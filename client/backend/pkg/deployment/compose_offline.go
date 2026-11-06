package deployment

import "strings"

// Shared opt-in Compose execution policy. This validates only the bounded
// offline subset; native Compose remains responsible for configuration meaning.
func validateOfflineComposeCandidate(candidate DeploymentCandidate) error {
	if candidate.Options.Pull || candidate.Options.Rebuild {
		return candidateInputError("offline execution cannot pull or build images")
	}
	return ValidateComposeFileBundle(candidate)
}

func (service *ComposeService) candidateEnvironment(candidate DeploymentCandidate) []string {
	env := service.composeEnvironment()
	if candidate.Options.PinProjectName {
		env = append(env, "COMPOSE_PROJECT_NAME="+candidate.ProjectName)
	}
	if candidate.Options.CreateOnly {
		profiles := ComposeProfilesFromDotenv(candidate.Dotenv)
		value := strings.Join(profiles, ",")
		if !strings.Contains(value, "$") {
			env = append(env, "COMPOSE_PROFILES="+value)
		}
	}
	if candidate.Options.Offline || candidate.Options.DeclaredFilesOnly {
		// Process environment overrides .env loader switches. Never let a
		// candidate or inherited COMPOSE_FILE select an unreviewed document.
		env = append(env, OfflineComposeEnvironment()...)
	}
	return env
}

// OfflineComposeEnvironment contains fixed loader controls, never arbitrary
// candidate values. Runtime adapters may admit these exact entries through
// their existing environment filters.
func OfflineComposeEnvironment() []string {
	return []string{"COMPOSE_FILE=docker-compose.yml", "COMPOSE_ENV_FILES=", "COMPOSE_EXPERIMENTAL_GIT_REMOTE=false", "COMPOSE_EXPERIMENTAL_OCI_REMOTE=false", "COMPOSE_BAKE=false"}
}
