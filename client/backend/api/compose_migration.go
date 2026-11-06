package api

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"dockerpanel/backend/pkg/composeconvert"
	"dockerpanel/backend/pkg/database"
	"dockerpanel/backend/pkg/deployment"
	tradisdocker "dockerpanel/backend/pkg/docker"
	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/filters"
	"github.com/docker/docker/errdefs"
	"github.com/gin-gonic/gin"
)

type composeMigrationDocker interface {
	ContainerInspect(context.Context, string) (types.ContainerJSON, error)
	ContainerList(context.Context, types.ContainerListOptions) ([]types.Container, error)
	ContainerUpdate(context.Context, string, container.UpdateConfig) (container.ContainerUpdateOKBody, error)
	ContainerStop(context.Context, string, container.StopOptions) error
	ContainerStart(context.Context, string, types.ContainerStartOptions) error
	ContainerRename(context.Context, string, string) error
	ContainerRemove(context.Context, string, types.ContainerRemoveOptions) error
	ImageInspectWithRaw(context.Context, string) (types.ImageInspect, []byte, error)
	Close() error
}

var composeMigrationClient = func(ctx context.Context) (composeMigrationDocker, error) {
	return tradisdocker.NewDockerClientWithContext(ctx)
}
var composeMigrationSlot = make(chan struct{}, 1)
var composeMigrationTargets sync.Map // full source ID -> source/backup names
var migrationIDPattern = regexp.MustCompile(`^compose-migrate-[a-f0-9]{32}$`)
var migrationBackupNamePattern = regexp.MustCompile(`-before-compose-[a-f0-9]{8}$`)

// Automation must not revive or remove the stopped source retained for rollback.
// Manual container management remains available after migration has completed.
func acquireAutomatedContainerLease(ctx context.Context, id string) (func(), error) {
	cli, err := tradisdocker.NewDockerClientWithContext(ctx)
	if err != nil {
		return nil, err
	}
	defer cli.Close()
	return acquireAutomatedContainerLeaseWithClient(ctx, cli, id)
}

func acquireAutomatedContainerLeaseWithClient(ctx context.Context, cli interface {
	ContainerInspect(context.Context, string) (types.ContainerJSON, error)
}, id string) (func(), error) {
	source, err := cli.ContainerInspect(ctx, id)
	if err != nil {
		return nil, err
	}
	release, acquired := acquireContainerUpdateLease(source.ID)
	if !acquired {
		return nil, errors.New("容器正在执行其他操作")
	}
	source, err = cli.ContainerInspect(ctx, source.ID)
	if err != nil || source.Config == nil {
		release()
		return nil, errors.New("无法核验目标容器")
	}
	if isSelfOrProtectedContainer(source.ID, strings.TrimPrefix(source.Name, "/"), source.Config.Image, source.Config.Labels) || migrationBackupNamePattern.MatchString(source.Name) {
		release()
		return nil, errors.New("自动任务不能操作自身容器或迁移恢复副本")
	}
	if isContainerMigrationTarget(source.ID) {
		release()
		return nil, errors.New("容器正在迁移，请等待任务完成")
	}
	return release, nil
}

type composeMigrationRecord struct {
	TaskID      string                  `json:"taskId"`
	SourceID    string                  `json:"sourceId"`
	Name        string                  `json:"name"`
	Backup      string                  `json:"backup"`
	Project     string                  `json:"project"`
	ImageID     string                  `json:"imageId"`
	Restart     container.RestartPolicy `json:"restart"`
	Running     bool                    `json:"running"`
	Phase       string                  `json:"phase"`
	ComposeHash string                  `json:"composeHash,omitempty"`
}

type composeMigrationRequest struct {
	Mounts                   []composeconvert.MountPathEdit `json:"mounts,omitempty"`
	Project                  string                         `json:"project"`
	Fingerprint              string                         `json:"fingerprint"`
	AcknowledgeWritableLayer bool                           `json:"acknowledgeWritableLayer"`
}

func migrationSource(ctx context.Context, cli composeMigrationDocker, id string) (types.ContainerJSON, composeconvert.Plan, error) {
	source, err := cli.ContainerInspect(ctx, id)
	if err != nil {
		return source, composeconvert.Plan{}, errors.New("无法读取容器，请刷新列表后重试")
	}
	if source.Config == nil || isSelfOrProtectedContainer(source.ID, strings.TrimPrefix(source.Name, "/"), source.Config.Image, source.Config.Labels) {
		return source, composeconvert.Plan{}, errors.New("此容器不支持迁移")
	}
	plan, err := composeconvert.Convert(source, "")
	if err != nil {
		return source, plan, err
	}
	image, _, err := cli.ImageInspectWithRaw(ctx, source.Image)
	if err != nil || image.ID != source.Image {
		return source, plan, errors.New("原镜像不在本机，请先恢复原镜像")
	}
	return source, plan, nil
}

func previewComposeMigration(c *gin.Context) {
	if _, ok := localEnvironmentScope(c); !ok {
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 25*time.Second)
	defer cancel()
	cli, err := composeMigrationClient(ctx)
	if err != nil {
		respondError(c, http.StatusServiceUnavailable, "Docker 暂时不可用", nil)
		return
	}
	defer cli.Close()
	_, plan, err := migrationSource(ctx, cli, c.Param("id"))
	if err != nil {
		respondError(c, http.StatusConflict, err.Error(), nil)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, plan)
}

func startComposeMigration(c *gin.Context) {
	if _, ok := localEnvironmentScope(c); !ok {
		return
	}
	var input composeMigrationRequest
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20)
	if c.ShouldBindJSON(&input) != nil || !input.AcknowledgeWritableLayer || len(input.Fingerprint) != 64 {
		respondError(c, http.StatusBadRequest, "请确认迁移配置及容器文件说明", nil)
		return
	}
	project, valid := validateComposeProjectName(input.Project)
	if !valid || len(project) > 63 || isSelfProjectName(project) {
		respondError(c, http.StatusBadRequest, "请填写有效的新项目名称", nil)
		return
	}
	select {
	case composeMigrationSlot <- struct{}{}:
	default:
		respondError(c, http.StatusConflict, "已有容器正在迁移，请稍后重试", nil)
		return
	}
	started := false
	defer func() {
		if !started {
			<-composeMigrationSlot
		}
	}()
	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()
	cli, err := composeMigrationClient(ctx)
	if err != nil {
		respondError(c, http.StatusServiceUnavailable, "Docker 暂时不可用", nil)
		return
	}
	defer cli.Close()
	source, plan, err := migrationSource(ctx, cli, c.Param("id"))
	if err != nil {
		respondError(c, http.StatusConflict, err.Error(), nil)
		return
	}
	if plan.Fingerprint != input.Fingerprint {
		respondError(c, http.StatusConflict, "容器配置已变化，请重新预览", nil)
		return
	}
	if _, err := composeconvert.ApplyMountPaths(source, input.Mounts); err != nil {
		respondError(c, http.StatusBadRequest, err.Error(), nil)
		return
	}
	release, acquired := acquireContainerUpdateLease(source.ID)
	if !acquired {
		respondError(c, http.StatusConflict, "容器已有操作正在执行", nil)
		return
	}
	defer func() {
		if !started {
			release()
		}
	}()
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		respondError(c, http.StatusServiceUnavailable, "暂时无法创建迁移任务", nil)
		return
	}
	id := "compose-migrate-" + hex.EncodeToString(nonce[:])
	record := composeMigrationRecord{TaskID: id, SourceID: source.ID, Name: plan.Name, Backup: plan.Name + "-before-compose-" + id[len(id)-8:], Project: project, ImageID: source.Image, Restart: source.HostConfig.RestartPolicy, Running: source.State.Running, Phase: "prepared"}
	if migrationPendingForSource(ctx, source.ID) {
		respondError(c, http.StatusConflict, "该容器存在待恢复的迁移，请先处理原任务", nil)
		return
	}
	if err := database.UpsertTask(id, "compose_migrate", "pending"); err != nil {
		respondError(c, http.StatusServiceUnavailable, "无法保存迁移任务", nil)
		return
	}
	parent, done, admitted := localTaskRunner().Acquire("compose-migration:" + id)
	if !admitted {
		_ = database.InterruptLocalTask(id, "服务正在关闭，迁移未启动")
		rejectClosingTask(c)
		return
	}
	workCtx, workCancel := context.WithTimeout(parent, 5*time.Minute)
	registerComposeTaskCancel(id, workCancel)
	composeMigrationTargets.Store(source.ID, []string{record.Name, record.Backup})
	started = true
	go func() {
		defer done()
		defer func() {
			release()
			if !migrationPendingForSource(context.WithoutCancel(workCtx), source.ID) {
				composeMigrationTargets.Delete(source.ID)
			}
			unregisterComposeTaskCancel(id)
			workCancel()
			<-composeMigrationSlot
		}()
		runComposeMigration(workCtx, record, input.Fingerprint, input.Mounts...)
	}()
	c.JSON(http.StatusAccepted, gin.H{"taskId": id})
}

// Keep persisted checkpoints free of env values, credentials and generated YAML.
func saveComposeMigration(ctx context.Context, record composeMigrationRecord) error {
	data, err := json.Marshal(record)
	if err != nil {
		return err
	}
	_, err = database.GetDB().ExecContext(ctx, `INSERT INTO global_settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, "compose_migration:"+record.TaskID, string(data))
	return err
}

func migrationPendingForSource(ctx context.Context, id string) bool {
	records, err := loadComposeMigrations(ctx)
	if err != nil {
		return true
	}
	for _, record := range records {
		if record.SourceID == id {
			return true
		}
	}
	return false
}

func loadComposeMigrations(ctx context.Context) ([]composeMigrationRecord, error) {
	rows, err := database.GetDB().QueryContext(ctx, `SELECT value FROM global_settings WHERE key LIKE 'compose_migration:%'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []composeMigrationRecord{}
	for rows.Next() {
		var data string
		if err := rows.Scan(&data); err != nil {
			return nil, err
		}
		var record composeMigrationRecord
		if json.Unmarshal([]byte(data), &record) != nil || !migrationIDPattern.MatchString(record.TaskID) || len(record.SourceID) != 64 || !containerNameRe.MatchString(record.Name) || !containerNameRe.MatchString(record.Backup) || !composeNameRe.MatchString(record.Project) {
			return nil, errors.New("invalid migration checkpoint")
		}
		items = append(items, record)
	}
	return items, rows.Err()
}

func forgetComposeMigration(ctx context.Context, id string) error {
	_, err := database.GetDB().ExecContext(ctx, `DELETE FROM global_settings WHERE key=?`, "compose_migration:"+id)
	return err
}

type migrationRuntime struct {
	deployment.ComposeRuntime
	running bool
	project string
}

func (runtime migrationRuntime) ValidateConfig(ctx context.Context, directory, file string, env []string) error {
	if err := os.Chmod(file, 0o600); err != nil {
		return err
	}
	return runtime.ComposeRuntime.ValidateConfig(ctx, directory, file, append(env, "COMPOSE_PROJECT_NAME="+runtime.project))
}
func (runtime migrationRuntime) Run(ctx context.Context, directory string, env, args []string, _ func(string)) error {
	if err := os.Chmod(filepath.Join(directory, "docker-compose.yml"), 0o600); err != nil {
		return err
	}
	if !runtime.running {
		args = []string{"compose", "create", "--pull", "never", "--no-build"}
	}
	args = append([]string{"compose", "--project-name", runtime.project}, args[1:]...)
	return runtime.ComposeRuntime.Run(ctx, directory, append(env, "COMPOSE_PROJECT_NAME="+runtime.project), args, func(string) {})
}

// Only fixed operation messages are published. Compose output may contain env/command values.
type migrationSink struct{}

func (*migrationSink) SetRunning() error                { return nil }
func (*migrationSink) Append(string, string) error      { return nil }
func (*migrationSink) Finish(string, any, string) error { return nil }

func runComposeMigration(ctx context.Context, record composeMigrationRecord, fingerprint string, mountEdits ...composeconvert.MountPathEdit) {
	fail := func(message string) {
		_ = database.FinishTask(record.TaskID, "error", nil, message)
		invalidateComposeProjectListCache()
	}
	projectLock := composeProjectMutationMutex(record.Project)
	if !projectLock.TryLock() {
		fail("项目已有操作正在执行，原容器未更改")
		return
	}
	defer projectLock.Unlock()
	cli, err := composeMigrationClient(ctx)
	if err != nil {
		fail("连接 Docker 失败，原容器未更改")
		return
	}
	defer cli.Close()
	source, _, err := migrationSource(ctx, cli, record.SourceID)
	if err != nil || composeconvert.Fingerprint(source) != fingerprint {
		fail("容器配置已变化，原容器未更改")
		return
	}
	expected, err := composeconvert.ApplyMountPaths(source, mountEdits)
	if err != nil {
		fail("挂载路径无效，原容器未更改")
		return
	}
	plan, err := composeconvert.Convert(expected, record.TaskID)
	if err != nil {
		fail("无法保留当前容器配置，原容器未更改")
		return
	}
	root := getProjectsBaseDir()
	projectDir := filepath.Join(root, record.Project)
	if _, err := os.Lstat(projectDir); !os.IsNotExist(err) {
		fail("项目目录已存在，请选择其他名称")
		return
	}
	projects, err := cli.ContainerList(ctx, types.ContainerListOptions{All: true, Filters: filters.NewArgs(filters.Arg("label", composeProjectLabel+"="+record.Project))})
	if err != nil || len(projects) > 0 {
		fail("项目名称已占用或暂时无法核实")
		return
	}
	runtime := migrationRuntime{ComposeRuntime: newLocalComposeServiceRuntime(), running: record.Running, project: record.Project}
	service, err := deployment.NewComposeService(root, effectiveHostProjectRoot(), runtime, nil)
	if err != nil {
		fail("Compose 服务暂时不可用")
		return
	}
	candidate := deployment.DeploymentCandidate{EnvironmentID: database.LocalEnvironmentID, ProjectName: record.Project, SourceType: deployment.DeploymentSourceManualCompose, ComposeYAML: plan.YAML, Options: deployment.DeploymentOptions{AutoStart: true, Offline: true, DeclaredFilesOnly: true}}
	if _, err := service.Preflight(ctx, candidate); err != nil {
		fail("当前 Compose 版本无法通过配置检查，原容器未更改")
		return
	}
	// Reinspect immediately before reserving the name and stopping the source.
	latest, err := cli.ContainerInspect(ctx, record.SourceID)
	if err != nil || composeconvert.Fingerprint(latest) != fingerprint {
		fail("容器配置已变化，原容器未更改")
		return
	}
	if err := os.Mkdir(projectDir, 0o700); err != nil {
		fail("无法建立项目目录，原容器未更改")
		return
	}
	if err := os.WriteFile(filepath.Join(projectDir, ".tradis-migration"), []byte(record.TaskID), 0o600); err != nil {
		_ = os.Remove(projectDir)
		fail("无法保存迁移标记，原容器未更改")
		return
	}
	digest := sha256.Sum256([]byte(plan.YAML))
	record.ComposeHash = hex.EncodeToString(digest[:])
	if err := saveComposeMigration(ctx, record); err != nil {
		_ = os.Remove(filepath.Join(projectDir, ".tradis-migration"))
		_ = os.Remove(projectDir)
		fail("无法保存恢复信息，原容器未更改")
		return
	}
	_ = database.UpsertTask(record.TaskID, "compose_migrate", "running")
	_ = database.AppendTaskLogWithSeq(record.TaskID, 1, time.Now(), "info", "正在迁移容器")
	completed := false
	defer func() {
		if completed {
			return
		}
		recovery, cancel := context.WithTimeout(context.WithoutCancel(ctx), 90*time.Second)
		defer cancel()
		if err := rollbackComposeMigration(recovery, cli, record); err != nil {
			fail("迁移未完成，原容器已保留。请勿删除恢复副本，重启 TRADIS 后重试恢复")
		} else {
			fail("迁移未完成，已恢复原容器")
		}
	}()
	if _, err := cli.ContainerUpdate(ctx, record.SourceID, container.UpdateConfig{RestartPolicy: container.RestartPolicy{Name: "no"}}); err != nil {
		return
	}
	if record.Running {
		timeout := 30
		if source.Config.StopTimeout != nil {
			timeout = *source.Config.StopTimeout
		}
		if err := cli.ContainerStop(ctx, record.SourceID, container.StopOptions{Timeout: &timeout}); err != nil {
			return
		}
	}
	if err := cli.ContainerRename(ctx, record.SourceID, record.Backup); err != nil {
		return
	}
	if err := service.ExecuteForJob(ctx, record.TaskID, candidate, &migrationSink{}); err != nil {
		return
	}
	created, err := migrationCreatedContainers(ctx, cli, record)
	if err != nil || len(created) != 1 {
		return
	}
	newContainer, err := cli.ContainerInspect(ctx, created[0].ID)
	if err != nil || newContainer.Config == nil || newContainer.State == nil || newContainer.Image != record.ImageID || strings.TrimPrefix(newContainer.Name, "/") != record.Name || newContainer.State.Running != record.Running || !composeconvert.ReplacementMatches(expected, newContainer) {
		return
	}
	if record.Running {
		verification, err := runtime.Verify(ctx, record.Project)
		if err != nil || !verification.Verified {
			return
		}
	}
	record.Phase = "committed"
	if err := saveComposeMigration(ctx, record); err != nil {
		return
	}
	completed = true
	finishComposeMigration(ctx, record)
}

func migrationCreatedContainers(ctx context.Context, cli composeMigrationDocker, record composeMigrationRecord) ([]types.Container, error) {
	return cli.ContainerList(ctx, types.ContainerListOptions{All: true, Filters: filters.NewArgs(filters.Arg("label", composeProjectLabel+"="+record.Project), filters.Arg("label", composeconvert.MigrationLabel+"="+record.TaskID))})
}

func finishComposeMigration(ctx context.Context, record composeMigrationRecord) {
	if remark, err := database.GetComposeProjectRemark(database.LocalEnvironmentID, containerRemarkKeyPrefix+record.Name); err == nil && remark != "" {
		_ = database.SetComposeProjectRemark(database.LocalEnvironmentID, record.Project, remark)
	}
	if err := database.FinishTask(record.TaskID, "success", map[string]any{"project": record.Project, "backup": record.Backup}, ""); err != nil {
		return
	}
	_ = forgetComposeMigration(ctx, record.TaskID)
	invalidateComposeProjectListCache()
}

func rollbackComposeMigration(ctx context.Context, cli composeMigrationDocker, record composeMigrationRecord) error {
	source, err := cli.ContainerInspect(ctx, record.SourceID)
	if err != nil || source.Config == nil || source.State == nil || source.Image != record.ImageID {
		return errors.New("source unavailable")
	}
	if isSelfOrProtectedContainer(source.ID, strings.TrimPrefix(source.Name, "/"), source.Config.Image, source.Config.Labels) {
		return errors.New("protected source")
	}
	name := strings.TrimPrefix(source.Name, "/")
	if name != record.Name && name != record.Backup {
		return errors.New("source changed")
	}
	created, err := migrationCreatedContainers(ctx, cli, record)
	if err != nil {
		return err
	}
	for _, item := range created {
		if item.ID == record.SourceID {
			return errors.New("invalid replacement identity")
		}
		if err := cli.ContainerRemove(ctx, item.ID, types.ContainerRemoveOptions{Force: true, RemoveVolumes: false}); err != nil && !errdefs.IsNotFound(err) {
			return err
		}
	}
	if name == record.Backup {
		if err := cli.ContainerRename(ctx, record.SourceID, record.Name); err != nil {
			return err
		}
	}
	if _, err := cli.ContainerUpdate(ctx, record.SourceID, container.UpdateConfig{RestartPolicy: record.Restart}); err != nil {
		return err
	}
	if record.Running && !source.State.Running {
		if err := cli.ContainerStart(ctx, record.SourceID, types.ContainerStartOptions{}); err != nil {
			return err
		}
	}
	directory := filepath.Join(getProjectsBaseDir(), record.Project)
	marker, err := os.ReadFile(filepath.Join(directory, ".tradis-migration"))
	if err == nil && string(marker) == record.TaskID {
		removeUnmodifiedMigrationFiles(directory, record)
	}
	return forgetComposeMigration(ctx, record.TaskID)
}

// A user may have added files while the process was offline. Never recursively
// remove a project during recovery or delete files that no longer match our output.
func removeUnmodifiedMigrationFiles(directory string, record composeMigrationRecord) {
	entries, err := os.ReadDir(directory)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
			return
		}
		switch entry.Name() {
		case ".tradis-migration":
		case ".env":
			data, err := os.ReadFile(filepath.Join(directory, entry.Name()))
			if err != nil || len(data) != 0 {
				return
			}
		case "docker-compose.yml":
			data, err := os.ReadFile(filepath.Join(directory, entry.Name()))
			if err != nil {
				return
			}
			digest := sha256.Sum256(data)
			if hex.EncodeToString(digest[:]) != record.ComposeHash {
				return
			}
		default:
			return
		}
	}
	for _, entry := range entries {
		_ = os.Remove(filepath.Join(directory, entry.Name()))
	}
	_ = os.Remove(directory)
}

// Called before the HTTP listener opens. Recovery never pulls an image or deletes a volume.
func RecoverComposeMigrations(parent context.Context) {
	ctx, cancel := context.WithTimeout(parent, 2*time.Minute)
	defer cancel()
	records, err := loadComposeMigrations(ctx)
	if err != nil {
		return
	}
	if len(records) == 0 {
		_, _ = database.FailActiveTasksByTypes([]string{"compose_migrate"}, "迁移被中断，原容器未更改")
		return
	}
	for _, record := range records {
		composeMigrationTargets.Store(record.SourceID, []string{record.Name, record.Backup})
	}
	cli, err := composeMigrationClient(ctx)
	if err != nil {
		return
	}
	defer cli.Close()
	for _, record := range records {
		if record.Phase == "committed" {
			finishComposeMigration(ctx, record)
			composeMigrationTargets.Delete(record.SourceID)
			continue
		}
		if err := rollbackComposeMigration(ctx, cli, record); err != nil {
			composeMigrationTargets.Store(record.SourceID, []string{record.Name, record.Backup})
			_ = database.FinishTask(record.TaskID, "error", nil, "原容器等待恢复，请检查 Docker 后重启 TRADIS")
			continue
		}
		_ = database.FinishTask(record.TaskID, "error", nil, "迁移被中断，已恢复原容器")
		composeMigrationTargets.Delete(record.SourceID)
	}
	_, _ = database.FailActiveTasksByTypes([]string{"compose_migrate"}, "迁移被中断，请刷新容器状态")
}

func containerMutationLease(c *gin.Context) {
	id := c.Param("id")
	updating := strings.Contains(c.FullPath(), "/update/")
	if id == "" || c.Request.Method == http.MethodGet && !updating {
		c.Next()
		return
	}
	if containerMigrationBusy(c, id) {
		c.Abort()
		return
	}
	// Remote requests are dispatched before these local routes.
	if _, ok := localEnvironmentScope(c); !ok {
		c.Abort()
		return
	}
	cli, ok := getDockerClient(c)
	if !ok {
		c.Abort()
		return
	}
	source, err := cli.ContainerInspect(c.Request.Context(), id)
	cli.Close()
	if err != nil {
		respondError(c, http.StatusConflict, "容器状态已变化，请刷新后重试", nil)
		c.Abort()
		return
	}
	// Resolve short IDs before checking pending recovery, and cover the new
	// container while it temporarily owns the original name during verification.
	if containerMigrationBusy(c, source.ID) || containerMigrationBusy(c, source.Name) {
		c.Abort()
		return
	}
	for i := range c.Params {
		if c.Params[i].Key == "id" {
			c.Params[i].Value = source.ID
		}
	}
	if updating {
		c.Next()
		return
	} // Update handlers hold this lease until their async task completes.
	release, acquired := acquireContainerUpdateLease(source.ID)
	if !acquired {
		respondError(c, http.StatusConflict, "容器已有操作正在执行", nil)
		c.Abort()
		return
	}
	defer release()
	c.Next()
}

// Normal lifecycle handlers refuse to mutate a source while migration owns it.
func containerMigrationBusy(c *gin.Context, id string) bool {
	busy := isContainerMigrationTarget(id)
	if busy {
		respondError(c, http.StatusConflict, "容器正在迁移，请等待任务完成", nil)
	}
	return busy
}

func isContainerMigrationTarget(id string) bool {
	busy := false
	composeMigrationTargets.Range(func(key, value any) bool {
		full, _ := key.(string)
		busy = id == full || len(id) >= 12 && strings.HasPrefix(full, id)
		for _, name := range value.([]string) {
			busy = busy || strings.TrimPrefix(id, "/") == name
		}
		return !busy
	})
	return busy
}

func acquireContainerCleanupLease() (func(), bool) {
	select {
	case composeMigrationSlot <- struct{}{}:
	default:
		return nil, false
	}
	release := func() { <-composeMigrationSlot }
	blocked := false
	composeMigrationTargets.Range(func(_, _ any) bool { blocked = true; return false })
	if blocked {
		release()
		return nil, false
	}
	return release, true
}
