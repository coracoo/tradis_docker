package api

import (
	"github.com/gin-gonic/gin"
	"strings"
	"sync"
	"time"
)

// Public: both editions bound forced catalog refreshes independently of cache TTL.
var appStoreRefreshBudget struct {
	sync.Mutex
	next [4]time.Time
}

func requestAppStoreRefresh(c *gin.Context) bool {
	if c.Query("refresh") != "1" && c.Query("force") != "1" {
		return false
	}
	appStoreRefreshBudget.Lock()
	defer appStoreRefreshBudget.Unlock()
	now := time.Now()
	category := 0
	path := c.Request.URL.Path
	switch {
	case strings.Contains(path, "/meta"):
		category = 1
	case strings.Contains(path, "deploy_counts"):
		category = 2
	case strings.Contains(path, "/apps/"):
		category = 3
	}
	if now.Before(appStoreRefreshBudget.next[category]) {
		return false
	}
	appStoreRefreshBudget.next[category] = now.Add(30 * time.Second)
	return true
}
