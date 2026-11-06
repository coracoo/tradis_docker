package api

import (
	"context"
	"database/sql"
	"dockerpanel/backend/pkg/config"
	"dockerpanel/backend/pkg/database"
	"dockerpanel/backend/pkg/docker"
	"dockerpanel/backend/pkg/logging"
	"dockerpanel/backend/pkg/settings"
	"dockerpanel/backend/pkg/system"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/docker/docker/api/types"
	"github.com/gin-gonic/gin"
)

type NavigationItem struct {
	ID            int       `json:"id"`
	Title         string    `json:"title"`
	DisplayTitle  string    `json:"display_title,omitempty"`
	ContainerName string    `json:"container_name,omitempty"`
	URL           string    `json:"url"` // Deprecated: Use LanUrl or WanUrl
	LanUrl        string    `json:"lan_url"`
	WanUrl        string    `json:"wan_url"`
	IconUrl       string    `json:"icon_url"`
	IconPath      string    `json:"icon_path,omitempty"`
	Category      string    `json:"category"`
	IsAuto        bool      `json:"is_auto"`
	AiGenerated   bool      `json:"ai_generated"`
	IsDeleted     bool      `json:"is_deleted"`
	HiddenReason  string    `json:"hidden_reason,omitempty"`
	ContainerID   string    `json:"container_id,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

type CreateNavigationRequest struct {
	Title    string `json:"title" binding:"required"`
	URL      string `json:"url"` // Optional now
	LanUrl   string `json:"lan_url"`
	WanUrl   string `json:"wan_url"`
	IconUrl  string `json:"icon_url"`
	Category string `json:"category"`
}

type UpdateNavigationRequest struct {
	Title    string `json:"title"`
	URL      string `json:"url"`
	LanUrl   string `json:"lan_url"`
	WanUrl   string `json:"wan_url"`
	IconUrl  string `json:"icon_url"`
	IconPath string `json:"icon_path"`
	Category string `json:"category"`
}

func RegisterNavigationRoutes(r *gin.RouterGroup) {
	nav := r.Group("/navigation")
	{
		nav.GET("", listNavigationItems)
		nav.POST("", createNavigationItem)
		nav.GET("/categories", listNavigationCategories)
		nav.POST("/categories", createNavigationCategory)
		nav.PUT("/categories", renameNavigationCategory)
		nav.DELETE("/categories", removeNavigationCategory)
		nav.PUT("/:id", updateNavigationItem)
		nav.DELETE("/:id", deleteNavigationItem)
		nav.POST("/:id/restore", restoreNavigationItem)
		nav.POST("/:id/icon", uploadNavigationIcon)
	}
}

// @Summary 获取导航项列表
// @Description 获取所有导航项，支持按分类分组
// @Tags navigation
// @Accept json
// @Produce json
// @Success 200 {array} NavigationItem
func listNavigationItems(c *gin.Context) {
	db := database.GetDB()
	configured, err := settings.GetSettings()
	if err != nil {
		respondError(c, http.StatusInternalServerError, "获取导航设置失败", err)
		return
	}
	if err := database.MaintainNavigationItems(c.Request.Context(), configured.NavigationHiddenRetentionDays); err != nil {
		respondError(c, http.StatusInternalServerError, "维护导航项失败", err)
		return
	}

	includeDeleted := c.Query("include_deleted") == "true"
	query := "SELECT id, title, url, lan_url, wan_url, icon, icon_path, category, is_auto, ai_generated, is_deleted, COALESCE(hidden_reason, ''), container_id, created_at, updated_at FROM navigation_items"
	if !includeDeleted {
		query += " WHERE is_deleted = 0"
	}
	query += " ORDER BY category, title"

	rows, err := db.QueryContext(c.Request.Context(), query)
	if err != nil {
		respondError(c, http.StatusInternalServerError, "获取导航项失败", err)
		return
	}
	defer rows.Close()

	var items []NavigationItem
	for rows.Next() {
		var item NavigationItem
		var isAuto int
		var aiGenerated int
		var isDeleted int
		// 处理可能为 NULL 的字段
		var url, lanUrl, wanUrl sql.NullString
		var icon, iconPath sql.NullString
		var containerID sql.NullString

		if err := rows.Scan(&item.ID, &item.Title, &url, &lanUrl, &wanUrl, &icon, &iconPath, &item.Category, &isAuto, &aiGenerated, &isDeleted, &item.HiddenReason, &containerID, &item.CreatedAt, &item.UpdatedAt); err != nil {
			respondError(c, http.StatusInternalServerError, "读取导航项失败", err)
			return
		}
		item.URL = url.String
		item.LanUrl = lanUrl.String
		item.WanUrl = wanUrl.String
		item.IconUrl = browserSafeNavigationIcon(icon.String)
		item.IconPath = iconPath.String
		item.ContainerID = containerID.String
		item.IsAuto = isAuto == 1
		item.AiGenerated = aiGenerated == 1
		item.IsDeleted = isDeleted == 1
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		respondError(c, http.StatusInternalServerError, "读取导航项失败", err)
		return
	}
	_ = rows.Close()
	enrichNavigationPresentation(c.Request.Context(), items)

	c.JSON(http.StatusOK, items)
}

// Public / Community shared: response-only presentation; never changes saved
// navigation names. Docker is read once for all entries and remains optional.
func enrichNavigationPresentation(ctx context.Context, items []NavigationItem) {
	linked := false
	for _, item := range items {
		linked = linked || item.ContainerID != ""
	}
	if !linked {
		return
	}
	remarks, _ := database.ListComposeProjectRemarks(database.LocalEnvironmentID)
	var containers []types.Container
	defer func() { applyNavigationPresentation(items, containers, remarks) }()
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	cli, err := docker.NewDockerClientWithContext(ctx)
	if err != nil {
		return
	}
	defer cli.Close()
	containers, _ = cli.ContainerList(ctx, types.ContainerListOptions{All: true})
}

func applyNavigationPresentation(items []NavigationItem, containers []types.Container, remarks map[string]string) {
	byID := make(map[string]types.Container, len(containers))
	bySource := make(map[string][]types.Container)
	for _, container := range containers {
		byID[container.ID] = container
		project := strings.TrimSpace(container.Labels["com.docker.compose.project"])
		service := strings.TrimSpace(container.Labels["com.docker.compose.service"])
		if project != "" {
			key := "compose:" + project
			bySource[key] = append(bySource[key], container)
			if service != "" {
				bySource[key+":"+service] = append(bySource[key+":"+service], container)
			}
		}
	}
	for index := range items {
		item := &items[index]
		item.ContainerName = ""
		item.DisplayTitle = ""
		container, found := byID[item.ContainerID]
		if !found {
			// Multiple replicas cannot safely attribute a single container remark.
			candidates := bySource[item.ContainerID]
			if len(candidates) == 0 {
				// Stable Compose identities can still use project remarks while
				// Docker is unavailable or the container has been removed.
				parts := strings.Split(item.ContainerID, ":")
				if len(parts) < 2 || len(parts) > 3 || parts[0] != "compose" || parts[1] == "" {
					continue
				}
				container.Labels = map[string]string{"com.docker.compose.project": parts[1]}
				if len(parts) == 3 {
					container.Labels["com.docker.compose.service"] = parts[2]
				}
			} else {
				container = candidates[0]
				if len(candidates) > 1 {
					container.Names = nil
				}
			}
		}
		if len(container.Names) > 0 {
			item.ContainerName = strings.TrimPrefix(container.Names[0], "/")
		}
		project := strings.TrimSpace(container.Labels["com.docker.compose.project"])
		remark := strings.TrimSpace(remarks[containerRemarkKeyPrefix+item.ContainerName])
		if remark == "" && project != "" {
			// Match Compose's managed directory identity before legacy project-name metadata.
			workingDir := strings.TrimSpace(container.Labels["com.docker.compose.project.working_dir"])
			if workingDir == "" {
				if files := container.Labels["com.docker.compose.project.config_files"]; files != "" {
					workingDir = filepath.Dir(strings.Split(files, ",")[0])
				}
			}
			path := canonicalComposeObservedProjectPath(workingDir, project)
			var exists bool
			if _, managed := pathRelativeToRoot(getProjectsBaseDir(), path); managed && path != "" {
				remark, exists = remarks[filepath.Base(path)]
			}
			if !exists {
				remark = remarks[project]
			}
		}
		item.DisplayTitle = system.NavigationPresentationTitle(item.Title, item.ContainerName, container.Labels, container.Image, remark, item.IsAuto, item.AiGenerated)
	}
}

// @Summary 创建导航项
// @Description 创建一个新的手动导航项
// @Tags navigation
// @Accept json
// @Produce json
// @Success 201 {object} NavigationItem
func createNavigationItem(c *gin.Context) {
	var req CreateNavigationRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		respondError(c, http.StatusBadRequest, "无效的请求参数", err)
		return
	}

	db := database.GetDB()
	tx, err := db.BeginTx(c.Request.Context(), nil)
	if err != nil {
		respondError(c, http.StatusInternalServerError, "创建导航项失败", err)
		return
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(c.Request.Context(),
		"INSERT INTO navigation_items (title, url, lan_url, wan_url, icon, category, is_auto) VALUES (?, ?, ?, ?, ?, ?, 0)",
		req.Title, req.URL, req.LanUrl, req.WanUrl, req.IconUrl, req.Category,
	)
	if err != nil {
		respondError(c, http.StatusInternalServerError, "创建导航项失败", err)
		return
	}
	if err := database.SuppressManualNavigationDuplicatesTx(c.Request.Context(), tx); err != nil {
		respondError(c, http.StatusInternalServerError, "更新导航端口优先级失败", err)
		return
	}
	if err := tx.Commit(); err != nil {
		respondError(c, http.StatusInternalServerError, "保存导航项失败", err)
		return
	}

	id, _ := result.LastInsertId()

	// Fetch the created item
	var item NavigationItem
	var isAuto int
	var aiGenerated int
	var isDeleted int
	var url, lanUrl, wanUrl sql.NullString
	var icon, iconPath sql.NullString
	var containerID sql.NullString
	err = db.QueryRow("SELECT id, title, url, lan_url, wan_url, icon, icon_path, category, is_auto, ai_generated, is_deleted, COALESCE(hidden_reason, ''), container_id, created_at, updated_at FROM navigation_items WHERE id = ?", id).
		Scan(&item.ID, &item.Title, &url, &lanUrl, &wanUrl, &icon, &iconPath, &item.Category, &isAuto, &aiGenerated, &isDeleted, &item.HiddenReason, &containerID, &item.CreatedAt, &item.UpdatedAt)
	if err != nil {
		respondError(c, http.StatusInternalServerError, "查询导航项失败", err)
		return
	}
	item.URL = url.String
	item.LanUrl = lanUrl.String
	item.WanUrl = wanUrl.String
	item.IconUrl = browserSafeNavigationIcon(icon.String)
	item.IconPath = iconPath.String
	item.ContainerID = containerID.String
	item.IsAuto = isAuto == 1
	item.AiGenerated = aiGenerated == 1
	item.IsDeleted = isDeleted == 1

	c.JSON(http.StatusCreated, item)
}

// @Summary 更新导航项
// @Description 更新现有的导航项
// @Tags navigation
// @Accept json
// @Produce json
// @Success 200 {object} NavigationItem
func updateNavigationItem(c *gin.Context) {
	id := c.Param("id")
	var req UpdateNavigationRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		respondError(c, http.StatusBadRequest, "无效的请求参数", err)
		return
	}

	db := database.GetDB()
	tx, err := db.BeginTx(c.Request.Context(), nil)
	if err != nil {
		respondError(c, http.StatusInternalServerError, "更新导航项失败", err)
		return
	}
	defer tx.Rollback()
	// 注意：这里我们更新所有字段，如果前端传空字符串，也会被更新进去。
	// 根据需求，用户可能想清空某个 URL，所以这是合理的。
	_, err = tx.ExecContext(c.Request.Context(),
		"UPDATE navigation_items SET title = ?, url = ?, lan_url = ?, wan_url = ?, icon = ?, icon_path = ?, category = ?, is_auto = 0, ai_generated = 0, updated_at = CURRENT_TIMESTAMP WHERE id = ?",
		req.Title, req.URL, req.LanUrl, req.WanUrl, req.IconUrl, req.IconPath, req.Category, id,
	)
	if err != nil {
		respondError(c, http.StatusInternalServerError, "更新导航项失败", err)
		return
	}
	if err := database.SuppressManualNavigationDuplicatesTx(c.Request.Context(), tx); err != nil {
		respondError(c, http.StatusInternalServerError, "更新导航端口优先级失败", err)
		return
	}
	if err := tx.Commit(); err != nil {
		respondError(c, http.StatusInternalServerError, "保存导航项失败", err)
		return
	}

	// Fetch the updated item
	var item NavigationItem
	var isAuto int
	var aiGenerated int
	var isDeleted int
	var url, lanUrl, wanUrl sql.NullString
	var icon, iconPath sql.NullString
	var containerID sql.NullString
	err = db.QueryRow("SELECT id, title, url, lan_url, wan_url, icon, icon_path, category, is_auto, ai_generated, is_deleted, COALESCE(hidden_reason, ''), container_id, created_at, updated_at FROM navigation_items WHERE id = ?", id).
		Scan(&item.ID, &item.Title, &url, &lanUrl, &wanUrl, &icon, &iconPath, &item.Category, &isAuto, &aiGenerated, &isDeleted, &item.HiddenReason, &containerID, &item.CreatedAt, &item.UpdatedAt)
	if err != nil {
		respondError(c, http.StatusInternalServerError, "查询导航项失败", err)
		return
	}
	item.URL = url.String
	item.LanUrl = lanUrl.String
	item.WanUrl = wanUrl.String
	item.IconUrl = browserSafeNavigationIcon(icon.String)
	item.IconPath = iconPath.String
	item.ContainerID = containerID.String
	item.IsAuto = isAuto == 1
	item.AiGenerated = aiGenerated == 1
	item.IsDeleted = isDeleted == 1

	c.JSON(http.StatusOK, item)
}

// browserSafeNavigationIcon prevents browsers from loading remote SVG content
// directly. Raster icons and locally cached assets remain unchanged.
func browserSafeNavigationIcon(raw string) string {
	value := strings.TrimSpace(raw)
	if !strings.HasPrefix(value, "http://") && !strings.HasPrefix(value, "https://") {
		return value
	}
	parsed, err := url.Parse(value)
	if err != nil {
		return "container"
	}
	if strings.EqualFold(filepath.Ext(parsed.Path), ".svg") {
		return "container"
	}
	return value
}

// @Summary 删除导航项
// @Description 删除指定的导航项 (软删除)
// @Tags navigation
// @Accept json
// @Produce json
// @Success 200 {object} map[string]string
func deleteNavigationItem(c *gin.Context) {
	id := c.Param("id")
	db := database.GetDB()

	permanent := false
	switch strings.ToLower(strings.TrimSpace(c.Query("permanent"))) {
	case "1", "true", "yes":
		permanent = true
	}

	if permanent {
		result, err := db.Exec("DELETE FROM navigation_items WHERE id = ?", id)
		if err != nil {
			respondError(c, http.StatusInternalServerError, "永久删除导航项失败", err)
			return
		}
		rowsAffected, _ := result.RowsAffected()
		if rowsAffected == 0 {
			respondError(c, http.StatusNotFound, "导航项不存在", nil)
			return
		}
		c.JSON(http.StatusOK, gin.H{"message": "导航项已永久删除"})
		return
	}

	result, err := db.Exec("UPDATE navigation_items SET is_deleted = 1, hidden_reason = 'manual', updated_at = CURRENT_TIMESTAMP WHERE id = ?", id)
	if err != nil {
		respondError(c, http.StatusInternalServerError, "删除导航项失败", err)
		return
	}

	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		respondError(c, http.StatusNotFound, "导航项不存在", nil)
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "导航项已隐藏"})
}

// @Summary 恢复导航项
// @Description 恢复已删除的导航项
// @Tags navigation
// @Accept json
// @Produce json
// @Success 200 {object} map[string]string
func restoreNavigationItem(c *gin.Context) {
	id := c.Param("id")
	db := database.GetDB()
	ctx := c.Request.Context()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		respondError(c, http.StatusInternalServerError, "恢复导航项失败", err)
		return
	}
	defer tx.Rollback()
	var automatic int
	var reason, advertised, lan, wan, source string
	err = tx.QueryRowContext(ctx, `SELECT is_auto,COALESCE(hidden_reason,''),COALESCE(url,''),COALESCE(lan_url,''),COALESCE(wan_url,''),COALESCE(container_id,'') FROM navigation_items WHERE id=?`, id).
		Scan(&automatic, &reason, &advertised, &lan, &wan, &source)
	if errors.Is(err, sql.ErrNoRows) {
		respondError(c, http.StatusNotFound, "导航项不存在", nil)
		return
	}
	if err != nil {
		respondError(c, http.StatusInternalServerError, "获取导航项失败", err)
		return
	}
	if reason == "navigation_merged" {
		respondError(c, http.StatusConflict, "此历史记录已合并，请使用对应的应用入口", nil)
		return
	}
	policy, err := database.LoadNavigationPolicy(ctx, tx)
	if err != nil {
		respondError(c, http.StatusInternalServerError, "读取导航端口优先级失败", err)
		return
	}
	if automatic == 1 && policy.URLOccupied(advertised, lan, wan) {
		respondError(c, http.StatusConflict, "该端口已有手工维护的导航入口", nil)
		return
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM navigation_hidden_sources WHERE source_key=?`, source); err != nil {
		respondError(c, http.StatusInternalServerError, "恢复导航项失败", err)
		return
	}
	if _, err = tx.ExecContext(ctx, `UPDATE navigation_items SET is_deleted=0,hidden_reason='',updated_at=CURRENT_TIMESTAMP WHERE id=?`, id); err != nil {
		respondError(c, http.StatusInternalServerError, "恢复导航项失败", err)
		return
	}
	if err = database.SuppressManualNavigationDuplicatesTx(ctx, tx); err != nil {
		respondError(c, http.StatusInternalServerError, "更新导航端口优先级失败", err)
		return
	}
	if err = tx.Commit(); err != nil {
		respondError(c, http.StatusInternalServerError, "保存导航项失败", err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "导航项已恢复"})
}

// uploadNavigationIcon 处理导航项图标上传并保存至本地
// 根据导航名称生成安全的文件名，保存到数据目录的 icons 子目录，并更新数据库中的 icon 字段
func uploadNavigationIcon(c *gin.Context) {
	id := c.Param("id")
	if parsedID, err := strconv.ParseInt(id, 10, 64); err != nil || parsedID <= 0 {
		respondError(c, http.StatusBadRequest, "导航 ID 无效", nil)
		return
	}
	// Bound the entire multipart request, not just the declared file size.
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 8<<20)
	file, err := c.FormFile("file")
	if c.Request.MultipartForm != nil {
		defer func() {
			if cleanupErr := c.Request.MultipartForm.RemoveAll(); cleanupErr != nil {
				logging.Warn("navigation icon temporary upload cleanup failed")
			}
		}()
	}
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			respondError(c, http.StatusRequestEntityTooLarge, "图标上传请求不能超过 8 MiB", nil)
			return
		}
		respondError(c, http.StatusBadRequest, "未接收到上传文件", err)
		return
	}

	db := database.GetDB()
	var title string
	err = db.QueryRow("SELECT title FROM navigation_items WHERE id = ?", id).Scan(&title)
	if err != nil {
		respondError(c, http.StatusNotFound, "导航项不存在", err)
		return
	}

	// 生成安全的文件名 (按标题重命名)
	slug := strings.ToLower(strings.TrimSpace(title))
	// 仅保留字母、数字、下划线和中划线
	re := regexp.MustCompile(`[^a-z0-9_-]+`)
	slug = re.ReplaceAllString(slug, "-")
	if slug == "" {
		slug = fmt.Sprintf("nav-%s", id)
	}

	upload, err := file.Open()
	if err != nil {
		respondError(c, http.StatusBadRequest, "无法读取图标", err)
		return
	}
	raw, readErr := io.ReadAll(io.LimitReader(upload, (8<<20)+1))
	_ = upload.Close()
	if readErr != nil {
		respondError(c, http.StatusBadRequest, "无法读取图标", readErr)
		return
	}
	content, ext, err := config.NormalizeIconContent(raw)
	if err != nil {
		respondError(c, http.StatusBadRequest, err.Error(), nil)
		return
	}

	// 统一存储到 data/pic 目录
	picDir := filepath.Join(settings.GetDataDir(), "pic")
	if err := os.MkdirAll(picDir, 0755); err != nil {
		respondError(c, http.StatusInternalServerError, "创建图片目录失败", err)
		return
	}

	if len(slug) > 80 {
		slug = slug[:80]
	}
	filename := "nav-" + id + "-" + slug + ext
	savePath := filepath.Join(picDir, filename)
	if err := writeNavigationIconAtomic(picDir, savePath, content); err != nil {
		respondError(c, http.StatusInternalServerError, "保存图标失败", err)
		return
	}

	// 更新数据库 icon 与 icon_path（相对 data 目录路径）
	publicPath := filepath.ToSlash(filepath.Join("/data/pic", filename))
	relativePath := filepath.ToSlash(filepath.Join("pic", filename))
	if _, err := db.Exec("UPDATE navigation_items SET icon = ?, icon_path = ?, ai_generated = 0, updated_at = CURRENT_TIMESTAMP WHERE id = ?", publicPath, relativePath, id); err != nil {
		respondError(c, http.StatusInternalServerError, "更新导航项图标失败", err)
		return
	}

	c.JSON(http.StatusOK, gin.H{"icon_url": publicPath})
}

func writeNavigationIconAtomic(dir, path string, content []byte) error {
	file, err := os.CreateTemp(dir, ".icon-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(file.Name()) }()
	if _, err := file.Write(content); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Chmod(0644); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}
