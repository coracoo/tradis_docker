package api

import (
	"context"
	"database/sql"
	"dockerpanel/backend/pkg/cleanup"
	"dockerpanel/backend/pkg/database"
	"dockerpanel/backend/pkg/docker"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/volume"
	"github.com/docker/docker/errdefs"
	"github.com/gin-gonic/gin"
)

const (
	cleanupTaskType           = "docker_cleanup"
	cleanupEvaluationCacheTTL = 30 * time.Second
	cleanupVolumeSizeTimeout  = 10 * time.Second
)

var (
	cleanupTaskStartMu       sync.Mutex
	errCleanupTaskActive     = errors.New("已有空间清理任务正在运行")
	errCleanupCandidateStale = errors.New("资源已不再符合清理条件")
)

type cleanupDockerClient interface {
	ContainerList(context.Context, types.ContainerListOptions) ([]types.Container, error)
	ImageList(context.Context, types.ImageListOptions) ([]types.ImageSummary, error)
	NetworkInspect(context.Context, string, types.NetworkInspectOptions) (types.NetworkResource, error)
	DiskUsage(context.Context, types.DiskUsageOptions) (types.DiskUsage, error)
	NetworkList(context.Context, types.NetworkListOptions) ([]types.NetworkResource, error)
	ContainerRemove(context.Context, string, types.ContainerRemoveOptions) error
	ImageRemove(context.Context, string, types.ImageRemoveOptions) ([]types.ImageDeleteResponseItem, error)
	VolumeRemove(context.Context, string, bool) error
	NetworkRemove(context.Context, string) error
	BuildCachePrune(context.Context, types.BuildCachePruneOptions) (*types.BuildCachePruneReport, error)
	VolumeList(context.Context, volume.ListOptions) (volume.ListResponse, error)
	Close() error
}

var cleanupDockerClientFactory = func() (cleanupDockerClient, error) {
	return docker.NewDockerClient()
}

var cleanupProtectedIdentity = func() (string, string) {
	id, name, _, _ := getSelfIdentity()
	return id, name
}

type cleanupTaskRequest struct {
	Items           []cleanup.Selection `json:"items"`
	ConfirmHighRisk bool                `json:"confirmHighRisk"`
}

func RegisterCleanupRoutes(group *gin.RouterGroup) {
	routes := group.Group("/cleanup")
	routes.GET("/evaluation", getCleanupEvaluation)
	routes.GET("/state", getCleanupReadState)
	routes.GET("/tasks", listCleanupTasks)
	routes.POST("/tasks", startCleanupTask)
	routes.GET("/tasks/:id", getCleanupTask)
	routes.GET("/tasks/:id/events", cleanupTaskEvents)
}

func getCleanupEvaluation(c *gin.Context) {
	if _, ok := localEnvironmentScope(c); !ok {
		return
	}
	evaluation, err := cachedCleanupEvaluation(c.Request.Context(), c.Query("refresh") == "true")
	if err != nil {
		respondError(c, cleanupEvaluationHTTPStatus(err), cleanupEvaluationErrorMessage(err), err)
		return
	}
	c.JSON(http.StatusOK, evaluation)
}

func listCleanupTasks(c *gin.Context) {
	environmentID, ok := localEnvironmentScope(c)
	if !ok {
		return
	}
	statuses := splitCleanupQuery(c.Query("statuses"))
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "20"))
	tasks, err := database.ListTasksInEnvironment(environmentID, []string{cleanupTaskType}, statuses, limit)
	if err != nil {
		respondError(c, http.StatusInternalServerError, "读取空间清理任务失败", err)
		return
	}
	c.JSON(http.StatusOK, tasks)
}

func getCleanupTask(c *gin.Context) {
	environmentID, ok := localEnvironmentScope(c)
	if !ok {
		return
	}
	task, err := database.GetTaskInEnvironment(environmentID, strings.TrimSpace(c.Param("id")))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			respondError(c, http.StatusNotFound, "空间清理任务不存在", nil)
			return
		}
		respondError(c, http.StatusInternalServerError, "读取空间清理任务失败", err)
		return
	}
	if task.Type != cleanupTaskType {
		respondError(c, http.StatusNotFound, "空间清理任务不存在", nil)
		return
	}
	c.JSON(http.StatusOK, task)
}

func startCleanupTask(c *gin.Context) {
	if _, ok := localEnvironmentScope(c); !ok {
		return
	}
	var request cleanupTaskRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		respondError(c, http.StatusBadRequest, "清理请求格式不正确", err)
		return
	}
	request.Items = normalizeCleanupSelections(request.Items)
	if len(request.Items) == 0 {
		respondError(c, http.StatusBadRequest, "请至少选择一个清理项目", nil)
		return
	}
	if len(request.Items) > 500 {
		respondError(c, http.StatusBadRequest, "单次最多清理 500 个项目", nil)
		return
	}
	if containsHighRiskCleanup(request.Items) && !request.ConfirmHighRisk {
		respondError(c, http.StatusBadRequest, "清理数据卷需要再次确认", nil)
		return
	}
	if active, err := hasActiveCleanupTask(); err != nil {
		respondError(c, http.StatusInternalServerError, "检查空间清理任务失败", err)
		return
	} else if active {
		respondError(c, http.StatusConflict, errCleanupTaskActive.Error(), nil)
		return
	}
	cli, err := cleanupDockerClientFactory()
	if err != nil {
		respondError(c, http.StatusInternalServerError, "连接 Docker 失败", err)
		return
	}
	ctx, cancel := docker.WithCleanupTimeoutFrom(c.Request.Context())
	evaluation, evaluationErr := collectCleanupEvaluation(ctx, cli, request.Items...)
	cancel()
	_ = cli.Close()
	if evaluationErr != nil {
		respondError(c, http.StatusInternalServerError, "验证空间清理候选失败", evaluationErr)
		return
	}
	valid, skipped := validateCleanupSelections(request.Items, evaluation)
	if len(skipped) > 0 || len(valid) != len(request.Items) {
		respondError(c, http.StatusBadRequest, "部分清理项目已失效，请重新评估", nil)
		return
	}

	taskID := fmt.Sprintf("cleanup-%d", time.Now().UnixNano())
	if err := reserveCleanupTask(taskID); errors.Is(err, errCleanupTaskActive) {
		respondError(c, http.StatusConflict, errCleanupTaskActive.Error(), nil)
		return
	} else if err != nil {
		respondError(c, http.StatusInternalServerError, "创建空间清理任务失败", err)
		return
	}
	if !launchLocalTask(taskID, docker.GetTimeoutConfig().Long, func(ctx context.Context) { runCleanupTaskWithContext(ctx, taskID, request) }) {
		rejectClosingTask(c)
		return
	}
	c.JSON(http.StatusAccepted, gin.H{"taskId": taskID, "status": "pending"})
}

func cleanupTaskEvents(c *gin.Context) {
	streamDatabaseTaskEvents(c, strings.TrimSpace(c.Param("id")))
}

func runCleanupTask(taskID string, request cleanupTaskRequest) {
	ctx, cancel := docker.WithLongTimeout()
	defer cancel()
	runCleanupTaskWithContext(ctx, taskID, request)
}

func runCleanupTaskWithContext(ctx context.Context, taskID string, request cleanupTaskRequest) {
	invalidateCleanupReadState()
	defer invalidateCleanupReadState()
	seq := int64(0)
	appendLog := func(kind, message string) {
		seq++
		_ = database.AppendTaskLogWithSeq(taskID, seq, time.Now(), kind, message)
	}
	finish := func(status string, result cleanup.TaskResult, errText string) {
		_ = database.FinishTask(taskID, status, result, errText)
		notificationType := "success"
		if status != "success" || len(result.Failed) > 0 {
			notificationType = "error"
		}
		message := fmt.Sprintf("空间清理完成：删除 %d 项，跳过 %d 项，失败 %d 项", len(result.Deleted), len(result.Skipped), len(result.Failed))
		if status != "success" && strings.TrimSpace(errText) != "" {
			message = "空间清理失败：" + errText
		}
		_ = database.SaveNotification(&database.Notification{
			Type: notificationType, EventType: cleanupTaskType, Category: "system", Message: message,
		})
	}

	_ = database.UpsertTask(taskID, cleanupTaskType, "running")
	appendLog("info", "正在重新评估清理候选")
	cli, err := cleanupDockerClientFactory()
	if err != nil {
		appendLog("error", "连接 Docker 失败")
		finish("error", emptyCleanupResult(), err.Error())
		return
	}
	defer cli.Close()

	evaluation, err := collectCleanupEvaluation(ctx, cli, request.Items...)
	if err != nil {
		appendLog("error", "重新评估失败："+err.Error())
		finish("error", emptyCleanupResult(), err.Error())
		return
	}
	valid, skippedSelections := validateCleanupSelections(request.Items, evaluation)
	result := executeCleanupItems(ctx, cli, valid, appendLog)
	invalidateCleanupEvaluationCache()
	for _, selection := range skippedSelections {
		result.Skipped = append(result.Skipped, cleanup.Outcome{Selection: selection, Message: "资源已被使用或不再符合清理条件"})
	}

	status := "success"
	errText := ""
	if len(result.Failed) > 0 {
		status = "error"
		if len(result.Deleted) == 0 {
			errText = "所选清理项目均执行失败"
		} else {
			errText = fmt.Sprintf("部分清理项目执行失败：成功 %d 项，失败 %d 项", len(result.Deleted), len(result.Failed))
		}
	}
	finish(status, result, errText)
}

// Live eligibility checks use metadata and references, never a capacity walk.
// Build-cache pruning itself atomically decides which cache remains unused.
func collectCleanupEvaluation(ctx context.Context, cli cleanupDockerClient, selections ...cleanup.Selection) (cleanup.Evaluation, error) {
	wanted := map[cleanup.Category]bool{}
	for _, item := range selections {
		wanted[item.Category] = true
	}
	all := len(selections) == 0
	readCtx, cancel := docker.WithShortTimeoutFrom(ctx)
	containers, err := cli.ContainerList(readCtx, types.ContainerListOptions{All: true, Size: false})
	cancel()
	if err != nil {
		return cleanup.Evaluation{}, err
	}
	snapshot := cleanupReadContainerSnapshot(containers)
	if all || wanted[cleanup.CategoryUnusedImage] || wanted[cleanup.CategoryDanglingImage] {
		readCtx, cancel := docker.WithShortTimeoutFrom(ctx)
		images, err := cli.ImageList(readCtx, types.ImageListOptions{})
		cancel()
		if err != nil {
			return cleanup.Evaluation{}, err
		}
		for i := range images {
			snapshot.DiskUsage.Images = append(snapshot.DiskUsage.Images, &images[i])
		}
	}
	if all || wanted[cleanup.CategoryUnusedVolume] {
		readCtx, cancel := docker.WithShortTimeoutFrom(ctx)
		volumes, err := cli.VolumeList(readCtx, volume.ListOptions{})
		cancel()
		if err != nil {
			return cleanup.Evaluation{}, err
		}
		snapshot.DiskUsage.Volumes = volumes.Volumes
	}
	if all || wanted[cleanup.CategoryUnusedNetwork] {
		readCtx, cancel := docker.WithShortTimeoutFrom(ctx)
		networks, err := cli.NetworkList(readCtx, types.NetworkListOptions{})
		if err != nil {
			cancel()
			return cleanup.Evaluation{}, err
		}
		referenced := map[string]bool{}
		for _, container := range containers {
			if container.NetworkSettings != nil {
				for name, endpoint := range container.NetworkSettings.Networks {
					referenced[name] = true
					if endpoint != nil {
						referenced[endpoint.NetworkID] = true
					}
				}
			}
		}
		for _, network := range networks {
			if !cleanupReadLocalCustomNetwork(network) || referenced[network.ID] || referenced[network.Name] {
				continue
			}
			inspected, err := cli.NetworkInspect(readCtx, network.ID, types.NetworkInspectOptions{})
			if err != nil {
				cancel()
				return cleanup.Evaluation{}, err
			}
			if inspected.ID == network.ID && cleanupReadLocalCustomNetwork(inspected) && len(inspected.Containers) == 0 {
				snapshot.Networks = append(snapshot.Networks, inspected)
			}
		}
		cancel()
	}
	if wanted[cleanup.CategoryBuildCache] {
		snapshot.DiskUsage.BuildCache = []*types.BuildCache{{ID: cleanup.BuildCacheAggregateID, Size: -1}}
	}
	snapshot.EvaluatedAt = time.Now()
	evaluation := cleanup.Evaluate(snapshot)
	for i := range evaluation.Categories {
		for j := range evaluation.Categories[i].Items {
			item := &evaluation.Categories[i].Items[j]
			if item.SizeState != cleanup.SizeNotApplicable {
				item.SizeState = cleanup.SizeUnknown
				item.SizeBytes = 0
			}
		}
	}
	return evaluation, nil
}

// Compatibility endpoint uses the same inventory as /cleanup/state, /images and
// /system/disk-usage; it no longer owns a second singleflight/cache/scanner.
func cachedCleanupEvaluation(ctx context.Context, force bool) (cleanup.Evaluation, error) {
	state := cleanupProgressiveState
	state.read("", force)
	readCtx, cancel := docker.WithShortTimeoutFrom(ctx)
	defer cancel()
	for {
		state.mu.Lock()
		if len(state.inventory.Updated) > 0 || state.evaluation.Summary.CandidateCount > 0 {
			value := cloneCleanupReadEvaluation(state.evaluation)
			state.mu.Unlock()
			return value, nil
		}
		changed, running := state.changed, state.job != nil
		state.mu.Unlock()
		if !running {
			return cleanup.Evaluation{}, errors.New("Docker 资源清单未取得，请稍后重试")
		}
		select {
		case <-changed:
		case <-readCtx.Done():
			return cleanup.Evaluation{}, readCtx.Err()
		}
	}
}

func invalidateCleanupEvaluationCache() { invalidateCleanupReadState() }

func cleanupEvaluationHTTPStatus(err error) int {
	if errors.Is(err, context.DeadlineExceeded) {
		return http.StatusGatewayTimeout
	}
	return http.StatusInternalServerError
}

func cleanupEvaluationErrorMessage(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return "Docker 空间统计超时，请稍后重试"
	}
	return "评估 Docker 可清理空间失败"
}

func validateCleanupSelections(selections []cleanup.Selection, evaluation cleanup.Evaluation) ([]cleanup.Item, []cleanup.Selection) {
	candidates := make(map[string]cleanup.Item)
	for _, category := range evaluation.Categories {
		for _, item := range category.Items {
			candidates[item.Key] = item
		}
	}
	valid := make([]cleanup.Item, 0, len(selections))
	skipped := make([]cleanup.Selection, 0)
	for _, selection := range normalizeCleanupSelections(selections) {
		key := string(selection.Category) + ":" + selection.ID
		if item, ok := candidates[key]; ok {
			valid = append(valid, item)
		} else {
			skipped = append(skipped, selection)
		}
	}
	return valid, skipped
}

func executeCleanupItems(ctx context.Context, cli cleanupDockerClient, items []cleanup.Item, appendLog func(string, string)) cleanup.TaskResult {
	result := emptyCleanupResult()
	for _, item := range items {
		outcome := cleanup.Outcome{Selection: cleanup.Selection{Category: item.Category, ID: item.ID}, Name: item.Name}
		reclaimed, err := executeCleanupItem(ctx, cli, item)
		if err != nil {
			outcome.Message = err.Error()
			if errors.Is(err, errCleanupCandidateStale) || errdefs.IsConflict(err) || errdefs.IsNotFound(err) {
				result.Skipped = append(result.Skipped, outcome)
				cleanupLog(appendLog, "warning", fmt.Sprintf("已跳过 %s：%s", item.Name, err.Error()))
			} else {
				result.Failed = append(result.Failed, outcome)
				cleanupLog(appendLog, "error", fmt.Sprintf("清理 %s 失败：%s", item.Name, err.Error()))
			}
			continue
		}
		result.Deleted = append(result.Deleted, outcome)
		if reclaimed >= 0 {
			result.SpaceReclaimed += reclaimed
		} else if item.SizeState == cleanup.SizeKnown {
			result.SpaceReclaimed += item.SizeBytes
			result.SpaceReclaimedEstimated = true
		} else {
			result.SpaceReclaimedEstimated = true
		}
		cleanupLog(appendLog, "success", "已清理 "+item.Name)
	}
	return result
}

func executeCleanupItem(ctx context.Context, cli cleanupDockerClient, item cleanup.Item) (int64, error) {
	switch item.Category {
	case cleanup.CategoryBuildCache:
		report, err := cli.BuildCachePrune(ctx, types.BuildCachePruneOptions{All: false})
		if err != nil {
			return 0, err
		}
		if len(report.CachesDeleted) == 0 {
			return 0, errCleanupCandidateStale
		}
		return int64(report.SpaceReclaimed), nil
	case cleanup.CategoryDanglingImage, cleanup.CategoryUnusedImage:
		_, err := cli.ImageRemove(ctx, item.ID, types.ImageRemoveOptions{Force: false, PruneChildren: false})
		return -1, err
	case cleanup.CategoryStoppedContainer:
		releaseCleanup, allowed := acquireContainerCleanupLease()
		if !allowed {
			return -1, fmt.Errorf("容器正在迁移或等待恢复，暂不能清理")
		}
		defer releaseCleanup()
		release, acquired := acquireContainerUpdateLease(item.ID)
		if !acquired || isContainerMigrationTarget(item.ID) {
			if acquired {
				release()
			}
			return -1, fmt.Errorf("容器已有操作正在执行")
		}
		defer release()
		return -1, cli.ContainerRemove(ctx, item.ID, types.ContainerRemoveOptions{Force: false, RemoveVolumes: false})
	case cleanup.CategoryUnusedNetwork:
		return 0, cli.NetworkRemove(ctx, item.ID)
	case cleanup.CategoryUnusedVolume:
		return -1, cli.VolumeRemove(ctx, item.ID, false)
	default:
		return 0, fmt.Errorf("不支持的清理类别 %q", item.Category)
	}
}

func normalizeCleanupSelections(items []cleanup.Selection) []cleanup.Selection {
	seen := make(map[string]struct{})
	result := make([]cleanup.Selection, 0, len(items))
	for _, item := range items {
		item.Category = cleanup.Category(strings.TrimSpace(string(item.Category)))
		item.ID = strings.TrimSpace(item.ID)
		if !validCleanupCategory(item.Category) || item.ID == "" {
			continue
		}
		key := string(item.Category) + ":" + item.ID
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		result = append(result, item)
	}
	return result
}

func validCleanupCategory(category cleanup.Category) bool {
	switch category {
	case cleanup.CategoryBuildCache, cleanup.CategoryDanglingImage, cleanup.CategoryUnusedImage,
		cleanup.CategoryStoppedContainer, cleanup.CategoryUnusedNetwork, cleanup.CategoryUnusedVolume:
		return true
	default:
		return false
	}
}

func containsHighRiskCleanup(items []cleanup.Selection) bool {
	for _, item := range items {
		if item.Category == cleanup.CategoryUnusedVolume {
			return true
		}
	}
	return false
}

func emptyCleanupResult() cleanup.TaskResult {
	return cleanup.TaskResult{Deleted: []cleanup.Outcome{}, Skipped: []cleanup.Outcome{}, Failed: []cleanup.Outcome{}}
}

func cleanupContainerName(item types.Container) string {
	for _, name := range item.Names {
		if name = strings.TrimPrefix(strings.TrimSpace(name), "/"); name != "" {
			return name
		}
	}
	return ""
}

func cleanupLog(appendLog func(string, string), kind, message string) {
	if appendLog != nil {
		appendLog(kind, message)
	}
}

func splitCleanupQuery(raw string) []string {
	parts := strings.Split(raw, ",")
	result := make([]string, 0, len(parts))
	for _, part := range parts {
		if part = strings.TrimSpace(part); part != "" {
			result = append(result, part)
		}
	}
	return result
}

func reserveCleanupTask(taskID string) error {
	cleanupTaskStartMu.Lock()
	defer cleanupTaskStartMu.Unlock()
	active, err := hasActiveCleanupTask()
	if err != nil {
		return err
	}
	if active {
		return errCleanupTaskActive
	}
	return database.UpsertTask(taskID, cleanupTaskType, "pending")
}

func hasActiveCleanupTask() (bool, error) {
	active, err := database.ListTasks([]string{cleanupTaskType}, []string{"pending", "running"}, 1)
	if err != nil {
		return false, err
	}
	return len(active) > 0, nil
}

func RecoverCleanupTasks() {
	tasks, err := database.ListTasks([]string{cleanupTaskType}, []string{"pending", "running"}, 200)
	if err != nil {
		return
	}
	for _, task := range tasks {
		_ = database.FinishTask(task.ID, "error", nil, "服务重启，空间清理任务已中断；为避免重复删除，任务不会自动恢复")
	}
}
