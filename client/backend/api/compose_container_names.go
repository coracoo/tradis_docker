package api

// PUBLIC: finish local Compose updates with the canonical container names.

import (
	"context"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"dockerpanel/backend/pkg/docker"
	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/filters"
	"github.com/docker/docker/errdefs"
)

var composeReplacementIDPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)

type composeContainerNameClient interface {
	ContainerList(context.Context, types.ContainerListOptions) ([]types.Container, error)
	ContainerInspect(context.Context, string) (types.ContainerJSON, error)
	ContainerRename(context.Context, string, string) error
}

func finalizeComposeUpdatedContainerNames(ctx context.Context, projectDir, projectName string, onLine func(string)) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cli, err := docker.NewDockerClientWithContext(ctx)
	if err != nil {
		return fmt.Errorf("无法读取更新后的容器名称: %w", err)
	}
	defer cli.Close()
	return restoreComposeContainerNames(ctx, cli, projectDir, projectName, onLine)
}

// Compose creates replacements as <old ID[:12]>_<canonical name>, then removes
// the old container and renames the new one. A prior interrupted recreate can
// leave this temporary name even when a later `up` reuses the current image.
// Only that exact provenance is accepted; ordinary user names are never trimmed.
func restoreComposeContainerNames(ctx context.Context, cli composeContainerNameClient, projectDir, projectName string, onLine func(string)) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	items, err := cli.ContainerList(ctx, types.ContainerListOptions{
		All: true, Filters: filters.NewArgs(filters.Arg("label", "com.docker.compose.project="+projectName)),
	})
	if err != nil {
		return fmt.Errorf("无法读取更新后的容器名称: %w", err)
	}
	wantedDir := filepath.Clean(canonicalComposeObservedProjectPath(projectDir, projectName))
	for _, item := range items {
		if err := ctx.Err(); err != nil {
			return err
		}
		labels := item.Labels
		replaced := labels["com.docker.compose.replace"]
		if labels["com.docker.compose.project"] != projectName ||
			labels["com.docker.compose.service"] == "" ||
			strings.EqualFold(labels["com.docker.compose.oneoff"], "true") ||
			!composeReplacementIDPattern.MatchString(replaced) || len(item.Names) == 0 {
			continue
		}
		name := strings.TrimPrefix(item.Names[0], "/")
		prefix := replaced[:12] + "_"
		if !strings.HasPrefix(name, prefix) {
			continue
		}
		target := strings.TrimPrefix(name, prefix)
		if !containerNameRe.MatchString(target) {
			continue
		}
		dir := strings.TrimSpace(labels["com.docker.compose.project.working_dir"])
		if dir == "" {
			if files := strings.TrimSpace(labels["com.docker.compose.project.config_files"]); files != "" {
				dir = filepath.Dir(strings.Split(files, ",")[0])
			}
		}
		if dir == "" || filepath.Clean(canonicalComposeObservedProjectPath(dir, projectName)) != wantedDir {
			return fmt.Errorf("容器 %s 的项目目录不匹配，未修改名称", target)
		}
		current, err := cli.ContainerInspect(ctx, item.ID)
		if err != nil {
			return fmt.Errorf("读取容器 %s 失败: %w", target, err)
		}
		if current.ContainerJSONBase == nil || current.Config == nil ||
			current.Config.Labels["com.docker.compose.project"] != projectName ||
			current.Config.Labels["com.docker.compose.service"] != labels["com.docker.compose.service"] ||
			current.Config.Labels["com.docker.compose.replace"] != replaced {
			return fmt.Errorf("容器 %s 的身份已变化，未修改名称", target)
		}
		if strings.TrimPrefix(current.Name, "/") == target {
			continue
		}
		if strings.TrimPrefix(current.Name, "/") != name {
			return fmt.Errorf("容器 %s 的名称已变化，未再次修改", target)
		}
		if _, err := cli.ContainerInspect(ctx, replaced); err == nil {
			return fmt.Errorf("旧容器尚未移除，未恢复名称 %s", target)
		} else if !errdefs.IsNotFound(err) {
			return fmt.Errorf("无法读取旧容器状态，未恢复名称 %s: %w", target, err)
		}
		if owner, err := cli.ContainerInspect(ctx, target); err == nil {
			if owner.ContainerJSONBase != nil && owner.ID == current.ID {
				continue
			}
			return fmt.Errorf("容器名称 %s 已被占用，未修改名称", target)
		} else if !errdefs.IsNotFound(err) {
			return fmt.Errorf("无法读取名称 %s 的占用状态: %w", target, err)
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := cli.ContainerRename(ctx, item.ID, target); err != nil {
			return fmt.Errorf("恢复容器名称 %s 失败: %w", target, err)
		}
		updated, err := cli.ContainerInspect(ctx, item.ID)
		if err != nil {
			return fmt.Errorf("读取恢复后的容器名称 %s 失败: %w", target, err)
		}
		if updated.ContainerJSONBase == nil || strings.TrimPrefix(updated.Name, "/") != target {
			return fmt.Errorf("容器名称 %s 尚未恢复", target)
		}
		if onLine != nil {
			onLine("容器名称已恢复: " + target)
		}
	}
	return nil
}
