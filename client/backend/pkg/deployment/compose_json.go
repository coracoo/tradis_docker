package deployment

import (
	"bytes"
	"log/slog"
	"os/exec"
	"strings"
)

// ComposeCommandReturnsJSON identifies machine-readable runtime results. These
// commands must never combine stderr diagnostics with their stdout payload.
func ComposeCommandReturnsJSON(arguments []string) bool {
	return len(arguments) >= 3 && arguments[len(arguments)-2] == "--format" && arguments[len(arguments)-1] == "json"
}

// RunComposeJSONCommand preserves stdout for the result consumer and retains
// stderr as diagnostics. It uses os/exec's managed copies so command context
// cancellation and configured WaitDelay still govern both streams.
func RunComposeJSONCommand(command *exec.Cmd, onLine func(string)) error {
	var stdout bytes.Buffer
	var diagnostics commandDiagnostics
	redact := commandValueRedactor(command)
	stderr := &commandLineWriter{emit: func(line string) {
		if line = redact(line); line != "" {
			diagnostics.append(line)
		}
	}}
	command.Stdout, command.Stderr = &stdout, stderr
	err := command.Run()
	stderr.flush()
	diagnostic := diagnostics.text()
	if err != nil {
		return CommandOutputError(err, diagnostic)
	}
	if diagnostic != "" {
		slog.Warn("Compose command diagnostic", "stderr", diagnostic)
	}
	if onLine != nil {
		for _, line := range strings.Split(stdout.String(), "\n") {
			if line = strings.TrimSpace(line); line != "" {
				onLine(line)
			}
		}
	}
	return nil
}
