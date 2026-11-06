package api

import (
	"context"
	"crypto/rand"
	"dockerpanel/backend/pkg/database"
	"dockerpanel/backend/pkg/docker"
	"dockerpanel/backend/pkg/settings"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/filters"
	"github.com/docker/go-connections/nat"
	"github.com/gin-gonic/gin"
)

const (
	volumeBrowseImage          = "filebrowser/filebrowser:v2.59.0"
	volumeBrowseTTL            = 2 * time.Minute
	volumeBrowseStartTimeout   = 30 * time.Second
	volumeBrowseCleanupTimeout = 5 * time.Second
)

type volumeBrowseSession struct {
	ID              string
	VolumeName      string
	ContainerID     string
	TargetHost      string
	Provider        string
	HelperKey       string
	HelperSessionID string
	ImageID         string
	ReadOnly        bool
	LastSeen        time.Time
	Requests        int
}

var (
	volumeBrowseMu       sync.Mutex
	volumeBrowseSessions = map[string]*volumeBrowseSession{}
	volumeBrowseStarting = map[string]struct{}{}
	volumeBrowseStarts   = make(chan struct{}, 2)
	volumeBrowseOnce     sync.Once
)

func startVolumeBrowse(c *gin.Context) {
	if !requireAdmin(c) {
		return
	}

	volumeName := strings.TrimSpace(c.Param("name"))
	if volumeName == "" {
		respondError(c, http.StatusBadRequest, "invalid volume", nil)
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), volumeBrowseStartTimeout)
	defer cancel()
	startedAt := time.Now()
	release, err := acquireVolumeBrowseStart(ctx)
	if err != nil {
		respondError(c, http.StatusGatewayTimeout, "卷浏览器启动等待超时，请重试", nil)
		return
	}
	defer release()
	cli, err := docker.NewDockerClientWithContext(ctx)
	if err != nil {
		respondError(c, http.StatusInternalServerError, "docker client init failed", err)
		return
	}
	defer cli.Close()

	if _, err := cli.VolumeInspect(ctx, volumeName); err != nil {
		respondError(c, http.StatusNotFound, "volume not found", err)
		return
	}

	readOnly := isVolumeInUse(ctx, cli, volumeName)
	configured, err := settings.GetSettings()
	if err != nil {
		respondError(c, http.StatusInternalServerError, "无法读取卷浏览器配置", nil)
		return
	}
	sid := newSessionID()
	access := &volumeBrowseSession{ID: sid, VolumeName: volumeName, Provider: configured.VolumeBrowserProvider, ReadOnly: readOnly}
	cfg, hostCfg, err := volumeBrowserContainerConfig(access, volumeName)
	if err != nil {
		respondError(c, http.StatusInternalServerError, "无法初始化卷浏览会话", nil)
		return
	}
	if access.Provider == "dufs" {
		cfg.Image, err = resolveLocalDufsImage(ctx, cli)
		if err != nil {
			if errors.Is(err, errDufsImageMissing) {
				respondError(c, http.StatusConflict, errDufsImageMissing.Error(), nil)
			} else {
				respondError(c, http.StatusBadGateway, "无法检查本机 Dufs 镜像，请检查 Docker 服务后重试", err)
			}
			return
		}
	} else if err := ensureImage(ctx, cli, cfg.Image); err != nil {
		respondError(c, http.StatusInternalServerError, "pull image failed", err)
		return
	}
	access.ImageID = cfg.Image

	// Track construction before Docker sees the container so the orphan reaper
	// cannot remove a helper that is still starting.
	volumeBrowseMu.Lock()
	volumeBrowseStarting[sid] = struct{}{}
	volumeBrowseMu.Unlock()
	defer func() {
		volumeBrowseMu.Lock()
		delete(volumeBrowseStarting, sid)
		volumeBrowseMu.Unlock()
	}()
	volumeBrowseOnce.Do(startVolumeBrowseReaper)
	helperAt := time.Now()
	reused, releaseReuse := reuseIdleVolumeBrowser(ctx, cli, access)
	defer releaseReuse()
	if !reused {
		err = startVolumeBrowserHelper(ctx, cli, cfg, hostCfg, access)
	}
	if err != nil || ctx.Err() != nil {
		if reused {
			removeVolumeBrowseHelper(cli, access.ContainerID)
		}
		respondError(c, http.StatusBadGateway, "卷浏览器未能启动，请重新打开", nil)
		return
	}
	c.Header("Server-Timing", fmt.Sprintf("prepare;dur=%.1f, helper;dur=%.1f", helperAt.Sub(startedAt).Seconds()*1000, time.Since(helperAt).Seconds()*1000))
	delivered := false
	defer func() {
		if !delivered || ctx.Err() != nil {
			volumeBrowseMu.Lock()
			delete(volumeBrowseSessions, sid)
			volumeBrowseMu.Unlock()
			removeVolumeBrowseHelper(cli, access.ContainerID)
		}
	}()

	volumeBrowseMu.Lock()
	access.LastSeen = time.Now()
	volumeBrowseSessions[sid] = access
	volumeBrowseMu.Unlock()

	c.JSON(http.StatusOK, gin.H{
		"sessionId": sid,
		"url":       "/api/volumes/browse/" + sid + "/ui",
		"readOnly":  readOnly,
		"provider":  access.Provider,
		"baseUrl":   volumeBrowserPrefix(sid),
	})
	delivered = true
}

func acquireVolumeBrowseStart(ctx context.Context) (func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	select {
	case volumeBrowseStarts <- struct{}{}:
		return func() { <-volumeBrowseStarts }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func removeVolumeBrowseHelper(cli *docker.Client, id string) {
	ctx, cancel := context.WithTimeout(context.Background(), volumeBrowseCleanupTimeout)
	defer cancel()
	_ = cli.ContainerRemove(ctx, id, types.ContainerRemoveOptions{Force: true, RemoveVolumes: true})
}

func startVolumeBrowserHelper(ctx context.Context, cli *docker.Client, cfg *container.Config, hostCfg *container.HostConfig, access *volumeBrowseSession) (err error) {
	if err := ctx.Err(); err != nil {
		return err
	}
	// A canceled create can reach Docker without delivering its response. The
	// deterministic, session-specific name still permits best-effort cleanup.
	id := fmt.Sprintf("tradis_volume_%s_%d", access.ID, time.Now().UnixMilli())
	defer func() {
		if err != nil {
			removeVolumeBrowseHelper(cli, id)
		}
	}()
	created, err := cli.ContainerCreate(ctx, cfg, hostCfg, nil, nil, id)
	if err != nil {
		return err
	}
	if created.ID == "" {
		return errors.New("helper container id missing")
	}
	id = created.ID
	if err := cli.ContainerStart(ctx, id, types.ContainerStartOptions{}); err != nil {
		return err
	}
	addressCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var targetHost string
	for targetHost == "" {
		ins, inspectErr := cli.ContainerInspect(addressCtx, id)
		if inspectErr == nil {
			targetHost = pickContainerHost(ins)
		}
		if err := addressCtx.Err(); err != nil {
			return err
		}
		if targetHost == "" {
			if err := waitVolumeBrowserRetry(addressCtx); err != nil {
				return err
			}
		}
	}
	if err := waitForVolumeBrowserReady(ctx, cli, id, targetHost, access); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	access.ContainerID, access.TargetHost = id, targetHost
	return nil
}

func waitVolumeBrowserRetry(ctx context.Context) error {
	timer := time.NewTimer(200 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func volumeBrowseUI(c *gin.Context) {
	if !requireAdmin(c) {
		return
	}

	sid := strings.TrimSpace(c.Param("sid"))
	if !validateSessionID(sid) {
		respondError(c, http.StatusBadRequest, "invalid session id", nil)
		return
	}
	s := getVolumeBrowseSession(sid)
	if s == nil {
		respondError(c, http.StatusNotFound, "session not found", nil)
		return
	}
	tp := "/api/volumes/browse/" + sid + "/fb/"
	hb := "/api/volumes/browse/" + sid + "/heartbeat"
	cl := "/api/volumes/browse/" + sid + "/close"

	html := `<!doctype html>
<html lang="zh-CN">
<head>
  <meta charset="utf-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1" />
  <link rel="icon" href="data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 32 32'%3E%3Crect width='32' height='32' fill='%230b0f19'/%3E%3Ctext x='16' y='21' font-size='14' text-anchor='middle' fill='%23e5e7eb'%3EFB%3C/text%3E%3C/svg%3E" />
  <title>卷文件浏览器</title>
  <style>
    html, body { height: 100%; margin: 0; background: #0b0f19; }
    .bar { height: 44px; display:flex; align-items:center; padding:0 12px; color:#e5e7eb; font: 14px system-ui, -apple-system, Segoe UI, Roboto, sans-serif; }
    .bar .hint { opacity: 0.75; }
    iframe { width: 100%; height: calc(100% - 44px); border: 0; background: #fff; }
  </style>
</head>
<body>
  <div class="bar">
    <div class="hint">关闭此页面将自动清理临时容器。</div>
  </div>
  <iframe id="fb"></iframe>
  <script>
    const iframe = document.getElementById('fb');
    const iframeUrl = new URL('` + tp + `', location.origin);

    const hbUrl = new URL('` + hb + `', location.origin);
    const closeUrl = new URL('` + cl + `', location.origin);

    let timer;
    let stopped = false;
    let pending = false;
    const stop = (message) => {
      stopped = true;
      clearTimeout(timer);
      iframe.remove();
      const hint = document.querySelector('.hint');
      hint.textContent = message;
      hint.setAttribute('role', 'alert');
    };
    const tick = async () => {
      if (stopped || pending) return;
      clearTimeout(timer);
      pending = true;
      const controller = new AbortController();
      const timeout = setTimeout(() => controller.abort(), 10000);
      try {
        const response = await fetch(hbUrl.toString(), { method: 'POST', credentials: 'same-origin', signal: controller.signal });
        if (stopped) return;
        if (!response.ok) {
          const message = response.status === 401 || response.status === 403
            ? '登录已失效，请回到面板登录后重新打开卷浏览器。'
            : response.status === 404
              ? '浏览会话已结束，请关闭此页面并从面板重新打开卷浏览器。'
              : '无法连接卷浏览器，请关闭此页面并从面板重新打开。';
          stop(message);
          return;
        }
        if (!iframe.hasAttribute('src')) iframe.src = iframeUrl.toString();
      } catch (e) {
        if (!stopped) stop('无法连接卷浏览器，请关闭此页面并从面板重新打开。');
      } finally {
        clearTimeout(timeout);
        pending = false;
        if (!stopped) timer = setTimeout(tick, 15000);
      }
    };
    tick();

    const close = () => {
      if (stopped) return;
      stopped = true;
      clearTimeout(timer);
      try {
        if (navigator.sendBeacon) {
          navigator.sendBeacon(closeUrl.toString(), '');
        } else {
          fetch(closeUrl.toString(), { method: 'POST', keepalive: true, credentials: 'same-origin' }).catch(() => {});
        }
      } catch (e) {}
    };
    window.addEventListener('beforeunload', close);
  </script>
</body>
</html>`

	c.Header("Content-Type", "text/html; charset=utf-8")
	c.String(http.StatusOK, html)
}

func volumeBrowseHeartbeat(c *gin.Context) {
	if !requireAdmin(c) {
		return
	}
	sid := strings.TrimSpace(c.Param("sid"))
	if !validateSessionID(sid) {
		respondError(c, http.StatusBadRequest, "invalid session id", nil)
		return
	}
	volumeBrowseMu.Lock()
	s := volumeBrowseSessions[sid]
	if s != nil {
		s.LastSeen = time.Now()
	}
	volumeBrowseMu.Unlock()
	if s == nil {
		respondError(c, http.StatusNotFound, "session not found", nil)
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func volumeBrowseClose(c *gin.Context) {
	if !requireAdmin(c) {
		return
	}
	sid := strings.TrimSpace(c.Param("sid"))
	if !validateSessionID(sid) {
		respondError(c, http.StatusBadRequest, "invalid session id", nil)
		return
	}
	_ = closeVolumeBrowseSession(sid)
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func volumeBrowseProxy(c *gin.Context) {
	if !requireAdmin(c) {
		return
	}

	sid := strings.TrimSpace(c.Param("sid"))
	if !validateSessionID(sid) {
		respondError(c, http.StatusBadRequest, "invalid session id", nil)
		return
	}

	s, release := beginVolumeBrowseRequest(sid)
	if s == nil {
		respondError(c, http.StatusNotFound, "session not found", nil)
		return
	}
	defer release()

	subPath := c.Param("path")
	if strings.TrimSpace(subPath) == "" {
		subPath = "/"
	}
	basePrefix := "/api/volumes/browse/" + sid + "/fb/"
	basePrefixNoSlash := strings.TrimSuffix(basePrefix, "/")

	target := &url.URL{Scheme: "http", Host: s.TargetHost}
	if s.Provider == "dufs" {
		serveDufsVolumeBrowser(c, s, target, subPath)
		return
	}
	proxy := newVolumeBrowserProxy(target, subPath)
	proxy.ModifyResponse = func(resp *http.Response) error {
		if err := isolateVolumeBrowserResponse(resp); err != nil {
			return err
		}
		ct := strings.ToLower(strings.TrimSpace(resp.Header.Get("Content-Type")))
		isHTML := strings.Contains(ct, "text/html")
		if !isHTML {
			return nil
		}

		p := ""
		if resp.Request != nil && resp.Request.URL != nil {
			p = strings.ToLower(strings.TrimSpace(resp.Request.URL.Path))
		}
		if strings.HasSuffix(p, ".js") || strings.HasSuffix(p, ".mjs") || strings.HasSuffix(p, ".css") {
			_ = resp.Body.Close()
			msg := "卷浏览器资源加载失败，请关闭后重新打开"

			resp.StatusCode = http.StatusBadGateway
			resp.Status = http.StatusText(resp.StatusCode)
			resp.Header.Set("Content-Type", "text/plain; charset=utf-8")
			resp.Body = io.NopCloser(strings.NewReader(msg))
			resp.ContentLength = int64(len(msg))
			resp.Header.Del("Content-Length")
			return nil
		}

		body, err := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
		if err != nil {
			return err
		}
		_ = resp.Body.Close()

		s := string(body)
		s = strings.ReplaceAll(s, "\"BaseURL\":\"\"", "\"BaseURL\":\""+basePrefixNoSlash+"\"")
		s = strings.ReplaceAll(s, "\"StaticURL\":\"/static\"", "\"StaticURL\":\""+basePrefixNoSlash+"/static\"")
		s = strings.ReplaceAll(s, "\"LogoutPage\":\"/login\"", "\"LogoutPage\":\""+basePrefixNoSlash+"/login\"")
		s = strings.ReplaceAll(s, "\"/static/", "\""+basePrefixNoSlash+"/static/")
		s = strings.ReplaceAll(s, "'/static/", "'"+basePrefixNoSlash+"/static/")
		s = strings.ReplaceAll(s, "src=/static/", "src="+basePrefixNoSlash+"/static/")
		s = strings.ReplaceAll(s, "href=/static/", "href="+basePrefixNoSlash+"/static/")

		s = strings.ReplaceAll(s, "\"/assets/", "\""+basePrefixNoSlash+"/assets/")
		s = strings.ReplaceAll(s, "'/assets/", "'"+basePrefixNoSlash+"/assets/")
		s = strings.ReplaceAll(s, "src=/assets/", "src="+basePrefixNoSlash+"/assets/")
		s = strings.ReplaceAll(s, "href=/assets/", "href="+basePrefixNoSlash+"/assets/")

		s = strings.ReplaceAll(s, "\"/favicon", "\""+basePrefixNoSlash+"/favicon")
		s = strings.ReplaceAll(s, "'/favicon", "'"+basePrefixNoSlash+"/favicon")

		resp.Body = io.NopCloser(strings.NewReader(s))
		resp.ContentLength = int64(len(s))
		resp.Header.Del("Content-Length")
		return nil
	}
	proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		if status := inspectVolumeBrowseContainerStatus(s.ContainerID); status != "" {
			err = fmt.Errorf("%w; helper status: %s", err, status)
		}
		respondError(c, http.StatusBadGateway, "proxy failed", err)
	}
	proxy.ServeHTTP(c.Writer, c.Request)
}

func waitForVolumeBrowserReady(ctx context.Context, cli *docker.Client, containerID, targetHost string, access *volumeBrowseSession) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	httpClient := &http.Client{Timeout: 1200 * time.Millisecond, Transport: volumeBrowserLocalTransport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	url := "http://" + targetHost + "/"
	method := http.MethodGet
	if access.Provider == "dufs" {
		url = "http://" + targetHost + volumeBrowserHelperPrefix(access) + "__dufs__/health"
		method = http.MethodHead
	}
	var lastErr error

	for {
		select {
		case <-ctx.Done():
			if err := ctx.Err(); errors.Is(err, context.Canceled) || access.Provider == "dufs" {
				return err
			}
			if lastErr != nil {
				return fmt.Errorf("timeout waiting for file browser at %s: %w; logs: %s", targetHost, lastErr, readVolumeBrowseContainerLogs(containerID))
			}
			return fmt.Errorf("timeout waiting for file browser at %s; logs: %s", targetHost, readVolumeBrowseContainerLogs(containerID))
		default:
		}

		req, err := http.NewRequestWithContext(ctx, method, url, nil)
		if err != nil {
			return err
		}
		if access.Provider == "dufs" {
			req.SetBasicAuth("tradis", access.HelperKey)
		}
		resp, err := httpClient.Do(req)
		if err == nil {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 16*1024))
			_ = resp.Body.Close()
			if resp.StatusCode >= 200 && resp.StatusCode < 400 {
				return nil
			}
			lastErr = fmt.Errorf("http status %d", resp.StatusCode)
		} else {
			lastErr = err
		}
		// A healthy HTTP endpoint needs no additional Docker round trip. Inspect
		// only failed probes to distinguish a stopped helper from slow startup.
		ins, err := cli.ContainerInspect(ctx, containerID)
		if err == nil && ins.State != nil && !ins.State.Running {
			if access.Provider == "dufs" {
				return errors.New("卷浏览器启动失败，请检查 Docker 服务后重试")
			}
			return fmt.Errorf("helper container exited with code %d: %s; logs: %s", ins.State.ExitCode, strings.TrimSpace(ins.State.Error), readVolumeBrowseContainerLogs(containerID))
		}

		if err := waitVolumeBrowserRetry(ctx); err != nil {
			return err
		}
	}
}

func inspectVolumeBrowseContainerStatus(containerID string) string {
	if strings.TrimSpace(containerID) == "" {
		return ""
	}
	cli, err := docker.NewDockerClient()
	if err != nil {
		return ""
	}
	defer cli.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	ins, err := cli.ContainerInspect(ctx, containerID)
	if err != nil {
		return err.Error()
	}

	parts := []string{}
	if ins.State != nil {
		parts = append(parts, "state="+strings.TrimSpace(ins.State.Status))
		if ins.State.Health != nil {
			parts = append(parts, "health="+strings.TrimSpace(ins.State.Health.Status))
		}
		if !ins.State.Running {
			parts = append(parts, fmt.Sprintf("exitCode=%d", ins.State.ExitCode))
		}
	}
	if logs := readVolumeBrowseContainerLogs(containerID); logs != "" {
		parts = append(parts, "logs="+logs)
	}
	return strings.Join(parts, "; ")
}

func readVolumeBrowseContainerLogs(containerID string) string {
	if strings.TrimSpace(containerID) == "" {
		return ""
	}
	cli, err := docker.NewDockerClient()
	if err != nil {
		return ""
	}
	defer cli.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	rc, err := cli.ContainerLogs(ctx, containerID, types.ContainerLogsOptions{
		ShowStdout: true,
		ShowStderr: true,
		Tail:       "30",
	})
	if err != nil {
		return err.Error()
	}
	defer rc.Close()

	b, err := io.ReadAll(io.LimitReader(rc, 16*1024))
	if err != nil {
		return err.Error()
	}
	logs := strings.TrimSpace(string(b))
	if len(logs) > 2000 {
		logs = logs[len(logs)-2000:]
	}
	return logs
}

func startVolumeBrowseReaper() {
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			expired := make([]string, 0, 8)
			now := time.Now()
			volumeBrowseMu.Lock()
			for sid, s := range volumeBrowseSessions {
				if s == nil {
					expired = append(expired, sid)
					continue
				}
				if s.Requests == 0 && now.Sub(s.LastSeen) > volumeBrowseTTL {
					expired = append(expired, sid)
				}
			}
			volumeBrowseMu.Unlock()
			for _, sid := range expired {
				_ = closeVolumeBrowseSessionBefore(sid, now.Add(-volumeBrowseTTL))
			}
			cleanupOrphanVolumeBrowsers()
		}
	}()
}

func cleanupOrphanVolumeBrowsers() {
	cli, err := docker.NewDockerClient()
	if err != nil {
		return
	}
	defer cli.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	args := filters.NewArgs(
		filters.Arg("label", "tradis.role=volume-browser"),
	)
	list, err := cli.ContainerList(ctx, types.ContainerListOptions{All: true, Filters: args})
	if err != nil {
		return
	}
	for _, c := range list {
		sid := strings.TrimSpace(c.Labels["tradis.session"])
		volumeBrowseMu.Lock()
		_, starting := volumeBrowseStarting[sid]
		s := volumeBrowseSessions[sid]
		active := starting || (s != nil && s.ContainerID == c.ID)
		if idle := volumeBrowseIdle[c.ID]; idle != nil {
			if time.Since(idle.LastSeen) < volumeBrowserIdleTTL {
				active = true
			} else {
				delete(volumeBrowseIdle, c.ID)
			}
		}
		if !active {
			for _, session := range volumeBrowseSessions {
				if session != nil && session.ContainerID == c.ID {
					active = true
					break
				}
			}
		}
		volumeBrowseMu.Unlock()
		if !active {
			_ = cli.ContainerRemove(ctx, c.ID, types.ContainerRemoveOptions{Force: true, RemoveVolumes: true})
			continue
		}
	}
}

func closeVolumeBrowseSession(sid string) error {
	return closeVolumeBrowseSessionBefore(sid, time.Time{})
}

func takeVolumeBrowseSession(sid string, expiredBefore time.Time) *volumeBrowseSession {
	s, _ := takeVolumeBrowseSessionForClose(sid, expiredBefore, false)
	return s
}

func takeVolumeBrowseSessionForClose(sid string, expiredBefore time.Time, retain bool) (*volumeBrowseSession, bool) {
	s := (*volumeBrowseSession)(nil)
	volumeBrowseMu.Lock()
	defer volumeBrowseMu.Unlock()
	if v, ok := volumeBrowseSessions[sid]; ok {
		// Heartbeats or requests may have arrived after the reaper's scan.
		if !expiredBefore.IsZero() && v != nil && (v.Requests > 0 || v.LastSeen.After(expiredBefore)) {
			return nil, false
		}
		s = v
		delete(volumeBrowseSessions, sid)
	}
	return s, retain && retainIdleVolumeBrowserLocked(s)
}

func closeVolumeBrowseSessionBefore(sid string, expiredBefore time.Time) error {
	s, retained := takeVolumeBrowseSessionForClose(sid, expiredBefore, expiredBefore.IsZero())
	if s == nil {
		return nil
	}

	if !retained {
		cli, err := docker.NewDockerClient()
		if err == nil {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			_ = cli.ContainerRemove(ctx, s.ContainerID, types.ContainerRemoveOptions{Force: true, RemoveVolumes: true})
			cli.Close()
		}
	}

	return nil
}

func beginVolumeBrowseRequest(sid string) (*volumeBrowseSession, func()) {
	volumeBrowseMu.Lock()
	defer volumeBrowseMu.Unlock()
	s := volumeBrowseSessions[sid]
	if s == nil {
		return nil, func() {}
	}
	s.Requests++
	s.LastSeen = time.Now()
	copy := *s
	var once sync.Once
	return &copy, func() {
		once.Do(func() {
			volumeBrowseMu.Lock()
			defer volumeBrowseMu.Unlock()
			if volumeBrowseSessions[sid] == s {
				s.Requests--
				s.LastSeen = time.Now()
			}
		})
	}
}

func getVolumeBrowseSession(sid string) *volumeBrowseSession {
	volumeBrowseMu.Lock()
	defer volumeBrowseMu.Unlock()
	s := volumeBrowseSessions[sid]
	if s == nil {
		return nil
	}
	cp := *s
	return &cp
}

func newSessionID() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// validateSessionID 验证 Session ID 格式：必须是24字符的十六进制字符串
func validateSessionID(sid string) bool {
	if len(sid) != 24 {
		return false
	}
	_, err := hex.DecodeString(sid)
	return err == nil
}

func pickContainerHost(ins types.ContainerJSON) string {
	if ins.NetworkSettings != nil {
		if ins.NetworkSettings.Ports != nil {
			if bindings, ok := ins.NetworkSettings.Ports[nat.Port("80/tcp")]; ok && len(bindings) > 0 {
				hostPort := strings.TrimSpace(bindings[0].HostPort)
				if hostPort != "" {
					return "127.0.0.1:" + hostPort
				}
			}
		}
		if ip := strings.TrimSpace(ins.NetworkSettings.IPAddress); ip != "" {
			return ip + ":80"
		}
		for _, n := range ins.NetworkSettings.Networks {
			if n == nil {
				continue
			}
			if ip := strings.TrimSpace(n.IPAddress); ip != "" {
				return ip + ":80"
			}
		}
	}
	return ""
}

func ensureImage(ctx context.Context, cli *docker.Client, image string) error {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	if _, _, err := cli.ImageInspectWithRaw(ctx, image); err == nil {
		return nil
	}
	rc, err := cli.ImagePull(ctx, image, types.ImagePullOptions{})
	if err != nil {
		return err
	}
	defer rc.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(rc, 2*1024*1024))
	return nil
}

func isVolumeInUse(ctx context.Context, cli *docker.Client, volName string) bool {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	containers, err := cli.ContainerList(ctx, types.ContainerListOptions{All: true, Filters: filters.NewArgs(filters.Arg("volume", volName))})
	if err != nil {
		return true
	}
	for _, ctr := range containers {
		if ctr.Labels["tradis.role"] == "volume-browser" {
			continue
		}
		for _, m := range ctr.Mounts {
			if m.Type == "volume" && strings.TrimSpace(m.Name) == volName {
				return true
			}
		}
	}
	return false
}

func requireAdmin(c *gin.Context) bool {
	// Both client editions currently authenticate local management accounts;
	// neither has a non-administrator role. Revalidate the stable identity and
	// session version supplied by AuthMiddleware. Mutable names and unrelated
	// account rows must not restrict a valid management session.
	id, version := c.GetInt("user_id"), c.GetInt("token_version")
	if id > 0 && version > 0 && database.GetDB() != nil {
		var currentVersion int
		err := database.GetDB().QueryRowContext(c.Request.Context(),
			"SELECT token_version FROM users WHERE id = ?", id).Scan(&currentVersion)
		if err == nil && currentVersion == version {
			return true
		}
	}
	respondError(c, http.StatusForbidden, "管理员权限 required", nil)
	return false
}
