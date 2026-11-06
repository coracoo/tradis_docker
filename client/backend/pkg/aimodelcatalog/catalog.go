// Package aimodelcatalog provides public model metadata shared by Full and
// Community. It contains no credentials, network calls, or Agent capabilities.
package aimodelcatalog

import "strings"

const VerifiedAt = "2026-10-20"

const (
	ProtocolOpenAIChat        = "openai-chat"
	ProtocolOpenAIResponses   = "openai-responses"
	ProtocolAnthropicMessages = "anthropic-messages"
)

type Capabilities struct {
	// ToolCalling describes client-executed function calls, not provider-hosted
	// search/code tools or a successful integration test of the local Harness.
	ToolCalling       bool     `json:"toolCalling"`
	ToolProtocol      string   `json:"toolProtocol,omitempty"`
	Thinking          string   `json:"thinking"`
	ReasoningEfforts  []string `json:"reasoningEfforts,omitempty"`
	Temperature       string   `json:"temperature"`
	TopP              string   `json:"topP"`
	ToolChoices       []string `json:"toolChoices,omitempty"`
	NativeUnsupported bool     `json:"nativeUnsupported,omitempty"`
}

// FieldEvidence records a partial review without falsely refreshing every
// specification on an Entry. Source is a public primary documentation URL.
type FieldEvidence struct {
	Fields     []string `json:"fields"`
	Source     string   `json:"source"`
	VerifiedAt string   `json:"verifiedAt"`
}

type Entry struct {
	ID                     string   `json:"id"`
	Aliases                []string `json:"aliases,omitempty"`
	Provider               string   `json:"provider"`
	Name                   string   `json:"name"`
	ContextWindow          int      `json:"contextWindow"`
	ContextWindowLabel     string   `json:"contextWindowLabel,omitempty"`
	MaxInputTokens         int      `json:"maxInputTokens"`
	MaxThinkingInputTokens int      `json:"maxThinkingInputTokens,omitempty"`
	MaxThinkingTokens      int      `json:"maxThinkingTokens,omitempty"`
	MaxOutputTokens        int      `json:"maxOutputTokens"`
	MaxOutputTokensLabel   string   `json:"maxOutputTokensLabel,omitempty"`
	// DefaultOutputTokens is the TRADIS request budget, not a provider default.
	DefaultOutputTokens int             `json:"defaultOutputTokens"`
	SharedBudget        bool            `json:"sharedBudget"`
	Source              string          `json:"source"`
	Sources             []string        `json:"sources,omitempty"`
	VerifiedAt          string          `json:"verifiedAt"`
	Protocols           []string        `json:"protocols"`
	Capabilities        Capabilities    `json:"capabilities"`
	FieldEvidence       []FieldEvidence `json:"fieldEvidence,omitempty"`
}

type Preset struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Provider     string `json:"provider"`
	BaseURL      string `json:"baseUrl"`
	Protocol     string `json:"protocol"`
	Model        string `json:"model"`
	UtilityModel string `json:"utilityModel"`
	// MaxTokens is an application recommendation, not the official output cap.
	MaxTokens int      `json:"maxTokens"`
	Kind      string   `json:"kind"`
	Source    string   `json:"source"`
	Sources   []string `json:"sources,omitempty"`
	// VerifiedAt dates the endpoint evidence, independently of model limits.
	VerifiedAt               string `json:"verifiedAt"`
	RuntimeDiscoveryRequired bool   `json:"runtimeDiscoveryRequired,omitempty"`
}

// CatalogMetadata describes the provenance boundary for existing JSON fields.
// Runtime queries are discovery requirements, not claims that this static
// catalog has contacted or inspected the target deployment.
type CatalogMetadata struct {
	SpecificationFields             []string `json:"specificationFields"`
	ApplicationRecommendationFields []string `json:"applicationRecommendationFields"`
	RecommendationPolicy            string   `json:"recommendationPolicy"`
	UnknownLimitMeaning             string   `json:"unknownLimitMeaning"`
	LocalRuntimeQueries             []string `json:"localRuntimeQueries"`
}

func Metadata() CatalogMetadata {
	return CatalogMetadata{
		SpecificationFields:             []string{"contextWindow", "contextWindowLabel", "maxInputTokens", "maxThinkingInputTokens", "maxThinkingTokens", "maxOutputTokens", "maxOutputTokensLabel", "sharedBudget", "protocols", "capabilities"},
		ApplicationRecommendationFields: []string{"defaultOutputTokens", "presets.model", "presets.utilityModel", "presets.maxTokens"},
		RecommendationPolicy:            "domestic-first",
		UnknownLimitMeaning:             "unverified-exact-integer",
		LocalRuntimeQueries:             []string{"GET /api/tags", "POST /api/show", "GET /api/ps"},
	}
}

// Entries returns detached metadata. Zero limits mean that the exact integer
// was not verified; labels preserve the vendor's published abbreviation.
func Entries() []Entry {
	result := make([]Entry, len(catalog))
	for index, entry := range catalog {
		result[index] = cloneEntry(entry)
	}
	return result
}

// Lookup accepts exact model IDs and the explicitly documented aliases only.
// A gateway prefix or a future snapshot must not inherit another model's limits.
func Lookup(model string) (Entry, bool) {
	for _, entry := range catalog {
		if model == entry.ID {
			return cloneEntry(entry), true
		}
		for _, alias := range entry.Aliases {
			if model == alias {
				return cloneEntry(entry), true
			}
		}
	}
	return Entry{}, false
}

func cloneEntry(entry Entry) Entry {
	entry.Aliases = append([]string(nil), entry.Aliases...)
	entry.Sources = append([]string(nil), entry.Sources...)
	entry.Protocols = append([]string(nil), entry.Protocols...)
	entry.Capabilities.ReasoningEfforts = append([]string(nil), entry.Capabilities.ReasoningEfforts...)
	entry.Capabilities.ToolChoices = append([]string(nil), entry.Capabilities.ToolChoices...)
	entry.FieldEvidence = append([]FieldEvidence(nil), entry.FieldEvidence...)
	for index := range entry.FieldEvidence {
		entry.FieldEvidence[index].Fields = append([]string(nil), entry.FieldEvidence[index].Fields...)
	}
	return entry
}

// Presets are public protocol examples, not subscription or entitlement claims.
// Domestic providers come first. These values never rewrite saved settings.
func Presets() []Preset {
	result := append([]Preset(nil), presets...)
	for index := range result {
		result[index].Sources = append([]string(nil), result[index].Sources...)
	}
	return result
}

// ResolveOutputTokens applies the scene budget independently of model limits.
// SharedBudget models still require the caller to reserve input/thinking space;
// this function has no prompt inventory from which to calculate that remainder.
func ResolveOutputTokens(model string, requested, sceneLimit int) int {
	budget, hardLimit := 8192, 16000
	if entry, ok := Lookup(model); ok {
		if entry.DefaultOutputTokens > 0 {
			budget = entry.DefaultOutputTokens
		}
		if entry.MaxOutputTokens > 0 {
			hardLimit = entry.MaxOutputTokens
		}
	}
	if requested > 0 {
		budget = requested
	}
	if budget > hardLimit {
		budget = hardLimit
	}
	if sceneLimit > 0 && budget > sceneLimit {
		budget = sceneLimit
	}
	return budget
}

// PrepareChatPayload returns a shallow root copy and leaves message content,
// reasoning blocks, tools, and explicit thinking choices untouched. It adapts
// only verified Chat Completions parameter differences for exact known models.
func PrepareChatPayload(payload map[string]any) map[string]any {
	result := make(map[string]any, len(payload))
	for key, value := range payload {
		result[key] = value
	}
	model, _ := result["model"].(string)
	entry, known := Lookup(model)
	if !known {
		return result
	}
	if entry.Provider == "kimi" || entry.Provider == "minimax" || entry.Provider == "openai" {
		if legacy, exists := result["max_tokens"]; exists {
			if _, modern := result["max_completion_tokens"]; !modern {
				result["max_completion_tokens"] = legacy
			}
			delete(result, "max_tokens")
		}
	}
	if entry.Capabilities.Temperature == "fixed" || (entry.Capabilities.Temperature == "non-thinking-only" && !thinkingDisabled(result)) {
		delete(result, "temperature")
	}
	if entry.Capabilities.TopP == "fixed" || (entry.Capabilities.TopP == "non-thinking-only" && !thinkingDisabled(result)) {
		delete(result, "top_p")
	}
	if entry.Provider == "kimi" || (entry.Provider == "deepseek" && !thinkingDisabled(result)) {
		delete(result, "presence_penalty")
		delete(result, "frequency_penalty")
	}
	return result
}

func thinkingDisabled(payload map[string]any) bool {
	if effort, _ := payload["reasoning_effort"].(string); strings.EqualFold(effort, "none") {
		return true
	}
	if reasoning, ok := payload["reasoning"].(map[string]any); ok {
		if effort, _ := reasoning["effort"].(string); strings.EqualFold(effort, "none") {
			return true
		}
	}
	thinking, _ := payload["thinking"].(map[string]any)
	return thinking["type"] == "disabled"
}
