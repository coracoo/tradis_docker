package api

// Public (Full and Community): static platform metadata only. No device
// discovery, account data, configuration mutation or execution authorization.
import (
	"dockerpanel/backend/pkg/nasfacts"
	"strings"

	"github.com/gin-gonic/gin"
)

func getNASFacts(c *gin.Context) {
	brand := c.Query("brand")
	catalog := nasfacts.Catalog()
	if strings.TrimSpace(brand) == "" {
		c.JSON(200, catalog)
		return
	}
	profile, known := nasfacts.Lookup(brand)
	c.JSON(200, gin.H{"known": known, "profile": profile, "defaults": nasfacts.Suggest(brand, nasfacts.Observations{}),
		"schemaVersion": catalog.SchemaVersion, "verifiedAt": catalog.VerifiedAt,
		"reviewIntervalDays": catalog.ReviewIntervalDays, "sources": catalog.Sources, "commonFacts": catalog.CommonFacts})
}
