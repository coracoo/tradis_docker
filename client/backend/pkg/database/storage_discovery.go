package database

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

var ErrStorageDiscoveryConflict = errors.New("storage discovery state changed")
var ErrStorageDiscoveryQuota = errors.New("storage discovery metadata quota reached")

const storageDiscoveryPayloadLimit = 8 << 20
const storageDiscoveryQuota = 32 << 20

type StorageDiscoveryRun struct {
	ID          string `json:"id"`
	DaemonID    string `json:"-"`
	State       string `json:"state"`
	Reason      string `json:"reason,omitempty"`
	PayloadJSON string `json:"-"`
	ProbeJSON   string `json:"-"`
	ContainerID string `json:"-"`
	Revision    int64  `json:"-"`
	UpdatedAt   string `json:"updatedAt"`
}

type StorageDiscoveryDocument struct {
	ID, RunID, DaemonID, SnapshotID, PayloadJSON, CreatedAt string
}

func createStorageDiscoveryTables() error {
	_, err := db.Exec(`
	CREATE TABLE IF NOT EXISTS storage_discovery_runs (
	 id TEXT PRIMARY KEY, environment_id TEXT NOT NULL DEFAULT 'local' CHECK(environment_id='local'),
	 daemon_id TEXT NOT NULL DEFAULT '', state TEXT NOT NULL, reason TEXT NOT NULL DEFAULT '',
	 payload_json TEXT NOT NULL DEFAULT '{}', probe_json TEXT NOT NULL DEFAULT '{}', container_id TEXT NOT NULL DEFAULT '',
	 revision INTEGER NOT NULL DEFAULT 1, updated_at TEXT NOT NULL
	);
	CREATE UNIQUE INDEX IF NOT EXISTS idx_storage_discovery_active ON storage_discovery_runs(environment_id)
	 WHERE state IN ('queued','running','paused','partial','blocked');
	CREATE TABLE IF NOT EXISTS storage_discovery_snapshots (
	 id TEXT PRIMARY KEY, run_id TEXT NOT NULL, daemon_id TEXT NOT NULL, payload_json TEXT NOT NULL, created_at TEXT NOT NULL
	);
	CREATE INDEX IF NOT EXISTS idx_storage_discovery_snapshots_run ON storage_discovery_snapshots(run_id,created_at);
	CREATE TABLE IF NOT EXISTS storage_discovery_plans (
	 id TEXT PRIMARY KEY, run_id TEXT NOT NULL, daemon_id TEXT NOT NULL, snapshot_id TEXT NOT NULL, payload_json TEXT NOT NULL, created_at TEXT NOT NULL
	);
	CREATE INDEX IF NOT EXISTS idx_storage_discovery_plans_snapshot ON storage_discovery_plans(snapshot_id);
	`)
	return err
}

func validStoragePayload(raw string) bool {
	return len(raw) <= storageDiscoveryPayloadLimit && json.Valid([]byte(raw))
}

func storageQuota(ctx context.Context, tx *sql.Tx, delta int) error {
	var total int64
	err := tx.QueryRowContext(ctx, `SELECT
	 COALESCE((SELECT SUM(length(CAST(payload_json AS BLOB))+length(CAST(probe_json AS BLOB))) FROM storage_discovery_runs),0)+
	 COALESCE((SELECT SUM(length(CAST(payload_json AS BLOB))) FROM storage_discovery_snapshots),0)+
	 COALESCE((SELECT SUM(length(CAST(payload_json AS BLOB))) FROM storage_discovery_plans),0)`).Scan(&total)
	if err != nil {
		return err
	}
	if total+int64(delta) > storageDiscoveryQuota {
		return ErrStorageDiscoveryQuota
	}
	return nil
}

func pruneStorageDiscovery(ctx context.Context, tx *sql.Tx) error {
	// Plans are drafts: retain a bounded recent set. Removed plans return 404,
	// never silently rebind to another snapshot.
	queries := []string{
		`DELETE FROM storage_discovery_plans WHERE id NOT IN (SELECT id FROM storage_discovery_plans ORDER BY created_at DESC,id DESC LIMIT 16)`,
		`DELETE FROM storage_discovery_runs WHERE state IN ('completed','cancelled','failed') AND container_id='' AND probe_json='{}' AND id NOT IN (SELECT id FROM storage_discovery_runs ORDER BY updated_at DESC,id DESC LIMIT 3) AND id NOT IN (SELECT run_id FROM storage_discovery_plans)`,
		`DELETE FROM storage_discovery_snapshots WHERE id NOT IN (SELECT id FROM storage_discovery_snapshots ORDER BY created_at DESC,id DESC LIMIT 2) AND id NOT IN (SELECT snapshot_id FROM storage_discovery_plans) AND id NOT IN (SELECT json_extract(payload_json,'$.lastSnapshotId') FROM storage_discovery_runs WHERE json_extract(payload_json,'$.lastSnapshotId') IS NOT NULL)`,
	}
	for _, query := range queries {
		if _, err := tx.ExecContext(ctx, query); err != nil {
			return err
		}
	}
	return nil
}

func CreateStorageDiscoveryRun(ctx context.Context, r *StorageDiscoveryRun) error {
	if db == nil {
		return errors.New("database unavailable")
	}
	if r.ID == "" || r.State != "queued" || !validStoragePayload(r.PayloadJSON) {
		return errors.New("invalid storage discovery run")
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = pruneStorageDiscovery(ctx, tx); err != nil {
		return err
	}
	var active int
	if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM storage_discovery_runs WHERE state IN ('queued','running','paused','partial','blocked') OR container_id<>'' OR probe_json<>'{}'`).Scan(&active); err != nil {
		return err
	}
	if active > 0 {
		return ErrStorageDiscoveryConflict
	}
	if err = storageQuota(ctx, tx, len(r.PayloadJSON)); err != nil {
		return err
	}
	r.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	r.Revision = 1
	r.ProbeJSON = "{}"
	_, err = tx.ExecContext(ctx, `INSERT INTO storage_discovery_runs(id,daemon_id,state,reason,payload_json,probe_json,updated_at) VALUES(?,?,?,?,?,'{}',?)`, r.ID, r.DaemonID, r.State, r.Reason, r.PayloadJSON, r.UpdatedAt)
	if err != nil {
		return err
	}
	return tx.Commit()
}

func scanStorageDiscoveryRun(row interface{ Scan(...any) error }) (StorageDiscoveryRun, error) {
	var r StorageDiscoveryRun
	err := row.Scan(&r.ID, &r.DaemonID, &r.State, &r.Reason, &r.PayloadJSON, &r.ProbeJSON, &r.ContainerID, &r.Revision, &r.UpdatedAt)
	return r, err
}

const storageRunColumns = `id,daemon_id,state,reason,payload_json,probe_json,container_id,revision,updated_at`

func GetStorageDiscoveryRun(ctx context.Context, id string) (StorageDiscoveryRun, error) {
	if db == nil {
		return StorageDiscoveryRun{}, errors.New("database unavailable")
	}
	return scanStorageDiscoveryRun(db.QueryRowContext(ctx, `SELECT `+storageRunColumns+` FROM storage_discovery_runs WHERE id=?`, id))
}

func LatestStorageDiscoveryRun(ctx context.Context) (StorageDiscoveryRun, error) {
	if db == nil {
		return StorageDiscoveryRun{}, errors.New("database unavailable")
	}
	return scanStorageDiscoveryRun(db.QueryRowContext(ctx, `SELECT `+storageRunColumns+` FROM storage_discovery_runs ORDER BY updated_at DESC,id DESC LIMIT 1`))
}

// A cancelled run can still own an unresolved probe. Such a journal blocks
// validation as well as new scans, regardless of the displayed task state.
func HasOtherStorageDiscoveryWork(ctx context.Context, exceptID string) (bool, error) {
	if db == nil {
		return false, errors.New("database unavailable")
	}
	var count int
	err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM storage_discovery_runs WHERE id<>? AND (state IN ('queued','running','paused','partial','blocked') OR probe_json<>'{}' OR container_id<>'')`, exceptID).Scan(&count)
	return count > 0, err
}

func UpdateStorageDiscoveryRun(ctx context.Context, r *StorageDiscoveryRun) error {
	if db == nil {
		return errors.New("database unavailable")
	}
	if !validStoragePayload(r.PayloadJSON) || !validStoragePayload(r.ProbeJSON) {
		return ErrStorageDiscoveryQuota
	}
	switch r.State {
	case "queued", "running", "paused", "partial", "completed", "cancelled", "failed", "blocked":
	default:
		return errors.New("invalid storage discovery state")
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var oldSize int
	if err = tx.QueryRowContext(ctx, `SELECT length(CAST(payload_json AS BLOB))+length(CAST(probe_json AS BLOB)) FROM storage_discovery_runs WHERE id=? AND revision=?`, r.ID, r.Revision).Scan(&oldSize); errors.Is(err, sql.ErrNoRows) {
		return ErrStorageDiscoveryConflict
	} else if err != nil {
		return err
	}
	delta := len(r.PayloadJSON) + len(r.ProbeJSON) - oldSize
	// Control/cleanup updates remain possible after the payload budget is reached.
	if delta > 0 {
		if err = storageQuota(ctx, tx, delta); err != nil {
			return err
		}
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	result, err := tx.ExecContext(ctx, `UPDATE storage_discovery_runs SET daemon_id=?,state=?,reason=?,payload_json=?,probe_json=?,container_id=?,revision=revision+1,updated_at=? WHERE id=? AND revision=?`, r.DaemonID, r.State, r.Reason, r.PayloadJSON, r.ProbeJSON, r.ContainerID, now, r.ID, r.Revision)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrStorageDiscoveryConflict
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	r.Revision++
	r.UpdatedAt = now
	return nil
}

func SaveStorageDiscoveryDocument(ctx context.Context, kind string, d StorageDiscoveryDocument) error {
	table, err := storageDocumentTable(kind)
	if err != nil {
		return err
	}
	if db == nil {
		return errors.New("database unavailable")
	}
	if !validStoragePayload(d.PayloadJSON) {
		return ErrStorageDiscoveryQuota
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = pruneStorageDiscovery(ctx, tx); err != nil {
		return err
	}
	if err = storageQuota(ctx, tx, len(d.PayloadJSON)); err != nil {
		return err
	}
	d.CreatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	if kind == "plan" {
		var daemon string
		if err = tx.QueryRowContext(ctx, `SELECT daemon_id FROM storage_discovery_snapshots WHERE id=?`, d.SnapshotID).Scan(&daemon); err != nil {
			return err
		}
		if daemon != d.DaemonID {
			return ErrStorageDiscoveryConflict
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO storage_discovery_plans(id,run_id,daemon_id,snapshot_id,payload_json,created_at) VALUES(?,?,?,?,?,?)`, d.ID, d.RunID, d.DaemonID, d.SnapshotID, d.PayloadJSON, d.CreatedAt)
	} else {
		_, err = tx.ExecContext(ctx, `INSERT INTO `+table+`(id,run_id,daemon_id,payload_json,created_at) VALUES(?,?,?,?,?)`, d.ID, d.RunID, d.DaemonID, d.PayloadJSON, d.CreatedAt)
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

func storageDocumentTable(kind string) (string, error) {
	switch kind {
	case "snapshot":
		return "storage_discovery_snapshots", nil
	case "plan":
		return "storage_discovery_plans", nil
	}
	return "", errors.New("invalid document kind")
}

func GetStorageDiscoveryDocument(ctx context.Context, kind, id string) (StorageDiscoveryDocument, error) {
	var d StorageDiscoveryDocument
	if db == nil {
		return d, errors.New("database unavailable")
	}
	table, err := storageDocumentTable(kind)
	if err != nil {
		return d, err
	}
	snapshotCol := "''"
	if kind == "plan" {
		snapshotCol = "snapshot_id"
	}
	err = db.QueryRowContext(ctx, `SELECT id,run_id,daemon_id,`+snapshotCol+`,payload_json,created_at FROM `+table+` WHERE id=?`, id).Scan(&d.ID, &d.RunID, &d.DaemonID, &d.SnapshotID, &d.PayloadJSON, &d.CreatedAt)
	return d, err
}

// CompareAndSwapLocalNASProfile compares the exact persisted overrides, including
// row absence. Observation I/O must finish before entering this transaction.
func CompareAndSwapLocalNASProfile(ctx context.Context, previous *string, next string) error {
	if db == nil {
		return errors.New("database unavailable")
	}
	if !json.Valid([]byte(next)) {
		return fmt.Errorf("invalid NAS profile JSON")
	}
	now := time.Now().In(chinaLocation).Format(time.RFC3339Nano)
	var result sql.Result
	var err error
	if previous == nil {
		result, err = db.ExecContext(ctx, `INSERT INTO nas_profiles(environment_id,profile_json,created_at,updated_at) VALUES('local',?,?,?) ON CONFLICT(environment_id) DO NOTHING`, next, now, now)
	} else {
		result, err = db.ExecContext(ctx, `UPDATE nas_profiles SET profile_json=?,updated_at=? WHERE environment_id='local' AND profile_json=?`, next, now, *previous)
	}
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrStorageDiscoveryConflict
	}
	return nil
}
