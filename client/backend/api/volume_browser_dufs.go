package api

// Shared Full/Community helper; panel authentication terminates at this proxy.
import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"path"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/docker/distribution/reference"
	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/filters"
	"github.com/docker/docker/api/types/mount"
	"github.com/docker/docker/errdefs"
	"github.com/docker/go-connections/nat"
	"github.com/gin-gonic/gin"
)

const volumeBrowseDufsImage = "sigoden/dufs:0.47.0"

var errDufsImageMissing = errors.New("本机没有可用的 Dufs 镜像，请先在镜像管理中下载 sigoden/dufs:0.47.0 或 sigoden/dufs:latest 后重试")

type dufsLocalImages interface {
	ImageInspectWithRaw(context.Context, string) (types.ImageInspect, []byte, error)
	ImageList(context.Context, types.ImageListOptions) ([]types.ImageSummary, error)
}

// A volume browser never downloads Dufs implicitly. Return the inspected image
// ID so a tag changed between lookup and creation cannot select another image.
func resolveLocalDufsImage(ctx context.Context, cli dufsLocalImages) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	inspect := func(name string) (string, error) {
		image, _, err := cli.ImageInspectWithRaw(ctx, name)
		if err != nil {
			if errdefs.IsNotFound(err) {
				return "", nil
			}
			return "", fmt.Errorf("检查本机 Dufs 镜像失败: %w", err)
		}
		if image.ID == "" {
			return "", errors.New("Docker 返回的 Dufs 镜像缺少镜像 ID")
		}
		return image.ID, nil
	}
	for _, name := range []string{volumeBrowseDufsImage, "sigoden/dufs:latest"} {
		id, err := inspect(name)
		if err != nil || id != "" {
			return id, err
		}
	}
	images, err := cli.ImageList(ctx, types.ImageListOptions{Filters: filters.NewArgs(filters.Arg("reference", "sigoden/dufs:*"))})
	if err != nil {
		return "", fmt.Errorf("读取本机 Dufs 镜像失败: %w", err)
	}
	type candidate struct {
		name  string
		patch int
	}
	candidates := []candidate{}
	for _, image := range images {
		for _, tag := range image.RepoTags {
			named, err := reference.ParseNormalizedNamed(tag)
			if err != nil || named.Name() != "docker.io/sigoden/dufs" {
				continue
			}
			tagged, ok := named.(reference.Tagged)
			if !ok {
				continue
			}
			// Only the known compatible 0.47 patch series is selected automatically.
			parts := strings.Split(tagged.Tag(), ".")
			if len(parts) != 3 || parts[0] != "0" || parts[1] != "47" {
				continue
			}
			patch, err := strconv.Atoi(parts[2])
			if err != nil || patch < 0 || strconv.Itoa(patch) != parts[2] {
				continue
			}
			candidates = append(candidates, candidate{tag, patch})
		}
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].patch == candidates[j].patch {
			return candidates[i].name < candidates[j].name
		}
		return candidates[i].patch > candidates[j].patch
	})
	for _, candidate := range candidates {
		id, err := inspect(candidate.name)
		if err != nil || id != "" {
			return id, err
		}
	}
	return "", errDufsImageMissing
}

// Docker helper traffic must never traverse an environment-configured proxy.
// A single pool is shared by streaming requests and readiness probes.
var volumeBrowserLocalTransport = func() *http.Transport {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	transport.DialContext = (&net.Dialer{Timeout: 3 * time.Second, KeepAlive: 30 * time.Second}).DialContext
	transport.ResponseHeaderTimeout = 15 * time.Second
	return transport
}()

// Dufs enumerates child directory entries before sending its JSON index. Slow
// disks can legitimately take longer than file metadata and health requests.
const volumeBrowserDirectoryTimeout = 2 * time.Minute

// Bound buffered index responses independently from streaming media/downloads.
var volumeBrowserDirectorySlots = make(chan struct{}, 2)
var volumeBrowserDirectoryTransport = func() *http.Transport {
	transport := volumeBrowserLocalTransport.Clone()
	transport.ResponseHeaderTimeout = volumeBrowserDirectoryTimeout
	return transport
}()

func volumeBrowserPrefix(id string) string { return "/api/volumes/browse/" + id + "/fb/" }

func volumeBrowserContainerConfig(s *volumeBrowseSession, volume string) (*container.Config, *container.HostConfig, error) {
	if s.Provider == "" {
		s.Provider = "dufs"
	}
	if !validateSessionID(s.ID) || (s.Provider != "dufs" && s.Provider != "filebrowser") {
		return nil, nil, errors.New("invalid browser session")
	}
	cfg := &container.Config{Image: volumeBrowseImage, User: "0:0", ExposedPorts: nat.PortSet{nat.Port("80/tcp"): {}},
		Labels: map[string]string{"tradis.managed": "true", "tradis.role": "volume-browser", "tradis.session": s.ID, "tradis.volume": volume, "tradis.browser": s.Provider}}
	host := &container.HostConfig{PortBindings: nat.PortMap{nat.Port("80/tcp"): {{HostIP: "127.0.0.1", HostPort: "0"}}},
		Mounts: []mount.Mount{{Type: mount.TypeVolume, Source: volume, Target: "/srv", ReadOnly: s.ReadOnly, VolumeOptions: &mount.VolumeOptions{NoCopy: true}}}}
	if s.Provider == "filebrowser" {
		cfg.Env = []string{"FB_NOAUTH=true", "FB_BASEURL=" + volumeBrowserPrefix(s.ID), "UID=0", "GID=0"}
		return cfg, host, nil
	}
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return nil, nil, err
	}
	s.HelperKey = hex.EncodeToString(secret)
	permission := "rw"
	if s.ReadOnly {
		permission = "ro"
	}
	cfg.Image = volumeBrowseDufsImage
	cfg.Env = []string{"DUFS_AUTH=tradis:" + s.HelperKey + "@/:" + permission}
	cfg.Cmd = []string{"/srv", "--bind", "0.0.0.0", "--port", "80", "--path-prefix", strings.TrimSuffix(volumeBrowserPrefix(s.ID), "/"), "--allow-search", "--allow-archive"}
	if !s.ReadOnly {
		cfg.Cmd = append(cfg.Cmd, "--allow-upload", "--allow-delete")
	}
	// No shell, host socket, privileged mode or traversal through outside symlinks.
	host.ReadonlyRootfs = true
	host.CapDrop = []string{"ALL"}
	host.CapAdd = []string{"DAC_OVERRIDE", "DAC_READ_SEARCH", "NET_BIND_SERVICE"}
	host.SecurityOpt = []string{"no-new-privileges:true"}
	return cfg, host, nil
}

func safeVolumeBrowserPath(path string) bool {
	if !strings.HasPrefix(path, "/") || strings.ContainsAny(path, "\\\x00\r\n") {
		return false
	}
	for _, part := range strings.Split(path, "/") {
		if part == ".." || part == "." {
			return false
		}
	}
	// Reject multiply encoded traversal/separators, while retaining ordinary names.
	lower := strings.ToLower(path)
	for _, encoded := range []string{"%2e", "%2f", "%5c", "%00", "%25"} {
		if strings.Contains(lower, encoded) {
			return false
		}
	}
	return true
}

func dufsDestination(raw, host, prefix string, target *url.URL) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Host != "" && !strings.EqualFold(u.Host, host)) || (u.Scheme != "" && u.Scheme != "http" && u.Scheme != "https") || !strings.HasPrefix(u.Path, prefix) || !safeVolumeBrowserPath(u.Path) {
		return "", errors.New("移动或复制的目标必须位于当前卷内")
	}
	u.Scheme, u.Host = target.Scheme, target.Host
	return u.String(), nil
}

type volumeBrowserWriteLock struct {
	busy chan struct{}
	refs int
}

var volumeBrowserWrites = struct {
	sync.Mutex
	locks map[string]*volumeBrowserWriteLock
}{locks: map[string]*volumeBrowserWriteLock{}}

// All helper sessions for one named volume share the mutation guard. Entries
// disappear after the last waiter, and waiting respects request cancellation.
func lockVolumeBrowserWrite(ctx context.Context, volume string) (func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	volumeBrowserWrites.Lock()
	lock := volumeBrowserWrites.locks[volume]
	if lock == nil {
		lock = &volumeBrowserWriteLock{busy: make(chan struct{}, 1)}
		volumeBrowserWrites.locks[volume] = lock
	}
	lock.refs++
	volumeBrowserWrites.Unlock()
	releaseRef := func() {
		volumeBrowserWrites.Lock()
		lock.refs--
		if lock.refs == 0 {
			delete(volumeBrowserWrites.locks, volume)
		}
		volumeBrowserWrites.Unlock()
	}
	select {
	case lock.busy <- struct{}{}:
		return func() { <-lock.busy; releaseRef() }, nil
	case <-ctx.Done():
		releaseRef()
		return nil, ctx.Err()
	}
}

func headDufsVolumePath(ctx context.Context, target *url.URL, requestPath string, s *volumeBrowseSession) (http.Header, bool, error) {
	u := &url.URL{Scheme: target.Scheme, Host: target.Host, Path: requestPath}
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, u.String(), nil)
	if err != nil {
		return nil, false, err
	}
	req.SetBasicAuth("tradis", s.HelperKey)
	client := &http.Client{Transport: volumeBrowserLocalTransport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return nil, false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return resp.Header, false, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, false, errors.New("cannot verify helper path")
	}
	return resp.Header, true, nil
}

func volumeBrowserETagMatches(condition, current string, weak bool) bool {
	for _, candidate := range strings.Split(condition, ",") {
		candidate = strings.TrimSpace(candidate)
		if candidate == "*" {
			return true
		}
		if weak {
			candidate = strings.TrimPrefix(candidate, "W/")
			current = strings.TrimPrefix(current, "W/")
		}
		if !strings.HasPrefix(candidate, "W/") && !strings.HasPrefix(current, "W/") && strings.HasPrefix(candidate, `"`) && strings.HasSuffix(candidate, `"`) && candidate == current {
			return true
		}
	}
	return false
}

// v0.47.0 only applies HTTP validators to reads and ignores Overwrite on MOVE.
// Verify explicit write preconditions while holding the per-volume guard.
func checkDufsWritePreconditions(c *gin.Context, s *volumeBrowseSession, target *url.URL, subPath, destination string) bool {
	requestPath := strings.TrimSuffix(volumeBrowserHelperPrefix(s), "/") + subPath
	noOverwrite := destination != "" && strings.EqualFold(strings.TrimSpace(c.GetHeader("Overwrite")), "F")
	if noOverwrite {
		u, _ := url.Parse(destination)
		requestPath = u.Path
	}
	ifMatch, ifNoneMatch, unmodified := c.GetHeader("If-Match"), c.GetHeader("If-None-Match"), c.GetHeader("If-Unmodified-Since")
	validateFile := (c.Request.Method == "PUT" || c.Request.Method == "PATCH") && (ifMatch != "" || ifNoneMatch != "" || unmodified != "")
	if !noOverwrite && !validateFile {
		return true
	}
	headers, exists, err := headDufsVolumePath(c.Request.Context(), target, requestPath, s)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": "无法确认目标文件状态，请重试"})
		return false
	}
	preconditionFailed := noOverwrite && exists
	if validateFile {
		if ifMatch != "" && (!exists || !volumeBrowserETagMatches(ifMatch, headers.Get("ETag"), false)) {
			preconditionFailed = true
		}
		if ifNoneMatch != "" && exists && volumeBrowserETagMatches(ifNoneMatch, headers.Get("ETag"), true) {
			preconditionFailed = true
		}
		if ifMatch == "" && unmodified != "" && exists {
			requested, requestErr := http.ParseTime(unmodified)
			modified, modifiedErr := http.ParseTime(headers.Get("Last-Modified"))
			if requestErr != nil || modifiedErr != nil || modified.After(requested) {
				preconditionFailed = true
			}
		}
	}
	if preconditionFailed {
		c.JSON(http.StatusPreconditionFailed, gin.H{"error": "文件已存在或已发生变化，请刷新后重试"})
		return false
	}
	return true
}

func newDufsVolumeProxy(target *url.URL, subPath, destination string, s *volumeBrowseSession) *httputil.ReverseProxy {
	prefix := volumeBrowserHelperPrefix(s)
	proxy := newVolumeBrowserProxy(target, strings.TrimSuffix(prefix, "/")+subPath)
	proxy.Transport = volumeBrowserCookieTransport{base: volumeBrowserLocalTransport}
	director := proxy.Director
	proxy.Director = func(req *http.Request) {
		webdav := make(http.Header)
		for _, key := range []string{"Depth", "Overwrite", "X-Update-Range"} {
			if value := req.Header.Get(key); value != "" {
				webdav.Set(key, value)
			}
		}
		director(req)
		// Never forward panel JWTs, cookies, custom credentials or helper tokens
		// supplied by a browser. Only this session's random helper key is used.
		for key := range req.Header {
			if strings.EqualFold(key, "X-Auth") || strings.EqualFold(key, "Accept-Encoding") {
				delete(req.Header, key)
			}
		}
		// Built-in HTML is adapted below; file bodies remain streamed untouched.
		req.Header.Set("Accept-Encoding", "identity")
		for key, values := range webdav {
			req.Header[key] = values
		}
		if destination != "" {
			req.Header.Set("Destination", destination)
		}
		req.SetBasicAuth("tradis", s.HelperKey)
		query := req.URL.Query()
		for key := range query {
			switch strings.ToLower(key) {
			case "token", "access_token", "jwt", "authorization", "auth_token":
				query.Del(key)
			}
		}
		req.URL.RawQuery = query.Encode()
	}
	proxy.ModifyResponse = func(resp *http.Response) error {
		if err := isolateVolumeBrowserResponse(resp); err != nil {
			return err
		}
		resp.Header.Del("WWW-Authenticate")
		resp.Header.Del("Access-Control-Allow-Origin")
		resp.Header.Del("Access-Control-Allow-Credentials")
		resp.Header.Set("X-Content-Type-Options", "nosniff")
		resp.Header.Set("Referrer-Policy", "no-referrer")
		resp.Header.Set("Cache-Control", "private, no-store")
		resp.Header.Set("Content-Security-Policy", "default-src 'self'; base-uri 'none'; frame-ancestors 'self'; object-src 'none'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; media-src 'self' blob:")
		// Dufs sets Content-Disposition on raw user files, never on its built-in
		// listing/editor UI. Active file contents must not execute on panel origin.
		if disposition := resp.Header.Get("Content-Disposition"); disposition != "" {
			resp.Header.Set("Content-Security-Policy", "sandbox; default-src 'none'; frame-ancestors 'self'")
			contentType, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
			if contentType == "text/html" || contentType == "application/xhtml+xml" || contentType == "image/svg+xml" {
				_, params, err := mime.ParseMediaType(disposition)
				if err != nil {
					params = nil
				}
				resp.Header.Set("Content-Disposition", mime.FormatMediaType("attachment", params))
			}
		} else {
			if err := adaptDufsVolumeJSON(resp, prefix, volumeBrowserPrefix(s.ID)); err != nil {
				return err
			}
			if err := adaptDufsVolumeUI(resp, prefix, volumeBrowserPrefix(s.ID)); err != nil {
				return err
			}
		}
		if location := resp.Header.Get("Location"); location != "" {
			u, err := url.Parse(location)
			if err != nil || u.User != nil || (u.Host != "" && !strings.EqualFold(u.Host, target.Host)) {
				return errors.New("invalid helper redirect")
			}
			if !strings.HasPrefix(u.Path, prefix) || !safeVolumeBrowserPath(u.Path) {
				return errors.New("helper redirect outside session")
			}
			u.Scheme, u.Host = "", ""
			u.Path = volumeBrowserPrefix(s.ID) + strings.TrimPrefix(u.Path, prefix)
			u.RawPath = ""
			resp.Header.Set("Location", u.String())
		}
		return nil
	}
	return proxy
}

func serveDufsVolumeBrowser(c *gin.Context, s *volumeBrowseSession, target *url.URL, subPath string) {
	if s.HelperKey == "" || !safeVolumeBrowserPath(subPath) {
		c.JSON(400, gin.H{"error": "卷浏览路径无效"})
		return
	}
	for key := range c.Request.URL.Query() {
		if strings.EqualFold(key, "tokengen") {
			c.JSON(http.StatusForbidden, gin.H{"error": "卷浏览器不提供独立分享令牌"})
			return
		}
	}
	read := false
	switch c.Request.Method {
	case "GET", "HEAD", "OPTIONS", "PROPFIND", "CHECKAUTH":
		read = true
	case "PUT", "PATCH", "DELETE", "MKCOL", "MOVE", "COPY":
	default:
		c.JSON(405, gin.H{"error": "不支持此操作"})
		return
	}
	if s.ReadOnly && !read {
		c.JSON(403, gin.H{"error": "此卷正在使用中，只能读取"})
		return
	}
	// Uploads need a transfer budget, while metadata and other mutations stay
	// short. Raw GET downloads and media inherit browser cancellation.
	directory := c.Request.Method == http.MethodGet && c.Request.URL.Query().Has("json")
	if c.Request.Method != http.MethodGet || directory || c.Request.URL.Query().Has("edit") || c.Request.URL.Query().Has("view") {
		budget := 30 * time.Second
		if directory {
			budget = volumeBrowserDirectoryTimeout
		}
		if c.Request.Method == http.MethodPut || c.Request.Method == http.MethodPatch {
			budget = 10 * time.Minute
		}
		ctx, cancel := context.WithTimeout(c.Request.Context(), budget)
		defer cancel()
		c.Request = c.Request.WithContext(ctx)
	}
	destination := ""
	if c.Request.Method == "MOVE" || c.Request.Method == "COPY" {
		var err error
		destination, err = dufsDestination(c.GetHeader("Destination"), c.Request.Host, volumeBrowserPrefix(s.ID), target)
		if err != nil {
			c.JSON(400, gin.H{"error": err.Error()})
			return
		}
		u, _ := url.Parse(destination)
		sourcePath := path.Clean(strings.TrimSuffix(volumeBrowserPrefix(s.ID), "/") + subPath)
		destinationPath := path.Clean(u.Path)
		if destinationPath == sourcePath || strings.HasPrefix(destinationPath, sourcePath+"/") {
			c.JSON(http.StatusBadRequest, gin.H{"error": "目标不能是原路径或其子目录"})
			return
		}
		u.Path = volumeBrowserHelperPrefix(s) + strings.TrimPrefix(u.Path, volumeBrowserPrefix(s.ID))
		u.RawPath = ""
		destination = u.String()
	}
	if !read {
		volumeKey := s.VolumeName
		if volumeKey == "" {
			volumeKey = s.ID
		}
		waitCtx, cancelWait := context.WithTimeout(c.Request.Context(), 30*time.Second)
		release, err := lockVolumeBrowserWrite(waitCtx, volumeKey)
		cancelWait()
		if err != nil {
			c.JSON(http.StatusGatewayTimeout, gin.H{"error": "文件操作等待超时，请重试"})
			return
		}
		defer release()
		if !checkDufsWritePreconditions(c, s, target, subPath, destination) {
			return
		}
	}
	proxy := newDufsVolumeProxy(target, subPath, destination, s)
	if directory {
		select {
		case volumeBrowserDirectorySlots <- struct{}{}:
			defer func() { <-volumeBrowserDirectorySlots }()
		case <-c.Request.Context().Done():
			c.JSON(http.StatusGatewayTimeout, gin.H{"error": "目录读取等待超时，请重试"})
			return
		}
		proxy.Transport = volumeBrowserCookieTransport{base: volumeBrowserDirectoryTransport}
	}
	proxy.ErrorHandler = func(w http.ResponseWriter, request *http.Request, err error) {
		if errors.Is(request.Context().Err(), context.Canceled) {
			return
		}
		if errors.Is(err, errDufsIndexTooLarge) {
			c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "目录内容过多，请按子文件夹整理后重试"})
			return
		}
		var timeout net.Error
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(request.Context().Err(), context.DeadlineExceeded) || errors.As(err, &timeout) && timeout.Timeout() {
			message := "文件操作超时，请刷新核对结果"
			if directory {
				message = "目录读取超时，请稍后刷新"
			}
			c.JSON(http.StatusGatewayTimeout, gin.H{"error": message})
			return
		}
		c.JSON(http.StatusBadGateway, gin.H{"error": "卷浏览服务连接中断，请刷新重试"})
	}
	proxy.ServeHTTP(c.Writer, c.Request)
}
