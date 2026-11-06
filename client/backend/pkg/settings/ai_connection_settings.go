package settings

// Public Full/Community: saved defaults are authoritative. Legacy scalar
// settings remain available until a saved connection is selected as default.
import (
	"context"
	"dockerpanel/backend/pkg/database"
)

// GetEffectiveAISettings reads the saved model identity without requiring a key.
func GetEffectiveAISettings(ctx context.Context) (Settings, error) {
	configured, err := GetSettings()
	if err != nil {
		return configured, err
	}
	catalog, err := readSavedAICatalog(ctx, database.GetDB())
	if err != nil {
		return configured, err
	}
	if catalog.DefaultID != "" {
		configured, _, _, err = ResolveSavedAIConnection(ctx, catalog.DefaultID, false)
	}
	return configured, err
}

// ResolveAISettingsConnection preserves the caller's configuration snapshot.
// A key belonging to another origin is retained in storage and never forwarded.
func ResolveAISettingsConnection(ctx context.Context, configured Settings) (Settings, string, error) {
	catalog, err := readSavedAICatalog(ctx, database.GetDB())
	if err != nil {
		return configured, "", err
	}
	if catalog.DefaultID != "" {
		saved, key, _, err := ResolveSavedAIConnection(ctx, catalog.DefaultID, false)
		if err != nil {
			return configured, "", err
		}
		if configured.AiBaseUrl != saved.AiBaseUrl || EffectiveAIProtocol(configured) != EffectiveAIProtocol(saved) {
			return configured, "", ErrAIConnectionConflict
		}
		return configured, key, nil
	}
	key, err := ResolveAIAPIKeyForBaseURL(configured.AiBaseUrl)
	return configured, key, err
}

func ResolveAIConnection(ctx context.Context) (Settings, string, error) {
	configured, err := GetEffectiveAISettings(ctx)
	if err != nil {
		return configured, "", err
	}
	return ResolveAISettingsConnection(ctx, configured)
}
