package api

// Public shared code. Controller-local settings never configure remote agents.
import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"

	"dockerpanel/backend/pkg/database"
	"dockerpanel/backend/pkg/settings"
	"github.com/docker/docker/api/types"
	"github.com/gin-gonic/gin"
)

func ghcrAccelerationSettings(c *gin.Context) {
	environment, valid := requestEnvironmentScope(c)
	if !valid {
		return
	}
	if environment != database.LocalEnvironmentID {
		respondErrorWithCode(c, http.StatusNotImplemented, "ghcr_acceleration_remote_unsupported", "请在目标 NAS 本机设置 GHCR 加速", nil)
		return
	}
	if c.Request.Method == http.MethodPut {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
		var config settings.GHCRAcceleration
		if err := json.NewDecoder(c.Request.Body).Decode(&config); err != nil {
			respondError(c, http.StatusBadRequest, "GHCR 加速配置格式无效", nil)
			return
		}
		config, err := settings.NormalizeGHCRAcceleration(config)
		if err != nil {
			respondError(c, http.StatusBadRequest, err.Error(), nil)
			return
		}
		config, err = settings.SaveGHCRAcceleration(c.Request.Context(), config)
		if err != nil {
			respondError(c, http.StatusInternalServerError, "保存 GHCR 加速配置失败", nil)
			return
		}
		c.JSON(http.StatusOK, config)
		return
	}
	config, err := settings.GetGHCRAcceleration(c.Request.Context())
	if err != nil {
		respondError(c, http.StatusInternalServerError, "读取 GHCR 加速配置失败", nil)
		return
	}
	c.JSON(http.StatusOK, config)
}

func ghcrPullOptions(config settings.GHCRAcceleration, image string, options types.ImagePullOptions) (string, types.ImagePullOptions) {
	resolved := config.Resolve(image)
	if resolved != image {
		// Neither the origin token nor a retry callback may reach a third party.
		options.RegistryAuth = ""
		options.PrivilegeFunc = nil
	}
	return resolved, options
}

func resolveGHCRPull(ctx context.Context, image string, options types.ImagePullOptions) (string, types.ImagePullOptions, error) {
	if !strings.HasPrefix(image, "ghcr.io/") {
		return image, options, nil
	}
	config, err := settings.GetGHCRAcceleration(ctx)
	if err != nil {
		return "", options, err
	}
	resolved, options := ghcrPullOptions(config, image, options)
	return resolved, options, nil
}

type ghcrImagePullStore interface {
	ImagePull(context.Context, string, types.ImagePullOptions) (io.ReadCloser, error)
	ImageTag(context.Context, string, string) error
}

type ghcrPullReader struct {
	*io.PipeReader
	upstream io.ReadCloser
}

func (reader *ghcrPullReader) Close() error {
	_ = reader.PipeReader.Close()
	return reader.upstream.Close()
}

func pullImageWithGHCRAcceleration(ctx context.Context, store ghcrImagePullStore, image string, options types.ImagePullOptions) (io.ReadCloser, error) {
	resolved, options, err := resolveGHCRPull(ctx, image, options)
	if err != nil {
		return nil, err
	}
	stream, err := store.ImagePull(ctx, resolved, options)
	if err != nil || resolved == image {
		return stream, err
	}
	reader, writer := io.Pipe()
	go func() {
		defer stream.Close()
		defer writer.Close()
		decoder, encoder := json.NewDecoder(stream), json.NewEncoder(writer)
		for {
			var payload map[string]any
			if err := decoder.Decode(&payload); err != nil {
				if err != io.EOF {
					_ = writer.CloseWithError(err)
					return
				}
				break
			}
			if err := encoder.Encode(payload); err != nil {
				return
			}
			if payload["error"] != nil || payload["errorDetail"] != nil {
				_ = writer.CloseWithError(errors.New("GHCR 加速镜像拉取失败"))
				return
			}
		}
		// Tags retain the requested local alias after a successful pull. Docker
		// cannot tag a digest: digest requests retain the mirror repo digest.
		if !strings.Contains(image, "@") {
			if err := store.ImageTag(ctx, resolved, image); err != nil {
				_ = writer.CloseWithError(fmt.Errorf("保留原始镜像标签失败: %w", err))
			}
		}
	}()
	return &ghcrPullReader{PipeReader: reader, upstream: stream}, nil
}

// Native Compose owns interpolation, dotenv, includes, profiles and overrides.
// Only its resolved service image fields change; source files stay untouched.
func accelerateComposeCommand(ctx context.Context, request composeCommandRequest) (composeCommandRequest, func(), error) {
	cleanup := func() {}
	if len(request.arguments) == 0 || request.arguments[0] != "compose" {
		return request, cleanup, nil
	}
	index := -1
	for i := 1; i < len(request.arguments); i++ {
		arg := request.arguments[i]
		switch arg {
		case "--file", "-f", "--project-directory", "--project-name", "-p", "--env-file", "--profile", "--parallel", "--progress", "--ansi":
			i++
			continue
		}
		if strings.HasPrefix(arg, "-") {
			continue
		}
		index = i
		break
	}
	if index < 0 {
		return request, cleanup, nil
	}
	switch request.arguments[index] {
	case "pull", "up", "create", "config", "build":
	default:
		return request, cleanup, nil
	}
	config, err := settings.GetGHCRAcceleration(ctx)
	if err != nil {
		return request, cleanup, err
	}
	if !config.Enabled {
		return request, cleanup, nil
	}
	inspection := request
	// Keep inactive services in the reusable document. Dropping them would
	// change explicit-service activation and --remove-orphans semantics.
	inspection.arguments = append(append([]string(nil), request.arguments[:index]...), "--profile", "*", "config", "--format", "json")
	cmd, release, err := configuredDockerCommand(ctx, inspection)
	if err != nil {
		return request, cleanup, err
	}
	defer release()
	output, err := cmd.Output()
	if err != nil {
		return request, cleanup, fmt.Errorf("读取 GHCR 加速所需的 Compose 配置失败: %w", err)
	}
	var document map[string]any
	if err := json.Unmarshal(output, &document); err != nil {
		return request, cleanup, fmt.Errorf("解析 GHCR 加速所需的 Compose 配置失败")
	}
	services, _ := document["services"].(map[string]any)
	changed := false
	for _, raw := range services {
		service, _ := raw.(map[string]any)
		// Locally built image names are build outputs, not registry inputs.
		if service["build"] != nil {
			continue
		}
		image, _ := service["image"].(string)
		if resolved := config.Resolve(image); resolved != image {
			service["image"] = resolved
			changed = true
		}
	}
	if !changed {
		return request, cleanup, nil
	}
	// Native Compose config emits a reusable document, including escaped
	// dollars. Preserve that representation without a second escaping pass.
	raw, err := json.Marshal(document)
	if err != nil {
		return request, cleanup, err
	}
	file, err := os.CreateTemp(request.directory, ".tradis-ghcr-*.json")
	if err != nil {
		return request, cleanup, err
	}
	cleanup = func() { _ = os.Remove(file.Name()) }
	if _, err = file.Write(raw); err != nil {
		_ = file.Close()
		cleanup()
		return request, func() {}, err
	}
	if err = file.Close(); err != nil {
		cleanup()
		return request, func() {}, err
	}
	args := []string{"compose"}
	for i := 1; i < index; i++ {
		arg := request.arguments[i]
		if arg == "--file" || arg == "-f" {
			i++
			continue
		}
		if strings.HasPrefix(arg, "--file=") || strings.HasPrefix(arg, "-f") {
			continue
		}
		args = append(args, arg)
	}
	args = append(args, "--file", file.Name())
	request.arguments = append(args, request.arguments[index:]...)
	return request, cleanup, nil
}
