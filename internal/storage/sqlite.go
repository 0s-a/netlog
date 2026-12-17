package storage

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

// TrafficRecord represents aggregated RX/TX bytes for one app (session, interface, scope, and protocol) in one UTC hour bucket.
type TrafficRecord struct {
	HourTS    int64
	SessionID int64
	AppName   string
	Iface     string
	IsLAN     bool
	Proto     string
	RXBytes   uint64
	TXBytes   uint64
}

// Store wraps a SQLite database handle for netlogd writes or netlog CLI reads.
type Store struct {
	db *sql.DB
}

// HourBucket returns the UTC Unix timestamp truncated to the start of the hour.
func HourBucket(t time.Time) int64 {
	return t.UTC().Truncate(time.Hour).Unix()
}

// OpenWrite opens (or creates) the SQLite database in WAL mode and runs pending migrations.
func OpenWrite(dbPath string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o750); err != nil {
		return nil, fmt.Errorf("create db directory: %w", err)
	}

	dsn := sqliteURI(dbPath, "_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(ON)&_pragma=cache_size(-1000)")
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite write %q: %w", dbPath, err)
	}
	// SQLite allows a single writer at a time; capping to 1 avoids internal SQLITE_BUSY contention.
	db.SetMaxOpenConns(1)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping sqlite %q: %w", dbPath, err)
	}
	if err := applyMigrations(ctx, db); err != nil {
		_ = db.Close()
		return nil, err
	}
	return &Store{db: db}, nil
}

// OpenReadOnly opens an existing SQLite database for concurrent WAL queries without writing.
func OpenReadOnly(dbPath string) (*Store, error) {
	if _, err := os.Stat(dbPath); err != nil {
		return nil, fmt.Errorf("stat db %q: %w", dbPath, err)
	}

	dsn := sqliteURI(dbPath, "_pragma=query_only(ON)&_pragma=busy_timeout(5000)&_pragma=cache_size(-1000)")
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite read %q: %w", dbPath, err)
	}
	db.SetMaxOpenConns(4)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping sqlite %q: %w", dbPath, err)
	}
	return &Store{db: db}, nil
}

func sqliteURI(dbPath, rawQuery string) string {
	u := url.URL{
		Scheme:   "file",
		Path:     dbPath,
		RawQuery: rawQuery,
	}
	return u.String()
}

// Close closes the underlying database connection pool.
func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

// DB exposes the underlying *sql.DB for query packages.
func (s *Store) DB() *sql.DB {
	return s.db
}

// JournalMode returns the active SQLite journal mode (expected "wal").
func (s *Store) JournalMode(ctx context.Context) (string, error) {
	var mode string
	if err := s.db.QueryRowContext(ctx, `PRAGMA journal_mode;`).Scan(&mode); err != nil {
		return "", err
	}
	return mode, nil
}

// SchemaVersion returns the highest applied migration version.
func (s *Store) SchemaVersion(ctx context.Context) (int, error) {
	var ver int
	if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&ver); err != nil {
		return 0, err
	}
	return ver, nil
}

// UpsertBatch accumulates traffic records into traffic_hourly within a single transaction.
func (s *Store) UpsertBatch(ctx context.Context, records []TrafficRecord) error {
	if len(records) == 0 {
		return nil
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin upsert tx: %w", err)
	}
	stmtHour, err := tx.PrepareContext(ctx, `
		INSERT INTO traffic_hourly (hour_ts, session_id, app_name, iface, is_lan, proto, rx_bytes, tx_bytes)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (hour_ts, session_id, app_name, iface, is_lan, proto) DO UPDATE SET
			rx_bytes = rx_bytes + excluded.rx_bytes,
			tx_bytes = tx_bytes + excluded.tx_bytes;
	`)
	if err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("prepare hourly upsert: %w", err)
	}
	defer stmtHour.Close()

	stmtDay, err := tx.PrepareContext(ctx, `
		INSERT INTO traffic_daily (day_ts, app_name, iface, is_lan, proto, rx_bytes, tx_bytes)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (day_ts, app_name, iface, is_lan, proto) DO UPDATE SET
			rx_bytes = rx_bytes + excluded.rx_bytes,
			tx_bytes = tx_bytes + excluded.tx_bytes;
	`)
	if err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("prepare daily upsert: %w", err)
	}
	defer stmtDay.Close()

	for _, rec := range records {
		if rec.AppName == "" || (rec.RXBytes == 0 && rec.TXBytes == 0) {
			continue
		}
		rxBytes := clampInt64(rec.RXBytes)
		txBytes := clampInt64(rec.TXBytes)
		isLAN := 0
		if rec.IsLAN {
			isLAN = 1
		}
		proto := rec.Proto
		if proto == "" {
			proto = "unknown"
		}
		if _, err := stmtHour.ExecContext(ctx, rec.HourTS, rec.SessionID, rec.AppName, rec.Iface, isLAN, proto, rxBytes, txBytes); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("upsert hourly %q: %w", rec.AppName, err)
		}
		dayTS := (rec.HourTS / 86400) * 86400
		if _, err := stmtDay.ExecContext(ctx, dayTS, rec.AppName, rec.Iface, isLAN, proto, rxBytes, txBytes); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("upsert daily %q: %w", rec.AppName, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit upsert tx: %w", err)
	}
	return nil
}

func clampInt64(v uint64) int64 {
	if v > math.MaxInt64 {
		return math.MaxInt64
	}
	return int64(v)
}
