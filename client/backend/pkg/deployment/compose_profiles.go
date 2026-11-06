package deployment

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// ComposeServiceEnabled follows compose up without explicit service arguments.
// A service without profiles always participates; '*' activates every profile.
func ComposeServiceEnabled(profiles, active []string) bool {
	return ComposeServiceActivation(profiles, active) == "enabled"
}

// ComposeServiceActivation distinguishes an unexpanded profile expression from
// a known disabled service. Unknown activation is left for Compose to resolve.
func ComposeServiceActivation(profiles, active []string) string {
	if len(profiles) == 0 {
		return "enabled"
	}
	unknown := false
	for _, value := range active {
		if value == "*" {
			return "enabled"
		}
		for _, profile := range profiles {
			if strings.Contains(value, "$") || strings.Contains(profile, "$") {
				unknown = true
				continue
			}
			if value == profile {
				return "enabled"
			}
		}
	}
	if unknown {
		return "unknown"
	}
	return "disabled"
}

const unresolvedComposeProfiles = "$TRADIS_UNKNOWN_PROFILES"

var composeProfileName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)

func composeProfilesValue(dotenv string) (string, bool) {
	value, declared := "", false
	for _, line := range strings.Split(dotenv, "\n") {
		line = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "export "))
		key, raw, exists := strings.Cut(line, "=")
		if strings.TrimSpace(key) != "COMPOSE_PROFILES" {
			continue
		}
		if !exists {
			raw = ""
		}
		raw = strings.TrimSpace(raw)
		if strings.HasPrefix(raw, "\"") || strings.HasPrefix(raw, "'") {
			quote := raw[:1]
			end := strings.LastIndex(raw[1:], quote)
			if end < 0 {
				return unresolvedComposeProfiles, true
			}
			end++
			tail := strings.TrimSpace(raw[end+1:])
			if tail != "" && !strings.HasPrefix(tail, "#") {
				return unresolvedComposeProfiles, true
			}
			raw = raw[1:end]
		} else if before, _, found := strings.Cut(raw, " #"); found {
			raw = strings.TrimSpace(before)
		}
		if strings.ContainsAny(raw, "$\\\"'\n") {
			return unresolvedComposeProfiles, true
		}
		value, declared = raw, true
	}
	return value, declared
}

func ComposeProfilesFromDotenv(dotenv string) []string {
	value, _ := composeProfilesValue(dotenv)
	return ComposeProfilesFromEnvironment(value)
}

// ComposeProfilesFromEnvironment receives an already evaluated CLI value. It
// never strips quotes or expands shell syntax a second time.
func ComposeProfilesFromEnvironment(value string) []string {
	if value == "" {
		return nil
	}
	profiles := strings.Split(value, ",")
	for index, profile := range profiles {
		if profile != strings.TrimSpace(profile) {
			return []string{unresolvedComposeProfiles}
		}
		if profile != "*" && !composeProfileName.MatchString(profile) {
			return []string{unresolvedComposeProfiles}
		}
		profiles[index] = profile
	}
	return profiles
}

func preflightComposeProfiles(intent Intent, sourceDir string, deps *PreflightDependencies) []string {
	// validateExpandedCompose appends non-nil Intent.Parameters to the command
	// environment. Outside that adapter, callers must pass the actual CLI values.
	if override, declared := intent.Parameters["COMPOSE_PROFILES"]; declared && override != nil {
		return ComposeProfilesFromEnvironment(fmt.Sprint(override))
	}
	// Generic Preflight's config executor preserves the shell environment; its
	// project dotenv is lower priority. AppStore's managed executor separately
	// removes declared dotenv keys from inherited env before invoking Compose.
	if value, declared := os.LookupEnv("COMPOSE_PROFILES"); declared {
		return ComposeProfilesFromEnvironment(value)
	}
	value := ""
	path := filepath.Join(sourceDir, ".env")
	if checkPreflightPathWithinRoot(deps, sourceDir, path) == nil {
		if raw, err := os.ReadFile(path); err == nil {
			if projectValue, declared := composeProfilesValue(string(raw)); declared {
				value = projectValue
			}
		}
	}
	return ComposeProfilesFromEnvironment(value)
}
