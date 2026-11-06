package docker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
)

var daemonConfigMu sync.Mutex

var (
	createDaemonConfigTemp    = os.CreateTemp
	renameDaemonConfig        = os.Rename
	syncDaemonConfigFile      = func(file *os.File) error { return file.Sync() }
	syncDaemonConfigDirectory = func(path string) error {
		dir, err := os.Open(path)
		if err != nil {
			return err
		}
		return errors.Join(dir.Sync(), dir.Close())
	}
)

// ErrDaemonConfigAtomicWriteUnavailable means the existing configuration was
// left untouched because the deployment cannot stage or replace a complete file.
var ErrDaemonConfigAtomicWriteUnavailable = errors.New("Docker configuration cannot be atomically replaced")

// ErrDaemonConfigDurabilityUnconfirmed means a complete replacement is visible,
// but persistence of its directory entry could not be confirmed.
var ErrDaemonConfigDurabilityUnconfirmed = errors.New("Docker configuration was replaced but durability is unconfirmed")

// DaemonConfig 定义 Docker daemon.json 的配置结构
type DaemonConfig struct {
	RegistryMirrors []string            `json:"registry-mirrors,omitempty"`
	Proxies         *ProxyConfig        `json:"proxies,omitempty"`
	ClearProxies    bool                `json:"-"`
	Registries      map[string]Registry `json:"registries,omitempty"`
	IPv6            bool                `json:"ipv6,omitempty"`
	FixedCIDRv6     string              `json:"fixed-cidr-v6,omitempty"`
	MinAPIVersion   string              `json:"min-api-version,omitempty"`
}

// ProxyConfig 定义代理配置结构
type ProxyConfig struct {
	HTTPProxy  string `json:"http-proxy,omitempty"`
	HTTPSProxy string `json:"https-proxy,omitempty"`
	NoProxy    string `json:"no-proxy,omitempty"`
}

// UpdateDaemonConfig 更新 Docker daemon.json 配置
func UpdateDaemonConfig(config *DaemonConfig) error {
	configPath, err := GetDaemonConfigPath()
	if err != nil {
		return fmt.Errorf("获取配置路径失败: %v", err)
	}
	return updateDaemonConfigAt(configPath, config)
}

func updateDaemonConfigAt(configPath string, config *DaemonConfig) error {
	_, err := updateDaemonConfigAtChecked(context.Background(), configPath, config, nil, false)
	return err
}

// EnsureMinAPIVersion sets the compatibility floor only if no floor is stored.
// The read and conditional write share the same mutex as ordinary updates.
func EnsureMinAPIVersion(value string) (bool, error) {
	path, err := GetDaemonConfigPath()
	if err != nil {
		return false, err
	}
	return ensureMinAPIVersionAt(path, value)
}

func ensureMinAPIVersionAt(path, value string) (bool, error) {
	return updateDaemonConfigAtChecked(context.Background(), path, &DaemonConfig{MinAPIVersion: value}, nil, true)
}

// ErrDaemonConfigChanged means an explicit compatibility confirmation is stale.
// The caller must reread rather than overwrite a newer value or retry blindly.
var ErrDaemonConfigChanged = errors.New("Docker configuration changed since confirmation")

// UpdateDaemonMinAPIVersion uses the same lock, merge and writer as ordinary
// settings updates. Only the expected field is compared, so unrelated settings
// are retained. This does not coordinate other processes writing daemon.json.
func UpdateDaemonMinAPIVersion(ctx context.Context, expected, target string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	path, err := GetDaemonConfigPath()
	if err != nil {
		return err
	}
	return updateDaemonMinAPIVersionAt(ctx, path, expected, target)
}

func updateDaemonMinAPIVersionAt(ctx context.Context, path, expected, target string) error {
	if target == "" {
		return errors.New("minimum API version cannot be empty")
	}
	_, err := updateDaemonConfigAtChecked(ctx, path, &DaemonConfig{MinAPIVersion: target}, &expected, false)
	return err
}

func updateDaemonConfigAtChecked(ctx context.Context, configPath string, config *DaemonConfig, expectedMinAPIVersion *string, onlyIfMissing bool) (bool, error) {
	if config == nil {
		return false, fmt.Errorf("Docker 配置不能为空")
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	daemonConfigMu.Lock()
	defer daemonConfigMu.Unlock()
	if err := ctx.Err(); err != nil {
		return false, err
	}

	var existing map[string]interface{}
	if _, statErr := os.Stat(configPath); os.IsNotExist(statErr) {
		existing = make(map[string]interface{})
	} else {
		raw, readErr := os.ReadFile(configPath)
		if readErr != nil {
			return false, fmt.Errorf("读取配置文件失败: %v", readErr)
		}
		if len(raw) == 0 {
			existing = make(map[string]interface{})
		} else {
			if unmarshalErr := json.Unmarshal(raw, &existing); unmarshalErr != nil {
				return false, fmt.Errorf("解析配置文件失败: %v", unmarshalErr)
			}
		}
	}

	if existing == nil {
		return false, fmt.Errorf("Docker 配置必须是 JSON 对象")
	}
	if onlyIfMissing {
		if current, exists := existing["min-api-version"]; exists {
			value, ok := current.(string)
			if !ok {
				return false, fmt.Errorf("min-api-version 必须是字符串")
			}
			if value != "" {
				return false, nil
			}
		}
	}
	if expectedMinAPIVersion != nil {
		current, ok := existing["min-api-version"].(string)
		if value, exists := existing["min-api-version"]; exists && value != nil && !ok {
			return false, errors.New("invalid minimum API version in Docker configuration")
		}
		if current != *expectedMinAPIVersion {
			return false, ErrDaemonConfigChanged
		}
		if current == config.MinAPIVersion {
			return false, ctx.Err()
		}
	}
	if config.RegistryMirrors != nil {
		existing["registry-mirrors"] = config.RegistryMirrors
	}

	if config.IPv6 {
		existing["ipv6"] = true
	}
	if config.FixedCIDRv6 != "" {
		existing["fixed-cidr-v6"] = config.FixedCIDRv6
	}

	if config.Proxies != nil {
		proxies := map[string]string{}
		if config.Proxies.HTTPProxy != "" {
			proxies["http-proxy"] = config.Proxies.HTTPProxy
		}
		if config.Proxies.HTTPSProxy != "" {
			proxies["https-proxy"] = config.Proxies.HTTPSProxy
		}
		if config.Proxies.NoProxy != "" {
			proxies["no-proxy"] = config.Proxies.NoProxy
		}
		existing["proxies"] = proxies
	} else if config.ClearProxies {
		delete(existing, "proxies")
	}

	if config.Registries != nil {
		existing["registries"] = config.Registries
	}

	if config.MinAPIVersion != "" {
		existing["min-api-version"] = config.MinAPIVersion
	}

	data, err := json.MarshalIndent(existing, "", "    ")
	if err != nil {
		return false, err
	}
	// Cancellation observed before the write starts must not change the file.
	// A cancellation racing an already-started filesystem write cannot roll it back.
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if err := writeDaemonConfig(configPath, data, 0o644); err != nil {
		return false, fmt.Errorf("写入配置文件失败: %w", err)
	}
	return true, nil
}

func writeDaemonConfig(path string, data []byte, mode os.FileMode) error {
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	dir := filepath.Dir(path)
	temp, err := createDaemonConfigTemp(dir, ".tradis-daemon-*.tmp")
	if err != nil {
		// A writable file with an unwritable parent cannot be replaced as a
		// complete unit. Never fall back to truncating the live configuration.
		if errors.Is(err, os.ErrPermission) || errors.Is(err, syscall.EROFS) {
			return fmt.Errorf("%w: %w", ErrDaemonConfigAtomicWriteUnavailable, err)
		}
		return err
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	if err := temp.Chmod(mode); err != nil {
		_ = temp.Close()
		return err
	}
	if _, err := temp.Write(data); err != nil {
		_ = temp.Close()
		return err
	}
	if err := syncDaemonConfigFile(temp); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	if err := renameDaemonConfig(tempPath, path); err != nil {
		if errors.Is(err, syscall.EBUSY) || errors.Is(err, os.ErrPermission) || errors.Is(err, syscall.EROFS) {
			return fmt.Errorf("%w: %w", ErrDaemonConfigAtomicWriteUnavailable, err)
		}
		return err
	}
	if err := syncDaemonConfigDirectory(dir); err != nil {
		// Rename has already published the complete replacement. Reporting this
		// as an untouched original would invite an incorrect recovery action.
		return fmt.Errorf("%w: %w", ErrDaemonConfigDurabilityUnconfirmed, err)
	}
	return nil
}

type Registry struct {
	Name     string `json:"name"`
	URL      string `json:"url"`
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"`
}

// GetDaemonConfigPath 获取 daemon.json 文件路径
func GetDaemonConfigPath() (string, error) {
	var configPath string

	switch runtime.GOOS {
	case "windows":
		configPath = filepath.Join(os.Getenv("ProgramData"), "Docker", "config", "daemon.json")
	case "linux":
		configPath = "/etc/docker/daemon.json"
	case "darwin":
		configPath = filepath.Join(os.Getenv("HOME"), "Library", "Containers", "com.docker.docker", "Data", "daemon.json")
	default:
		return "", fmt.Errorf("不支持的操作系统: %s", runtime.GOOS)
	}

	return configPath, nil
}

// GetDaemonConfig 读取 Docker daemon.json 配置
func GetDaemonConfig() (*DaemonConfig, error) {
	daemonConfigMu.Lock()
	defer daemonConfigMu.Unlock()
	configPath, err := GetDaemonConfigPath()
	if err != nil {
		return nil, err
	}

	// 检查文件是否存在
	if _, err := os.Stat(configPath); os.IsNotExist(err) {
		// 如果文件不存在，返回空配置
		return &DaemonConfig{}, nil
	}

	// 读取配置文件
	data, err := os.ReadFile(configPath)
	if err != nil {
		return nil, fmt.Errorf("读取 daemon.json 失败: %v", err)
	}

	// 如果文件为空，返回空配置
	if len(data) == 0 {
		return &DaemonConfig{}, nil
	}

	// 解析 JSON
	var config DaemonConfig
	if err := json.Unmarshal(data, &config); err != nil {
		return nil, fmt.Errorf("解析 daemon.json 失败: %v", err)
	}

	return &config, nil
}
