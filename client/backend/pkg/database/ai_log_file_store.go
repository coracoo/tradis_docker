package database

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
	"unicode/utf8"
)

// AILogRecord is the logical local diagnostic, independent of its storage.
type AILogRecord struct {
	ID                             int64
	Scope, Level, Message, Details sql.NullString
	CreatedAt                      time.Time
	// Legacy usage reads the original SQL text, which can intentionally be an
	// invalid or missing timestamp fact even when SQLite decoded a time.Time.
	usageCreatedAt *sql.NullString
}

// The flat wire format keeps null distinct from empty. seq is the global SQL ID.
type aiLogWire struct {
	Seq            int64           `json:"seq"`
	Scope          *string         `json:"scope"`
	Level          *string         `json:"level"`
	Message        *string         `json:"message"`
	CreatedAt      string          `json:"createdAt"`
	Details        *string         `json:"details"`
	UsageCreatedAt json.RawMessage `json:"usageCreatedAt,omitempty"`
}

func aiWire(r AILogRecord) aiLogWire {
	ptr := func(s sql.NullString) *string {
		if !s.Valid {
			return nil
		}
		return &s.String
	}
	var usageTime json.RawMessage
	if r.usageCreatedAt != nil {
		usageTime, _ = json.Marshal(ptr(*r.usageCreatedAt))
	}
	return aiLogWire{r.ID, ptr(r.Scope), ptr(r.Level), ptr(r.Message), r.CreatedAt.Format(time.RFC3339Nano), ptr(r.Details), usageTime}
}

func aiLogUsageTime(r AILogRecord) string {
	if r.usageCreatedAt != nil {
		return r.usageCreatedAt.String
	}
	return r.CreatedAt.Format(time.RFC3339Nano)
}

// AILogQueryer may be a DB or an already opened read snapshot.
type AILogQueryer interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}
type AILogReader struct{ path string }

type aiLogAppendState struct {
	info      os.FileInfo
	high, end int64
	newline   bool
}

// Only successfully synced appends populate this cache. It is an optimization,
// never an authority: metadata changes and resets rebuild it from the file.
var aiLogAppendStates sync.Map // path -> aiLogAppendState

// Resolve before BeginTx: PRAGMA must not wait for a connection held by the caller.
func NewAILogReader(ctx context.Context, source *sql.DB) (*AILogReader, error) {
	if source == nil {
		return nil, fmt.Errorf("database unavailable")
	}
	root := strings.TrimSpace(os.Getenv(logStoreRootEnv))
	if root != "" {
		if !filepath.IsAbs(root) {
			return nil, fmt.Errorf("%s must be absolute", logStoreRootEnv)
		}
	} else {
		rows, err := source.QueryContext(ctx, `PRAGMA database_list`)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var seq int
			var name, file string
			if err := rows.Scan(&seq, &name, &file); err != nil {
				return nil, err
			}
			if name == "main" && file != "" {
				root = filepath.Join(filepath.Dir(file), logStoreDirName)
			}
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
		// In-memory supplied databases have no file history.
		if root == "" {
			return &AILogReader{}, nil
		}
	}
	return &AILogReader{path: filepath.Join(root, "ai", "all.jsonl")}, nil
}

func (r *AILogReader) append(ctx context.Context, source *sql.DB, record AILogRecord) error {
	if r.path == "" {
		return fmt.Errorf("AI log file root unavailable")
	}
	unlock := lockLogFile(r.path)
	defer unlock()
	committed := false
	defer func() {
		if !committed {
			aiLogAppendStates.Delete(r.path)
		}
	}()
	var high int64
	if err := source.QueryRowContext(ctx, `SELECT COALESCE(MAX(id),0) FROM ai_logs`).Scan(&high); err != nil {
		return err
	}
	var hasSequence int
	if err := source.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE name='sqlite_sequence'`).Scan(&hasSequence); err != nil {
		return err
	}
	if hasSequence > 0 {
		var seq int64
		if err := source.QueryRowContext(ctx, `SELECT COALESCE(MAX(seq),0) FROM sqlite_sequence WHERE name='ai_logs'`).Scan(&seq); err != nil {
			return err
		}
		if seq > high {
			high = seq
		}
	}
	info, err := os.Stat(r.path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	var state aiLogAppendState
	known := false
	if cached, ok := aiLogAppendStates.Load(r.path); ok && err == nil {
		candidate := cached.(aiLogAppendState)
		if os.SameFile(candidate.info, info) && candidate.info.Size() == info.Size() && candidate.info.ModTime().Equal(info.ModTime()) {
			state = candidate
			known = true
		}
	}
	if !known {
		state.end, state.newline, err = r.scan(ctx, 0, func(v AILogRecord, _ bool) error {
			if v.ID > state.high {
				state.high = v.ID
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	if state.high > high {
		high = state.high
	}
	if high == math.MaxInt64 {
		return fmt.Errorf("AI log ID exhausted")
	}
	record.ID = high + 1
	raw, err := json.Marshal(aiWire(record))
	if err != nil {
		return err
	}
	if !known {
		if err = ensureLogDirectory(filepath.Dir(r.path)); err != nil {
			return err
		}
	}
	file, err := os.OpenFile(r.path, os.O_CREATE|os.O_RDWR, 0644)
	if err != nil {
		return err
	}
	defer file.Close()
	// scan returns the end of the last valid record, excluding an interrupted tail.
	if err = file.Truncate(state.end); err != nil {
		return err
	}
	if _, err = file.Seek(state.end, io.SeekStart); err != nil {
		return err
	}
	if state.end > 0 && !state.newline {
		if _, err = file.Write([]byte{'\n'}); err != nil {
			return err
		}
	}
	if _, err = file.Write(append(raw, '\n')); err != nil {
		return err
	}
	if err = file.Sync(); err != nil {
		return err
	}
	if err = syncLogDirectory(filepath.Dir(r.path)); err != nil {
		return err
	}
	info, err = file.Stat()
	if err != nil {
		return err
	}
	aiLogAppendStates.Store(r.path, aiLogAppendState{info: info, high: record.ID, end: info.Size(), newline: true})
	committed = true
	return nil
}

// scan holds only one record at a time. capBytes < 0 reads complete diagnostics;
// bounded callers never materialize an entire JSON string. Readers never repair.
func (r *AILogReader) scan(ctx context.Context, capBytes int, visit func(AILogRecord, bool) error) (int64, bool, error) {
	if err := ctx.Err(); err != nil {
		return 0, false, err
	}
	if r.path == "" {
		return 0, false, nil
	}
	f, err := os.Open(r.path)
	if errors.Is(err, os.ErrNotExist) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	defer f.Close()
	return scanAILogFile(ctx, f, capBytes, func(v AILogRecord, truncated bool, _, _ int64) error { return visit(v, truncated) })
}

func scanAILogFile(ctx context.Context, f *os.File, capBytes int, visit func(AILogRecord, bool, int64, int64) error) (int64, bool, error) {
	br := bufio.NewReaderSize(f, 64<<10)
	decoderReader := bufio.NewReaderSize(strings.NewReader(""), 32<<10)
	var offset, end int64
	newline := false
	for {
		if err := ctx.Err(); err != nil {
			return end, newline, err
		}
		// Fixed-size line framing provides bounded memory even for multi-MiB bodies.
		start := offset
		for {
			chunk, e := br.ReadSlice('\n')
			offset += int64(len(chunk))
			if e == bufio.ErrBufferFull {
				if err := ctx.Err(); err != nil {
					return end, newline, err
				}
				continue
			}
			if e != nil && e != io.EOF {
				return end, newline, e
			}
			break
		}
		if offset == start {
			return end, newline, nil
		}
		last := []byte{0}
		if _, err := f.ReadAt(last, offset-1); err != nil {
			return end, newline, err
		}
		terminated := last[0] == '\n'
		section := io.NewSectionReader(f, start, offset-start)
		decoderReader.Reset(section)
		rec, truncated, parseErr := parseAILog(ctx, decoderReader, capBytes)
		if parseErr != nil {
			if ctx.Err() != nil {
				return end, newline, ctx.Err()
			}
			if !terminated {
				return end, newline, nil
			}
			return end, newline, fmt.Errorf("AI log damaged at offset %d: %w", start, parseErr)
		}
		if err := visit(rec, truncated, start, offset-start); err != nil {
			return end, newline, err
		}
		end = offset
		newline = terminated
	}
}

// A small schema-specific decoder consumes strings incrementally. encoding/json's
// Decoder.Token/Decode allocate entire strings, which would defeat usage bounds.
type aiLogParser struct {
	r   *bufio.Reader
	ctx context.Context
	n   int
}

func (p *aiLogParser) byte() (byte, error) {
	p.n++
	if p.n%4096 == 0 {
		if err := p.ctx.Err(); err != nil {
			return 0, err
		}
	}
	return p.r.ReadByte()
}
func (p *aiLogParser) nonspace() (byte, error) {
	for {
		b, e := p.byte()
		if e != nil {
			return b, e
		}
		if b != ' ' && b != '\r' && b != '\n' && b != '\t' {
			return b, nil
		}
	}
}
func (p *aiLogParser) expect(w byte) error {
	b, e := p.nonspace()
	if e != nil {
		return e
	}
	if b != w {
		return fmt.Errorf("expected %q", w)
	}
	return nil
}
func (p *aiLogParser) hexRune() (rune, error) {
	var a [4]byte
	for i := range a {
		b, e := p.byte()
		if e != nil {
			return 0, e
		}
		a[i] = b
	}
	n, e := strconv.ParseUint(string(a[:]), 16, 16)
	return rune(n), e
}
func (p *aiLogParser) str(capBytes int) (string, bool, error) {
	var out strings.Builder
	truncated := false
	add := func(s string) {
		if capBytes < 0 {
			out.WriteString(s)
		} else {
			left := capBytes - out.Len()
			if len(s) > left {
				truncated = true
				s = s[:left]
			}
			out.WriteString(s)
		}
	}
	for {
		b, e := p.byte()
		if e != nil {
			return "", false, e
		}
		if b == '"' {
			return out.String(), truncated, nil
		}
		if b < 0x20 {
			return "", false, fmt.Errorf("control in string")
		}
		if b != '\\' {
			add(string([]byte{b}))
			continue
		}
		b, e = p.byte()
		if e != nil {
			return "", false, e
		}
		switch b {
		case '"', '\\', '/':
			add(string(b))
		case 'b':
			add("\b")
		case 'f':
			add("\f")
		case 'n':
			add("\n")
		case 'r':
			add("\r")
		case 't':
			add("\t")
		case 'u':
			u, e := p.hexRune()
			if e != nil {
				return "", false, e
			}
			if utf16.IsSurrogate(u) {
				peek, _ := p.r.Peek(6)
				if u >= 0xD800 && u <= 0xDBFF && len(peek) == 6 && peek[0] == '\\' && peek[1] == 'u' {
					v, e := strconv.ParseUint(string(peek[2:]), 16, 16)
					if e == nil && v >= 0xDC00 && v <= 0xDFFF {
						for i := 0; i < 6; i++ {
							_, _ = p.byte()
						}
						u = utf16.DecodeRune(u, rune(v))
					} else {
						u = utf8.RuneError
					}
				} else {
					u = utf8.RuneError
				}
			}
			add(string(u))
		default:
			return "", false, fmt.Errorf("invalid escape")
		}
	}
}
func parseAILog(ctx context.Context, input io.Reader, capBytes int) (AILogRecord, bool, error) {
	p := aiLogParser{r: bufio.NewReaderSize(input, 32<<10), ctx: ctx}
	var rec AILogRecord
	truncated := false
	if e := p.expect('{'); e != nil {
		return rec, false, e
	}
	seen := map[string]bool{}
	for {
		if e := p.expect('"'); e != nil {
			return rec, false, e
		}
		key, over, e := p.str(16)
		if e != nil || over {
			return rec, false, fmt.Errorf("invalid field name")
		}
		if seen[key] {
			return rec, false, fmt.Errorf("duplicate field %s", key)
		}
		seen[key] = true
		if e = p.expect(':'); e != nil {
			return rec, false, e
		}
		if key == "seq" {
			var n strings.Builder
			for {
				b, e := p.byte()
				if e != nil {
					return rec, false, e
				}
				if b == ',' || b == '}' {
					_ = p.r.UnreadByte()
					break
				}
				if n.Len() > 24 {
					return rec, false, fmt.Errorf("invalid seq")
				}
				n.WriteByte(b)
			}
			number := strings.Trim(n.String(), " \t\r\n")
			if len(number) == 0 || number[0] < '1' || number[0] > '9' {
				return rec, false, fmt.Errorf("invalid seq")
			}
			for _, b := range number {
				if b < '0' || b > '9' {
					return rec, false, fmt.Errorf("invalid seq")
				}
			}
			rec.ID, e = strconv.ParseInt(number, 10, 64)
			if e != nil || rec.ID <= 0 {
				return rec, false, fmt.Errorf("invalid seq")
			}
		} else {
			limit := capBytes
			if key != "details" && capBytes >= 0 {
				limit = 256
			}
			if key == "usageCreatedAt" && capBytes >= 0 {
				limit = 64
			}
			b, e := p.nonspace()
			if e != nil {
				return rec, false, e
			}
			var value sql.NullString
			var over bool
			if b == 'n' {
				for _, w := range []byte("ull") {
					v, e := p.byte()
					if e != nil || v != w {
						return rec, false, fmt.Errorf("invalid null")
					}
				}
			} else if b == '"' {
				value.String, over, e = p.str(limit)
				if e != nil {
					return rec, false, e
				}
				value.Valid = true
			} else {
				return rec, false, fmt.Errorf("invalid string")
			}
			switch key {
			case "scope":
				if !over {
					rec.Scope = value
				}
			case "level":
				rec.Level = value
			case "message":
				if !over {
					rec.Message = value
				}
			case "details":
				rec.Details = value
				truncated = over
			case "createdAt":
				if !value.Valid || over {
					return rec, false, fmt.Errorf("invalid time")
				}
				rec.CreatedAt, e = time.Parse(time.RFC3339Nano, value.String)
				if e != nil {
					return rec, false, e
				}
			case "usageCreatedAt":
				if over {
					value.String = ""
				}
				rec.usageCreatedAt = &value
			default:
				return rec, false, fmt.Errorf("unknown field %s", key)
			}
		}
		b, e := p.nonspace()
		if e != nil {
			return rec, false, e
		}
		if b == '}' {
			break
		}
		if b != ',' {
			return rec, false, fmt.Errorf("invalid separator")
		}
	}
	for _, key := range []string{"seq", "scope", "level", "message", "details", "createdAt"} {
		if !seen[key] {
			return rec, false, fmt.Errorf("incomplete record")
		}
	}
	if _, e := p.nonspace(); e != io.EOF {
		return rec, false, fmt.Errorf("trailing data")
	}
	return rec, truncated, nil
}

func scanAILogSQL(rows *sql.Rows) (AILogRecord, error) {
	var r AILogRecord
	var stamp sql.NullTime
	err := rows.Scan(&r.ID, &r.Scope, &r.Level, &r.Message, &r.Details, &stamp)
	r.CreatedAt = stamp.Time
	return r, err
}

// ReadTail applies visibility before limiting. SQL is read first so migration
// cannot open a visibility gap; file records replace SQL IDs even when hidden.
func (r *AILogReader) ReadTail(ctx context.Context, q AILogQueryer, limit int, accept func(AILogRecord) bool) ([]AILogRecord, error) {
	if limit <= 0 {
		return []AILogRecord{}, nil
	}
	// Keep SQL candidates separate until every file ID has invalidated its SQL copy.
	// SQL is streamed in descending batches; only the final visible window is retained.
	result := make([]AILogRecord, 0, limit)
	before := int64(math.MaxInt64)
	for len(result) < limit {
		selected := map[int64]AILogRecord{}
		add := func(v AILogRecord) {
			if v.ID > before {
				return
			}
			selected[v.ID] = v
			if len(selected) > limit {
				var low int64 = math.MaxInt64
				for id := range selected {
					if id < low {
						low = id
					}
				}
				delete(selected, low)
			}
		}
		rows, err := q.QueryContext(ctx, `SELECT id,scope,level,message,details,created_at FROM ai_logs WHERE id<=? ORDER BY id DESC LIMIT ?`, before, limit)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			v, e := scanAILogSQL(rows)
			if e != nil {
				rows.Close()
				return nil, e
			}
			add(v)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, err
		}
		_, _, err = r.scan(ctx, -1, func(v AILogRecord, _ bool) error { add(v); return nil })
		if err != nil {
			return nil, err
		}
		window := make([]AILogRecord, 0, len(selected))
		for _, v := range selected {
			window = append(window, v)
		}
		sort.Slice(window, func(i, j int) bool { return window[i].ID > window[j].ID })
		for _, v := range window {
			before = v.ID - 1
			if accept == nil || accept(v) {
				result = append(result, v)
				if len(result) == limit {
					return result, nil
				}
			}
		}
		if len(window) < limit || before <= 0 {
			break
		}
	}
	return result, nil
}

// AILogUsageProjection contains only the bounded diagnostic prefix required by usage.
type AILogUsageProjection struct {
	ID        int64
	Eligible  bool
	RawPrefix []byte
	Truncated bool
	CreatedAt string
}

func (r *AILogReader) ReadUsageAfter(ctx context.Context, q AILogQueryer, after int64, limit, maxBytes int) ([]AILogUsageProjection, error) {
	if limit <= 0 || maxBytes < 0 {
		return nil, fmt.Errorf("invalid AI usage window")
	}
	selected := map[int64]AILogUsageProjection{}
	type location struct{ start, length int64 }
	locations := map[int64]location{}
	add := func(v AILogUsageProjection) {
		if v.ID <= after {
			return
		}
		selected[v.ID] = v
		if len(selected) > limit {
			var high int64
			for id := range selected {
				if id > high {
					high = id
				}
			}
			delete(selected, high)
			delete(locations, high)
		}
	}
	rows, err := q.QueryContext(ctx, `SELECT id,COALESCE(scope='agent' AND message='adk_model_done',0),CASE WHEN scope='agent' AND message='adk_model_done' THEN substr(CAST(COALESCE(details,'') AS BLOB),1,?) ELSE X'' END,CASE WHEN scope='agent' AND message='adk_model_done' THEN length(CAST(COALESCE(details,'') AS BLOB))>? ELSE 0 END,CASE WHEN length(CAST(COALESCE(created_at,'') AS BLOB))<=64 THEN COALESCE(created_at,'') ELSE '' END FROM ai_logs WHERE id>? ORDER BY id ASC LIMIT ?`, maxBytes, maxBytes, after, limit)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var v AILogUsageProjection
		if err := rows.Scan(&v.ID, &v.Eligible, &v.RawPrefix, &v.Truncated, &v.CreatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		add(v)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if r.path != "" {
		file, err := os.Open(r.path)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		if err == nil {
			defer file.Close()
			// First pass retains only IDs/offsets. Keep this descriptor open through
			// projection so a concurrent migration rename cannot invalidate offsets.
			_, _, err = scanAILogFile(ctx, file, 0, func(v AILogRecord, _ bool, start, length int64) error {
				if v.ID <= after {
					return nil
				}
				locations[v.ID] = location{start, length}
				add(AILogUsageProjection{ID: v.ID, Eligible: v.Scope.Valid && v.Scope.String == "agent" && v.Message.Valid && v.Message.String == "adk_model_done", CreatedAt: aiLogUsageTime(v)})
				return nil
			})
			if err != nil {
				return nil, err
			}
			for id, loc := range locations {
				p, ok := selected[id]
				if !ok || !p.Eligible {
					continue
				}
				v, truncated, err := parseAILog(ctx, io.NewSectionReader(file, loc.start, loc.length), maxBytes)
				if err != nil {
					return nil, err
				}
				p.RawPrefix = []byte(v.Details.String)
				p.Truncated = truncated
				selected[id] = p
			}
		}
	}
	out := make([]AILogUsageProjection, 0, len(selected))
	for _, v := range selected {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}
