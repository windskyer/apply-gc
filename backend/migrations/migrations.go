package migrations

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"github.com/go-sql-driver/mysql"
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
	// Duplicate-column errors make these upgrades safe to retry after MySQL DDL autocommits.
	for _, table := range []string{"products", "orders"} {
		_, err := db.ExecContext(ctx, "ALTER TABLE "+table+" ADD COLUMN payment_qr VARCHAR(255) NOT NULL DEFAULT ''")
		var mysqlErr *mysql.MySQLError
		if err != nil && !(errors.As(err, &mysqlErr) && mysqlErr.Number == 1060) {
			return fmt.Errorf("payment QR migration: %w", err)
		}
	}
	_, err := db.ExecContext(ctx, "ALTER TABLE orders ADD COLUMN archived_at DATETIME(6) NULL")
	var mysqlErr *mysql.MySQLError
	if err != nil && !(errors.As(err, &mysqlErr) && mysqlErr.Number == 1060) {
		return fmt.Errorf("order archive migration: %w", err)
	}
	_, err = db.ExecContext(ctx, "ALTER TABLE orders ADD COLUMN review_started_at DATETIME(6) NULL")
	if err != nil && !(errors.As(err, &mysqlErr) && mysqlErr.Number == 1060) {
		return fmt.Errorf("review start migration: %w", err)
	}
	for _, column := range []string{"verified_at DATETIME(6) NULL", "refund_status VARCHAR(16) NOT NULL DEFAULT 'none'"} {
		_, err = db.ExecContext(ctx, "ALTER TABLE orders ADD COLUMN "+column)
		if err != nil && !(errors.As(err, &mysqlErr) && mysqlErr.Number == 1060) {
			return fmt.Errorf("refund migration: %w", err)
		}
	}
	return nil
}
