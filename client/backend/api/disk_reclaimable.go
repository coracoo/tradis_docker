package api

import (
	"github.com/docker/docker/api/types"
	"math"
	"strings"
)

// Conservative display estimate, not permission to delete. Unknown sizes and
// shared layers are excluded; Docker still decides what an explicit prune frees.
func reclaimableDisplayBytes(usage types.DiskUsage) (int64, map[string]int64, bool) {
	totals := map[string]int64{"images": 0, "containers": 0, "volumes": 0, "build_cache": 0}
	seen := map[string]bool{}
	incomplete := false
	add := func(kind, id string, size int64) {
		if size < 0 {
			incomplete = true
			return
		}
		key := kind + ":" + id
		if id != "" && seen[key] {
			return
		}
		seen[key] = true
		if totals[kind] > math.MaxInt64-size {
			totals[kind] = math.MaxInt64
			incomplete = true
		} else {
			totals[kind] += size
		}
	}
	for _, image := range usage.Images {
		if image == nil {
			continue
		}
		if image.Containers < 0 || image.SharedSize < 0 || image.Size < image.SharedSize {
			incomplete = true
			continue
		}
		if image.Containers == 0 {
			add("images", image.ID, image.Size-image.SharedSize)
		}
	}
	for _, container := range usage.Containers {
		if container == nil {
			continue
		}
		switch strings.ToLower(container.State) {
		case "created", "exited", "dead":
			add("containers", container.ID, container.SizeRw)
		}
	}
	for _, volume := range usage.Volumes {
		if volume == nil {
			continue
		}
		if volume.UsageData == nil || volume.UsageData.RefCount < 0 {
			incomplete = true
			continue
		}
		if volume.UsageData.RefCount == 0 {
			add("volumes", volume.Name, volume.UsageData.Size)
		}
	}
	for _, cache := range usage.BuildCache {
		if cache != nil && !cache.InUse && !cache.Shared {
			add("build_cache", cache.ID, cache.Size)
		}
	}
	total := int64(0)
	for _, size := range totals {
		if total > math.MaxInt64-size {
			total = math.MaxInt64
			incomplete = true
			break
		}
		total += size
	}
	return total, totals, incomplete
}
