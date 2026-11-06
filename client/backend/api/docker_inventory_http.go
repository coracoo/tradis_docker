package api

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"dockerpanel/backend/pkg/database"
	"dockerpanel/backend/pkg/docker"
	"github.com/docker/docker/api/types"
	"github.com/gin-gonic/gin"
)

type inventoryReadStatus struct {
	Pending          bool                        `json:"pending"`
	Partial          bool                        `json:"partial"`
	IdentityVerified bool                        `json:"identityVerified"`
	ObservedAt       time.Time                   `json:"observedAt"`
	Failures         map[string]inventoryFailure `json:"failures,omitempty"`
	UnknownSizes     map[string]int              `json:"unknownSizes,omitempty"`
	Available        map[string]bool             `json:"available"`
}

// Only a genuinely cold reader waits. Refresh requests with history return it
// immediately and enqueue work on the same backend-lifetime producer.
func readInventoryUsage(c *gin.Context, kind string) (types.DiskUsage, bool) {
	environmentID, valid := requestEnvironmentScope(c)
	if !valid {
		return types.DiskUsage{}, false
	}
	if environmentID != database.LocalEnvironmentID {
		respondErrorWithCode(c, http.StatusNotImplemented, "DOCKER_READ_REMOTE_UNSUPPORTED", "远程资源必须通过目标设备通道", nil)
		return types.DiskUsage{}, false
	}
	wanted := append([]string{}, cleanupReadStages...)
	if kind == "all" {
		wanted = append(wanted, "all_sizes")
	}
	if kind == "images" {
		wanted = []string{"images"}
	} else if kind == "build" {
		wanted = []string{"build_cache"}
	}
	state := cleanupProgressiveState
	force := c.Query("force") == "1" || c.Query("refresh") == "1"
	state.readFor("", force, wanted...)
	ctx, cancel := docker.WithShortTimeoutFrom(c.Request.Context())
	defer cancel()
	for {
		state.mu.Lock()
		ready := false
		status := inventoryReadStatus{Pending: state.job != nil, IdentityVerified: state.identityVerified, Failures: map[string]inventoryFailure{}, Available: map[string]bool{}}
		if kind == "images" {
			status.Pending = state.job != nil && (!state.identityVerified || state.stages["images"] == "pending" || state.stages["images"] == "running" || state.wanted["images"])
		}
		if kind == "build" {
			status.Pending = state.job != nil && (!state.identityVerified || state.stages["build_cache"] == "pending" || state.stages["build_cache"] == "running")
		}
		for _, stage := range wanted {
			stamp := state.inventory.Updated[stage]
			status.Available[stage] = !stamp.IsZero()
			if !stamp.IsZero() {
				ready = true
				if status.ObservedAt.IsZero() || stamp.Before(status.ObservedAt) {
					status.ObservedAt = stamp
				}
			}
			if failure, ok := state.inventory.Failures[stage]; ok {
				status.Failures[stage] = failure
			}
		}
		for stage, failure := range state.inventory.Failures {
			if stage == "identity" || kind == "all" && (strings.Contains(stage, "_sizes")) {
				status.Failures[stage] = failure
			}
		}
		status.Partial = status.Pending || len(status.Failures) > 0 || !state.identityVerified
		if ready {
			usage := state.inventory.snapshot(state.now()).DiskUsage
			status.UnknownSizes = map[string]int{}
			for _, item := range usage.BuildCache {
				if item.Size < 0 {
					status.UnknownSizes["build_cache"]++
				}
			}
			if kind == "images" {
				for _, item := range usage.Images {
					if item.Size < 0 {
						status.UnknownSizes["images"]++
					}
				}
			}
			if kind == "all" {
				for _, item := range usage.Images {
					if item.Size < 0 {
						status.UnknownSizes["images"]++
					}
				}
				for _, item := range usage.Containers {
					if item.SizeRw < 0 {
						status.UnknownSizes["containers"]++
					}
				}
				for _, item := range usage.Volumes {
					if item.UsageData == nil || item.UsageData.Size < 0 {
						status.UnknownSizes["volumes"]++
					}
				}
			}
			if len(status.UnknownSizes) > 0 {
				status.Partial = true
			}
			state.mu.Unlock()
			cache := "hit"
			if status.Partial {
				cache = "stale"
			}
			c.Header("X-Tradis-Read-Cache", cache)
			c.Header("X-Tradis-Read-Pending", strconv.FormatBool(status.Pending))
			c.Header("X-Tradis-Read-Partial", strconv.FormatBool(status.Partial))
			c.Header("X-Tradis-Read-Captured-At", status.ObservedAt.Format(time.RFC3339Nano))
			c.Header("X-Tradis-Cache-Age-Ms", strconv.FormatInt(max(0, time.Since(status.ObservedAt).Milliseconds()), 10))
			c.Set("inventory_read_status", status)
			return usage, true
		}
		changed, running := state.changed, state.job != nil
		state.mu.Unlock()
		if !running {
			respondErrorWithCode(c, http.StatusServiceUnavailable, "DOCKER_INVENTORY_UNAVAILABLE", "尚未取得资源清单，历史结果为空，请稍后刷新", nil)
			return types.DiskUsage{}, false
		}
		select {
		case <-changed:
		case <-ctx.Done():
			c.Header("Retry-After", "1")
			respondErrorWithCode(c, http.StatusServiceUnavailable, "DOCKER_INVENTORY_PENDING", "资源正在后台采集，请稍后刷新", ctx.Err())
			return types.DiskUsage{}, false
		}
	}
}

func inventoryHTTPStatus(c *gin.Context) inventoryReadStatus {
	value, _ := c.Get("inventory_read_status")
	status, _ := value.(inventoryReadStatus)
	return status
}
