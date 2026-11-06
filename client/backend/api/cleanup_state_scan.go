package api

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"dockerpanel/backend/pkg/cleanup"
	"dockerpanel/backend/pkg/docker"
	"dockerpanel/backend/pkg/logging"
	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/versions"
	"github.com/docker/docker/api/types/volume"
)

// The single inventory producer has no mutation methods. All three display
// endpoints consume it; deletion never treats its history as authorization.
type cleanupReadDockerClient interface {
	ContainerList(context.Context, types.ContainerListOptions) ([]types.Container, error)
	ImageList(context.Context, types.ImageListOptions) ([]types.ImageSummary, error)
	ImageInspectWithRaw(context.Context, string) (types.ImageInspect, []byte, error)
	VolumeList(context.Context, volume.ListOptions) (volume.ListResponse, error)
	NetworkList(context.Context, types.NetworkListOptions) ([]types.NetworkResource, error)
	NetworkInspect(context.Context, string, types.NetworkInspectOptions) (types.NetworkResource, error)
	DiskUsage(context.Context, types.DiskUsageOptions) (types.DiskUsage, error)
	Close() error
}

type inventoryContainerSizer interface {
	ContainerInspectWithRaw(context.Context, string, bool) (types.ContainerJSON, []byte, error)
}

var cleanupReadErrorMessages = map[string]string{
	"containers": "容器清单未更新，保留历史结果", "images": "镜像清单未更新，保留历史结果",
	"volumes": "数据卷清单未更新，保留历史结果", "networks": "网络清单未更新，保留历史结果",
	"sizes": "部分容量未更新；已有样本保留，无样本项目显示未知", "build_cache": "构建缓存未更新，保留历史结果",
}

func (state *cleanupReadState) setErrorLocked(stage string) {
	state.stages[stage] = "error"
	state.errors[stage] = cleanupReadErrorMessages[stage]
}

func (state *cleanupReadState) acquisitionFailedLocked(stage, operation string, started time.Time, err error) {
	code := "docker_read_failed"
	if errors.Is(err, context.DeadlineExceeded) {
		code = "deadline_exceeded"
	} else if errors.Is(err, context.Canceled) {
		code = "canceled"
	} else if errors.Is(err, docker.ErrPoolBusy) {
		code = "pool_busy"
	}
	old := state.inventory.Failures[stage]
	attempt := old.Attempts + 1
	delay := inventoryRetryDelay(attempt)
	if code == "size_unavailable" {
		delay = inventorySizeTTL
	}
	state.inventory.Failures[stage] = inventoryFailure{Code: code, Operation: operation, Message: code, DurationMS: time.Since(started).Milliseconds(), FailedAt: state.now(), RetryAt: state.now().Add(delay), Attempts: attempt}
	publicStage := stage
	if strings.HasSuffix(stage, "_sizes") || strings.HasPrefix(stage, "image_sizes:") || strings.HasPrefix(stage, "container_sizes:") {
		publicStage = "sizes"
	}
	if _, ok := cleanupReadErrorMessages[publicStage]; ok {
		state.setErrorLocked(publicStage)
		if code == "deadline_exceeded" {
			state.errors[publicStage] = "Docker 容量统计超时；已有样本保留，无样本项目显示未知"
			if publicStage != "sizes" {
				state.errors[publicStage] = cleanupReadErrorMessages[publicStage] + "（超时）"
			}
		}
	}
	logging.Warn("Docker inventory acquisition failed", "stage", stage, "operation", operation, "duration_ms", time.Since(started).Milliseconds(), "error", logging.RedactText(err.Error()))
}

func (state *cleanupReadState) scan(ctx context.Context, job *cleanupReadJob) {
	defer state.finish(job)
	ctx = resourceDisplayScanContext(ctx)
	connectStarted := time.Now()
	cli, err := state.factory(ctx)
	if err != nil {
		state.publish(ctx, job, func() {
			state.identityVerified = false
			state.acquisitionFailedLocked("identity", "connect", connectStarted, err)
			for stage := range job.wanted {
				if stage != "sizes" {
					state.acquisitionFailedLocked(stage, "connect", time.Now(), err)
				}
			}
			state.projectInventoryLocked()
		})
		return
	}
	defer cli.Close()
	identity, _ := ctx.Value(resourceDisplayIdentityKey{}).(*resourceDisplayIdentity)
	if identityClient, ok := cli.(resourceDisplayInfoClient); ok {
		probe, cancel := docker.WithShortTimeoutFrom(ctx)
		started := time.Now()
		info, probeErr := identityClient.Info(probe)
		cancel()
		if probeErr == nil && info.ID == "" {
			probeErr = errors.New("Docker daemon identity missing")
		}
		state.publish(ctx, job, func() {
			state.identityVerified = probeErr == nil && info.ID != ""
			if state.identityVerified && currentResourceDisplayIdentity().Target == identity.Target {
				daemon := resourceDisplayHash(info.ID)
				if state.scopeTarget != "" && state.scopeTarget != identity.Target || state.scopeDaemon != "" && state.scopeDaemon != daemon {
					state.inventory = newDockerInventoryData()
					state.evaluation = cleanup.Evaluate(cleanup.Snapshot{})
					state.invalidSamples = map[string]bool{}
					state.invalidStages = map[string]bool{}
					state.imageChanges = nil
					state.errors = map[string]string{}
					for _, stage := range cleanupReadStages {
						state.stages[stage] = "pending"
					}
				}
				state.scopeTarget, state.scopeDaemon = identity.Target, daemon
				identity.Daemon = daemon
				delete(state.inventory.Failures, "identity")
			} else if probeErr != nil {
				state.acquisitionFailedLocked("identity", "info", started, probeErr)
			}
			state.projectInventoryLocked()
		})
		state.mu.Lock()
		unverifiedHistory := state.scopeDaemon != "" && !state.identityVerified
		state.mu.Unlock()
		if unverifiedHistory {
			return
		}
	}
	// Each metadata index has its own freshness and failure backoff. An image-only
	// read never starts container/volume capacity scans.
	if job.wanted["containers"] && state.stageDue("containers", job.force) {
		started := time.Now()
		readCtx, cancel := docker.WithTimeoutFrom(ctx, docker.GetTimeoutConfig().Inventory)
		containers, readErr := cli.ContainerList(readCtx, types.ContainerListOptions{All: true, Size: false})
		cancel()
		var protection cleanup.Snapshot
		if readErr == nil {
			protection = cleanupReadContainerSnapshot(containers)
		}
		state.publish(ctx, job, func() {
			if readErr != nil {
				state.acquisitionFailedLocked("containers", "container_list", started, readErr)
				state.projectInventoryLocked()
				return
			}
			records := make([]inventoryContainer, 0, len(containers))
			for _, item := range containers {
				record := inventoryContainer{ID: item.ID, Names: item.Names, Image: item.Image, ImageID: item.ImageID, State: item.State, Created: item.Created}
				_, record.Protected = protection.ProtectedContainerIDs[item.ID]
				if _, ok := protection.ProtectedContainerNames[cleanupContainerName(item)]; ok {
					record.Protected = true
				}
				for _, mount := range item.Mounts {
					if mount.Name != "" {
						record.Volumes = append(record.Volumes, mount.Name)
					}
				}
				if item.NetworkSettings != nil {
					for name, endpoint := range item.NetworkSettings.Networks {
						record.Networks = append(record.Networks, name)
						if endpoint != nil {
							record.Networks = append(record.Networks, endpoint.NetworkID)
						}
					}
				}
				records = append(records, record)
			}
			state.inventory.Containers = records
			state.stageSucceededLocked("containers")
			state.projectInventoryLocked()
		})
	}
	var workers sync.WaitGroup
	for _, stage := range []string{"images", "volumes", "networks"} {
		if !job.wanted[stage] || !state.stageDue(stage, job.force) {
			continue
		}
		workers.Add(1)
		go func(stage string) { defer workers.Done(); state.scanInventoryIndex(ctx, job, cli, stage) }(stage)
	}
	workers.Wait()
	if ctx.Err() != nil {
		return
	}
	if job.wanted["sizes"] || job.wanted["all_sizes"] || job.wanted["build_cache"] {
		state.scanSizes(ctx, job, cli)
	}
	state.publish(ctx, job, func() { state.pruneInventorySamplesLocked(); state.projectInventoryLocked() })
}

func (state *cleanupReadState) stageDue(stage string, force bool) bool {
	state.mu.Lock()
	defer state.mu.Unlock()
	return state.inventoryDueLocked(stage, force)
}

func (state *cleanupReadState) scanInventoryIndex(ctx context.Context, job *cleanupReadJob, cli cleanupReadDockerClient, stage string) {
	started := time.Now()
	// Listing the daemon's image store can exceed the interactive request budget.
	// This work is already detached from HTTP; keep its own bounded background budget.
	readCtx, cancel := docker.WithTimeoutFrom(ctx, docker.GetTimeoutConfig().Inventory)
	defer cancel()
	var apply func()
	var err error
	operation := stage + "_list"
	switch stage {
	case "images":
		var items []types.ImageSummary
		var full bool
		items, full, err = state.readInventoryImages(ctx, cli)
		if !full {
			operation = "image_changes_inspect"
		}
		apply = func() {
			sampleSource := "image_list"
			if !full {
				sampleSource = "image_event_inspect"
			}
			records := make([]persistedImageDisplay, 0, len(items))
			for _, item := range items {
				records = append(records, persistedImageDisplay{ID: item.ID, ParentID: item.ParentID, RepoTags: item.RepoTags, RepoDigests: item.RepoDigests, Created: item.Created})
				if item.Size >= 0 {
					state.rememberSize("image:"+item.ID, item.Size, item.ID, sampleSource)
				}
			}
			state.inventory.Images = records
			if full {
				state.inventory.Updated["images_full"] = state.now()
			}
			state.imageChanges = nil
		}
	case "volumes":
		var items volume.ListResponse
		items, err = cli.VolumeList(readCtx, volume.ListOptions{})
		apply = func() {
			records := make([]inventoryVolume, 0, len(items.Volumes))
			for _, item := range items.Volumes {
				if item == nil {
					continue
				}
				fp := inventoryFingerprint([]any{item.Name, item.Driver, item.Scope, item.CreatedAt, item.Mountpoint, item.Options})
				key := "volume:" + item.Name
				if sample, ok := state.inventory.Sizes[key]; ok && sample.Fingerprint != fp {
					delete(state.inventory.Sizes, key)
				}
				records = append(records, inventoryVolume{Name: item.Name, Driver: item.Driver, Scope: item.Scope, CreatedAt: item.CreatedAt, Fingerprint: fp})
				if item.UsageData != nil {
					state.rememberSize(key, item.UsageData.Size, fp, "volume_list")
				}
			}
			state.inventory.Volumes = records
		}
	case "networks":
		state.mu.Lock()
		snapshot := state.inventory.snapshot(state.now())
		state.mu.Unlock()
		containers := make([]types.Container, 0, len(snapshot.DiskUsage.Containers))
		for _, item := range snapshot.DiskUsage.Containers {
			containers = append(containers, *item)
		}
		// Network references are kept separately from size samples.
		state.mu.Lock()
		refs := map[string]bool{}
		for _, item := range state.inventory.Containers {
			for _, id := range item.Networks {
				refs[id] = true
			}
		}
		state.mu.Unlock()
		var items []types.NetworkResource
		items, err = cli.NetworkList(readCtx, types.NetworkListOptions{})
		var unused []inventoryNetwork
		if err == nil {
			for _, item := range items {
				if !cleanupReadLocalCustomNetwork(item) || refs[item.ID] || refs[item.Name] {
					continue
				}
				var inspected types.NetworkResource
				inspected, err = cli.NetworkInspect(readCtx, item.ID, types.NetworkInspectOptions{})
				if err != nil {
					break
				}
				if inspected.ID == item.ID && cleanupReadLocalCustomNetwork(inspected) && len(inspected.Containers) == 0 {
					unused = append(unused, inventoryNetwork{ID: item.ID, Name: item.Name, Driver: item.Driver})
				}
			}
		}
		apply = func() { state.inventory.Networks = unused }
	}
	state.publish(ctx, job, func() {
		if err != nil {
			state.acquisitionFailedLocked(stage, operation, started, err)
		} else {
			apply()
			state.stageSucceededLocked(stage)
		}
		state.projectInventoryLocked()
	})
}

type inventoryCapacityTask struct {
	stage, operation string
	run              func(context.Context) (types.DiskUsage, error)
}

func (state *cleanupReadState) scanSizes(ctx context.Context, job *cleanupReadJob, cli cleanupReadDockerClient) {
	state.publish(ctx, job, func() {
		if job.wanted["sizes"] {
			state.stages["sizes"] = "running"
		}
		if job.wanted["build_cache"] && state.inventoryDueLocked("build_cache", false) {
			state.stages["build_cache"] = "running"
		}
	})
	fallback := &cleanupUsageFallback{}
	tasks := []inventoryCapacityTask{}
	if job.wanted["build_cache"] && state.stageDue("build_cache", false) {
		tasks = append(tasks, inventoryCapacityTask{"build_cache", "build_cache_usage", func(ctx context.Context) (types.DiskUsage, error) {
			return cleanupReadUsage(ctx, cli, []types.DiskUsageObject{types.BuildCacheObject}, fallback)
		}})
	}
	state.mu.Lock()
	if job.wanted["sizes"] || job.wanted["all_sizes"] {
		for _, kind := range []string{"volume", "container"} {
			if state.needsCapacityLocked(kind, job.wanted["all_sizes"]) {
				if sizer, ok := cli.(inventoryContainerSizer); ok && kind == "container" {
					for _, item := range state.inventory.Containers {
						if !job.wanted["all_sizes"] && item.State != "exited" && item.State != "created" && item.State != "dead" {
							continue
						}
						key := "container:" + item.ID
						sample, known := state.inventory.Sizes[key]
						if known && !state.invalidSamples[key] && state.now().Sub(sample.ObservedAt) < inventorySizeTTL {
							continue
						}
						if failure := state.inventory.Failures["container_sizes:"+item.ID]; state.now().Before(failure.RetryAt) {
							continue
						}
						id := item.ID
						tasks = append(tasks, inventoryCapacityTask{"container_sizes:" + id, "container_inspect_size", func(ctx context.Context) (types.DiskUsage, error) {
							value, _, err := sizer.ContainerInspectWithRaw(ctx, id, true)
							if err == nil && (value.ContainerJSONBase == nil || value.ID != id || value.SizeRw == nil || *value.SizeRw < 0) {
								err = errors.New("container size identity mismatch or unavailable")
							}
							if err != nil {
								return types.DiskUsage{}, err
							}
							return types.DiskUsage{Containers: []*types.Container{{ID: id, SizeRw: *value.SizeRw}}}, nil
						}})
					}
					continue
				}
				object := types.ContainerObject
				if kind == "volume" {
					object = types.VolumeObject
				}
				tasks = append(tasks, inventoryCapacityTask{kind + "_sizes", kind + "_usage", func(ctx context.Context) (types.DiskUsage, error) {
					return cleanupReadUsage(ctx, cli, []types.DiskUsageObject{object}, fallback)
				}})
			}
		}
		if state.needsCapacityLocked("image") {
			for _, image := range state.inventory.Images {
				if failure := state.inventory.Failures["image_sizes:"+image.ID]; state.now().Before(failure.RetryAt) {
					continue
				}
				if _, ok := state.inventory.Sizes["image:"+image.ID]; ok && !state.invalidSamples["image:"+image.ID] {
					continue
				}
				id := image.ID
				tasks = append(tasks, inventoryCapacityTask{"image_sizes:" + id, "image_inspect", func(ctx context.Context) (types.DiskUsage, error) {
					value, _, err := cli.ImageInspectWithRaw(ctx, id)
					if err == nil && (value.ID != id || value.Size < 0) {
						err = errors.New("image size identity mismatch or unavailable")
					}
					return types.DiskUsage{Images: []*types.ImageSummary{{ID: id, Size: value.Size}}}, err
				}})
			}
		}
	}
	state.mu.Unlock()
	var workers sync.WaitGroup
	jobs := make(chan inventoryCapacityTask)
	for i := 0; i < cleanupCapacityConcurrency; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for task := range jobs {
				started := time.Now()
				budget := docker.GetTimeoutConfig().Short
				if task.stage == "volume_sizes" || inventoryLegacyUsage(cli) && !strings.Contains(task.stage, ":") {
					budget = docker.GetTimeoutConfig().VolumeUsage
				}
				readCtx, cancel := context.WithTimeout(ctx, budget)
				usage, err := task.run(readCtx)
				cancel()
				state.publish(ctx, job, func() {
					if err != nil {
						state.acquisitionFailedLocked(task.stage, task.operation, started, err)
					} else {
						if task.stage == "container_sizes" {
							for _, item := range state.inventory.Containers {
								state.inventory.Attempted["container:"+item.ID] = state.now()
							}
						}
						if task.stage == "volume_sizes" {
							for _, item := range state.inventory.Volumes {
								state.inventory.Attempted["volume:"+item.Name] = state.now()
							}
						}
						switch task.stage {
						case "build_cache":
							state.inventory.BuildCache = []inventoryBuildRecord{}
							for _, item := range usage.BuildCache {
								if item != nil {
									state.inventory.BuildCache = append(state.inventory.BuildCache, inventoryBuildRecord{ID: item.ID, Type: item.Type, Size: item.Size, InUse: item.InUse, Shared: item.Shared, CreatedAt: item.CreatedAt, LastUsedAt: item.LastUsedAt, UsageCount: item.UsageCount})
								}
							}
						case "container_sizes":
							for _, item := range usage.Containers {
								if item != nil {
									state.rememberSize("container:"+item.ID, item.SizeRw, item.ID, "container_usage")
								}
							}
						case "volume_sizes":
							for _, item := range usage.Volumes {
								if item != nil && item.UsageData != nil {
									for _, record := range state.inventory.Volumes {
										if record.Name == item.Name {
											state.rememberSize("volume:"+item.Name, item.UsageData.Size, record.Fingerprint, "volume_usage")
										}
									}
								}
							}
						}
						if strings.HasPrefix(task.stage, "image_sizes:") {
							for _, item := range usage.Images {
								if item != nil {
									state.rememberSize("image:"+item.ID, item.Size, item.ID, "image_inspect")
								}
							}
						}
						if strings.HasPrefix(task.stage, "container_sizes:") {
							for _, item := range usage.Containers {
								if item != nil {
									state.rememberSize("container:"+item.ID, item.SizeRw, item.ID, "container_inspect_size")
								}
							}
						}
						state.stageSucceededLocked(task.stage)
					}
					state.projectInventoryLocked()
				})
			}
		}()
	}
submit:
	for _, task := range tasks {
		select {
		case jobs <- task:
		case <-ctx.Done():
			break submit
		}
	}
	close(jobs)
	workers.Wait()
	state.publish(ctx, job, func() {
		if job.wanted["sizes"] {
			failed := false
			timedOut := false
			for stage, failure := range state.inventory.Failures {
				if strings.HasSuffix(stage, "_sizes") || strings.HasPrefix(stage, "image_sizes:") || strings.HasPrefix(stage, "container_sizes:") {
					failed = failed || failure.Code != ""
					timedOut = timedOut || failure.Code == "deadline_exceeded"
				}
			}
			if failed {
				state.setErrorLocked("sizes")
				if timedOut {
					state.errors["sizes"] = "Docker 容量统计超时；已有样本保留，无样本项目显示未知"
				}
			} else {
				state.stages["sizes"] = "complete"
				delete(state.errors, "sizes")
			}
		}
		state.projectInventoryLocked()
	})
}

type cleanupUsageFallback struct {
	mu    sync.Mutex
	done  chan struct{}
	usage types.DiskUsage
	err   error
}

func cleanupReadUsage(ctx context.Context, cli cleanupReadDockerClient, objects []types.DiskUsageObject, fallback *cleanupUsageFallback) (types.DiskUsage, error) {
	if inventoryLegacyUsage(cli) {
		return cleanupReadFullUsage(ctx, cli, fallback)
	}
	usage, err := cli.DiskUsage(ctx, types.DiskUsageOptions{Types: objects})
	if err == nil || !dockerDiskUsageCompatibilityError(err) || ctx.Err() != nil {
		return usage, err
	}
	return cleanupReadFullUsage(ctx, cli, fallback)
}

// Older API routes silently ignore the type filter, rather than returning an
// unsupported-filter error. Do not accidentally launch several full scans.
func inventoryLegacyUsage(cli cleanupReadDockerClient) bool {
	versioned, ok := cli.(interface{ ClientVersion() string })
	return ok && versioned.ClientVersion() != "" && versions.LessThan(versioned.ClientVersion(), "1.42")
}

func cleanupReadFullUsage(ctx context.Context, cli cleanupReadDockerClient, fallback *cleanupUsageFallback) (types.DiskUsage, error) {
	fallback.mu.Lock()
	if fallback.done == nil {
		fallback.done = make(chan struct{})
		fallback.mu.Unlock()
		usage, err := cli.DiskUsage(ctx, types.DiskUsageOptions{})
		fallback.mu.Lock()
		fallback.usage, fallback.err = usage, err
		close(fallback.done)
		fallback.mu.Unlock()
		return usage, err
	}
	done := fallback.done
	fallback.mu.Unlock()
	select {
	case <-done:
		fallback.mu.Lock()
		defer fallback.mu.Unlock()
		return fallback.usage, fallback.err
	case <-ctx.Done():
		return types.DiskUsage{}, ctx.Err()
	}
}

func cleanupReadContainerSnapshot(containers []types.Container) cleanup.Snapshot {
	snapshot := cleanup.Snapshot{ProtectedContainerIDs: map[string]struct{}{}, ProtectedContainerNames: map[string]struct{}{}}
	selfID, selfName := cleanupProtectedIdentity()
	if selfID = strings.TrimSpace(selfID); selfID != "" {
		snapshot.ProtectedContainerIDs[selfID] = struct{}{}
	}
	if selfName = strings.TrimPrefix(strings.TrimSpace(selfName), "/"); selfName != "" {
		snapshot.ProtectedContainerNames[selfName] = struct{}{}
	}
	for i := range containers {
		item := &containers[i]
		snapshot.DiskUsage.Containers = append(snapshot.DiskUsage.Containers, item)
		name := cleanupContainerName(*item)
		if isSelfOrProtectedContainer(item.ID, name, item.Image, item.Labels) {
			snapshot.ProtectedContainerIDs[item.ID] = struct{}{}
		}
	}
	return snapshot
}

func cleanupReadLocalCustomNetwork(item types.NetworkResource) bool {
	name := strings.ToLower(strings.TrimSpace(item.Name))
	return item.ID != "" && item.Scope == "local" && !item.Ingress && !item.ConfigOnly && name != "bridge" && name != "host" && name != "none"
}
