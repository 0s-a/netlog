package storage

import (
	"context"
	"fmt"
	"time"
)

// PruneOlderThan deletes hourly records strictly older than cutoff's UTC hour bucket,
// and removes daily rollup rows strictly older than cutoff's UTC day.
func (s *Store) PruneOlderThan(ctx context.Context, cutoff time.Time) (int64, error) {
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
	if _, err := s.db.ExecContext(ctx, `DELETE FROM boot_sessions WHERE last_seen_ts < ?`, cutoffTS); err != nil {
		return n + nDaily, fmt.Errorf("prune boot sessions older than %d: %w", cutoffTS, err)
	}
	return n + nDaily, nil
}
