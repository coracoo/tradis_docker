package system

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
)

// LogEntry is shared by event production and the public/local bounded reader.
type LogEntry struct {
	ID        string `json:"id"`
	Type      string `json:"type"`
	TypeClass string `json:"typeClass"`
	Time      string `json:"time"`
	Message   string `json:"message"`
	Timestamp int64  `json:"timestamp"`
}

const (
	eventTailBudget  = 2 << 20
	eventTailBlock   = 32 << 10
	eventRecordLimit = 256 << 10
	eventResultLimit = 1000
)

var (
	errEventReadBudget = errors.New("event log read budget exceeded; result is partial")
	errEventRecordSize = errors.New("event log record exceeds size limit; result is partial")
	errEventRecordJSON = errors.New("event log contains malformed records; result is partial")
)

type eventLogSnapshot struct {
	file *os.File
	size int64
}

// Call while holding only the append/rotation lock. Open handles pin the files
// through rotation; recorded sizes exclude later appends. Parsing never holds
// the producer lock.
func openEventLogSnapshots(path string) ([]eventLogSnapshot, error) {
	var files []eventLogSnapshot
	for _, name := range []string{path, path + ".1"} {
		f, err := os.Open(name)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			closeEventLogSnapshots(files)
			return nil, fmt.Errorf("open event log: %w", err)
		}
		info, err := f.Stat()
		if err != nil || !info.Mode().IsRegular() {
			_ = f.Close()
			closeEventLogSnapshots(files)
			if err == nil {
				err = errors.New("event log is not a regular file")
			}
			return nil, err
		}
		files = append(files, eventLogSnapshot{f, info.Size()})
	}
	return files, nil
}
func closeEventLogSnapshots(files []eventLogSnapshot) {
	for _, f := range files {
		_ = f.file.Close()
	}
}

// Select the most recently appended records, not an unbounded global timestamp
// search. Sort that bounded selection newest timestamp first for display; ties
// keep reverse append order. limit and total bytes are both bounded.
func recentEventLogSnapshots(files []eventLogSnapshot, limit int) ([]LogEntry, error) {
	result := make([]LogEntry, 0)
	if limit <= 0 {
		return result, nil
	}
	limit = min(limit, eventResultLimit)
	budget := int64(eventTailBudget)
	var readErr error
	for _, snapshot := range files {
		entries, err := readEventTail(snapshot.file, snapshot.size, limit-len(result), &budget)
		result = append(result, entries...)
		readErr = errors.Join(readErr, err)
		if len(result) >= limit {
			break
		}
	}
	sort.SliceStable(result, func(i, j int) bool { return result[i].Timestamp > result[j].Timestamp })
	return result, readErr
}

// ReaderAt plus a captured size gives a finite snapshot without copying the
// whole log. Overlarge or malformed lines are skipped explicitly, not silently.
func readEventTail(r io.ReaderAt, size int64, limit int, budget *int64) ([]LogEntry, error) {
	result := make([]LogEntry, 0)
	if limit <= 0 || size == 0 {
		return result, nil
	}
	var carry []byte
	dropping := false
	var badJSON, oversized bool
	var ioErr error
	decode := func(line []byte) {
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			return
		}
		if len(line) > eventRecordLimit {
			oversized = true
			return
		}
		var entry LogEntry
		if err := json.Unmarshal(line, &entry); err != nil {
			badJSON = true
			return
		}
		result = append(result, entry)
	}
	offset := size
	for offset > 0 && len(result) < limit && *budget > 0 {
		n := min(int64(eventTailBlock), offset, *budget)
		offset -= n
		*budget -= n
		chunk := make([]byte, int(n))
		got, err := r.ReadAt(chunk, offset)
		if got != len(chunk) || err != nil {
			ioErr = fmt.Errorf("event log snapshot changed or read failed: %w", errors.Join(err, io.ErrUnexpectedEOF))
			break
		}
		if dropping {
			idx := bytes.LastIndexByte(chunk, '\n')
			if idx < 0 {
				continue
			}
			chunk = chunk[:idx]
			dropping = false
		}
		block := append(chunk, carry...)
		carry = nil
		end := len(block)
		for end > 0 && len(result) < limit {
			idx := bytes.LastIndexByte(block[:end], '\n')
			if idx < 0 {
				carry = bytes.Clone(block[:end])
				break
			}
			decode(block[idx+1 : end])
			end = idx
		}
		if len(carry) > eventRecordLimit {
			oversized = true
			carry = nil
			dropping = true
		}
	}
	if offset == 0 && !dropping && len(carry) > 0 && len(result) < limit {
		decode(carry)
	}
	if badJSON {
		ioErr = errors.Join(ioErr, errEventRecordJSON)
	}
	if oversized {
		ioErr = errors.Join(ioErr, errEventRecordSize)
	}
	if offset > 0 && len(result) < limit && *budget == 0 {
		ioErr = errors.Join(ioErr, errEventReadBudget)
	}
	return result, ioErr
}
