package migrations

import (
	"context"
	"database/sql"
	_ "embed"
	"fmt"
	"strings"
)

//go:embed 001_init.sql
var schema string

// Apply creates the initial schema without requiring multiStatements in the DSN.
// MySQL DDL autocommits; every statement is intentionally safe to retry.
func Apply(ctx context.Context, db *sql.DB) error {
	for i, s := range strings.Split(schema, ";") {
		if strings.TrimSpace(s) == "" {
			continue
		}
		if _, e := db.ExecContext(ctx, s); e != nil {
			return fmt.Errorf("migration statement %d: %w", i+1, e)
		}
	}
	return nil
}
