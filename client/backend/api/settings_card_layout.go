package api

// Public: card placement only, stored in the current edition's settings database.
import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"

	"dockerpanel/backend/pkg/database"
	"github.com/gin-gonic/gin"
)

var settingsCardKey = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]{0,63}$`)

func saveSettingsCardLayout(c *gin.Context, value string, initialize bool) {
	var positions map[string]struct {
		Column *int `json:"column"`
		Order  *int `json:"order"`
	}
	decoder := json.NewDecoder(strings.NewReader(value))
	decoder.DisallowUnknownFields()
	if len(value) > 16384 || !json.Valid([]byte(value)) || decoder.Decode(&positions) != nil || positions == nil || len(positions) > 100 {
		respondError(c, http.StatusBadRequest, "Invalid settings layout", nil)
		return
	}
	for key, position := range positions {
		if !settingsCardKey.MatchString(key) || position.Column == nil || position.Order == nil || *position.Column < 0 || *position.Column > 1 || *position.Order < 0 || *position.Order > 1000 {
			respondError(c, http.StatusBadRequest, "Invalid settings layout", nil)
			return
		}
	}
	query := `INSERT INTO global_settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`
	if initialize {
		query += ` WHERE global_settings.value=''`
	}
	db := database.GetDB()
	if _, err := db.ExecContext(c.Request.Context(), query, kvSettingsCardLayout, value); err != nil {
		respondError(c, http.StatusInternalServerError, "Failed to save settings layout", err)
		return
	}
	var saved string
	if err := db.QueryRowContext(c.Request.Context(), `SELECT value FROM global_settings WHERE key=?`, kvSettingsCardLayout).Scan(&saved); err != nil {
		respondError(c, http.StatusInternalServerError, "Failed to read settings layout", err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"key": kvSettingsCardLayout, "value": saved})
}
