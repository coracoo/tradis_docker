package api

// Public Full/Community: presentation preferences, never route authorization.
import (
	"encoding/json"
	"net/http"
	"regexp"

	"dockerpanel/backend/pkg/database"
	"github.com/gin-gonic/gin"
)

var sidebarPath = regexp.MustCompile(`^/(?:[a-z][a-z0-9-]{0,63})?$`)

func saveSidebarVisibility(c *gin.Context, value string) {
	var paths []string
	if len(value) > 8192 || json.Unmarshal([]byte(value), &paths) != nil || paths == nil || len(paths) > 100 {
		respondError(c, http.StatusBadRequest, "侧边栏配置无效", nil)
		return
	}
	seen := make(map[string]bool, len(paths))
	for _, path := range paths {
		if !sidebarPath.MatchString(path) || seen[path] {
			respondError(c, http.StatusBadRequest, "侧边栏配置无效", nil)
			return
		}
		seen[path] = true
	}
	if _, err := database.GetDB().ExecContext(c.Request.Context(), `INSERT INTO global_settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, kvSidebarVisibility, value); err != nil {
		respondError(c, http.StatusInternalServerError, "侧边栏配置保存失败", err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"key": kvSidebarVisibility, "value": value})
}
