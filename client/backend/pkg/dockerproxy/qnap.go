// Package dockerproxy is shared by Full and Community Docker settings.
// It edits only the observed Container Station launcher; it never restarts Docker.
package dockerproxy

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"strings"
)

var (
	ErrUnavailable = errors.New("无法访问 Container Station 配置，请检查设备连接和 TRADIS 容器权限")
	ErrUnsupported = errors.New("Container Station 启动脚本格式不受支持，配置未修改")
	ErrConflict    = errors.New("Container Station 配置已变化，请重新读取后保存")
	ErrOverride    = errors.New("Docker 启动参数或配置文件另有代理设置，请先统一代理配置来源")
	ErrInvalid     = errors.New("代理地址无效，请使用完整的 HTTP 或 HTTPS 地址")
	ErrPlatform    = errors.New("当前设备尚不支持在线修改 Docker 代理")
	ErrDetection   = errors.New("无法确认 Docker 设备类型，请恢复设备连接后重试")
)

func ErrorCode(err error) string {
	for code, known := range map[string]error{"docker_proxy_conflict": ErrConflict, "docker_proxy_invalid": ErrInvalid, "docker_proxy_unsupported": ErrUnsupported, "docker_proxy_override": ErrOverride, "docker_proxy_unavailable": ErrUnavailable, "docker_proxy_platform": ErrPlatform} {
		if errors.Is(err, known) {
			return code
		}
	}
	return ""
}

func ErrorFromCode(code string) error {
	return map[string]error{"docker_proxy_conflict": ErrConflict, "docker_proxy_invalid": ErrInvalid, "docker_proxy_unsupported": ErrUnsupported, "docker_proxy_override": ErrOverride, "docker_proxy_unavailable": ErrUnavailable, "docker_proxy_platform": ErrPlatform}[code]
}

const DefaultNoProxy = "localhost,127.0.0.0/8,10.0.0.0/8,172.16.0.0/12,192.168.0.0/16,*.local,*.lan"
const RestartMessage = "代理配置已保存，重启 Container Station 后生效；重启会中断其管理的容器"
const maxFileBytes = 256 << 10
const blockBegin = "# BEGIN TRADIS DOCKER PROXY"
const blockEnd = "# END TRADIS DOCKER PROXY"

type Settings struct {
	Enabled    bool   `json:"enabled"`
	HTTPProxy  string `json:"HTTP Proxy"`
	HTTPSProxy string `json:"HTTPS Proxy"`
	NoProxy    string `json:"No Proxy"`
	Revision   string `json:"revision"`
}

type Status struct {
	Settings
	Platform         string   `json:"platform"`
	ConfigPath       string   `json:"config_path"`
	ProxySource      string   `json:"proxy_source"`
	RestartService   string   `json:"restart_service"`
	RestartCommand   string   `json:"restart_command"`
	PendingRestart   bool     `json:"pending_restart"`
	CanUpdateMirrors bool     `json:"can_update_mirrors"`
	RegistryMirrors  []string `json:"registry-mirrors"`
	Effective        Settings `json:"effective"`
	DefaultNoProxy   string   `json:"default_no_proxy"`
	Message          string   `json:"message"`
}

type hostFiles interface {
	Read(context.Context, string) ([]byte, error)
	Replace(context.Context, string, string, []byte) error
}

func digest(data []byte) string { sum := sha256.Sum256(data); return hex.EncodeToString(sum[:]) }

var installPathPattern = regexp.MustCompile(`^/share/[a-zA-Z0-9_./-]+/\.qpkg/container-station$`)

func installationPath(data []byte) (string, error) {
	section, found := "", ""
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section = strings.TrimSpace(line[1 : len(line)-1])
			continue
		}
		if section != "container-station" {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok || strings.TrimSpace(key) != "Install_Path" {
			continue
		}
		value = strings.Trim(strings.TrimSpace(value), `"`)
		if found != "" || !installPathPattern.MatchString(value) || path.Clean(value) != value {
			return "", ErrUnsupported
		}
		found = value
	}
	if found == "" {
		return "", ErrUnavailable
	}
	return found + "/script/run-docker.sh", nil
}

var launchPattern = regexp.MustCompile(`^[ \t]*exec[ \t]+(?:/[a-zA-Z0-9_./-]+/)?dockerd[ \t]+(?:\$DOCKER_OPTS|"\$DOCKER_OPTS"|\$\{DOCKER_OPTS\})[ \t]*(?:#.*)?$`)
var exportPattern = regexp.MustCompile(`^export[ \t]+(http_proxy|https_proxy|no_proxy|HTTP_PROXY|HTTPS_PROXY|NO_PROXY)=(.*)$`)
var assignmentPattern = regexp.MustCompile(`(?i)(?:^|[ \t;])(http_proxy|https_proxy|no_proxy)[ \t]*=`)
var proxyDirectivePattern = regexp.MustCompile(`(?im)^[^#\n]*(?:http_proxy|https_proxy|no_proxy)`)

// Parse only literal shell words. Never expand variables, source or execute the
// launcher when inspecting it. Unsupported expressions remain a visible error.
func literal(value string) (string, error) {
	var out strings.Builder
	quote := byte(0)
	for i := 0; i < len(value); i++ {
		c := value[i]
		if quote == '\'' {
			if c == '\'' {
				quote = 0
			} else {
				out.WriteByte(c)
			}
			continue
		}
		if c == '\\' {
			if i+1 == len(value) {
				return "", ErrUnsupported
			}
			if quote == '"' && !strings.ContainsRune("$`\"\\", rune(value[i+1])) {
				out.WriteByte(c)
			}
			i++
			out.WriteByte(value[i])
			continue
		}
		if quote == '"' {
			if c == '"' {
				quote = 0
			} else if c == '$' || c == '`' {
				return "", ErrUnsupported
			} else {
				out.WriteByte(c)
			}
			continue
		}
		switch c {
		case '\'', '"':
			quote = c
		case '$', '`', ';', '&', '|', '<', '>', '(', ')':
			return "", ErrUnsupported
		case ' ', '\t':
			rest := strings.TrimSpace(value[i:])
			if rest != "" && !strings.HasPrefix(rest, "#") {
				return "", ErrUnsupported
			}
			return out.String(), nil
		default:
			out.WriteByte(c)
		}
	}
	if quote != 0 {
		return "", ErrUnsupported
	}
	return out.String(), nil
}

func parseLauncher(data []byte) (Settings, int, error) {
	if len(data) == 0 || len(data) > maxFileBytes || strings.ContainsAny(string(data), "\x00\r") {
		return Settings{}, 0, ErrUnsupported
	}
	values := map[string]string{}
	lines := strings.Split(string(data), "\n")
	launch := -1
	for i, original := range lines {
		line := strings.TrimSpace(original)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if launch >= 0 {
			return Settings{}, 0, ErrUnsupported
		}
		if launchPattern.MatchString(original) {
			launch = i
			continue
		}
		if strings.Contains(line, "--http-proxy") || strings.Contains(line, "--https-proxy") || strings.Contains(line, "--no-proxy") || strings.Contains(line, "--config-file") {
			return Settings{}, 0, ErrOverride
		}
		if match := exportPattern.FindStringSubmatch(line); match != nil {
			v, err := literal(match[2])
			if err != nil {
				return Settings{}, 0, err
			}
			values[match[1]] = v
		} else if words := strings.Fields(line); len(words) > 1 && words[0] == "unset" {
			for _, key := range words[1:] {
				if key == "http_proxy" || key == "HTTP_PROXY" || key == "https_proxy" || key == "HTTPS_PROXY" || key == "no_proxy" || key == "NO_PROXY" {
					delete(values, key)
				}
			}
		} else if assignmentPattern.MatchString(line) {
			return Settings{}, 0, ErrUnsupported
		}
	}
	if launch < 0 {
		return Settings{}, 0, ErrUnsupported
	}
	get := func(key string) (string, error) {
		lower, upper := values[key], values[strings.ToUpper(key)]
		if lower != "" && upper != "" && lower != upper {
			return "", ErrOverride
		}
		if upper != "" {
			return upper, nil
		}
		return lower, nil
	}
	s := Settings{Revision: digest(data)}
	var err error
	if s.HTTPProxy, err = get("http_proxy"); err != nil {
		return s, 0, err
	}
	if s.HTTPSProxy, err = get("https_proxy"); err != nil {
		return s, 0, err
	}
	if s.NoProxy, err = get("no_proxy"); err != nil {
		return s, 0, err
	}
	s.Enabled = s.HTTPProxy != "" || s.HTTPSProxy != ""
	return s, launch, nil
}

func validate(s Settings) error {
	for _, value := range []string{s.HTTPProxy, s.HTTPSProxy} {
		if value == "" {
			continue
		}
		if len(value) > 2048 || strings.ContainsAny(value, "\x00\r\n\t ") {
			return ErrInvalid
		}
		u, err := url.Parse(value)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
			return ErrInvalid
		}
	}
	if len(s.NoProxy) > 4096 || strings.ContainsAny(s.NoProxy, "\x00\r\n") || (s.Enabled && s.HTTPProxy == "" && s.HTTPSProxy == "") {
		return ErrInvalid
	}
	return nil
}

func renderLauncher(data []byte, desired Settings) ([]byte, error) {
	if err := validate(desired); err != nil {
		return nil, err
	}
	if _, _, err := parseLauncher(data); err != nil {
		return nil, err
	}
	text := string(data)
	if strings.Contains(text, blockBegin) || strings.Contains(text, blockEnd) {
		if strings.Count(text, blockBegin) != 1 || strings.Count(text, blockEnd) != 1 {
			return nil, ErrUnsupported
		}
		start, end := strings.Index(text, blockBegin), strings.Index(text, blockEnd)
		if end < start || (start > 0 && text[start-1] != '\n') {
			return nil, ErrUnsupported
		}
		text = text[:start] + text[end+len(blockEnd):]
	}
	_, launch, err := parseLauncher([]byte(text))
	if err != nil {
		return nil, err
	}
	lines := strings.Split(text, "\n")
	block := []string{blockBegin, "unset http_proxy https_proxy no_proxy HTTP_PROXY HTTPS_PROXY NO_PROXY"}
	if desired.Enabled {
		for _, entry := range []struct{ k, v string }{{"http_proxy", desired.HTTPProxy}, {"https_proxy", desired.HTTPSProxy}, {"no_proxy", desired.NoProxy}} {
			quoted := "'" + strings.ReplaceAll(entry.v, "'", "'\\''") + "'"
			block = append(block, "export "+entry.k+"="+quoted, "export "+strings.ToUpper(entry.k)+"="+quoted)
		}
	}
	block = append(block, blockEnd)
	// Removing a prior block must not accumulate blank lines on each save.
	for launch > 0 && strings.TrimSpace(lines[launch-1]) == "" {
		lines = append(lines[:launch-1], lines[launch:]...)
		launch--
	}
	result := append(append(append([]string{}, lines[:launch]...), block...), lines[launch:]...)
	return []byte(strings.TrimRight(strings.Join(result, "\n"), "\n") + "\n"), nil
}

func readConfiguration(ctx context.Context, files hostFiles, runtime Settings, mirrors []string) (*Status, []byte, error) {
	config, err := files.Read(ctx, "/etc/config/qpkg.conf")
	if err != nil {
		return nil, nil, err
	}
	filename, err := installationPath(config)
	if err != nil {
		return nil, nil, err
	}
	data, err := files.Read(ctx, filename)
	if err != nil {
		return nil, nil, ErrUnavailable
	}
	settings, _, err := parseLauncher(data)
	if err != nil {
		return nil, nil, err
	}
	// A launcher with no proxy directives may inherit the service environment.
	// Show Docker's effective values until this form explicitly manages them.
	if !proxyDirectivePattern.Match(data) {
		revision := settings.Revision
		settings = runtime
		settings.Revision = revision
	}
	return &Status{Settings: settings, Platform: "qnap", ConfigPath: filename, ProxySource: "container_station", RestartService: "Container Station", RestartCommand: "/etc/init.d/container-station.sh restart", RegistryMirrors: mirrors, Effective: runtime, PendingRestart: !same(settings, runtime), DefaultNoProxy: DefaultNoProxy}, data, nil
}

func same(a, b Settings) bool {
	return a.Enabled == b.Enabled && a.HTTPProxy == b.HTTPProxy && a.HTTPSProxy == b.HTTPSProxy && a.NoProxy == b.NoProxy
}

func updateConfiguration(ctx context.Context, files hostFiles, status *Status, original []byte, desired Settings) (*Status, error) {
	if desired.Revision == "" || desired.Revision != status.Revision {
		return nil, ErrConflict
	}
	data, err := renderLauncher(original, desired)
	if err != nil {
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	if digest(data) != digest(original) {
		if err = files.Replace(ctx, status.ConfigPath, status.Revision, data); err != nil {
			return nil, err
		}
	}
	settings, _, err := parseLauncher(data)
	if err != nil {
		return nil, fmt.Errorf("%w", ErrUnsupported)
	}
	status.Settings = settings
	status.PendingRestart = !same(settings, status.Effective)
	status.Message = RestartMessage
	if !status.PendingRestart {
		status.Message = "代理配置已保存"
	}
	return status, nil
}
