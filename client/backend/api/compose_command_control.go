package api

import (
	"context"
	"errors"
	"os/exec"
	"strings"

	"dockerpanel/backend/pkg/deployment"
)

// Optional, backend-owned execution hooks. Shared/manual Compose has no control
// by default; JSON, project files and process environment cannot create one.
type composeCommandRequest struct {
	directory   string
	arguments   []string
	environment []string
	stdin       string
}

type composeCommandControl struct {
	prepare func(context.Context, composeCommandRequest) (context.Context, composeCommandRequest, func(), error)
	failure func(context.Context, error) error
	finish  func(context.Context, string, any, string) (string, any, string)
}

type composeCommandControlContextKey struct{}

// A submitted native command can already have changed daemon state even when
// its client is canceled. Keep this evidence through cleanup error wrapping.
type composeCommandSubmittedError struct{ error }

func (err *composeCommandSubmittedError) Unwrap() error { return err.error }

func composeCommandWasSubmitted(err error) bool {
	var submitted *composeCommandSubmittedError
	return errors.As(err, &submitted)
}

func composeCommandControlFromContext(ctx context.Context) *composeCommandControl {
	if ctx == nil {
		return nil
	}
	control, _ := ctx.Value(composeCommandControlContextKey{}).(*composeCommandControl)
	return control
}

func composeCommandFailure(ctx context.Context, err error) error {
	if control := composeCommandControlFromContext(ctx); control != nil {
		return control.failure(ctx, err)
	}
	return err
}

func finishControlledComposeTask(ctx context.Context, status string, result any, errText string) (string, any, string) {
	if control := composeCommandControlFromContext(ctx); control != nil {
		return control.finish(ctx, status, result, errText)
	}
	return status, result, errText
}

func configuredDockerCommand(ctx context.Context, request composeCommandRequest) (*exec.Cmd, func(), error) {
	cleanup := func() {}
	control := composeCommandControlFromContext(ctx)
	if control != nil {
		var err error
		ctx, request, cleanup, err = control.prepare(ctx, request)
		if err != nil {
			return nil, nil, err
		}
	}
	command := exec.CommandContext(ctx, "docker", request.arguments...)
	command.Dir, command.Env = request.directory, request.environment
	if request.stdin != "" {
		command.Stdin = strings.NewReader(request.stdin)
	}
	cleanupChildren := configureCommandCancellation(command)
	release := cleanup
	cleanup = func() { cleanupChildren(); release() }
	return command, cleanup, nil
}

// Use os/exec's managed output-copy goroutines for controlled commands, so
// WaitDelay can close their pipes even when the parent exits before a plugin.
// Scanning StdoutPipe before calling Wait would bypass that bound entirely.
func runControlledCommandStreamLines(command *exec.Cmd, onLine func(string)) error {
	return deployment.RunComposeStreamCommand(command, onLine)
}
