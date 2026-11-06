//go:build community

package api

// Community only needs the existing local AI diagnostic list. It has no
// private Agent or NAS conversation ownership rules.
import (
	"context"
	"database/sql"
	"dockerpanel/backend/pkg/database"
)

func queryVisibleAILogs(ctx context.Context, db *sql.DB, limit int) ([]database.AILogRecord, error) {
	reader, err := database.NewAILogReader(ctx, db)
	if err != nil {
		return nil, err
	}
	return reader.ReadTail(ctx, db, limit, nil)
}
