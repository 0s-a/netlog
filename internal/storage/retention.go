package storage

import (
	"context"
	"fmt"
	"time"
)

// PruneOlderThan deletes hourly records strictly older than cutoff's UTC hour bucket,
// removes daily rollup rows strictly older than cutoff's UTC day, and prunes ended
// boot_sessions that no longer have hourly traffic.
func (s *Store) PruneOlderThan(ctx context.Context, cutoff time.Time) (int64, error) {
	return s.PruneOlderThanWithActive(ctx, cutoff)
}

// PruneOlderThanWithActive behaves like PruneOlderThan while excluding activeSessionIDs from session pruning.
func (s *Store) PruneOlderThanWithActive(ctx context.Context, cutoff time.Time, activeSessionIDs ...int64) (int64, error) {
	cutoffTS := HourBucket(cutoff)
	cutoffDayTS := (cutoffTS / 86400) * 86400

	res, err := s.db.ExecContext(ctx, `DELETE FROM traffic_hourly WHERE hour_ts < ?`, cutoffTS)
	if err != nil {
		return 0, fmt.Errorf("prune records older than %d: %w", cutoffTS, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("prune rows affected: %w", err)
	}

	resDaily, err := s.db.ExecContext(ctx, `DELETE FROM traffic_daily WHERE day_ts < ?`, cutoffDayTS)
	if err != nil {
		return n, fmt.Errorf("prune daily records older than %d: %w", cutoffDayTS, err)
	}
	nDaily, err := resDaily.RowsAffected()
	if err != nil {
		return n, fmt.Errorf("prune daily rows affected: %w", err)
	}

	pruneSessionsSQL := `
		DELETE FROM boot_sessions
		WHERE ended_at < ?
		  AND NOT EXISTS (SELECT 1 FROM traffic_hourly th WHERE th.session_id = boot_sessions.id)`
	args := []any{cutoffTS}
	if len(activeSessionIDs) > 0 {
		pruneSessionsSQL += ` AND id NOT IN (`
		for i, id := range activeSessionIDs {
			if i > 0 {
				pruneSessionsSQL += `,`
			}
			pruneSessionsSQL += `?`
			args = append(args, id)
		}
		pruneSessionsSQL += `)`
	}
	if _, err := s.db.ExecContext(ctx, pruneSessionsSQL, args...); err != nil {
		return n + nDaily, fmt.Errorf("prune boot sessions older than %d: %w", cutoffTS, err)
	}
	return n + nDaily, nil
}
