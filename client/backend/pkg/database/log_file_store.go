package database

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// 阶段 6：运维日志（task_logs / deployment_job_steps / ai_logs）改存文件。
//
// 布局：data/logs/<kind>/<scope>/<id>.jsonl，每行一条完整记录，按 seq 递增
// 追加。写入是「文件先、DB 索引状态后」，读取先文件、再合并 DB 里的存量行，
// 因此迁移可以在服务运行时分批进行而不丢历史。
//
// 首版只搬迁不轮转：不引入 TTL、不截断、不压缩。
// AI 日志使用 ai_log_file_store.go 的全局 ai/all.jsonl、SQL 快照优先读取
// 和有界 usage 投影；不受下列 task/job 单行大小上限约束。

const (
	logStoreDirName = "logs"
	// logFileMaxLineBytes 与 harness 文件一致的单行上限。
	logFileMaxLineBytes   = 8 << 20
	taskLogKind           = "tasks"
	deploymentJobStepKind = "deployment-jobs"
)

// deploymentJobStepFileRecord 是 data/logs/deployment-jobs 下每行的形状。
type deploymentJobStepFileRecord struct {
	Seq         int64  `json:"seq"`
	Type        string `json:"type"`
	Stage       string `json:"stage"`
	Message     string `json:"message"`
	PayloadJSON string `json:"payload,omitempty"`
	ErrorCode   string `json:"errorCode,omitempty"`
	CreatedAt   string `json:"createdAt"`
}

// taskLogFileRecord 是 data/logs/tasks 下每行的形状。
type taskLogFileRecord struct {
	Seq     int64  `json:"seq"`
	Time    string `json:"time"`
	Type    string `json:"type"`
	Message string `json:"message"`
}

// 测试通过 TRADIS_LOG_FILE_ROOT 指到独立目录。
const logStoreRootEnv = "TRADIS_LOG_FILE_ROOT"

var logFileLocks sync.Map   // path -> *sync.Mutex
var logFileLastSeq sync.Map // path -> int64

// Filesystem synchronization boundary shared by log append and publication.
var syncLogDirectory = syncDirectory

// ensureLogDirectory persists every parent entry, including entries left by a
// previous failed attempt. Existence alone is not proof that mkdir was synced.
// The filesystem root is the durable anchor; walking from it also handles an
// arbitrary nested root override without trusting an unsynced existing parent.
// Callers still sync the leaf after file creation/rename. AI warm appends can
// reuse their successfully synced file state and avoid this cold-path work.
func ensureLogDirectory(path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(abs, 0755); err != nil {
		return err
	}
	var parents []string
	for parent := filepath.Dir(abs); ; parent = filepath.Dir(parent) {
		parents = append(parents, parent)
		if filepath.Dir(parent) == parent {
			break
		}
	}
	for i := len(parents) - 1; i >= 0; i-- {
		if err := syncLogDirectory(parents[i]); err != nil {
			return fmt.Errorf("persist log directory parent %s: %w", parents[i], err)
		}
	}
	return nil
}

func logStoreRoot() (string, error) {
	if override := strings.TrimSpace(os.Getenv(logStoreRootEnv)); override != "" {
		if !filepath.IsAbs(override) {
			return "", fmt.Errorf("%s 必须是绝对路径", logStoreRootEnv)
		}
		return override, nil
	}
	if db == nil {
		return "", fmt.Errorf("数据库连接未初始化")
	}
	row := db.QueryRow(`PRAGMA database_list`)
	var seq int
	var name, file string
	if err := row.Scan(&seq, &name, &file); err != nil {
		return "", err
	}
	if file == "" {
		return "", fmt.Errorf("无法定位数据库文件路径")
	}
	return filepath.Join(filepath.Dir(file), logStoreDirName), nil
}

// logSafeName 把任意标识变成安全的文件名片段；发生替换时追加原始值的
// 短哈希，避免 "a/b" 与 "a?b" 这类不同标识落到同一文件。
func logSafeName(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", fmt.Errorf("日志标识不能为空")
	}
	var builder strings.Builder
	changed := false
	for _, r := range value {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			builder.WriteRune(r)
		default:
			builder.WriteByte('_')
			changed = true
		}
	}
	cleaned := builder.String()
	if len(cleaned) > 96 {
		cleaned = cleaned[:96]
		changed = true
	}
	if !changed {
		return cleaned, nil
	}
	sum := sha256.Sum256([]byte(value))
	return cleaned + "-" + hex.EncodeToString(sum[:6]), nil
}

// logFilePath 解析 <root>/<kind>/<scope>/<id>.jsonl；scope 为空时省略一层。
func logFilePath(kind, scope, id string) (string, error) {
	root, err := logStoreRoot()
	if err != nil {
		return "", err
	}
	name, err := logSafeName(id)
	if err != nil {
		return "", err
	}
	parts := []string{root, strings.TrimSpace(kind)}
	if scope = strings.TrimSpace(scope); scope != "" {
		safeScope, err := logSafeName(scope)
		if err != nil {
			return "", err
		}
		parts = append(parts, safeScope)
	}
	return filepath.Join(append(parts, name+".jsonl")...), nil
}

func lockLogFile(path string) func() {
	lock, _ := logFileLocks.LoadOrStore(path, &sync.Mutex{})
	mutex := lock.(*sync.Mutex)
	mutex.Lock()
	return mutex.Unlock
}

// readLogLines 逐行解析 JSONL；末尾不完整行（崩溃半行）被跳过，中间损坏行
// 返回错误，不让坏数据静默通过。
func readLogLines[T any](path string) ([]T, error) {
	file, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	reader := bufio.NewReaderSize(file, 1<<20)
	out := make([]T, 0, 64)
	for {
		line, readErr := reader.ReadBytes('\n')
		trimmed := strings.TrimSpace(string(line))
		if len(trimmed) > 0 {
			var record T
			if err := json.Unmarshal([]byte(trimmed), &record); err != nil {
				if errors.Is(readErr, io.EOF) {
					break // 崩溃半行
				}
				return nil, fmt.Errorf("日志文件 %s 存在损坏行: %w", filepath.Base(path), err)
			}
			out = append(out, record)
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			return nil, readErr
		}
	}
	return out, nil
}

// logFileHasSeq 判断文件里是否已有该 seq（对应 SQL 的 INSERT OR IGNORE）。
func logFileHasSeq[T any](path string, seq int64, seqOf func(T) int64) (bool, error) {
	records, err := readLogLines[T](path)
	if err != nil {
		return false, err
	}
	for _, record := range records {
		if seqOf(record) == seq {
			return true, nil
		}
	}
	return false, nil
}

// appendLogLine 追加一行。seq 已存在时跳过并返回 false，等价于
// INSERT OR IGNORE；单次 Write 保证并发下不会写出半行。
func appendLogLine[T any](path string, seq int64, record T, seqOf func(T) int64) (bool, error) {
	unlock := lockLogFile(path)
	defer unlock()
	last, known, err := cachedLastLogSeq(path)
	if err != nil {
		return false, err
	}
	if known && seq <= last {
		if seq == last {
			return false, nil
		}
		exists, err := logFileHasSeq[T](path, seq, seqOf)
		if err != nil {
			return false, err
		}
		if exists {
			return false, nil
		}
	}
	if err := writeLogLineLocked(path, seq, record, last, known); err != nil {
		return false, err
	}
	return true, nil
}

// appendLogLineAuto 在文件锁内用「文件最大 seq」和调用方给出的基线算出新
// seq 再追加，供需要自增序号的日志使用（对应 SQL 的 MAX(seq)+1）。
func appendLogLineAuto[T any](path string, baseline int64, build func(seq int64) T, seqOf func(T) int64) (T, error) {
	var zero T
	unlock := lockLogFile(path)
	defer unlock()
	last, known, err := cachedLastLogSeq(path)
	if err != nil {
		return zero, err
	}
	next := last
	if baseline > next {
		next = baseline
	}
	next++
	record := build(next)
	if err := writeLogLineLocked(path, next, record, last, known); err != nil {
		return zero, err
	}
	return record, nil
}

// writeLogLineLocked 在已持有锁的前提下写一行并更新 seq 缓存。
func writeLogLineLocked[T any](path string, seq int64, record T, last int64, known bool) error {
	raw, err := json.Marshal(record)
	if err != nil {
		return err
	}
	if len(raw)+1 > logFileMaxLineBytes {
		return fmt.Errorf("日志记录超过单行上限")
	}
	raw = append(raw, '\n')
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := repairJSONLTrailingRecord(path); err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	if _, err := file.Write(raw); err != nil {
		return err
	}
	if err := file.Sync(); err != nil {
		return err
	}
	if seq > last || !known {
		logFileLastSeq.Store(path, seq)
	}
	return nil
}

// Caller holds the file/run append lock. Remove only an invalid unterminated
// trailing record; a valid final JSON value needs a separator before appending.
func repairJSONLTrailingRecord(path string) error {
	file, err := os.OpenFile(path, os.O_RDWR, 0)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || info.Size() == 0 {
		return err
	}
	size := info.Size()
	last := []byte{0}
	if _, err := file.ReadAt(last, size-1); err != nil {
		return err
	}
	if last[0] == '\n' {
		return nil
	}
	start := size - logFileMaxLineBytes
	if start < 0 {
		start = 0
	}
	tail := make([]byte, size-start)
	if _, err := file.ReadAt(tail, start); err != nil {
		return err
	}
	boundary := bytes.LastIndexByte(tail, '\n') + 1
	if boundary == 0 && start > 0 {
		return fmt.Errorf("JSONL trailing record exceeds limit: %s", filepath.Base(path))
	}
	if json.Valid(bytes.TrimSpace(tail[boundary:])) {
		_, err = file.WriteAt([]byte{'\n'}, size)
	} else {
		err = file.Truncate(start + int64(boundary))
	}
	if err != nil {
		return err
	}
	return file.Sync()
}

// cachedLastLogSeq 首次访问某个文件时读一遍拿到最大 seq 并缓存；文件只由
// 本进程追加，缓存不会过期。
func cachedLastLogSeq(path string) (int64, bool, error) {
	if cached, ok := logFileLastSeq.Load(path); ok {
		return cached.(int64), true, nil
	}
	records, err := readLogLines[logSeqRecord](path)
	if err != nil {
		return 0, false, err
	}
	var last int64
	for _, record := range records {
		if record.Seq > last {
			last = record.Seq
		}
	}
	logFileLastSeq.Store(path, last)
	return last, len(records) > 0, nil
}

// logSeqRecord 只用于探测文件里已有的最大 seq。
type logSeqRecord struct {
	Seq int64 `json:"seq"`
}

// ResetLogStoreCache 清除文件 seq 缓存（迁移/测试在外部改文件后调用）。
func ResetLogStoreCache() {
	aiLogAppendStates.Clear()
	logFileLastSeq.Range(func(key, _ any) bool {
		logFileLastSeq.Delete(key)
		return true
	})
}
