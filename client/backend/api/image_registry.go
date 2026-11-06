package api

import (
	"dockerpanel/backend/pkg/database"
	"encoding/json"
	"github.com/gin-gonic/gin"
	"net/http"
)

func RegisterImageRegistryRoutes(r *gin.RouterGroup) {
	group := r.Group("/image-registry") // 修改路由路径
	{
		group.GET("", getImageRegistries)
		group.POST("", updateImageRegistries)
	}
}

// 获取所有镜像注册表配置
func getImageRegistries(c *gin.Context) {
	registries, err := database.GetAllRegistries()
	if err != nil {
		respondError(c, http.StatusInternalServerError, "获取镜像注册表配置失败", err)
		return
	}
	for _, registry := range registries {
		registry.PasswordSet = registry.Password != ""
		registry.Password = ""
	}
	c.JSON(http.StatusOK, gin.H{"registries": registries})
}

// 更新镜像注册表配置
func updateImageRegistries(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20)
	raw, err := c.GetRawData()
	if err != nil {
		respondError(c, http.StatusBadRequest, "无效的请求数据", err)
		return
	}

	var payload struct {
		Registries map[string]database.Registry `json:"registries"`
	}
	var registries map[string]database.Registry
	if err := json.Unmarshal(raw, &payload); err == nil && payload.Registries != nil {
		registries = payload.Registries
	} else if err := json.Unmarshal(raw, &registries); err != nil {
		respondError(c, http.StatusBadRequest, "无效的请求数据", err)
		return
	}

	values := make([]database.Registry, 0, len(registries))
	seen := map[string]bool{}
	for key, registry := range registries {
		// 确保 URL 不为空
		if registry.URL == "" {
			registry.URL = key // 如果 URL 为空，使用键作为 URL
		}

		registry.IsDefault = (key == "docker.io")

		if seen[registry.URL] {
			respondError(c, http.StatusBadRequest, "镜像注册表地址重复", nil)
			return
		}
		seen[registry.URL] = true
		values = append(values, registry)
	}
	if err := database.ReplaceRegistries(c.Request.Context(), values); err != nil {
		respondError(c, http.StatusInternalServerError, "保存镜像注册表配置失败", err)
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "镜像注册表配置已更新"})
}
