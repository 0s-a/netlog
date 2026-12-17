package storage

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// BootSession represents a recorded device boot window tracked by netlogd.
type BootSession struct {
	ID         int64
	BootID     string
	StartedAt  int64
	EndedAt    int64
	RXBytes    uint64
	TXBytes    uint64
	TotalBytes uint64
}

// EnsureBootSession returns the session ID for bootID, creating a row if needed
// or reusing the existing row if netlogd restarted within the same OS boot.
func (s *Store) EnsureBootSession(ctx context.Context, bootID string, startedAt, now int64) (int64, error) {
	if bootID == "" || startedAt <= 0 {
		return 0, fmt.Errorf("invalid boot session parameters")
	}
	if now < startedAt {
		now = startedAt
	}
	if _, err := s.db.ExecContext(ctx, `
		INSERT INTO boot_sessions (boot_id, started_at, ended_at)
		VALUES (?, ?, ?)
		ON CONFLICT (boot_id) DO UPDATE SET
			started_at = MIN(boot_sessions.started_at, excluded.started_at),
			ended_at   = MAX(boot_sessions.ended_at, excluded.ended_at)
	`, bootID, startedAt, now); err != nil {
		return 0, fmt.Errorf("ensure boot session %q: %w", bootID, err)
	}

	var id int64
	if err := s.db.QueryRowContext(ctx, `SELECT id FROM boot_sessions WHERE boot_id = ?`, bootID).Scan(&id); err != nil {
		return 0, fmt.Errorf("query boot session id %q: %w", bootID, err)
	}
	return id, nil
}

// UpdateBootSessionEnd updates ended_at for the given boot session ID.
func (s *Store) UpdateBootSessionEnd(ctx context.Context, sessionID, endedAt int64) error {
	if sessionID <= 0 {
		return nil
	}
	if _, err := s.db.ExecContext(ctx, `
		UPDATE boot_sessions
		SET ended_at = MAX(ended_at, ?)
		WHERE id = ?
	`, endedAt, sessionID); err != nil {
		return fmt.Errorf("update boot session %d end: %w", sessionID, err)
	}
	return nil
}

// ListBootSessions returns recorded boot sessions ordered newest-first with aggregated RX/TX from traffic_hourly.
func (s *Store) ListBootSessions(ctx context.Context, limit int) ([]BootSession, error) {
	query := `
		SELECT
			bs.id,
			bs.boot_id,
			bs.started_at,
			bs.ended_at,
			COALESCE(SUM(th.rx_bytes), 0),
			COALESCE(SUM(th.tx_bytes), 0)
		FROM boot_sessions bs
		LEFT JOIN traffic_hourly th ON th.session_id = bs.id
		GROUP BY bs.id, bs.boot_id, bs.started_at, bs.ended_at
		ORDER BY bs.started_at DESC, bs.id DESC`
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
		if err := rows.Scan(&bs.ID, &bs.BootID, &bs.StartedAt, &bs.EndedAt, &bs.RXBytes, &bs.TXBytes); err != nil {
			return nil, fmt.Errorf("scan boot session: %w", err)
		}
		bs.TotalBytes = bs.RXBytes + bs.TXBytes
		sessions = append(sessions, bs)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate boot sessions: %w", err)
	}
	return sessions, nil
}

// ResolveBootSessionByOffset returns a boot session by non-positive offset (0 = newest, -1 = previous, ...).
func (s *Store) ResolveBootSessionByOffset(ctx context.Context, offset int) (BootSession, error) {
	if offset > 0 {
		return BootSession{}, fmt.Errorf("session offset must be <= 0 (0 = current, -1 = previous), got %d", offset)
	}
	skip := -offset
	var bs BootSession
	err := s.db.QueryRowContext(ctx, `
		SELECT id, boot_id, started_at, ended_at
		FROM boot_sessions
		ORDER BY started_at DESC, id DESC
		LIMIT 1 OFFSET ?
	`, skip).Scan(&bs.ID, &bs.BootID, &bs.StartedAt, &bs.EndedAt)
	if err != nil {
		if err == sql.ErrNoRows {
			return BootSession{}, fmt.Errorf("boot session at offset %d not found", offset)
		}
		return BootSession{}, fmt.Errorf("resolve boot session offset %d: %w", offset, err)
	}
	return bs, nil
}

// BootTimeFromUptime computes the device boot timestamp from now and uptime seconds.
func BootTimeFromUptime(now time.Time, uptimeSec int64) time.Time {
	if uptimeSec < 0 {
		uptimeSec = 0
	}
	return now.Add(-time.Duration(uptimeSec) * time.Second).Truncate(time.Second)
}
