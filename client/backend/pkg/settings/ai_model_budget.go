package settings

import (
	"context"
	"errors"

	"dockerpanel/backend/pkg/aimodelcatalog"
)

type AIModelLimits struct {
	ContextWindow        int    `json:"contextWindow"`
	MaxOutputTokens      int    `json:"maxOutputTokens"`
	ContextWindowLabel   string `json:"contextWindowLabel"`
	MaxOutputTokensLabel string `json:"maxOutputTokensLabel"`
	ContextSource        string `json:"contextSource"`
	OutputSource         string `json:"outputSource"`
}

// EffectiveAIModelLimits resolves each field independently. Manual Full/Go
// overrides remain separate from observations and builtin defaults in storage.
func EffectiveAIModelLimits(ctx context.Context, baseURL, protocol, model string) (AIModelLimits, error) {
	limits := AIModelLimits{ContextSource: "unknown", OutputSource: "unknown"}
	if entry, known := aimodelcatalog.Lookup(model); known {
		limits.ContextWindow, limits.ContextWindowLabel = entry.ContextWindow, entry.ContextWindowLabel
		limits.MaxOutputTokens, limits.MaxOutputTokensLabel = entry.MaxOutputTokens, entry.MaxOutputTokensLabel
		if limits.ContextWindow > 0 || limits.ContextWindowLabel != "" {
			limits.ContextSource = "builtin"
		}
		if limits.MaxOutputTokens > 0 || limits.MaxOutputTokensLabel != "" {
			limits.OutputSource = "builtin"
		}
	}
	metadata, _, providerErr := readAIProviderModelMetadata(ctx, baseURL, protocol, model)
	if metadata.ContextWindow > 0 {
		limits.ContextWindow, limits.ContextWindowLabel, limits.ContextSource = metadata.ContextWindow, "", "provider"
	}
	if metadata.MaxOutputTokens > 0 {
		limits.MaxOutputTokens, limits.MaxOutputTokensLabel, limits.OutputSource = metadata.MaxOutputTokens, "", "provider"
	}
	contextOverride, outputOverride, profileErr := aiModelProfileOverrides(ctx, baseURL, protocol, model)
	if contextOverride > 0 {
		limits.ContextWindow, limits.ContextWindowLabel, limits.ContextSource = contextOverride, "", "custom"
	}
	if outputOverride > 0 {
		limits.MaxOutputTokens, limits.MaxOutputTokensLabel, limits.OutputSource = outputOverride, "", "custom"
	}
	return limits, errors.Join(providerErr, profileErr)
}

// Context estimates are advisory. Only the verified output cap and the caller's
// scene budget constrain this result; no estimated context becomes a hard gate.
func ResolveAIOutputTokens(ctx context.Context, baseURL, protocol, model string, requested, sceneLimit int) int {
	budget := requested
	if budget <= 0 {
		budget = 8192
		if entry, known := aimodelcatalog.Lookup(model); known && entry.DefaultOutputTokens > 0 {
			budget = entry.DefaultOutputTokens
		}
	}
	limits, _ := EffectiveAIModelLimits(ctx, baseURL, protocol, model)
	hardLimit := limits.MaxOutputTokens
	if hardLimit <= 0 {
		hardLimit = 16000
	}
	if budget > hardLimit {
		budget = hardLimit
	}
	if sceneLimit > 0 && budget > sceneLimit {
		budget = sceneLimit
	}
	return budget
}
