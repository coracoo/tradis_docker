package api

import (
	"dockerpanel/backend/pkg/cleanup"
	"encoding/json"
	"strings"
	"time"
)

func (state *cleanupReadState) restoreInventory() {
	if state.persistenceKind == "" || !state.restoreStarted.CompareAndSwap(false, true) {
		return
	}
	identity := currentResourceDisplayIdentity()
	value, ok := loadResourceDisplayFile("inventory")
	var inventory dockerInventoryData
	if ok {
		ok = json.Unmarshal(value.Data, &inventory) == nil
	}
	state.mu.Lock()
	defer state.mu.Unlock()
	state.scopeTarget = identity.Target
	if ok && state.job == nil {
		state.inventory = inventory
		for key := range state.inventory.Sizes {
			if strings.HasPrefix(key, "container:") || strings.HasPrefix(key, "volume:") {
				state.invalidSamples[key] = true
			}
		}
		state.scopeDaemon = value.identity.Daemon
		for _, stage := range []string{"containers", "images", "volumes", "networks"} {
			state.invalidStages[stage] = true
		}
		for _, stage := range cleanupReadStages {
			if !state.inventory.Updated[stage].IsZero() {
				state.stages[stage] = "complete"
			}
		}
		state.stages["sizes"] = "complete"
		state.projectInventoryLocked()
		state.version++
		return
	}
	// One-way migration from previous presentation snapshots. They never become
	// authoritative indexes; the first producer must reconcile the live lists.
	if value, ok := loadResourceDisplayFile("cleanup"); ok && state.job == nil {
		var legacy cleanupDisplaySnapshot
		if json.Unmarshal(value.Data, &legacy) == nil {
			state.evaluation = legacy.Evaluation
			state.scopeDaemon = value.identity.Daemon
			for id, size := range legacy.ImageSizes {
				if cleanupImageDigest.MatchString(id) && size >= 0 {
					state.inventory.Sizes["image:"+id] = inventorySizeSample{Bytes: size, ObservedAt: value.CapturedAt, Source: "legacy_image_cache"}
				}
			}
			for _, cat := range legacy.Categories {
				for _, item := range cat.Items {
					key := ""
					switch item.Category {
					case cleanup.CategoryStoppedContainer:
						key = "container:" + item.ID
					case cleanup.CategoryUnusedVolume:
						key = "volume:" + item.ID
					case cleanup.CategoryUnusedImage, cleanup.CategoryDanglingImage:
						key = "image:" + item.ID
					}
					if key != "" && item.SizeState == cleanup.SizeKnown {
						state.inventory.Sizes[key] = inventorySizeSample{Bytes: item.SizeBytes, ObservedAt: value.CapturedAt, Source: "legacy_snapshot"}
					}
				}
			}
			state.version++
		}
	}
	if value, ok := loadResourceDisplayFile("images"); ok && state.job == nil && (state.scopeDaemon == "" || state.scopeDaemon == value.identity.Daemon) {
		var legacy struct {
			Images []persistedImageDisplay `json:"Images"`
		}
		if json.Unmarshal(value.Data, &legacy) == nil {
			state.inventory.Images = legacy.Images
			state.scopeDaemon = value.identity.Daemon
			state.inventory.Updated["images"] = value.CapturedAt
			state.invalidStages["images"] = true
			for _, item := range legacy.Images {
				if _, exists := state.inventory.Sizes["image:"+item.ID]; !exists && item.Size >= 0 {
					state.inventory.Sizes["image:"+item.ID] = inventorySizeSample{Bytes: item.Size, ObservedAt: value.CapturedAt, Source: "legacy_image_list"}
				}
			}
		}
	}
}

func (state *cleanupReadState) inventoryNeedsReadLocked(force bool, wanted []string) bool {
	if !state.identityVerified && state.now().Before(state.inventory.Failures["identity"].RetryAt) {
		return false
	}
	if len(wanted) > 0 && !state.identityVerified && state.scopeDaemon != "" {
		return true
	}
	for _, stage := range wanted {
		if stage == "sizes" || stage == "all_sizes" {
			if state.needsCapacityLocked("container", stage == "all_sizes") || state.needsCapacityLocked("volume", stage == "all_sizes") || state.needsCapacityLocked("image") {
				return true
			}
			continue
		}
		if state.inventoryDueLocked(stage, force) {
			return true
		}
	}
	return false
}

func (state *cleanupReadState) needsCapacityLocked(kind string, all ...bool) bool {
	includeAll := len(all) > 0 && all[0]
	stage := kind + "_sizes"
	if failure := state.inventory.Failures[stage]; state.now().Before(failure.RetryAt) {
		return false
	}
	keys := []string{}
	switch kind {
	case "container":
		for _, item := range state.inventory.Containers {
			if includeAll || item.State == "exited" || item.State == "created" || item.State == "dead" {
				keys = append(keys, item.ID)
			}
		}
	case "volume":
		used := map[string]bool{}
		for _, container := range state.inventory.Containers {
			for _, name := range container.Volumes {
				used[name] = true
			}
		}
		for _, item := range state.inventory.Volumes {
			if includeAll || !used[item.Name] {
				keys = append(keys, item.Name)
			}
		}
	case "image":
		for _, item := range state.inventory.Images {
			keys = append(keys, item.ID)
		}
	}
	for _, id := range keys {
		if failure := state.inventory.Failures[kind+"_sizes:"+id]; state.now().Before(failure.RetryAt) {
			continue
		}
		if failure := state.inventory.Failures["image_sizes:"+id]; kind == "image" && state.now().Before(failure.RetryAt) {
			continue
		}
		sample, ok := state.inventory.Sizes[kind+":"+id]
		if !ok && !state.invalidSamples[kind+":"+id] && !state.inventory.Attempted[kind+":"+id].IsZero() && state.now().Sub(state.inventory.Attempted[kind+":"+id]) < inventorySizeTTL {
			continue
		}
		if !ok || state.invalidSamples[kind+":"+id] || (kind != "image" && state.now().Sub(sample.ObservedAt) >= inventorySizeTTL) {
			return true
		}
	}
	return false
}

func (state *cleanupReadState) stageSucceededLocked(stage string) {
	state.inventory.Updated[stage] = state.now()
	delete(state.inventory.Failures, stage)
	delete(state.invalidStages, stage)
	delete(state.errors, stage)
	state.stages[stage] = "complete"
}

// Retry backoff belongs to the failed acquisition, not to an entire page.
func inventoryRetryDelay(attempt int) time.Duration {
	delay := resourceReadRetryDelay
	for i := 1; i < attempt && delay < 5*time.Minute; i++ {
		delay *= 2
	}
	if delay > 5*time.Minute {
		delay = 5 * time.Minute
	}
	return delay
}
