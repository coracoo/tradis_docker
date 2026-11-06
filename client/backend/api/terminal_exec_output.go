package api

import (
	"context"
	"errors"
	"io"
	"sync"

	"github.com/docker/docker/pkg/stdcopy"
)

const maxExecOutputBytes = 1 << 20

// readExecOutput owns the attached connection from this point onward. Docker's
// hijacked reader does not observe the HTTP context after attach succeeds, so
// cancellation must close that connection to unblock even a silent process.
// Closing the attachment does not establish that the container process stopped.
func readExecOutput(ctx context.Context, reader io.Reader, closeAttachment func()) ([]byte, bool, error) {
	var closed sync.Once
	closeOnce := func() { closed.Do(closeAttachment) }
	stopOnCancel := context.AfterFunc(ctx, closeOnce)
	defer func() {
		stopOnCancel()
		// Also waits for a concurrent cancellation callback's close to finish.
		closeOnce()
	}()
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	var output execOutputBuffer
	_, err := stdcopy.StdCopy(&output, &output, newExecFrameReader(reader))
	if errors.Is(err, errExecOutputLimit) {
		err = nil
	}
	// Some readers report EOF rather than an error when closed. Cancellation is
	// still an incomplete observation, not a successful command result.
	if cause := ctx.Err(); cause != nil {
		err = cause
	}
	return output.Bytes(), output.truncated, err
}
