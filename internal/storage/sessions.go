package storage

import (
	"context"
	"fmt"
	"time"
)

// BootSession represents a recorded device boot window tracked by netlogd.
type BootSession struct {
	BootID     string
	BootTS     int64
	LastSeenTS int64
}

// UpsertBootSession records or updates the active boot session timestamps.
func (s *Store) UpsertBootSession(ctx context.Context, bootID string, bootTS, lastSeenTS int64) error {
	if bootID == "" || bootTS <= 0 {
		return nil
	}
	if lastSeenTS < bootTS {
		lastSeenTS = bootTS
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO boot_sessions (boot_id, boot_ts, last_seen_ts)
		VALUES (?, ?, ?)
		ON CONFLICT (boot_id) DO UPDATE SET
			boot_ts      = MIN(boot_sessions.boot_ts, excluded.boot_ts),
			last_seen_ts = MAX(boot_sessions.last_seen_ts, excluded.last_seen_ts)
	`, bootID, bootTS, lastSeenTS)
	if err != nil {
		return fmt.Errorf("upsert boot session %q: %w", bootID, err)
	}
	return nil
}

// ListBootSessions returns recorded boot sessions ordered newest-first.
// When limit <= 0, all recorded sessions are returned.
func (s *Store) ListBootSessions(ctx context.Context, limit int) ([]BootSession, error) {
	query := `SELECT boot_id, boot_ts, last_seen_ts FROM boot_sessions ORDER BY boot_ts DESC`
	var args []any
	if limit > 0 {
		query += ` LIMIT ?`
		args = append(args, limit)
	}
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list boot sessions: %w", err)
	}
	defer rows.Close()

	var sessions []BootSession
	for rows.Next() {
		var bs BootSession
		if err := rows.Scan(&bs.BootID, &bs.BootTS, &bs.LastSeenTS); err != nil {
			return nil, fmt.Errorf("scan boot session: %w", err)
		}
		sessions = append(sessions, bs)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate boot sessions: %w", err)
	}
	return sessions, nil
}

// BootTimeFromUptime computes the device boot timestamp from now and uptime seconds.
func BootTimeFromUptime(now time.Time, uptimeSec int64) time.Time {
	if uptimeSec < 0 {
		uptimeSec = 0
	}
	return now.Add(-time.Duration(uptimeSec) * time.Second).Truncate(time.Second)
}
