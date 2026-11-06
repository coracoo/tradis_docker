package api

import (
	"context"
	"dockerpanel/backend/pkg/docker"
	"errors"
	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/events"
	"github.com/docker/docker/errdefs"
	"sort"
	"strings"
	"sync"
	"time"
)

func invalidateDockerInventoryEvent(event events.Message) {
	state := cleanupProgressiveState
	state.mu.Lock()
	defer state.mu.Unlock()
	if state.scopeTarget != "" && state.scopeTarget != currentResourceDisplayIdentity().Target {
		return
	}
	id := event.Actor.ID
	if id == "" {
		id = event.ID
	}
	changed := false
	mark := func(stages ...string) {
		for _, stage := range stages {
			state.invalidStages[stage] = true
			delete(state.inventory.Failures, stage)
		}
		changed = true
	}
	switch string(event.Type) {
	case "daemon":
		if event.Action == "reconnect" {
			state.imageChanges = nil
			state.identityVerified = false
			delete(state.inventory.Failures, "identity")
			for key := range state.inventory.Sizes {
				if strings.HasPrefix(key, "container:") || strings.HasPrefix(key, "volume:") {
					state.invalidSamples[key] = true
				}
			}
			mark("containers", "images", "volumes", "networks")
		}
	case "container":
		switch string(event.Action) {
		case "create", "start", "stop", "die", "destroy", "rename", "update", "kill", "pause", "unpause":
			mark("containers", "networks")
			state.invalidSamples["container:"+id] = true
			delete(state.inventory.Failures, "container_sizes")
		}
	case "image":
		switch string(event.Action) {
		case "pull", "load", "import", "tag", "untag", "delete", "prune":
			// A dirty index with no individual IDs requires full reconciliation.
			// Do not turn it back into a partial update when another event arrives.
			if !state.inventory.Updated["images"].IsZero() && cleanupImageDigest.MatchString(id) && (!state.invalidStages["images"] || len(state.imageChanges) > 0) {
				if state.imageChanges == nil {
					state.imageChanges = map[string]bool{}
				}
				state.imageChanges[id] = true
				// Retagging may transfer a tag from an existing image to a new ID.
				if tag := event.Actor.Attributes["name"]; tag != "" {
					for _, item := range state.inventory.Images {
						for _, oldTag := range item.RepoTags {
							if tag == oldTag {
								state.imageChanges[item.ID] = true
							}
						}
					}
				}
				if len(state.imageChanges) > 64 {
					state.imageChanges = nil
				}
			} else {
				state.imageChanges = nil
			}
			mark("images")
		}
	case "volume":
		switch string(event.Action) {
		case "create", "destroy", "mount", "unmount":
			mark("volumes", "containers")
			state.invalidSamples["volume:"+id] = true
			delete(state.inventory.Failures, "volume_sizes")
			if event.Action == "create" || event.Action == "destroy" {
				delete(state.inventory.Sizes, "volume:"+id)
			}
		}
	case "network":
		if event.Action == "connect" || event.Action == "disconnect" || event.Action == "create" || event.Action == "destroy" {
			mark("networks", "containers")
		}
	case "builder":
		if strings.Contains(string(event.Action), "prune") {
			mark("build_cache")
		}
	}
	if changed {
		state.generation++
		if state.job != nil {
			state.job.cancel()
		}
		state.version++
	}
}

// A warm image index is reconciled only for IDs mentioned by daemon events.
// Cold, expired and unscoped invalidations still use an authoritative full list.
func (state *cleanupReadState) readInventoryImages(ctx context.Context, cli cleanupReadDockerClient) ([]types.ImageSummary, bool, error) {
	state.mu.Lock()
	ids := make([]string, 0, len(state.imageChanges))
	for id := range state.imageChanges {
		ids = append(ids, id)
	}
	stamp := state.inventory.Updated["images_full"]
	if stamp.IsZero() {
		stamp = state.inventory.Updated["images"]
	}
	full := len(ids) == 0 || stamp.IsZero() || state.now().Sub(stamp) >= inventoryIndexTTL
	base := append([]persistedImageDisplay(nil), state.inventory.Images...)
	state.mu.Unlock()
	if full {
		readCtx, cancel := docker.WithTimeoutFrom(ctx, docker.GetTimeoutConfig().Inventory)
		defer cancel()
		items, err := cli.ImageList(readCtx, types.ImageListOptions{})
		return items, true, err
	}
	// Keep the baseline timestamp: small event updates must not indefinitely defer
	// the periodic full reconciliation that compensates for missed events.
	type result struct {
		id      string
		image   types.ImageInspect
		missing bool
		err     error
	}
	results := make(chan result, len(ids))
	queue := make(chan string, len(ids))
	for _, id := range ids {
		queue <- id
	}
	close(queue)
	var workers sync.WaitGroup
	for i := 0; i < cleanupCapacityConcurrency && i < len(ids); i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for id := range queue {
				if err := ctx.Err(); err != nil {
					results <- result{err: err}
					return
				}
				readCtx, cancel := docker.WithTimeoutFrom(ctx, docker.GetTimeoutConfig().Inventory)
				image, _, err := cli.ImageInspectWithRaw(readCtx, id)
				cancel()
				missing := errdefs.IsNotFound(err)
				if err == nil && image.ID != id {
					err = errors.New("image identity did not match inventory event")
				}
				results <- result{id, image, missing, err}
			}
		}()
	}
	workers.Wait()
	close(results)
	updates := map[string]result{}
	for item := range results {
		if item.err != nil && !item.missing {
			return nil, false, item.err
		}
		updates[item.id] = item
	}
	items := make([]types.ImageSummary, 0, len(base)+len(updates))
	appendUpdate := func(item result, created int64) {
		if item.missing {
			return
		}
		if parsed, err := time.Parse(time.RFC3339Nano, item.image.Created); err == nil {
			created = parsed.Unix()
		}
		items = append(items, types.ImageSummary{ID: item.id, ParentID: item.image.Parent, RepoTags: item.image.RepoTags, RepoDigests: item.image.RepoDigests, Created: created, Size: item.image.Size})
	}
	for _, old := range base {
		if update, ok := updates[old.ID]; ok {
			appendUpdate(update, old.Created)
			delete(updates, old.ID)
		} else {
			// No remeasurement of unchanged content; its size sample is retained.
			items = append(items, types.ImageSummary{ID: old.ID, ParentID: old.ParentID, RepoTags: old.RepoTags, RepoDigests: old.RepoDigests, Created: old.Created, Size: -1})
		}
	}
	for _, update := range updates {
		// Unknown untagged parent layers are not ordinary ImageList candidates.
		if len(update.image.RepoTags) > 0 {
			appendUpdate(update, 0)
		}
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Created == items[j].Created {
			return items[i].ID < items[j].ID
		}
		return items[i].Created > items[j].Created
	})
	return items, false, nil
}
