package database

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
)

// 阶段 6 存量迁移：把 task_logs / deployment_job_steps / ai_logs 的既有行导出到
// data/logs 下的 JSONL，逐条回读对账，通过后才删除对应 DB 行。
//
// task/job 沿用 seq 窗口删除；AI 只删除字段未变化的精确快照 ID。
// 导出合并已有文件并回读校验，可重复执行；AI 内容冲突保留 SQL 来源。

// OpsLogMigrationStats 是一次运维日志迁移的规模。
type OpsLogMigrationStats struct {
	Tasks      int   `json:"tasks"`
	TaskLogs   int   `json:"taskLogs"`
	Jobs       int   `json:"jobs"`
	JobSteps   int   `json:"jobSteps"`
	AILogs     int   `json:"aiLogs"`
	Bytes      int64 `json:"bytes"`
	Applied    bool  `json:"applied"`
	SkippedErr int   `json:"skippedErrors"`
}

// MigrateOpsLogsToFiles 导出并（可选）删除运维日志的 DB 行。
func MigrateOpsLogsToFiles(apply bool) (OpsLogMigrationStats, error) {
	stats := OpsLogMigrationStats{Applied: apply}
	if db == nil {
		return stats, fmt.Errorf("数据库连接未初始化")
	}
	if err := migrateTaskLogs(apply, &stats); err != nil {
		return stats, err
	}
	if err := migrateDeploymentJobSteps(apply, &stats); err != nil {
		return stats, err
	}
	if err := migrateAILogs(apply, &stats); err != nil {
		return stats, err
	}
	return stats, nil
}

type taskLogGroup struct {
	environmentID string
	taskID        string
	records       []taskLogFileRecord
}

func migrateTaskLogs(apply bool, stats *OpsLogMigrationStats) error {
	rows, err := db.Query(`
		SELECT task_id, environment_id, seq, COALESCE(time, ''), COALESCE(type, ''), COALESCE(message, '')
		FROM task_logs ORDER BY environment_id, task_id, seq`)
	if err != nil {
		return err
	}
	groups := make([]taskLogGroup, 0, 256)
	var current taskLogGroup
	flush := func() {
		if len(current.records) > 0 {
			groups = append(groups, current)
		}
		current = taskLogGroup{}
	}
	for rows.Next() {
		var taskID, environmentID, at, logType, message string
		var seq int64
		if err := rows.Scan(&taskID, &environmentID, &seq, &at, &logType, &message); err != nil {
			_ = rows.Close()
			return err
		}
		if current.taskID != taskID || current.environmentID != environmentID {
			flush()
			current = taskLogGroup{environmentID: environmentID, taskID: taskID}
		}
		current.records = append(current.records, taskLogFileRecord{Seq: seq, Time: at, Type: logType, Message: message})
	}
	err = rows.Err()
	_ = rows.Close()
	if err != nil {
		return err
	}
	flush()

	for _, group := range groups {
		path, err := logFilePath(taskLogKind, group.environmentID, group.taskID)
		if err != nil {
			return err
		}
		if err := mergeAndVerifyLogFile(path, group.records, func(r taskLogFileRecord) int64 { return r.Seq }); err != nil {
			return err
		}
		stats.Tasks++
		stats.TaskLogs += len(group.records)
		if info, err := os.Stat(path); err == nil {
			stats.Bytes += info.Size()
		}
		if !apply {
			continue
		}
		maxSeq := group.records[len(group.records)-1].Seq
		if _, err := db.Exec(`DELETE FROM task_logs WHERE environment_id=? AND task_id=? AND seq<=?`, group.environmentID, group.taskID, maxSeq); err != nil {
			return err
		}
	}
	if apply {
		ResetLogStoreCache()
	}
	return nil
}

type jobStepGroup struct {
	jobID   string
	records []deploymentJobStepFileRecord
}

func migrateDeploymentJobSteps(apply bool, stats *OpsLogMigrationStats) error {
	rows, err := db.Query(`
		SELECT job_id, seq, COALESCE(type, ''), COALESCE(stage, ''), COALESCE(message, ''),
		       COALESCE(payload_json, ''), COALESCE(error_code, ''), COALESCE(created_at, '')
		FROM deployment_job_steps ORDER BY job_id, seq`)
	if err != nil {
		return err
	}
	groups := make([]jobStepGroup, 0, 64)
	var current jobStepGroup
	flush := func() {
		if len(current.records) > 0 {
			groups = append(groups, current)
		}
		current = jobStepGroup{}
	}
	for rows.Next() {
		var jobID, stepType, stage, message, payload, errorCode, createdAt string
		var seq int64
		if err := rows.Scan(&jobID, &seq, &stepType, &stage, &message, &payload, &errorCode, &createdAt); err != nil {
			_ = rows.Close()
			return err
		}
		if current.jobID != jobID {
			flush()
			current = jobStepGroup{jobID: jobID}
		}
		current.records = append(current.records, deploymentJobStepFileRecord{
			Seq: seq, Type: stepType, Stage: stage, Message: message,
			PayloadJSON: payload, ErrorCode: errorCode, CreatedAt: createdAt,
		})
	}
	err = rows.Err()
	_ = rows.Close()
	if err != nil {
		return err
	}
	flush()

	for _, group := range groups {
		path, err := logFilePath(deploymentJobStepKind, "", group.jobID)
		if err != nil {
			return err
		}
		if err := mergeAndVerifyLogFile(path, group.records, func(r deploymentJobStepFileRecord) int64 { return r.Seq }); err != nil {
			return err
		}
		stats.Jobs++
		stats.JobSteps += len(group.records)
		if info, err := os.Stat(path); err == nil {
			stats.Bytes += info.Size()
		}
		if !apply {
			continue
		}
		maxSeq := group.records[len(group.records)-1].Seq
		if _, err := db.Exec(`DELETE FROM deployment_job_steps WHERE job_id=? AND seq<=?`, group.jobID, maxSeq); err != nil {
			return err
		}
	}
	if apply {
		ResetLogStoreCache()
	}
	return nil
}

// File records take precedence, matching the normal mixed-backend readers.
// Keep the append lock through merge and complete readback verification.
func mergeAndVerifyLogFile[T comparable](path string, sqlRecords []T, seqOf func(T) int64) error {
	unlock := lockLogFile(path)
	defer unlock()
	existing, err := readLogLines[T](path)
	if err != nil {
		return err
	}
	bySeq := make(map[int64]T, len(sqlRecords)+len(existing))
	for _, record := range sqlRecords {
		bySeq[seqOf(record)] = record
	}
	for _, record := range existing {
		bySeq[seqOf(record)] = record
	}
	merged := make([]T, 0, len(bySeq))
	for _, record := range bySeq {
		merged = append(merged, record)
	}
	sort.Slice(merged, func(i, j int) bool { return seqOf(merged[i]) < seqOf(merged[j]) })
	if err := writeLogFileRecords(path, merged); err != nil {
		return err
	}
	written, err := readLogLines[T](path)
	if err != nil {
		return err
	}
	if len(written) != len(merged) {
		return fmt.Errorf("日志迁移回读行数不一致: %s", path)
	}
	for i := range merged {
		if written[i] != merged[i] {
			return fmt.Errorf("日志迁移回读字段不一致: %s 第 %d 行", path, i)
		}
	}
	logFileLastSeq.Delete(path)
	return nil
}

// writeLogFileRecords 整文件重写（临时文件 + rename），迁移走批量写而不是
// 逐行 append：几十万行逐条 fsync 没有意义。
func writeLogFileRecords[T any](path string, records []T) error {
	lines := make([][]byte, 0, len(records))
	for _, record := range records {
		raw, err := json.Marshal(record)
		if err != nil {
			return err
		}
		lines = append(lines, append(raw, '\n'))
	}
	if err := ensureLogDirectory(filepath.Dir(path)); err != nil {
		return err
	}
	tmp := path + ".tmp"
	file, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	for _, line := range lines {
		if _, err := file.Write(line); err != nil {
			_ = file.Close()
			_ = os.Remove(tmp)
			return err
		}
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	return syncLogDirectory(filepath.Dir(path))
}

type aiLogSnapshot struct {
	record     AILogRecord
	storedTime sql.NullString
}

func sameAILog(a, b AILogRecord) bool {
	if a.usageCreatedAt != nil && b.usageCreatedAt != nil && *a.usageCreatedAt != *b.usageCreatedAt {
		return false
	}
	return a.ID == b.ID && a.Scope == b.Scope && a.Level == b.Level && a.Message == b.Message && a.Details == b.Details && a.CreatedAt.Equal(b.CreatedAt) && aiLogUsageTime(a) == aiLogUsageTime(b)
}

// AI migration verifies every original field, then deletes exact, unchanged
// snapshot rows. Conflicts are errors, even though normal reads prefer files.
func migrateAILogs(apply bool, stats *OpsLogMigrationStats) error {
	ctx := context.Background()
	reader, err := NewAILogReader(ctx, db)
	if err != nil {
		return err
	}
	rows, err := db.Query(`SELECT id,scope,level,message,details,created_at,CAST(created_at AS TEXT) FROM ai_logs ORDER BY id`)
	if err != nil {
		return err
	}
	var snapshot []aiLogSnapshot
	for rows.Next() {
		var s aiLogSnapshot
		r := &s.record
		var stamp sql.NullTime
		if err := rows.Scan(&r.ID, &r.Scope, &r.Level, &r.Message, &r.Details, &stamp, &s.storedTime); err != nil {
			rows.Close()
			return err
		}
		r.CreatedAt = stamp.Time
		r.usageCreatedAt = &s.storedTime
		snapshot = append(snapshot, s)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	if len(snapshot) == 0 {
		return nil
	}
	unlock := lockLogFile(reader.path)
	defer unlock()
	// Both dry-run rewrites and failed migration attempts invalidate append
	// metadata; the next writer verifies the authoritative file again.
	defer aiLogAppendStates.Delete(reader.path)
	merged := map[int64]AILogRecord{}
	for _, s := range snapshot {
		merged[s.record.ID] = s.record
	}
	_, _, err = reader.scan(ctx, -1, func(r AILogRecord, _ bool) error {
		if old, ok := merged[r.ID]; ok && !sameAILog(old, r) {
			return fmt.Errorf("AI log migration conflict: id=%d", r.ID)
		}
		merged[r.ID] = r
		return nil
	})
	if err != nil {
		return err
	}
	wire := make([]aiLogWire, 0, len(merged))
	for _, r := range merged {
		wire = append(wire, aiWire(r))
	}
	sort.Slice(wire, func(i, j int) bool { return wire[i].Seq < wire[j].Seq })
	if err := writeLogFileRecords(reader.path, wire); err != nil {
		return err
	}
	verified := map[int64]bool{}
	_, _, err = reader.scan(ctx, -1, func(r AILogRecord, _ bool) error {
		expected, ok := merged[r.ID]
		if !ok || verified[r.ID] || !sameAILog(expected, r) {
			return fmt.Errorf("AI log migration readback mismatch: id=%d", r.ID)
		}
		verified[r.ID] = true
		return nil
	})
	if err != nil {
		return err
	}
	if len(verified) != len(merged) {
		return fmt.Errorf("AI log migration readback count mismatch")
	}
	stats.AILogs += len(snapshot)
	if info, err := os.Stat(reader.path); err == nil {
		stats.Bytes += info.Size()
	}
	if !apply {
		return nil
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, s := range snapshot {
		r := s.record
		result, err := tx.Exec(`DELETE FROM ai_logs WHERE id=? AND scope IS ? AND level IS ? AND message IS ? AND details IS ? AND CAST(created_at AS TEXT) IS ?`, r.ID, r.Scope, r.Level, r.Message, r.Details, s.storedTime)
		if err != nil {
			return err
		}
		count, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if count != 1 {
			return fmt.Errorf("AI log changed after snapshot: id=%d", r.ID)
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	logFileLastSeq.Delete(reader.path)
	return nil
}
