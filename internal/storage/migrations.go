package storage

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

type migration struct {
	version int
	sql     string
}

var migrations = []migration{
	{
		version: 1,
		sql: `
CREATE TABLE IF NOT EXISTS traffic_hourly (
	hour_ts   INTEGER NOT NULL,
	app_name  TEXT    NOT NULL,
	rx_bytes  INTEGER NOT NULL DEFAULT 0 CHECK (rx_bytes >= 0),
	tx_bytes  INTEGER NOT NULL DEFAULT 0 CHECK (tx_bytes >= 0),
	PRIMARY KEY (hour_ts, app_name)
) WITHOUT ROWID;

CREATE INDEX IF NOT EXISTS idx_traffic_app_hour ON traffic_hourly (app_name, hour_ts);
`,
	},
	{
		version: 2,
		sql: `
CREATE TABLE IF NOT EXISTS traffic_daily (
	day_ts    INTEGER NOT NULL,
	app_name  TEXT    NOT NULL,
	rx_bytes  INTEGER NOT NULL DEFAULT 0 CHECK (rx_bytes >= 0),
	tx_bytes  INTEGER NOT NULL DEFAULT 0 CHECK (tx_bytes >= 0),
	PRIMARY KEY (day_ts, app_name)
) WITHOUT ROWID;

INSERT OR REPLACE INTO traffic_daily (day_ts, app_name, rx_bytes, tx_bytes)
SELECT (hour_ts / 86400) * 86400, app_name, SUM(rx_bytes), SUM(tx_bytes)
FROM traffic_hourly
GROUP BY 1, 2;
`,
	},
}

func applyMigrations(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version    INTEGER PRIMARY KEY,
			applied_at INTEGER NOT NULL
		);
	`); err != nil {
		return fmt.Errorf("ensure schema_migrations: %w", err)
	}

	var current int
	if err := db.QueryRowContext(ctx, `SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&current); err != nil {
		return fmt.Errorf("read current schema version: %w", err)
	}

	for _, m := range migrations {
		if m.version <= current {
			continue
		}
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("begin migration v%d: %w", m.version, err)
		}
		if _, err := tx.ExecContext(ctx, m.sql); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("apply migration v%d: %w", m.version, err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations(version, applied_at) VALUES (?, ?)`, m.version, time.Now().UTC().Unix()); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("record migration v%d: %w", m.version, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit migration v%d: %w", m.version, err)
		}
	}
	return nil
}
