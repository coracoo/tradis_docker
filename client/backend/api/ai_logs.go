package api

import (
	"database/sql"
	"dockerpanel/backend/pkg/database"
	"dockerpanel/backend/pkg/settings"
	"dockerpanel/backend/pkg/system"
	"encoding/json"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

type aiLogItem struct {
	ID        int            `json:"id"`
	Scope     sql.NullString `json:"scope"`
	Level     sql.NullString `json:"level"`
	Message   sql.NullString `json:"message"`
	Details   sql.NullString `json:"details"`
	CreatedAt time.Time      `json:"created_at"`
}

func listAILogs(c *gin.Context) {
	limit := 200
	if v := strings.TrimSpace(c.Query("limit")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 1000 {
			limit = n
		}
	}

	db := database.GetDB()
	rows, err := queryVisibleAILogs(c.Request.Context(), db, limit)
	if err != nil {
		respondError(c, http.StatusInternalServerError, "Failed to query ai logs", err)
		return
	}
	items := make([]aiLogItem, 0, limit)
	for _, row := range rows {
		it := aiLogItem{ID: int(row.ID), Scope: row.Scope, Level: row.Level, Message: row.Message, Details: row.Details, CreatedAt: row.CreatedAt}
		details := publicAILogDetails(it.Message.String, it.Details.String)
		it.Details = sql.NullString{String: details, Valid: details != ""}
		items = append(items, it)
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"items": items})
}

var aiLogPublicReference = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,128}$`)
var aiLogPublicAmount = regexp.MustCompile(`^[0-9]{1,30}(?:\.[0-9]{1,12})?$`)
var aiLogPublicCurrency = regexp.MustCompile(`^[A-Z]{3}$`)

// Shared HTTP boundary. Detailed provider diagnostics remain in the local
// log store; the model settings UI only needs budget, usage and cost metadata.
func publicAILogDetails(message, raw string) string {
	if message != "adk_model_budget" && message != "adk_model_done" {
		return ""
	}
	var details map[string]any
	if len(raw) > 1<<20 || json.Unmarshal([]byte(raw), &details) != nil {
		return ""
	}
	public := publicAILogObservation(details)
	if message == "adk_model_done" {
		observation, _ := details["observation"].(map[string]any)
		public = map[string]any{"observation": publicAILogObservation(observation)}
		if usage, ok := details["usage"].(map[string]any); ok {
			counts, _ := usage["counts"].(map[string]any)
			publicUsage := map[string]any{"counts": publicAILogNumbers(counts, "promptTokens", "completionTokens", "totalTokens", "cachedTokens", "cacheWriteTokens", "reasoningTokens", "inputTokens", "outputTokens", "cacheReadInputTokens", "cacheCreationInputTokens")}
			if invalid, ok := usage["invalidFields"].([]any); ok && len(invalid) > 0 {
				publicUsage["invalidFields"] = []string{"invalid_usage"}
			}
			public["usage"] = publicUsage
		}
	}
	encoded, _ := json.Marshal(public)
	return string(encoded)
}

func publicAILogObservation(details map[string]any) map[string]any {
	public := map[string]any{}
	for _, key := range []string{"requestId", "modelKey"} {
		if value, ok := details[key].(string); ok && aiLogPublicReference.MatchString(value) {
			public[key] = value
		}
	}
	if budget, ok := details["budget"].(map[string]any); ok {
		value := publicAILogNumbers(budget, "inputTokens", "outputReserveTokens", "contextWindow", "warningPercent", "utilizationPercent")
		publicAILogEnum(value, budget, "status", "not_configured", "profile_unavailable", "below_threshold", "near_limit", "over_limit", "usage_unknown")
		publicAILogEnum(value, budget, "basis", "json_bytes_div_3_estimate", "provider_usage")
		publicAILogEnum(value, budget, "usageStatus", "unknown")
		public["budget"] = value
	}
	if cost, ok := details["cost"].(map[string]any); ok {
		value := publicAILogNumbers(cost, "inputTokens", "outputTokens")
		publicAILogEnum(value, cost, "status", "price_not_configured", "profile_unavailable", "usage_unknown", "usage_inconsistent", "price_invalid", "estimated")
		publicAILogEnum(value, cost, "basis", "provider_usage_user_rates")
		if amount, ok := cost["amount"].(string); ok && aiLogPublicAmount.MatchString(amount) {
			value["amount"] = amount
		}
		if currency, ok := cost["currency"].(string); ok && aiLogPublicCurrency.MatchString(currency) {
			value["currency"] = currency
		}
		public["cost"] = value
	}
	return public
}

func publicAILogNumbers(details map[string]any, keys ...string) map[string]any {
	public := map[string]any{}
	for _, key := range keys {
		if value, ok := details[key].(float64); ok && value >= 0 && value <= 1e15 {
			public[key] = value
		}
	}
	return public
}

func publicAILogEnum(public, details map[string]any, key string, choices ...string) {
	value, ok := details[key].(string)
	if !ok {
		return
	}
	for _, choice := range choices {
		if value == choice {
			public[key] = value
			return
		}
	}
}

func checkAIEnabled(c *gin.Context) bool {
	s, err := settings.GetSettings()
	if err != nil || !s.AiEnabled {
		respondError(c, http.StatusServiceUnavailable, "AI 未启用，请先在设置中开启并配置 AI", nil)
		return false
	}
	return true
}

func enrichNavigationOnce(c *gin.Context) {
	type reqBody struct {
		Limit   int  `json:"limit"`
		Force   bool `json:"force"`
		Cleanup bool `json:"cleanup"`
	}
	var req reqBody
	_ = c.ShouldBindJSON(&req)
	limit := req.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}

	log.Printf("[API] enrichNavigationOnce called: cleanup=%v, force=%v, limit=%d", req.Cleanup, req.Force, limit)

	go func() {
		if req.Cleanup {
			log.Printf("[API] Cleanup requested, rebuilding auto navigation...")
			system.RebuildAutoNavigationAll()
		}
		attempted := system.RunNavigationAIEnrich(limit, req.Force)
		log.Printf("[API] enrichNavigationOnce completed: attempted=%d", attempted)
	}()
	c.JSON(http.StatusAccepted, gin.H{"accepted": true, "force": req.Force, "cleanup": req.Cleanup})
}

func enrichNavigationByTitle(c *gin.Context) {
	if !checkAIEnabled(c) {
		return
	}

	type reqBody struct {
		Title string `json:"title"`
		Limit int    `json:"limit"`
		Force bool   `json:"force"`
	}
	var req reqBody
	_ = c.ShouldBindJSON(&req)
	title := strings.TrimSpace(req.Title)
	if title == "" {
		respondError(c, http.StatusBadRequest, "title is required", nil)
		return
	}
	limit := req.Limit
	if limit <= 0 || limit > 200 {
		limit = 20
	}
	go system.RunNavigationAIEnrichByTitle(title, limit, req.Force)
	c.JSON(http.StatusAccepted, gin.H{"accepted": true, "force": req.Force, "title": title})
}

func enrichNavigationByID(c *gin.Context) {
	if !checkAIEnabled(c) {
		return
	}

	type reqBody struct {
		NavID int  `json:"navId"`
		Force bool `json:"force"`
	}
	var req reqBody
	_ = c.ShouldBindJSON(&req)
	if req.NavID <= 0 {
		respondError(c, http.StatusBadRequest, "navId is required", nil)
		return
	}
	go system.RunNavigationAIEnrichByID(req.NavID, req.Force)
	c.JSON(http.StatusAccepted, gin.H{"accepted": true, "force": req.Force, "navId": req.NavID})
}
