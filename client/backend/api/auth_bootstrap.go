package api

import (
	"dockerpanel/backend/pkg/config"
	"os"
	"strings"
)

// ConfigureClientAuthentication runs once before requests/background services.
// Merely importing api never installs a known or date-derived signing key.
func ConfigureClientAuthentication() error {
	development := strings.EqualFold(strings.TrimSpace(os.Getenv("TRADIS_ALLOW_INSECURE_DEV")), "true")
	key, err := config.ResolveClientAuthKey(os.Getenv("JWT_SECRET"), os.Getenv("GIN_MODE"), development, os.Getenv("BACKEND_BIND"))
	if err != nil {
		return err
	}
	if !development {
		// Keep Gin's effective mode and security's environment-based decisions in
		// agreement even when a custom docker run omitted GIN_MODE.
		if err := os.Setenv("GIN_MODE", "release"); err != nil {
			return err
		}
	}
	jwtSecret = key
	return nil
}
