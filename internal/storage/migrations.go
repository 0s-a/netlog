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
	{
		version: 3,
		sql: `
CREATE TABLE traffic_hourly_v3 (
	hour_ts   INTEGER NOT NULL,
	app_name  TEXT    NOT NULL,
	iface     TEXT    NOT NULL DEFAULT '',
	rx_bytes  INTEGER NOT NULL DEFAULT 0 CHECK (rx_bytes >= 0),
	tx_bytes  INTEGER NOT NULL DEFAULT 0 CHECK (tx_bytes >= 0),
	PRIMARY KEY (hour_ts, app_name, iface)
) WITHOUT ROWID;

INSERT INTO traffic_hourly_v3 (hour_ts, app_name, iface, rx_bytes, tx_bytes)
SELECT hour_ts, app_name, '', rx_bytes, tx_bytes
FROM traffic_hourly;

DROP TABLE traffic_hourly;
ALTER TABLE traffic_hourly_v3 RENAME TO traffic_hourly;

CREATE INDEX IF NOT EXISTS idx_traffic_app_hour ON traffic_hourly (app_name, hour_ts);
CREATE INDEX IF NOT EXISTS idx_traffic_iface_hour ON traffic_hourly (iface, hour_ts);

CREATE TABLE traffic_daily_v3 (
	day_ts    INTEGER NOT NULL,
	app_name  TEXT    NOT NULL,
	iface     TEXT    NOT NULL DEFAULT '',
	rx_bytes  INTEGER NOT NULL DEFAULT 0 CHECK (rx_bytes >= 0),
	tx_bytes  INTEGER NOT NULL DEFAULT 0 CHECK (tx_bytes >= 0),
	PRIMARY KEY (day_ts, app_name, iface)
) WITHOUT ROWID;

INSERT INTO traffic_daily_v3 (day_ts, app_name, iface, rx_bytes, tx_bytes)
SELECT day_ts, app_name, '', rx_bytes, tx_bytes
FROM traffic_daily;

DROP TABLE traffic_daily;
ALTER TABLE traffic_daily_v3 RENAME TO traffic_daily;

CREATE INDEX IF NOT EXISTS idx_traffic_daily_iface_day ON traffic_daily (iface, day_ts);
`,
	},
	{
		version: 4,
		sql: `
CREATE TABLE traffic_hourly_v4 (
	hour_ts   INTEGER NOT NULL,
	app_name  TEXT    NOT NULL,
	iface     TEXT    NOT NULL DEFAULT '',
	is_lan    INTEGER NOT NULL DEFAULT 0 CHECK (is_lan IN (0, 1)),
	rx_bytes  INTEGER NOT NULL DEFAULT 0 CHECK (rx_bytes >= 0),
	tx_bytes  INTEGER NOT NULL DEFAULT 0 CHECK (tx_bytes >= 0),
	PRIMARY KEY (hour_ts, app_name, iface, is_lan)
) WITHOUT ROWID;

INSERT INTO traffic_hourly_v4 (hour_ts, app_name, iface, is_lan, rx_bytes, tx_bytes)
SELECT hour_ts, app_name, iface, 0, rx_bytes, tx_bytes
FROM traffic_hourly;

DROP TABLE traffic_hourly;
ALTER TABLE traffic_hourly_v4 RENAME TO traffic_hourly;

CREATE INDEX IF NOT EXISTS idx_traffic_app_hour ON traffic_hourly (app_name, hour_ts);
CREATE INDEX IF NOT EXISTS idx_traffic_iface_hour ON traffic_hourly (iface, hour_ts);

CREATE TABLE traffic_daily_v4 (
	day_ts    INTEGER NOT NULL,
	app_name  TEXT    NOT NULL,
	iface     TEXT    NOT NULL DEFAULT '',
	is_lan    INTEGER NOT NULL DEFAULT 0 CHECK (is_lan IN (0, 1)),
	rx_bytes  INTEGER NOT NULL DEFAULT 0 CHECK (rx_bytes >= 0),
	tx_bytes  INTEGER NOT NULL DEFAULT 0 CHECK (tx_bytes >= 0),
	PRIMARY KEY (day_ts, app_name, iface, is_lan)
) WITHOUT ROWID;

INSERT INTO traffic_daily_v4 (day_ts, app_name, iface, is_lan, rx_bytes, tx_bytes)
SELECT day_ts, app_name, iface, 0, rx_bytes, tx_bytes
FROM traffic_daily;

DROP TABLE traffic_daily;
ALTER TABLE traffic_daily_v4 RENAME TO traffic_daily;

CREATE INDEX IF NOT EXISTS idx_traffic_daily_iface_day ON traffic_daily (iface, day_ts);
`,
	},
	{
		version: 5,
		sql: `
CREATE TABLE traffic_hourly_v5 (
	hour_ts   INTEGER NOT NULL,
	app_name  TEXT    NOT NULL,
	iface     TEXT    NOT NULL DEFAULT '',
	is_lan    INTEGER NOT NULL DEFAULT 0 CHECK (is_lan IN (0, 1)),
	proto     TEXT    NOT NULL DEFAULT 'unknown',
	rx_bytes  INTEGER NOT NULL DEFAULT 0 CHECK (rx_bytes >= 0),
	tx_bytes  INTEGER NOT NULL DEFAULT 0 CHECK (tx_bytes >= 0),
	PRIMARY KEY (hour_ts, app_name, iface, is_lan, proto)
) WITHOUT ROWID;

INSERT INTO traffic_hourly_v5 (hour_ts, app_name, iface, is_lan, proto, rx_bytes, tx_bytes)
SELECT hour_ts, app_name, iface, is_lan, 'unknown', rx_bytes, tx_bytes
FROM traffic_hourly;

DROP TABLE traffic_hourly;
ALTER TABLE traffic_hourly_v5 RENAME TO traffic_hourly;

CREATE INDEX IF NOT EXISTS idx_traffic_app_hour ON traffic_hourly (app_name, hour_ts);
CREATE INDEX IF NOT EXISTS idx_traffic_iface_hour ON traffic_hourly (iface, hour_ts);

CREATE TABLE traffic_daily_v5 (
	day_ts    INTEGER NOT NULL,
	app_name  TEXT    NOT NULL,
	iface     TEXT    NOT NULL DEFAULT '',
	is_lan    INTEGER NOT NULL DEFAULT 0 CHECK (is_lan IN (0, 1)),
	proto     TEXT    NOT NULL DEFAULT 'unknown',
	rx_bytes  INTEGER NOT NULL DEFAULT 0 CHECK (rx_bytes >= 0),
	tx_bytes  INTEGER NOT NULL DEFAULT 0 CHECK (tx_bytes >= 0),
	PRIMARY KEY (day_ts, app_name, iface, is_lan, proto)
) WITHOUT ROWID;

INSERT INTO traffic_daily_v5 (day_ts, app_name, iface, is_lan, proto, rx_bytes, tx_bytes)
SELECT day_ts, app_name, iface, is_lan, 'unknown', rx_bytes, tx_bytes
FROM traffic_daily;

DROP TABLE traffic_daily;
ALTER TABLE traffic_daily_v5 RENAME TO traffic_daily;

CREATE INDEX IF NOT EXISTS idx_traffic_daily_iface_day ON traffic_daily (iface, day_ts);
`,
	},
	{
		version: 6,
		sql: `
CREATE INDEX IF NOT EXISTS idx_traffic_daily_app ON traffic_daily (app_name, day_ts);
`,
	},
	{
		version: 7,
		sql: `
CREATE TABLE IF NOT EXISTS boot_sessions (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	boot_id    TEXT    NOT NULL UNIQUE,
	started_at INTEGER NOT NULL,
	ended_at   INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_boot_sessions_started ON boot_sessions (started_at DESC, id DESC);

CREATE TABLE traffic_hourly_v7 (
	hour_ts    INTEGER NOT NULL,
	session_id INTEGER NOT NULL DEFAULT 0,
	app_name   TEXT    NOT NULL,
	iface      TEXT    NOT NULL DEFAULT 'unknown',
	is_lan     INTEGER NOT NULL DEFAULT 0 CHECK (is_lan IN (0, 1)),
	proto      TEXT    NOT NULL DEFAULT 'unknown',
	rx_bytes   INTEGER NOT NULL DEFAULT 0 CHECK (rx_bytes >= 0),
	tx_bytes   INTEGER NOT NULL DEFAULT 0 CHECK (tx_bytes >= 0),
	PRIMARY KEY (hour_ts, session_id, app_name, iface, is_lan, proto)
) WITHOUT ROWID;

INSERT INTO traffic_hourly_v7 (hour_ts, session_id, app_name, iface, is_lan, proto, rx_bytes, tx_bytes)
SELECT hour_ts, 0, app_name, iface, is_lan, proto, rx_bytes, tx_bytes
FROM traffic_hourly;

DROP TABLE traffic_hourly;
ALTER TABLE traffic_hourly_v7 RENAME TO traffic_hourly;

CREATE INDEX IF NOT EXISTS idx_traffic_hourly_app        ON traffic_hourly (app_name, hour_ts);
CREATE INDEX IF NOT EXISTS idx_traffic_hourly_iface_hour ON traffic_hourly (iface, hour_ts);
CREATE INDEX IF NOT EXISTS idx_traffic_hourly_session    ON traffic_hourly (session_id, hour_ts);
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
