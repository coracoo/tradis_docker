package settings

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"time"
	"unicode"

	"dockerpanel/backend/pkg/database"
)

const aiModelMetadataLimit = 2000
const aiModelTokenLimit = 100000000

var ErrAIModelMetadataInvalid = errors.New("invalid AI model metadata")

// AIProviderModelMetadata is a public whitelist, never a raw model response.
type AIProviderModelMetadata struct {
	ID              string `json:"id"`
	ContextWindow   int    `json:"contextWindow"`
	MaxInputTokens  int    `json:"maxInputTokens"`
	MaxOutputTokens int    `json:"maxOutputTokens"`
}

// ParseAIProviderModelMetadata accepts only documented numeric budget fields.
// Unknown fields are discarded rather than persisted or sent back to clients.
func ParseAIProviderModelMetadata(body []byte) []AIProviderModelMetadata {
	var response struct {
		Data []map[string]json.RawMessage `json:"data"`
	}
	if len(body) > 4<<20 || json.Unmarshal(body, &response) != nil {
		return nil
	}
	result := make([]AIProviderModelMetadata, 0)
	seen := make(map[string]bool)
	for _, row := range response.Data {
		var id string
		if json.Unmarshal(row["id"], &id) != nil || !validAIModelID(id) {
			continue
		}
		id = strings.TrimSpace(id)
		if seen[id] {
			continue
		}
		seen[id] = true
		item := AIProviderModelMetadata{ID: id}
		item.ContextWindow = positiveAIModelLimit(row["context_window"])
		if item.ContextWindow == 0 {
			item.ContextWindow = positiveAIModelLimit(row["context_length"])
		}
		item.MaxInputTokens = positiveAIModelLimit(row["max_input_tokens"])
		item.MaxOutputTokens = positiveAIModelLimit(row["max_output_tokens"])
		if item.MaxOutputTokens == 0 {
			item.MaxOutputTokens = positiveAIModelLimit(row["max_tokens"])
		}
		if item.MaxOutputTokens == 0 {
			var provider map[string]json.RawMessage
			if json.Unmarshal(row["top_provider"], &provider) == nil {
				item.MaxOutputTokens = positiveAIModelLimit(provider["max_completion_tokens"])
			}
		}
		result = append(result, item)
		if len(result) == aiModelMetadataLimit {
			break
		}
	}
	return result
}

func positiveAIModelLimit(raw json.RawMessage) int {
	var value int64
	if json.Unmarshal(raw, &value) != nil || value <= 0 || value > aiModelTokenLimit {
		return 0
	}
	return int(value)
}

func validAIModelID(id string) bool {
	return strings.TrimSpace(id) != "" && len(id) <= 256 && !strings.ContainsFunc(id, unicode.IsControl)
}

func normalizedAIModelProtocol(protocol string) (string, error) {
	protocol = strings.TrimSpace(protocol)
	if err := ValidateAIProtocol(protocol); err != nil {
		return "", err
	}
	if protocol == "" {
		protocol = "openai-chat"
	}
	return protocol, nil
}

// Preserve query parameters as endpoint identity without retaining them in the
// cache value or key. An origin alone is insufficient for gateway model limits.
func canonicalAIModelEndpoint(baseURL string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || len(baseURL) > 2048 || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.User != nil || parsed.Fragment != "" {
		return "", ErrAIModelMetadataInvalid
	}
	result := parsed.Scheme + "://" + strings.ToLower(parsed.Host) + strings.TrimRight(parsed.EscapedPath(), "/")
	if parsed.ForceQuery || parsed.RawQuery != "" {
		result += "?" + parsed.RawQuery
	}
	return result, nil
}

func aiProviderModelMetadataKey(baseURL, protocol string) (string, error) {
	endpoint, err := canonicalAIModelEndpoint(baseURL)
	if err != nil {
		return "", err
	}
	protocol, err = normalizedAIModelProtocol(protocol)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256([]byte(endpoint + "\x00" + protocol))
	return "ai_model_metadata_v1:" + hex.EncodeToString(digest[:]), nil
}

type aiProviderModelSnapshot struct {
	ObservedAt time.Time                 `json:"observedAt"`
	Items      []AIProviderModelMetadata `json:"items"`
}

func validAIProviderModelItems(items []AIProviderModelMetadata) bool {
	if len(items) > aiModelMetadataLimit {
		return false
	}
	seen := make(map[string]bool)
	for _, item := range items {
		if !validAIModelID(item.ID) || seen[item.ID] {
			return false
		}
		seen[item.ID] = true
		for _, limit := range []int{item.ContextWindow, item.MaxInputTokens, item.MaxOutputTokens} {
			if limit < 0 || limit > aiModelTokenLimit {
				return false
			}
		}
	}
	return true
}

// SaveAIProviderModelMetadata records a successful authenticated model-list
// observation supplied by the caller. It never fetches models or edits manual
// profiles. Only the sanitized DTO and local observation time are persisted.
func SaveAIProviderModelMetadata(ctx context.Context, baseURL, protocol string, items []AIProviderModelMetadata) error {
	key, err := aiProviderModelMetadataKey(baseURL, protocol)
	if err != nil {
		return err
	}
	if !validAIProviderModelItems(items) {
		return ErrAIModelMetadataInvalid
	}
	raw, err := json.Marshal(aiProviderModelSnapshot{ObservedAt: time.Now().UTC(), Items: items})
	if err != nil {
		return err
	}
	db := database.GetDB()
	if db == nil {
		return errors.New("model metadata store unavailable")
	}
	_, err = db.ExecContext(ctx, "INSERT INTO global_settings (key,value) VALUES (?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", key, string(raw))
	return err
}

func readAIProviderModelMetadata(ctx context.Context, baseURL, protocol, model string) (AIProviderModelMetadata, bool, error) {
	key, err := aiProviderModelMetadataKey(baseURL, protocol)
	if err != nil {
		return AIProviderModelMetadata{}, false, err
	}
	db := database.GetDB()
	if db == nil {
		return AIProviderModelMetadata{}, false, errors.New("model metadata store unavailable")
	}
	var raw string
	err = db.QueryRowContext(ctx, "SELECT value FROM global_settings WHERE key=?", key).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return AIProviderModelMetadata{}, false, nil
	}
	if err != nil {
		return AIProviderModelMetadata{}, false, err
	}
	var snapshot aiProviderModelSnapshot
	if len(raw) > 2<<20 || json.Unmarshal([]byte(raw), &snapshot) != nil || !validAIProviderModelItems(snapshot.Items) {
		return AIProviderModelMetadata{}, false, ErrAIModelMetadataInvalid
	}
	now := time.Now()
	if snapshot.ObservedAt.IsZero() || snapshot.ObservedAt.After(now) || now.Sub(snapshot.ObservedAt) >= 24*time.Hour {
		return AIProviderModelMetadata{}, false, nil
	}
	for _, item := range snapshot.Items {
		if item.ID == model {
			return item, true, nil
		}
	}
	return AIProviderModelMetadata{}, false, nil
}
