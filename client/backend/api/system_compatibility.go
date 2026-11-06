package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"dockerpanel/backend/pkg/docker"

	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/versions"
	"github.com/gin-gonic/gin"
)

// Public/local in both editions. No Docker restart or automatic migration.
func applyMinAPIVersionFix(c *gin.Context) {
	applyMinAPIVersionFixWithRuntime(c, minAPIVersionFixRuntime{
		version: docker.ProbeServerVersion,
		config:  docker.GetDaemonConfig,
		update:  docker.UpdateDaemonMinAPIVersion,
	})
}

// Dependencies are per request, not mutable globals. The handler and its tests
// share the same control flow; only external Docker/filesystem calls differ.
type minAPIVersionFixRuntime struct {
	version func(context.Context) (types.Version, error)
	config  func() (*docker.DaemonConfig, error)
	update  func(context.Context, string, string) error
}

func applyMinAPIVersionFixWithRuntime(c *gin.Context, runtime minAPIVersionFixRuntime) {
	if _, ok := localEnvironmentScope(c); !ok {
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()
	if compatibilityRequestCanceled(c, ctx) {
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1024)
	var input struct {
		Confirm               bool    `json:"confirm"`
		Overwrite             bool    `json:"overwrite"`
		ExpectedMinAPIVersion *string `json:"expected_min_api_version"`
	}
	if err := c.ShouldBindJSON(&input); err != nil || !input.Confirm {
		respondErrorWithCode(c, http.StatusBadRequest, "CONFIRMATION_REQUIRED", "请明确确认应用 Docker API 兼容配置", nil)
		return
	}
	version, err := runtime.version(ctx)
	if compatibilityRequestCanceled(c, ctx) {
		return
	}
	if err != nil {
		respondErrorWithCode(c, http.StatusServiceUnavailable, "DOCKER_VERSION_UNAVAILABLE", "无法核验当前 Docker 版本，未修改配置", nil)
		return
	}
	needed, rangeErr := compatibilityRangeNeedsFix(version)
	if rangeErr != nil {
		respondErrorWithCode(c, http.StatusServiceUnavailable, "DOCKER_VERSION_UNAVAILABLE", "Docker API 版本范围无效，未修改配置", nil)
		return
	}
	if !needed {
		c.JSON(http.StatusOK, gin.H{"applied": false, "changed": false, "restart_required": false, "message": "当前 Docker 版本无需此兼容配置"})
		return
	}
	config, err := runtime.config()
	if compatibilityRequestCanceled(c, ctx) {
		return
	}
	if err != nil || config == nil {
		respondErrorWithCode(c, http.StatusServiceUnavailable, "DAEMON_CONFIG_READ_FAILED", "无法读取当前 Docker 配置，未执行写入", nil)
		return
	}
	const target = "1.43"
	current := config.MinAPIVersion
	if input.ExpectedMinAPIVersion != nil && *input.ExpectedMinAPIVersion != current {
		respondErrorWithCode(c, http.StatusConflict, "DAEMON_CONFIG_CHANGED", "配置已变化，请重新读取后确认", nil)
		return
	}
	if current == target {
		// The disk value may already be saved while the daemon is not restarted.
		c.JSON(http.StatusOK, gin.H{"applied": true, "changed": false, "min_api_version": target, "restart_required": version.MinAPIVersion != target, "message": "已存在相同兼容配置，未重复写入"})
		return
	}
	if current != "" && (!input.Overwrite || input.ExpectedMinAPIVersion == nil) {
		respondErrorWithCode(c, http.StatusConflict, "OVERWRITE_CONFIRMATION_REQUIRED", "已存在配置；请明确允许覆盖并提供 expected_min_api_version", nil)
		return
	}
	if compatibilityRequestCanceled(c, ctx) {
		return
	}
	if err := runtime.update(ctx, current, target); err != nil {
		if respondDaemonConfigWriteError(c, err) {
			return
		}
		if compatibilityRequestCanceled(c, ctx) {
			return
		}
		if errors.Is(err, docker.ErrDaemonConfigChanged) {
			respondErrorWithCode(c, http.StatusConflict, "DAEMON_CONFIG_CHANGED", "写入前配置已变化，未覆盖新值，请重新读取后确认", nil)
			return
		}
		respondErrorWithCode(c, http.StatusInternalServerError, "DAEMON_CONFIG_WRITE_FAILED", "更新 Docker 兼容配置失败，请检查当前配置后再操作", nil)
		return
	}
	c.JSON(http.StatusOK, gin.H{"applied": true, "changed": true, "min_api_version": target, "restart_required": true, "message": "兼容配置已保存；请自行安排重启 Docker 服务"})
}

// These two outcomes are shared by the existing local daemon settings writers.
// Other errors keep the caller's existing response contract.
func respondDaemonConfigWriteError(c *gin.Context, err error) bool {
	switch {
	case errors.Is(err, docker.ErrDaemonConfigAtomicWriteUnavailable):
		respondErrorWithCode(c, http.StatusServiceUnavailable, "DAEMON_CONFIG_ATOMIC_WRITE_UNAVAILABLE", "原配置未修改。请确认配置目录可写；若为 daemon.json 单文件挂载，请改为可写目录挂载并重建面板容器后再保存", nil)
	case errors.Is(err, docker.ErrDaemonConfigDurabilityUnconfirmed):
		respondErrorWithCode(c, http.StatusInternalServerError, "DAEMON_CONFIG_DURABILITY_UNCONFIRMED", "配置已替换，但尚未确认持久化。请检查存储状态并重新读取配置，确认后再安排重启 Docker", nil)
	default:
		return false
	}
	return true
}

// Engine major versions are not evidence that the configured API floor needs
// lowering. In particular, newer Docker 29 builds may already accept 1.43.
// Missing/malformed/inverted ranges must never authorize a configuration write.
func compatibilityRangeNeedsFix(version types.Version) (bool, error) {
	for _, raw := range []string{version.MinAPIVersion, version.APIVersion} {
		major, minor, ok := parseAPIVersion(raw)
		if !ok || raw != fmt.Sprintf("%d.%d", major, minor) {
			return false, errors.New("invalid Docker API range")
		}
	}
	if versions.GreaterThan(version.MinAPIVersion, version.APIVersion) {
		return false, errors.New("inverted Docker API range")
	}
	return versions.GreaterThan(version.MinAPIVersion, "1.43"), nil
}

func compatibilityRequestCanceled(c *gin.Context, ctx context.Context) bool {
	if err := ctx.Err(); err != nil {
		status, code := http.StatusRequestTimeout, "REQUEST_CANCELED"
		if errors.Is(err, context.DeadlineExceeded) {
			status, code = http.StatusGatewayTimeout, "REQUEST_TIMEOUT"
		}
		respondErrorWithCode(c, status, code, "请求已取消或超时；不会继续发起配置写入", nil)
		return true
	}
	return false
}
