package deployment

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"
)

// ComposeRuntime isolates the target Docker/Compose implementation. The same
// service can therefore run on the Controller or inside tradis-agent.
type ComposeRuntime interface {
	ValidateConfig(ctx context.Context, projectDir, composePath string, env []string) error
	Run(ctx context.Context, projectDir string, env, arguments []string, onLine func(string)) error
	Verify(ctx context.Context, projectName string) (VerificationResult, error)
}

// ComposeTaskSink is deliberately small: persistence and user notifications
// remain the concern of the Controller or Agent task adapter.
type ComposeTaskSink interface {
	SetRunning() error
	Append(logType, message string) error
	Finish(status string, result any, errText string) error
}

// TerminalPersistenceError preserves the actual outcome for persistence-only retry.
type TerminalPersistenceError struct {
	Status    string
	Result    any
	ErrorText string
	Err       error
}

func (err *TerminalPersistenceError) Error() string {
	return "persist deployment outcome: " + err.Err.Error()
}
func (err *TerminalPersistenceError) Unwrap() error { return err.Err }

// ComposeProjectGuard hosts caller-specific project protection rules, such as
// the Controller/Agent self-project guards.
type ComposeProjectGuard interface {
	CheckProject(ctx context.Context, projectRoot, projectName string) error
}

type ComposePreflightResult struct {
	CandidateHash        string           `json:"candidate_hash"`
	ResolvedProjectName  string           `json:"resolved_project_name"`
	HostProjectPath      string           `json:"host_project_path,omitempty"`
	RequiresConfirmation bool             `json:"requires_confirmation"`
	Changes              []PlanChange     `json:"changes,omitempty"`
	Issues               []PreflightIssue `json:"issues,omitempty"`
}

// ComposeService owns only deterministic candidate execution. It has no Gin,
// database, notification, or source-template dependency.
type ComposeService struct {
	projectRoot     string
	hostProjectRoot string
	runtime         ComposeRuntime
	guard           ComposeProjectGuard
}

var composeServiceProjectLocks sync.Map // absolute project path -> *sync.Mutex

func NewComposeService(projectRoot, hostProjectRoot string, runtime ComposeRuntime, guard ComposeProjectGuard) (*ComposeService, error) {
	projectRoot = strings.TrimSpace(projectRoot)
	if projectRoot == "" {
		return nil, errors.New("compose project root is required")
	}
	if runtime == nil {
		return nil, errors.New("compose runtime is required")
	}
	absRoot, err := filepath.Abs(projectRoot)
	if err != nil {
		return nil, fmt.Errorf("resolve compose project root: %w", err)
	}
	return &ComposeService{
		projectRoot:     filepath.Clean(absRoot),
		hostProjectRoot: strings.TrimRight(strings.TrimSpace(hostProjectRoot), string(filepath.Separator)),
		runtime:         runtime,
		guard:           guard,
	}, nil
}

func (service *ComposeService) Preflight(ctx context.Context, candidate DeploymentCandidate) (ComposePreflightResult, error) {
	normalized, err := NormalizeDeploymentCandidate(candidate)
	if err != nil {
		return ComposePreflightResult{}, err
	}
	if service.guard != nil {
		if err := service.guard.CheckProject(ctx, service.projectRoot, normalized.ProjectName); err != nil {
			return ComposePreflightResult{}, NewStructuredError(ErrorCodePreflightBlocked, err, false, nil, map[string]any{"project": normalized.ProjectName})
		}
	}
	projectDir, err := service.projectDir(normalized.ProjectName)
	if err != nil {
		return ComposePreflightResult{}, err
	}

	result := ComposePreflightResult{
		CandidateHash:       normalized.CandidateHash,
		ResolvedProjectName: normalized.ProjectName,
		HostProjectPath:     service.hostProjectPath(normalized.ProjectName),
	}
	existingCompose, exists, err := composeProjectExists(projectDir)
	if err != nil {
		return ComposePreflightResult{}, NewStructuredError(ErrorCodePreflightBlocked, err, false, nil, map[string]any{"project": normalized.ProjectName})
	}
	if exists && existingCompose {
		if !normalized.Options.Replace {
			return ComposePreflightResult{}, NewStructuredError(ErrorCodeProjectExists, errors.New("project compose already exists"), false, []string{"replace_project", "ask_user"}, map[string]any{"project": normalized.ProjectName})
		}
		result.RequiresConfirmation = true
		result.Changes = []PlanChange{{
			Type:       "replace",
			Target:     "project/" + normalized.ProjectName,
			Before:     "existing compose",
			After:      "candidate compose",
			ReasonCode: "project_exists",
		}}
	}
	absoluteBindIssues, err := composeAbsoluteBindIssues(normalized.ComposeYAML)
	if err != nil {
		return ComposePreflightResult{}, NewStructuredError(ErrorCodePreflightBlocked, err, false, []string{"fix_compose_configuration"}, map[string]any{"project": normalized.ProjectName})
	}
	if len(absoluteBindIssues) > 0 {
		result.RequiresConfirmation = true
		result.Issues = append(result.Issues, absoluteBindIssues...)
	}
	if err := service.validateCandidate(ctx, normalized); err != nil {
		return ComposePreflightResult{}, NewStructuredError(ErrorCodePreflightBlocked, err, false, []string{"fix_compose_configuration"}, map[string]any{"project": normalized.ProjectName})
	}
	return result, nil
}

func composeAbsoluteBindIssues(composeYAML string) ([]PreflightIssue, error) {
	var document map[string]any
	if err := yaml.Unmarshal([]byte(composeYAML), &document); err != nil {
		return nil, err
	}
	services, _ := stringMap(document["services"])
	issues := make([]PreflightIssue, 0)
	for _, serviceName := range sortedMapKeys(services) {
		service, _ := stringMap(services[serviceName])
		for _, source := range composeBindSources(service["volumes"]) {
			if !filepath.IsAbs(source) {
				continue
			}
			issues = append(issues, PreflightIssue{
				Code:        "absolute_bind_requires_confirmation",
				Severity:    PreflightWarning,
				NextActions: []string{"confirm_bind_path"},
				Details: map[string]any{
					"service": serviceName,
					"path":    filepath.Clean(source),
				},
			})
		}
	}
	return issues, nil
}

func (service *ComposeService) Execute(ctx context.Context, taskID string, candidate DeploymentCandidate, sink ComposeTaskSink) (returnErr error) {
	return service.execute(ctx, taskID, candidate, sink, false)
}

// ExecuteForJob uses the same deterministic executor. Its owner must verify
// the deployment before reporting success; no second task or verifier is added.
func (service *ComposeService) ExecuteForJob(ctx context.Context, taskID string, candidate DeploymentCandidate, sink ComposeTaskSink) error {
	return service.execute(ctx, taskID, candidate, sink, true)
}

func (service *ComposeService) execute(ctx context.Context, taskID string, candidate DeploymentCandidate, sink ComposeTaskSink, deferVerification bool) (returnErr error) {
	if strings.TrimSpace(taskID) == "" {
		return NewStructuredError(ErrorCodeInvalidInput, errors.New("task id is required"), false, nil, nil)
	}
	if sink == nil {
		return NewStructuredError(ErrorCodeInvalidInput, errors.New("task sink is required"), false, nil, nil)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	normalized, err := NormalizeDeploymentCandidate(candidate)
	if err != nil {
		return err
	}
	unlock := service.lock(normalized.ProjectName)
	defer unlock()
	if err := ctx.Err(); err != nil {
		return NewStructuredError(ErrorCodeCanceled, err, false, nil, nil)
	}
	if _, err := service.Preflight(ctx, normalized); err != nil {
		return err
	}
	if err := sink.SetRunning(); err != nil {
		return err
	}
	appendLog := func(logType, message string) { _ = sink.Append(logType, message) }
	var persistErr error
	defer func() {
		if persistErr != nil {
			returnErr = errors.Join(returnErr, persistErr)
		}
	}()
	finish := func(status string, result any, errText string) {
		if err := sink.Finish(status, result, errText); err != nil {
			persistErr = &TerminalPersistenceError{Status: status, Result: result, ErrorText: errText, Err: err}
		}
	}

	projectDir, err := service.projectDir(normalized.ProjectName)
	if err != nil {
		finish("error", nil, err.Error())
		return err
	}
	if err := service.materialize(projectDir, normalized); err != nil {
		finish("error", nil, err.Error())
		return NewStructuredError(ErrorCodeExecutionFailed, err, false, nil, map[string]any{"project": normalized.ProjectName})
	}
	appendLog("success", "配置已保存")
	if !normalized.Options.AutoStart {
		if !normalized.Options.CreateOnly {
			finish("success", map[string]any{"project": normalized.ProjectName, "autoStart": false}, "")
			return nil
		}
		createEnv := service.candidateEnvironment(normalized)
		appendLog("info", "正在创建服务容器...")
		if err := service.runtime.Run(ctx, projectDir, createEnv, []string{"compose", "create"}, func(line string) {
			appendLog("info", line)
		}); err != nil {
			return service.finishExecutionError(finish, err, normalized.ProjectName)
		}
		if err := service.verifyCreated(ctx, projectDir, createEnv, normalized); err != nil {
			finish("error", map[string]any{"project": normalized.ProjectName}, err.Error())
			return NewStructuredError(ErrorCodeVerificationFailed, err, true, []string{"inspect_deployment", "retry"}, map[string]any{"project": normalized.ProjectName})
		}
		finish("success", map[string]any{"project": normalized.ProjectName, "autoStart": false, "created": true}, "")
		return nil
	}

	env := service.candidateEnvironment(normalized)
	run := func(arguments []string, message string) error {
		appendLog("info", message)
		return service.runtime.Run(ctx, projectDir, env, arguments, func(line string) {
			appendLog("info", line)
		})
	}
	if normalized.Options.Pull {
		if err := run([]string{"compose", "pull"}, "开始拉取镜像..."); err != nil {
			return service.finishExecutionError(finish, err, normalized.ProjectName)
		}
	}
	if normalized.Options.Rebuild {
		if err := run([]string{"compose", "build", "--pull", "--no-cache"}, "开始无缓存重构镜像..."); err != nil {
			return service.finishExecutionError(finish, err, normalized.ProjectName)
		}
	}
	upArguments := []string{"compose", "up", "-d"}
	if normalized.Options.Offline {
		upArguments = append(upArguments, "--pull", "never", "--no-build")
	}
	if normalized.Options.Pull && !normalized.Options.Rebuild {
		upArguments = append(upArguments, "--pull", "always")
	}
	if err := run(upArguments, "正在启动服务..."); err != nil {
		return service.finishExecutionError(finish, err, normalized.ProjectName)
	}
	if deferVerification {
		finish("success", map[string]any{"project": normalized.ProjectName, "verificationDeferred": true}, "")
		return nil
	}
	verification, err := service.runtime.Verify(ctx, normalized.ProjectName)
	if err != nil || !verification.Verified {
		if err == nil {
			err = errors.New("deployment verification failed")
		}
		diagnostic := VerificationFailureMessage(verification, err)
		finish("error", map[string]any{"project": normalized.ProjectName, "verification": verification}, diagnostic)
		return NewStructuredError(ErrorCodeVerificationFailed, fmt.Errorf("%s: %w", diagnostic, err), true, []string{"inspect_deployment", "retry"}, map[string]any{"project": normalized.ProjectName})
	}
	appendLog("success", "所有服务已成功启动")
	finish("success", map[string]any{"project": normalized.ProjectName, "verification": verification}, "")
	return nil
}

var ErrProjectContentChanged = errors.New("project compose content changed")
var ErrProjectNotOwned = errors.New("project belongs to another deployment")

type deploymentOwnerReceipt struct {
	OwnerKey       string `json:"ownerKey"`
	PinProjectName bool   `json:"pinProjectName"`
}

func (service *ComposeService) finishExecutionError(finish func(string, any, string), err error, projectName string) error {
	if errors.Is(err, context.DeadlineExceeded) {
		finish("error", nil, "部署执行超时")
		return NewStructuredError(ErrorCodeExecutionFailed, err, true, []string{"inspect_deployment", "retry"}, map[string]any{"project": projectName})
	}
	if errors.Is(err, context.Canceled) {
		finish("canceled", nil, "部署已取消")
		return NewStructuredError(ErrorCodeCanceled, err, false, nil, map[string]any{"project": projectName})
	}
	finish("error", nil, err.Error())
	return NewStructuredError(ErrorCodeExecutionFailed, err, true, []string{"inspect_deployment", "retry"}, map[string]any{"project": projectName})
}

func (service *ComposeService) verifyCreated(ctx context.Context, projectDir string, env []string, candidate DeploymentCandidate) error {
	// Native Compose resolves the same ordered files and environment used by
	// create. Inspect its model rather than recreating override/merge semantics.
	var configLines []string
	if err := service.runtime.Run(ctx, projectDir, env, []string{"compose", "config", "--format", "json"}, func(line string) { configLines = append(configLines, line) }); err != nil {
		return err
	}
	var config struct {
		Services map[string]struct {
			Profiles []string `json:"profiles"`
		} `json:"services"`
	}
	if err := json.Unmarshal([]byte(strings.Join(configLines, "\n")), &config); err != nil {
		return fmt.Errorf("resolve effective Compose services: %w", err)
	}
	if len(config.Services) == 0 {
		return errors.New("effective Compose configuration contains no services")
	}
	activeProfiles := ComposeProfilesFromDotenv(candidate.Dotenv)
	var lines []string
	if err := service.runtime.Run(ctx, projectDir, env, []string{"compose", "ps", "-a", "--format", "json"}, func(line string) {
		lines = append(lines, line)
	}); err != nil {
		return err
	}
	entries, err := parseComposePS(lines)
	if err != nil {
		return err
	}
	seen := make(map[string]string, len(entries))
	for _, entry := range entries {
		seen[entry.Service] = entry.State
	}
	for serviceName, definition := range config.Services {
		switch ComposeServiceActivation(definition.Profiles, activeProfiles) {
		case "disabled":
			continue
		case "unknown":
			return fmt.Errorf("service %s profile activation could not be resolved", serviceName)
		}
		state, exists := seen[serviceName]
		if !exists {
			return fmt.Errorf("service %s was not created", serviceName)
		}
		switch strings.ToLower(strings.TrimSpace(state)) {
		case "created", "exited", "stopped":
		default:
			return fmt.Errorf("service %s is %s, want created or stopped", serviceName, state)
		}
	}
	return nil
}

type composePSEntry struct {
	Service string `json:"Service"`
	State   string `json:"State"`
}

func parseComposePS(lines []string) ([]composePSEntry, error) {
	joined := strings.TrimSpace(strings.Join(lines, "\n"))
	if joined == "" {
		return nil, errors.New("compose ps returned no services")
	}
	var entries []composePSEntry
	if err := json.Unmarshal([]byte(joined), &entries); err == nil {
		return entries, nil
	}
	entries = nil
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var entry composePSEntry
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			return nil, err
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

// DestroyProject removes a project created by a migration apply. The compose
// file content must match expectedComposeSHA256 so a project the user changed
// since the migration is never deleted. External volumes and bind contents are
// untouched: `compose down --volumes` only removes anonymous and
// project-declared volumes, and only the project directory is removed.
func (service *ComposeService) DestroyProject(ctx context.Context, projectName, expectedComposeSHA256 string) error {
	return service.destroyProject(ctx, projectName, expectedComposeSHA256, "", false)
}

// DestroyOwnedProject requires the receipt written atomically by this apply.
// Content equality alone cannot distinguish concurrent identical candidates.
func (service *ComposeService) DestroyOwnedProject(ctx context.Context, projectName, expectedComposeSHA256, ownerKey string) error {
	return service.destroyProject(ctx, projectName, expectedComposeSHA256, ownerKey, true)
}

func (service *ComposeService) destroyProject(ctx context.Context, projectName, expectedComposeSHA256, ownerKey string, requireOwner bool) error {
	unlock := service.lock(projectName)
	defer unlock()
	projectDir, err := service.projectDir(projectName)
	if err != nil {
		return err
	}
	cleanupEnv := service.composeEnvironment()
	if requireOwner {
		owner, err := os.ReadFile(filepath.Join(projectDir, ".tradis-deployment-owner"))
		var receipt deploymentOwnerReceipt
		if err != nil || json.Unmarshal(owner, &receipt) != nil || ownerKey == "" || receipt.OwnerKey != ownerKey {
			return ErrProjectNotOwned
		}
		if receipt.PinProjectName {
			cleanupEnv = append(cleanupEnv, "COMPOSE_PROJECT_NAME="+projectName)
		}
	}
	composePath := filepath.Join(projectDir, "docker-compose.yml")
	raw, err := os.ReadFile(composePath)
	if err != nil {
		return err
	}
	if ComposeContentHash(string(raw)) != strings.TrimSpace(expectedComposeSHA256) {
		return ErrProjectContentChanged
	}
	if err := service.runtime.Run(ctx, projectDir, cleanupEnv, []string{"compose", "down", "--volumes", "--remove-orphans"}, func(string) {}); err != nil {
		return err
	}
	return os.RemoveAll(projectDir)
}

func (service *ComposeService) projectDir(projectName string) (string, error) {
	projectDir := filepath.Join(service.projectRoot, projectName)
	relative, err := filepath.Rel(service.projectRoot, projectDir)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) || filepath.IsAbs(relative) {
		return "", candidateInputError("project path escapes root")
	}
	resolved, err := ResolveWithinRoot(service.projectRoot, projectName)
	if err != nil {
		return "", candidateInputError(err.Error())
	}
	return resolved, nil
}

func (service *ComposeService) hostProjectPath(projectName string) string {
	if service.hostProjectRoot == "" {
		return ""
	}
	return filepath.Join(service.hostProjectRoot, projectName)
}

func (service *ComposeService) lock(projectName string) func() {
	value, _ := composeServiceProjectLocks.LoadOrStore(filepath.Join(service.projectRoot, projectName), &sync.Mutex{})
	lock := value.(*sync.Mutex)
	lock.Lock()
	return lock.Unlock
}

func (service *ComposeService) validateCandidate(ctx context.Context, candidate DeploymentCandidate) error {
	if err := os.MkdirAll(service.projectRoot, 0o755); err != nil {
		return err
	}
	stageDir, err := os.MkdirTemp(service.projectRoot, ".tradis-preflight-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stageDir)
	if err := writeCandidateFiles(stageDir, candidate); err != nil {
		return err
	}
	return service.runtime.ValidateConfig(ctx, stageDir, filepath.Join(stageDir, "docker-compose.yml"), service.candidateEnvironment(candidate))
}

// ResolveCandidateConfig asks native Compose for the evaluated configuration
// using the same staged files and environment as validation and execution.
// Callers must not persist or log this result because it can include dotenv.
func (service *ComposeService) ResolveCandidateConfig(ctx context.Context, candidate DeploymentCandidate) (string, error) {
	normalized, err := NormalizeDeploymentCandidate(candidate)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(service.projectRoot, 0755); err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp(service.projectRoot, ".tradis-preflight-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	if err := writeCandidateFiles(dir, normalized); err != nil {
		return "", err
	}
	var lines []string
	if err := service.runtime.Run(ctx, dir, service.candidateEnvironment(normalized), []string{"compose", "config", "--format", "json"}, func(line string) { lines = append(lines, line) }); err != nil {
		return "", err
	}
	result := strings.Join(lines, "\n")
	if !json.Valid([]byte(result)) {
		return "", errors.New("native Compose returned invalid configuration")
	}
	return result, nil
}

// composeEnvironment reserves PROJECT_ROOT for the deployment target. Compose
// expands process variables before .env, so this prevents an imported dotenv
// from silently redirecting ${PROJECT_ROOT} binds away from the configured host
// project root. The same environment is used for preflight and execution.
func (service *ComposeService) composeEnvironment() []string {
	hostRoot := strings.TrimSpace(service.hostProjectRoot)
	if hostRoot == "" {
		return nil
	}
	return []string{"PROJECT_ROOT=" + hostRoot}
}

func (service *ComposeService) materialize(projectDir string, candidate DeploymentCandidate) error {
	if err := os.MkdirAll(service.projectRoot, 0o755); err != nil {
		return err
	}
	if _, exists, err := composeProjectExists(projectDir); err != nil {
		return err
	} else if !exists {
		stageDir, err := os.MkdirTemp(service.projectRoot, ".tradis-deploy-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(stageDir)
		if err := writeCandidateFiles(stageDir, candidate); err != nil {
			return err
		}
		return os.Rename(stageDir, projectDir)
	}
	if err := os.MkdirAll(projectDir, 0o755); err != nil {
		return err
	}
	return writeCandidateFiles(projectDir, candidate)
}

func composeProjectExists(projectDir string) (hasCompose bool, exists bool, err error) {
	info, err := os.Stat(projectDir)
	if os.IsNotExist(err) {
		return false, false, nil
	}
	if err != nil {
		return false, false, err
	}
	if !info.IsDir() {
		return false, true, errors.New("project path is not a directory")
	}
	for _, name := range []string{"docker-compose.yml", "docker-compose.yaml", "compose.yml", "compose.yaml"} {
		fileInfo, statErr := os.Lstat(filepath.Join(projectDir, name))
		if os.IsNotExist(statErr) {
			continue
		}
		if statErr != nil {
			return false, true, statErr
		}
		if !fileInfo.Mode().IsRegular() {
			return false, true, fmt.Errorf("compose file is not a regular file: %s", name)
		}
		return true, true, nil
	}
	return false, true, nil
}

func writeCandidateFiles(projectDir string, candidate DeploymentCandidate) error {
	entries := append([]DeploymentFile{{Path: "docker-compose.yml", Content: candidate.ComposeYAML, Mode: 0o644}, {Path: ".env", Content: candidate.Dotenv, Mode: 0o600}}, candidate.Files...)
	sort.Slice(entries, func(i, j int) bool { return entries[i].Path < entries[j].Path })
	for _, entry := range entries {
		path, err := safeCandidateDestination(projectDir, entry.Path)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := writeCandidateFileAtomic(path, []byte(entry.Content), os.FileMode(entry.Mode)); err != nil {
			return err
		}
	}
	if candidate.IdempotencyKey != "" {
		owner, err := json.Marshal(deploymentOwnerReceipt{OwnerKey: candidate.IdempotencyKey, PinProjectName: candidate.Options.PinProjectName})
		if err != nil {
			return err
		}
		return writeCandidateFileAtomic(filepath.Join(projectDir, ".tradis-deployment-owner"), owner, 0o600)
	}
	return nil
}

func safeCandidateDestination(projectDir, filePath string) (string, error) {
	destination, err := ResolveWithinRoot(projectDir, filepath.FromSlash(filePath))
	if err != nil {
		return "", candidateInputError("extra file escapes project: " + err.Error())
	}
	return destination, nil
}

func writeCandidateFileAtomic(path string, content []byte, mode os.FileMode) error {
	temporary, err := os.CreateTemp(filepath.Dir(path), ".tradis-write-")
	if err != nil {
		return err
	}
	temporaryName := temporary.Name()
	defer os.Remove(temporaryName)
	if err := temporary.Chmod(mode); err != nil {
		_ = temporary.Close()
		return err
	}
	if _, err := temporary.Write(content); err != nil {
		_ = temporary.Close()
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	return os.Rename(temporaryName, path)
}
