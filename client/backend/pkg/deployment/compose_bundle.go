package deployment

// Optional closed file bundle validation. Existing online manual deployments
// retain their loader semantics unless the caller explicitly opts in.
import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// ExpandComposeValue reuses the existing Compose interpolation rules used by
// ports and env_file preflight, including suffixes and default expressions.
func ExpandComposeValue(raw string, values map[string]string) (string, error) {
	return expandComposePortValue(raw, values)
}

// ComposeOverrideArguments appends the standard override after the explicitly
// selected main file. Closed single-file candidates retain their loader policy.
// Both controller and Agent adapters use this for validation and execution.
func ComposeOverrideArguments(composePath string, env []string) []string {
	for _, item := range env {
		if strings.HasPrefix(item, "COMPOSE_FILE=") {
			return nil
		}
	}
	ext := filepath.Ext(composePath)
	if ext != ".yml" && ext != ".yaml" {
		return nil
	}
	name := strings.TrimSuffix(composePath, ext) + ".override" + ext
	if info, err := os.Stat(name); err == nil && info.Mode().IsRegular() {
		return []string{"--file", name}
	}
	return nil
}

func ValidateComposeFileBundle(candidate DeploymentCandidate) error {
	files, err := normalizeDeploymentFiles(candidate.Files)
	if err != nil {
		return err
	}
	declared := map[string]bool{".env": true}
	for _, file := range files {
		declared[file.Path] = true
	}
	requireFile := func(raw string) error {
		name := normalizeCandidateFilePath(raw)
		if name == "" || strings.ContainsAny(raw, "$~") || strings.Contains(raw, ":") || !declared[name] {
			return candidateInputError("configuration reference must name a declared project file")
		}
		return nil
	}
	var document map[string]any
	decoder := yaml.NewDecoder(strings.NewReader(candidate.ComposeYAML))
	if err := decoder.Decode(&document); err != nil {
		return err
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return candidateInputError("a file bundle requires a single compose document")
	}
	blocked := func() error {
		return candidateInputError("a file bundle cannot load includes, external extends, providers or models")
	}
	for _, key := range []string{"include", "models"} {
		if _, exists := document[key]; exists {
			return blocked()
		}
	}
	for _, section := range []string{"services", "jobs"} {
		services, _ := stringMap(document[section])
		for _, raw := range services {
			service, _ := stringMap(raw)
			if _, exists := service["provider"]; exists {
				return blocked()
			}
			if extends, ok := stringMap(service["extends"]); ok {
				if _, exists := extends["file"]; exists {
					return blocked()
				}
			}
			for _, key := range []string{"env_file", "label_file"} {
				for _, reference := range composeEnvFiles(service[key]) {
					if err := requireFile(reference.Path); err != nil {
						return err
					}
				}
			}
		}
	}
	for _, section := range []string{"configs", "secrets"} {
		entries, _ := stringMap(document[section])
		for _, raw := range entries {
			entry, _ := stringMap(raw)
			if value, exists := entry["file"]; exists {
				name, ok := value.(string)
				if !ok {
					return candidateInputError("configuration file path must be concrete")
				}
				if err := requireFile(name); err != nil {
					return err
				}
			}
		}
	}
	return nil
}
