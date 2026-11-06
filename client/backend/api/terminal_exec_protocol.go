package api

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
)

var errExecOutputLimit = errors.New("exec output limit reached")
var errExecFrameSize = errors.New("exec frame exceeds bounded decoder limit")

// StdCopy buffers entire Docker frames. Validate lengths before handing its
// decoder a header, and distinguish incomplete frames from a clean stream EOF.
// Demultiplexing itself remains Docker SDK stdcopy's responsibility.
type execFrameReader struct {
	reader           io.Reader
	header           [8]byte
	headerOffset     int
	payloadRemaining int64
}

func newExecFrameReader(reader io.Reader) *execFrameReader {
	return &execFrameReader{reader: reader, headerOffset: 8}
}
func (r *execFrameReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if r.headerOffset < 8 {
		n := copy(p, r.header[r.headerOffset:])
		r.headerOffset += n
		return n, nil
	}
	if r.payloadRemaining > 0 {
		n, err := r.reader.Read(p[:min(int64(len(p)), r.payloadRemaining)])
		r.payloadRemaining -= int64(n)
		if err == io.EOF {
			if r.payloadRemaining > 0 {
				err = io.ErrUnexpectedEOF
			} else if n > 0 {
				err = nil
			}
		}
		return n, err
	}
	n, err := io.ReadFull(r.reader, r.header[:])
	if err != nil {
		if n > 0 && err == io.EOF {
			err = io.ErrUnexpectedEOF
		}
		return 0, err
	}
	if r.header[0] > 3 || r.header[1] != 0 || r.header[2] != 0 || r.header[3] != 0 {
		return 0, errors.New("invalid Docker exec stream header")
	}
	length := int64(binary.BigEndian.Uint32(r.header[4:]))
	if length > maxExecOutputBytes+1 {
		return 0, errExecFrameSize
	}
	r.payloadRemaining = length
	r.headerOffset = 0
	n = copy(p, r.header[:])
	r.headerOffset = n
	return n, nil
}

type execOutputBuffer struct {
	bytes.Buffer
	truncated bool
}

func (b *execOutputBuffer) Write(p []byte) (int, error) {
	remaining := maxExecOutputBytes - b.Len()
	if len(p) > remaining {
		n, _ := b.Buffer.Write(p[:remaining])
		b.truncated = true
		return n, errExecOutputLimit
	}
	return b.Buffer.Write(p)
}

type execCompletion struct {
	Status               string `json:"status"`
	ExitCode             *int   `json:"exit_code"`
	ExecutionMayContinue bool   `json:"execution_may_continue"`
}

func observedExecCompletion(running bool, exitCode int, err error) execCompletion {
	if err != nil {
		return execCompletion{Status: "unknown", ExecutionMayContinue: true}
	}
	if running {
		return execCompletion{Status: "running", ExecutionMayContinue: true}
	}
	status := "completed"
	if exitCode != 0 {
		status = "failed"
	}
	return execCompletion{Status: status, ExitCode: &exitCode}
}
