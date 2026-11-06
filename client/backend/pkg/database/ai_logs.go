package database

import (
	"context"
	"database/sql"
	"dockerpanel/backend/pkg/logging"
	"strings"
	"time"
)

func AppendAILog(scope string, level string, message string, details string) error {
	if db == nil {
		return nil
	}
	reader, err := NewAILogReader(context.Background(), db)
	if err != nil {
		return err
	}
	return reader.append(context.Background(), db, AILogRecord{
		Scope:     sql.NullString{String: strings.TrimSpace(scope), Valid: true},
		Level:     sql.NullString{String: strings.TrimSpace(level), Valid: true},
		Message:   sql.NullString{String: logging.RedactText(strings.TrimSpace(message)), Valid: true},
		Details:   sql.NullString{String: logging.RedactText(strings.TrimSpace(details)), Valid: true},
		CreatedAt: time.Now().UTC(),
	})
}
