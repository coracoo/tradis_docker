package database

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/mattn/go-sqlite3"
)

// Public local persistence safety; shared by both builds, without update services.
const ExpectedSQLiteVersion = "3.53.4"
const DatabaseSchemaRevision = 3

var processDatabaseLock *os.File

func SQLiteVersion() string { version, _, _ := sqlite3.Version(); return version }

func syncDirectory(path string) error {
	dir, err := os.Open(path)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}

func writeDurableFile(path string, raw []byte, exclusive bool) error {
	flags := os.O_CREATE | os.O_WRONLY | os.O_TRUNC
	if exclusive {
		flags = os.O_CREATE | os.O_WRONLY | os.O_EXCL
	}
	f, err := os.OpenFile(path, flags, 0600)
	if err != nil {
		return err
	}
	if _, err := f.Write(raw); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return syncDirectory(filepath.Dir(path))
}

func validateDatabaseBoundary(ctx context.Context, conn *sql.DB) error {
	var marker int
	if err := conn.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_schema WHERE type='table' AND name='tradis_database_runtime'").Scan(&marker); err != nil {
		return err
	}
	if marker == 0 {
		return validateLegacyDatabaseBoundary(ctx, conn)
	}
	var edition string
	var revision int
	if err := conn.QueryRowContext(ctx, "SELECT edition,schema_revision FROM tradis_database_runtime WHERE id=1").Scan(&edition, &revision); err != nil {
		return err
	}
	if edition != databaseEdition || revision > DatabaseSchemaRevision {
		return fmt.Errorf("incompatible database edition/schema; use a matching container and independent data directory")
	}
	return nil
}

func validateExistingDatabase(ctx context.Context, path string) error {
	conn, err := sql.Open("sqlite3", databaseDSN(path, "ro"))
	if err != nil {
		return err
	}
	defer conn.Close()
	if err := validateDatabaseBoundary(ctx, conn); err != nil {
		return err
	}
	return integrityCheck(ctx, conn)
}

func databaseDSN(path, mode string) string {
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(path), OmitHost: true}
	q := url.Values{"mode": {mode}, "_busy_timeout": {"5000"}}
	if mode != "ro" {
		q.Set("_txlock", "immediate")
		q.Set("_journal_mode", "WAL")
		q.Set("_synchronous", "FULL")
	}
	u.RawQuery = q.Encode()
	return u.String()
}

func acquireDatabaseLock(path string) (*os.File, error) {
	f, err := os.OpenFile(path+".maintenance.lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, fmt.Errorf("database is already in use; stop all panel instances before migration: %w", err)
	}
	return f, nil
}

func integrityCheck(ctx context.Context, conn *sql.DB) error {
	rows, err := conn.QueryContext(ctx, "PRAGMA integrity_check")
	if err != nil {
		return fmt.Errorf("database integrity check: %w", err)
	}
	defer rows.Close()
	count := 0
	for rows.Next() {
		var result string
		if err := rows.Scan(&result); err != nil {
			return err
		}
		if result != "ok" {
			return fmt.Errorf("database integrity check failed: %s", result)
		}
		count++
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if count != 1 {
		return fmt.Errorf("database integrity check returned no confirmation")
	}
	return nil
}

// CheckDatabase does not initialize, migrate, repair, or create a missing database.
func CheckDatabase(ctx context.Context, path string) error {
	conn, err := sql.Open("sqlite3", databaseDSN(path, "ro"))
	if err != nil {
		return err
	}
	defer conn.Close()
	if err := validateDatabaseBoundary(ctx, conn); err != nil {
		return err
	}
	return integrityCheck(ctx, conn)
}

func snapshotDatabase(ctx context.Context, source *sql.DB, destination string) (err error) {
	if err := integrityCheck(ctx, source); err != nil {
		return err
	}
	// Reserve the path exclusively and create with restrictive permissions from the start.
	f, err := os.OpenFile(destination, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		os.Remove(destination)
		return err
	}
	defer func() {
		if err != nil {
			_ = os.Remove(destination)
		}
	}()
	escaped := strings.ReplaceAll(destination, "'", "''")
	if _, err = source.ExecContext(ctx, "VACUUM INTO '"+escaped+"'"); err != nil {
		return err
	}
	if err = CheckDatabase(ctx, destination); err != nil {
		return err
	}
	f, err = os.Open(destination)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := f.Sync(); err != nil {
		return err
	}
	return syncDirectory(filepath.Dir(destination))
}

// BackupDatabase uses the linked SQLite engine; it includes committed WAL data.
func BackupDatabase(ctx context.Context, source, destination string) error {
	conn, err := sql.Open("sqlite3", databaseDSN(source, "ro"))
	if err != nil {
		return err
	}
	defer conn.Close()
	if err := validateDatabaseBoundary(ctx, conn); err != nil {
		return err
	}
	return snapshotDatabase(ctx, conn, destination)
}

func prepareDatabaseMigration(ctx context.Context, path string, existed bool) (bool, error) {
	var runtime string
	if err := db.QueryRowContext(ctx, "SELECT sqlite_version()").Scan(&runtime); err != nil {
		return false, err
	}
	if runtime != ExpectedSQLiteVersion {
		return false, fmt.Errorf("SQLite runtime %s does not match pinned %s", runtime, ExpectedSQLiteVersion)
	}
	if !existed {
		return true, nil
	}
	if err := integrityCheck(ctx, db); err != nil {
		return false, err
	}
	var markerTable int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_schema WHERE type='table' AND name='tradis_database_runtime'").Scan(&markerTable); err != nil {
		return false, err
	}
	if markerTable != 0 {
		var previous string
		var edition string
		var revision int
		if err := db.QueryRowContext(ctx, "SELECT sqlite_version, schema_revision, edition FROM tradis_database_runtime WHERE id=1").Scan(&previous, &revision, &edition); err != nil {
			return false, err
		}
		if edition != databaseEdition {
			return false, fmt.Errorf("database edition %s differs from this %s build; use a separate data directory", edition, databaseEdition)
		}
		if revision > DatabaseSchemaRevision {
			return false, fmt.Errorf("database schema is newer than this container; use a compatible image or an offline pre-upgrade backup")
		}
		if previous == runtime && revision == DatabaseSchemaRevision {
			return false, nil
		}
	}
	root := filepath.Join(filepath.Dir(path), "database-backups")
	if err := os.MkdirAll(root, 0700); err != nil {
		return false, err
	}
	dir, err := os.MkdirTemp(root, "pre-migration-")
	if err != nil {
		return false, err
	}
	destination := filepath.Join(dir, "data.db")
	if err := snapshotDatabase(ctx, db, destination); err != nil {
		return false, fmt.Errorf("pre-migration snapshot failed: %w", err)
	}
	metadata := struct {
		SQLite   string `json:"target_sqlite"`
		Revision int    `json:"target_schema_revision"`
		Created  string `json:"created_at"`
	}{runtime, DatabaseSchemaRevision, time.Now().UTC().Format(time.RFC3339)}
	raw, _ := json.MarshalIndent(metadata, "", "  ")
	if err := writeDurableFile(filepath.Join(dir, "metadata.json"), raw, true); err != nil {
		return false, err
	}
	if err := syncDirectory(root); err != nil {
		return false, err
	}
	if err := syncDirectory(filepath.Dir(root)); err != nil {
		return false, err
	}
	return true, nil
}

func finishDatabaseMigration(ctx context.Context) error {
	if err := integrityCheck(ctx, db); err != nil {
		return err
	}
	_, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS tradis_database_runtime (id INTEGER PRIMARY KEY CHECK(id=1), sqlite_version TEXT NOT NULL, schema_revision INTEGER NOT NULL, edition TEXT NOT NULL);
	INSERT INTO tradis_database_runtime VALUES(1, ?, ?, ?) ON CONFLICT(id) DO UPDATE SET sqlite_version=excluded.sqlite_version, schema_revision=excluded.schema_revision, edition=excluded.edition`, ExpectedSQLiteVersion, DatabaseSchemaRevision, databaseEdition)
	return err
}

// CheckpointDatabase is maintenance-only. PASSIVE never forces active readers out.
func CheckpointDatabase(ctx context.Context, path string) (busy, frames, checkpointed int, err error) {
	if err := validateExistingDatabase(ctx, path); err != nil {
		return 0, 0, 0, err
	}
	conn, err := sql.Open("sqlite3", databaseDSN(path, "rw"))
	if err != nil {
		return 0, 0, 0, err
	}
	defer conn.Close()
	err = conn.QueryRowContext(ctx, "PRAGMA wal_checkpoint(PASSIVE)").Scan(&busy, &frames, &checkpointed)
	return
}

// RestoreDatabase is offline-only; the caller must stop legacy/non-cooperating writers too.
// Original main/WAL/SHM files are retained together, never mixed with the restored snapshot.
func RestoreDatabase(ctx context.Context, path, backup string) (quarantine string, err error) {
	lock, err := acquireDatabaseLock(path)
	if err != nil {
		return "", err
	}
	defer lock.Close()
	intentPath := path + ".restore-in-progress.json"
	if _, err := os.Lstat(intentPath); err == nil {
		return "", fmt.Errorf("interrupted restore found; run database restore-recover --offline first")
	} else if !os.IsNotExist(err) {
		return "", err
	}
	root := filepath.Dir(path)
	staging, err := os.MkdirTemp(root, ".database-restore-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(staging)
	prepared := filepath.Join(staging, "data.db")
	if err := BackupDatabase(ctx, backup, prepared); err != nil {
		return "", err
	}
	if err := validateExistingDatabase(ctx, prepared); err != nil {
		return "", err
	}
	quarantine, err = os.MkdirTemp(filepath.Join(root), "database-original-")
	if err != nil {
		return "", err
	}
	intent := restoreIntent{Quarantine: quarantine}
	for _, name := range []string{path, path + "-wal", path + "-shm"} {
		if _, statErr := os.Lstat(name); statErr == nil {
			intent.Originals = append(intent.Originals, name)
		} else if !os.IsNotExist(statErr) {
			return quarantine, statErr
		}
	}
	raw, err := json.Marshal(intent)
	if err != nil {
		return quarantine, err
	}
	if err := writeDurableFile(intentPath, raw, true); err != nil {
		return quarantine, err
	}
	if err := syncDirectory(quarantine); err != nil {
		return quarantine, err
	}
	var moved []string
	installed := false
	defer func() {
		if !installed {
			rolledBack := true
			for i := len(moved) - 1; i >= 0; i-- {
				name := moved[i]
				if restoreErr := os.Rename(filepath.Join(quarantine, filepath.Base(name)), name); restoreErr != nil {
					rolledBack = false
					err = fmt.Errorf("%v; restoring original %s failed: %w", err, name, restoreErr)
				}
			}
			if rolledBack && syncDirectory(root) == nil && syncDirectory(quarantine) == nil {
				_ = os.Remove(intentPath)
				_ = syncDirectory(root)
			}
		}
	}()
	for _, name := range []string{path, path + "-wal", path + "-shm"} {
		if _, statErr := os.Lstat(name); os.IsNotExist(statErr) {
			continue
		} else if statErr != nil {
			return quarantine, statErr
		}
		if err := os.Rename(name, filepath.Join(quarantine, filepath.Base(name))); err != nil {
			return quarantine, err
		}
		moved = append(moved, name)
		if err := syncDirectory(quarantine); err != nil {
			return quarantine, err
		}
		if err := syncDirectory(root); err != nil {
			return quarantine, err
		}
	}
	if err := os.Rename(prepared, path); err != nil {
		return quarantine, err
	}
	installed = true
	if err := syncDirectory(quarantine); err != nil {
		return quarantine, err
	}
	if err := syncDirectory(root); err != nil {
		return quarantine, err
	}
	if err := os.Remove(intentPath); err != nil {
		return quarantine, err
	}
	return quarantine, syncDirectory(root)
}

type restoreIntent struct {
	Quarantine string   `json:"quarantine"`
	Originals  []string `json:"originals"`
}

// RecoverDatabaseRestore rolls back an interrupted offline restore to its original files.
// The durable intent remains until all file changes have been synchronized.
func RecoverDatabaseRestore(ctx context.Context, path string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	lock, err := acquireDatabaseLock(path)
	if err != nil {
		return err
	}
	defer lock.Close()
	intentPath := path + ".restore-in-progress.json"
	raw, err := os.ReadFile(intentPath)
	if err != nil {
		return err
	}
	var intent restoreIntent
	if err := json.Unmarshal(raw, &intent); err != nil {
		return err
	}
	root := filepath.Dir(path)
	if filepath.Dir(intent.Quarantine) != root || !strings.HasPrefix(filepath.Base(intent.Quarantine), "database-original-") {
		return fmt.Errorf("invalid restore journal location")
	}
	allowed := map[string]bool{path: true, path + "-wal": true, path + "-shm": true}
	originals := map[string]bool{}
	for _, name := range intent.Originals {
		if !allowed[name] {
			return fmt.Errorf("invalid original path in restore journal")
		}
		originals[name] = true
	}
	saved, err := os.MkdirTemp(intent.Quarantine, "interrupted-new-")
	if err != nil {
		return err
	}
	if err := syncDirectory(intent.Quarantine); err != nil {
		return err
	}
	for _, name := range []string{path, path + "-wal", path + "-shm"} {
		old := filepath.Join(intent.Quarantine, filepath.Base(name))
		_, oldErr := os.Lstat(old)
		_, currentErr := os.Lstat(name)
		if oldErr != nil && !os.IsNotExist(oldErr) {
			return oldErr
		}
		if currentErr != nil && !os.IsNotExist(currentErr) {
			return currentErr
		}
		if originals[name] && os.IsNotExist(oldErr) {
			if os.IsNotExist(currentErr) {
				return fmt.Errorf("original file missing in both locations: %s", name)
			}
			continue
		}
		if currentErr == nil {
			if err := os.Rename(name, filepath.Join(saved, filepath.Base(name))); err != nil {
				return err
			}
			if err := syncDirectory(saved); err != nil {
				return err
			}
			if err := syncDirectory(root); err != nil {
				return err
			}
		}
		if originals[name] {
			if err := os.Rename(old, name); err != nil {
				return err
			}
			if err := syncDirectory(root); err != nil {
				return err
			}
			if err := syncDirectory(intent.Quarantine); err != nil {
				return err
			}
		}
	}
	for _, dir := range []string{saved, intent.Quarantine, root} {
		if err := syncDirectory(dir); err != nil {
			return err
		}
	}
	if err := os.Remove(intentPath); err != nil {
		return err
	}
	return syncDirectory(root)
}
