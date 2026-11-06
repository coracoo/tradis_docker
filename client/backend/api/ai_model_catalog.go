package api

import (
	"dockerpanel/backend/pkg/aimodelcatalog"
	"net/http"

	"github.com/gin-gonic/gin"
)

// GetAIModelCatalog exposes static, public metadata in both editions. It does
// not read settings, credentials, remote inventory, or any provider endpoint.
func GetAIModelCatalog(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"models": aimodelcatalog.Entries(), "presets": aimodelcatalog.Presets(), "verifiedAt": aimodelcatalog.VerifiedAt,
		"metadata": aimodelcatalog.Metadata(),
	})
}
