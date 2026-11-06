package api

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
	"sync"
	"time"

	"dockerpanel/backend/pkg/docker"
	"dockerpanel/backend/pkg/logging"
	"dockerpanel/backend/pkg/secrets"
	"github.com/docker/docker/api/types"
)

func resolveAppStoreCompose(ctx context.Context, dir string, env []string) ([]byte, error) {
	cmd, cleanup, err := newDockerCommand(ctx, dir, env, []string{"compose", "config", "--format", "json"})
	if err != nil {
		return nil, err
	}
	defer cleanup()
	// Compose warnings (for example an obsolete version key) are on stderr;
	// never mix them into JSON or persist the resolved environment on failure.
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	output, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("%w: %s", err, appStoreDiagnostic(stderr.String()))
	}
	return output, nil
}

// Use a fresh, bounded read, including stopped containers which still own names.
var appStoreListContainers = func(ctx context.Context) ([]types.Container, error) {
	cli, err := docker.NewDockerClient()
	if err != nil {
		return nil, err
	}
	defer cli.Close()
	return cli.ContainerList(ctx, types.ContainerListOptions{All: true})
}

// Input is Compose's resolved JSON: interpolation and active profiles are owned
// by Compose, never reimplemented here. Do not log this potentially secret input.
func checkAppStoreContainerNames(ctx context.Context, config []byte) error {
	var model struct {
		Services map[string]struct {
			ContainerName string `json:"container_name"`
		} `json:"services"`
	}
	if err := json.Unmarshal(config, &model); err != nil || len(model.Services) == 0 {
		return fmt.Errorf("无法读取 Compose 解析后的服务配置")
	}
	wanted := map[string]bool{}
	for _, service := range model.Services {
		if service.ContainerName != "" {
			wanted[service.ContainerName] = true
		}
	}
	if len(wanted) == 0 {
		return nil
	}
	readCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	containers, err := appStoreListContainers(readCtx)
	if err != nil {
		return fmt.Errorf("检查容器名占用失败: %s", appStoreDiagnostic(err.Error()))
	}
	conflicts := map[string]bool{}
	for _, container := range containers {
		for _, name := range container.Names {
			name = strings.TrimPrefix(name, "/")
			if wanted[name] {
				conflicts[name] = true
			}
		}
	}
	if len(conflicts) > 0 {
		names := make([]string, 0, len(conflicts))
		for name := range conflicts {
			names = append(names, name)
		}
		sort.Strings(names)
		return fmt.Errorf("容器名已被占用: %s；请修改模板的 container_name 后重试", strings.Join(names, ", "))
	}
	return nil
}

const appStoreDiagnosticLimit = 8192

func appStoreDiagnostic(text string) string {
	text = strings.TrimSpace(logging.RedactText(secrets.RedactString(text)))
	if len(text) > appStoreDiagnosticLimit {
		text = "…" + strings.ToValidUTF8(text[len(text)-appStoreDiagnosticLimit:], "")
	}
	return text
}

type appStoreOutputTail struct {
	mu   sync.Mutex
	text string
}

func (tail *appStoreOutputTail) append(line string) {
	tail.mu.Lock()
	defer tail.mu.Unlock()
	tail.text = appStoreDiagnostic(tail.text + "\n" + line)
}

func (tail *appStoreOutputTail) failure(err error) string {
	tail.mu.Lock()
	defer tail.mu.Unlock()
	return appStoreDiagnostic(err.Error() + "\n" + tail.text)
}

// Never emit partial lines: a credential may straddle read boundaries. Discard
// oversized lines completely, keep draining, and retain later error messages.
func streamAppStoreOutput(r io.Reader, emit func(string)) {
	reader := bufio.NewReaderSize(r, 16*1024)
	discarding := false
	for {
		line, err := reader.ReadSlice('\n')
		if err == bufio.ErrBufferFull {
			discarding = true
			continue
		}
		if discarding {
			emit("[省略过长的命令输出行]")
			discarding = false
		} else {
			for _, part := range strings.Split(string(line), "\r") {
				if clean := appStoreDiagnostic(part); clean != "" {
					emit(clean)
				}
			}
		}
		if err != nil {
			return
		}
	}
}
