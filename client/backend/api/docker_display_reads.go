package api

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/docker/docker/api/types"
	"github.com/gin-gonic/gin"
)

// Images, disk statistics and cleanup share the same inventory and samples.
// There is no page-owned Docker client, scanner or capacity cache here.
func readDockerDisplayImages(c *gin.Context) {
	started := time.Now()
	usage, ok := readInventoryUsage(c, "images")
	recordDockerReadTiming(c, "read", started)
	if !ok {
		return
	}
	if usage.Images == nil {
		usage.Images = []*types.ImageSummary{}
	}
	c.JSON(http.StatusOK, usage.Images)
}

func readDockerDisplayUsage(c *gin.Context, kind string) (types.DiskUsage, bool) {
	started := time.Now()
	usage, ok := readInventoryUsage(c, kind)
	recordDockerReadTiming(c, "read", started)
	return usage, ok
}

func recordDockerReadTiming(c *gin.Context, stage string, started time.Time) {
	appendDockerReadTiming(c, stage, time.Since(started))
}
func appendDockerReadTiming(c *gin.Context, stage string, duration time.Duration) {
	value := fmt.Sprintf("%s;dur=%.2f", stage, float64(duration)/float64(time.Millisecond))
	if existing := c.Writer.Header().Get("Server-Timing"); existing != "" {
		value = existing + ", " + value
	}
	c.Header("Server-Timing", value)
}

func dockerDisplayInvalidationMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		path := strings.TrimPrefix(c.Request.URL.Path, "/api")
		resource := false
		for _, prefix := range []string{"/containers", "/images", "/volumes", "/networks", "/compose", "/cleanup", "/appstore/deploy"} {
			if path == prefix || strings.HasPrefix(path, prefix+"/") {
				resource = true
				break
			}
		}
		write := c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead && c.Request.Method != http.MethodOptions
		if resource && write {
			stages := []string{"containers", "images", "volumes", "networks"}
			switch {
			case path == "/images/updates/clear", path == "/images/proxy", path == "/images/mirrors/check", path == "/images/ghcr-acceleration":
				// These update preferences/records or perform checks, not Docker resources.
				stages = nil
			case strings.HasPrefix(path, "/containers"):
				stages = []string{"containers", "volumes", "networks"}
			case strings.HasPrefix(path, "/volumes"):
				stages = []string{"volumes", "containers"}
			case strings.HasPrefix(path, "/networks"):
				stages = []string{"networks", "containers"}
			}
			if len(stages) > 0 {
				cleanupProgressiveState.invalidate(stages...)
				defer cleanupProgressiveState.invalidate(stages...)
			}
		}
		c.Next()
	}
}
