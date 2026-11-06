//go:build community

package database

import (
	"context"
	"database/sql"
	"fmt"
)

const databaseEdition = "community"

func recoverEditionTasks(context.Context, *sql.Tx) error { return nil }

func validateLegacyDatabaseBoundary(ctx context.Context, conn *sql.DB) error {
	// Read schema metadata before any writable connection. These prefixes identify
	// older edition-specific persistence; no commercial table definitions are compiled.
	var count int
	err := conn.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_schema WHERE type='table' AND (
	name LIKE 'ai_a%' OR name LIKE 'remote_%' OR name LIKE 'github_%' OR
	name LIKE 'protection_%' OR name LIKE 'tutorial_%' OR name LIKE 'update_r%')`).Scan(&count)
	if err != nil {
		return err
	}
	if count > 0 {
		return fmt.Errorf("legacy database belongs to another edition; Community requires an independent data directory")
	}
	return nil
}

func createEditionEnvironmentTables() error {
	return nil
}

func createEditionDatabaseTables() error {
	return nil
}
