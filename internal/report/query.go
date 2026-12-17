package report

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

type AppUsage struct {
	App        string `json:"app"`
	Proto      string `json:"proto,omitempty"`
	RXBytes    uint64 `json:"rx_bytes"`
	TXBytes    uint64 `json:"tx_bytes"`
	TotalBytes uint64 `json:"total_bytes"`
}

type Totals struct {
	RXBytes    uint64 `json:"rx_bytes"`
	TXBytes    uint64 `json:"tx_bytes"`
	TotalBytes uint64 `json:"total_bytes"`
}

type Period struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
}

type SummaryReport struct {
	Period Period     `json:"period"`
	Unit   string     `json:"unit"`
	Total  Totals     `json:"total"`
	Apps   []AppUsage `json:"apps"`
}

type TimelinePoint struct {
	Timestamp  time.Time `json:"timestamp"`
	RXBytes    uint64    `json:"rx_bytes"`
	TXBytes    uint64    `json:"tx_bytes"`
	TotalBytes uint64    `json:"total_bytes"`
}

type AppReport struct {
	App     string          `json:"app"`
	Period  Period          `json:"period"`
	GroupBy string          `json:"group_by"`
	Unit    string          `json:"unit"`
	Total   Totals          `json:"total"`
	Points  []TimelinePoint `json:"points"`
}

// TimeBucket represents aggregated RX/TX bytes for a single time bucket in a timeline report.
type TimeBucket struct {
	Label      string `json:"label"`
	RXBytes    uint64 `json:"rx_bytes"`
	TXBytes    uint64 `json:"tx_bytes"`
	TotalBytes uint64 `json:"total_bytes"`
}

// TimelineReport represents traffic aggregated across time buckets (hour, day, week, month).
type TimelineReport struct {
	Period  Period       `json:"period"`
	GroupBy string       `json:"group_by"`
	Unit    string       `json:"unit"`
	Total   Totals       `json:"total"`
	Buckets []TimeBucket `json:"buckets"`
}

func startOfDay(t time.Time) time.Time {
	loc := t.Location()
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc)
}

func endOfDay(t time.Time) time.Time {
	loc := t.Location()
	return time.Date(t.Year(), t.Month(), t.Day(), 23, 59, 59, 0, loc)
}

func startOfWeek(t time.Time) time.Time {
	loc := t.Location()
	offset := (int(t.Weekday()) + 6) % 7 // Monday = 0, Sunday = 6
	d := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc)
	return d.AddDate(0, 0, -offset)
}

func TodayPeriod(now time.Time) Period {
	return Period{From: startOfDay(now), To: endOfDay(now)}
}

func DaysPeriod(now time.Time, days int) (Period, error) {
	if days <= 0 {
		return Period{}, fmt.Errorf("days must be positive, got %d", days)
	}
	from := startOfDay(now).AddDate(0, 0, -(days - 1))
	to := endOfDay(now)
	return Period{From: from, To: to}, nil
}

func MonthPeriod(ym string, loc *time.Location) (Period, error) {
	parsed, err := time.ParseInLocation("2006-01", ym, loc)
	if err != nil {
		return Period{}, fmt.Errorf("invalid year-month format %q: %w", ym, err)
	}
	from := time.Date(parsed.Year(), parsed.Month(), 1, 0, 0, 0, 0, loc)
	to := from.AddDate(0, 1, 0).Add(-time.Second)
	return Period{From: from, To: to}, nil
}

// ParseGroupBy normalizes short or long timeline grouping intervals (h/hour, d/day, w/week, m/month).
func ParseGroupBy(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "":
		return "", nil
	case "h", "hour":
		return "hour", nil
	case "d", "day":
		return "day", nil
	case "w", "week":
		return "week", nil
	case "m", "month":
		return "month", nil
	default:
		return "", fmt.Errorf("invalid --by %q: must be h/hour, d/day, w/week, or m/month", raw)
	}
}

func isoWeekPeriod(expr string, loc *time.Location) (Period, bool, error) {
	up := strings.ToUpper(strings.TrimSpace(expr))
	idx := strings.Index(up, "-W")
	if idx != 4 || len(up) < 7 || len(up) > 8 {
		return Period{}, false, nil
	}
	yr, err1 := strconv.Atoi(up[:4])
	wk, err2 := strconv.Atoi(up[6:])
	if err1 != nil || err2 != nil || wk < 1 || wk > 53 {
		return Period{}, true, fmt.Errorf("invalid ISO week %q (expected YYYY-Www)", expr)
	}
	// Jan 4 is always in ISO week 1.
	jan4 := time.Date(yr, 1, 4, 0, 0, 0, 0, loc)
	week1Mon := startOfWeek(jan4)
	from := week1Mon.AddDate(0, 0, (wk-1)*7)
	_, actualWk := from.ISOWeek()
	if actualWk != wk {
		return Period{}, true, fmt.Errorf("ISO week %q does not exist in year %d", expr, yr)
	}
	to := from.AddDate(0, 0, 7).Add(-time.Second)
	return Period{From: from, To: to}, true, nil
}

func parseFlexibleTimeWithBoot(s string, now time.Time, bootTime time.Time, isEnd bool) (time.Time, bool, error) {
	s = strings.TrimSpace(s)
	loc := now.Location()
	switch strings.ToLower(s) {
	case "hour":
		h := now.Truncate(time.Hour)
		if isEnd {
			return h.Add(time.Hour - time.Second), false, nil
		}
		return h, false, nil
	case "day", "today":
		if isEnd {
			return endOfDay(now), false, nil
		}
		return startOfDay(now), false, nil
	case "yesterday":
		y := now.AddDate(0, 0, -1)
		if isEnd {
			return endOfDay(y), false, nil
		}
		return startOfDay(y), false, nil
	case "week":
		w := startOfWeek(now)
		if isEnd {
			return w.AddDate(0, 0, 7).Add(-time.Second), false, nil
		}
		return w, false, nil
	case "month":
		m := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, loc)
		if isEnd {
			return m.AddDate(0, 1, 0).Add(-time.Second), false, nil
		}
		return m, false, nil
	case "year":
		y := time.Date(now.Year(), 1, 1, 0, 0, 0, 0, loc)
		if isEnd {
			return time.Date(now.Year(), 12, 31, 23, 59, 59, 0, loc), false, nil
		}
		return y, false, nil
	case "boot", "session":
		if bootTime.IsZero() {
			return time.Time{}, false, fmt.Errorf("boot time is unavailable")
		}
		if isEnd {
			return now, false, nil
		}
		return bootTime, false, nil
	}
	if wp, ok, err := isoWeekPeriod(s, loc); ok {
		if err != nil {
			return time.Time{}, false, err
		}
		if isEnd {
			return wp.To, false, nil
		}
		return wp.From, false, nil
	}
	if mp, err := MonthPeriod(s, loc); err == nil {
		if isEnd {
			return mp.To, false, nil
		}
		return mp.From, false, nil
	}
	for _, layout := range []string{"2006-01-02T15", "2006-01-02 15"} {
		if t, err := time.ParseInLocation(layout, s, loc); err == nil {
			if isEnd {
				return t.Add(time.Hour - time.Second), true, nil
			}
			return t, true, nil
		}
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05", "2006-01-02 15:04:05", "2006-01-02T15:04", "2006-01-02 15:04"} {
		if t, err := time.ParseInLocation(layout, s, loc); err == nil {
			return t, true, nil
		}
	}
	if d, err := time.ParseInLocation("2006-01-02", s, loc); err == nil {
		if isEnd {
			return endOfDay(d), false, nil
		}
		return startOfDay(d), false, nil
	}
	return time.Time{}, false, fmt.Errorf("invalid date/time %q (expected YYYY-MM-DD, YYYY-MM, YYYY-Www, YYYY-MM-DD HH, today, week, month, year, or boot)", s)
}

func DateRangePeriod(fromStr, toStr string, loc *time.Location) (Period, error) {
	return FlexibleRangePeriod(fromStr, toStr, time.Now().In(loc))
}

// FlexibleRangePeriod parses --from and optional --to into a Period.
// When toStr is empty, To defaults to now.
func FlexibleRangePeriod(fromStr, toStr string, now time.Time, bootTime ...time.Time) (Period, error) {
	if strings.TrimSpace(fromStr) == "" {
		return Period{}, fmt.Errorf("from date cannot be empty")
	}
	var bt time.Time
	if len(bootTime) > 0 {
		bt = bootTime[0]
	}
	from, _, err := parseFlexibleTimeWithBoot(fromStr, now, bt, false)
	if err != nil {
		return Period{}, fmt.Errorf("invalid from: %w", err)
	}
	to := now
	if strings.TrimSpace(toStr) != "" {
		to, _, err = parseFlexibleTimeWithBoot(toStr, now, bt, true)
		if err != nil {
			return Period{}, fmt.Errorf("invalid to: %w", err)
		}
	}
	if to.Before(from) {
		return Period{}, fmt.Errorf("to time %s cannot be before from time %s", to.Format(time.RFC3339), from.Format(time.RFC3339))
	}
	return Period{From: from, To: to}, nil
}

// ResolveTimeSpec resolves any single positional [when] specification into a Period:
// relative durations (6h, 24h, 7d, 2w, 1mo, 1y), named periods (hour, today, yesterday,
// week, last-week, month, last-month, year, all, boot, session), or calendar units
// (YYYY-MM-DD, YYYY-MM-DD HH, YYYY-Www, YYYY-MM).
func ResolveTimeSpec(spec string, now time.Time, bootTime time.Time) (Period, bool, error) {
	s := strings.TrimSpace(spec)
	if s == "" {
		return TodayPeriod(now), false, nil
	}
	lower := strings.ToLower(s)
	if lower == "boot" || lower == "session" {
		p, err := NamedPeriod(now, "boot", bootTime)
		return p, true, err
	}
	if lower == "hour" {
		h := now.Truncate(time.Hour)
		return Period{From: h, To: now}, false, nil
	}
	if p, err := NamedPeriod(now, lower, bootTime); err == nil {
		return p, false, nil
	}
	if wp, ok, err := isoWeekPeriod(s, now.Location()); ok {
		return wp, false, err
	}
	if mp, err := MonthPeriod(s, now.Location()); err == nil {
		return mp, false, nil
	}
	for _, layout := range []string{"2006-01-02T15", "2006-01-02 15"} {
		if t, err := time.ParseInLocation(layout, s, now.Location()); err == nil {
			return Period{From: t, To: t.Add(time.Hour - time.Second)}, false, nil
		}
	}
	if d, err := time.ParseInLocation("2006-01-02", s, now.Location()); err == nil {
		return Period{From: startOfDay(d), To: endOfDay(d)}, false, nil
	}
	if p, err := LastPeriod(now, s); err == nil {
		return p, false, nil
	} else if strings.Contains(err.Error(), "minimum granularity") {
		return Period{}, false, err
	}
	return Period{}, false, fmt.Errorf("invalid time spec %q (expected e.g. today, 7d, 2w, month, 2026-W51, 2026-12, 2026-12-17, or boot)", spec)
}

// NamedPeriod resolves human-friendly period names: today, yesterday, week/this-week,
// last-week, month/this-month, last-month, and boot.
func NamedPeriod(now time.Time, name string, bootTime time.Time) (Period, error) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "today":
		return TodayPeriod(now), nil
	case "yesterday":
		y := now.AddDate(0, 0, -1)
		return Period{From: startOfDay(y), To: endOfDay(y)}, nil
	case "week", "this-week":
		return Period{From: startOfWeek(now), To: endOfDay(now)}, nil
	case "last-week":
		thisWeek := startOfWeek(now)
		lastWeek := thisWeek.AddDate(0, 0, -7)
		return Period{From: lastWeek, To: thisWeek.Add(-time.Second)}, nil
	case "month", "this-month":
		from := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
		return Period{From: from, To: endOfDay(now)}, nil
	case "last-month":
		thisMonth := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
		lastMonth := thisMonth.AddDate(0, -1, 0)
		return Period{From: lastMonth, To: thisMonth.Add(-time.Second)}, nil
	case "year", "this-year":
		from := time.Date(now.Year(), 1, 1, 0, 0, 0, 0, now.Location())
		return Period{From: from, To: endOfDay(now)}, nil
	case "all":
		return Period{From: time.Unix(0, 0).In(now.Location()), To: endOfDay(now)}, nil
	case "boot":
		if bootTime.IsZero() {
			return Period{}, fmt.Errorf("boot time is unavailable")
		}
		if bootTime.After(now) {
			bootTime = now
		}
		return Period{From: bootTime, To: now}, nil
	default:
		return Period{}, fmt.Errorf("invalid --period %q: must be today, yesterday, week, last-week, month, last-month, year, all, or boot", name)
	}
}

// LastPeriod parses a relative duration like "24h", "7d", "2w", "3mo", or "1y" into a Period ending at now.
// Durations shorter than 1h are rejected because historical storage uses 1-hour buckets.
func LastPeriod(now time.Time, expr string) (Period, error) {
	expr = strings.TrimSpace(strings.ToLower(expr))
	if expr == "" {
		return Period{}, fmt.Errorf("last duration cannot be empty")
	}
	if strings.HasSuffix(expr, "mo") {
		nStr := strings.TrimSuffix(expr, "mo")
		n, err := strconv.Atoi(nStr)
		if err != nil || n <= 0 {
			return Period{}, fmt.Errorf("invalid --last duration %q: expected e.g. 24h, 7d, 2w, 1mo, 1y", expr)
		}
		return Period{From: startOfDay(now.AddDate(0, -n, 0)), To: endOfDay(now)}, nil
	}
	if strings.HasSuffix(expr, "y") {
		nStr := strings.TrimSuffix(expr, "y")
		n, err := strconv.Atoi(nStr)
		if err != nil || n <= 0 {
			return Period{}, fmt.Errorf("invalid --last duration %q: expected e.g. 24h, 7d, 2w, 1mo, 1y", expr)
		}
		return Period{From: startOfDay(now.AddDate(-n, 0, 0)), To: endOfDay(now)}, nil
	}
	if strings.HasSuffix(expr, "w") {
		nStr := strings.TrimSuffix(expr, "w")
		n, err := strconv.Atoi(nStr)
		if err != nil || n <= 0 {
			return Period{}, fmt.Errorf("invalid --last duration %q: expected e.g. 24h, 7d, 2w, 1mo, 1y", expr)
		}
		return DaysPeriod(now, n*7)
	}
	if strings.HasSuffix(expr, "d") {
		nStr := strings.TrimSuffix(expr, "d")
		n, err := strconv.Atoi(nStr)
		if err != nil || n <= 0 {
			return Period{}, fmt.Errorf("invalid --last duration %q: expected e.g. 24h, 7d, 2w, 1mo, 1y", expr)
		}
		return DaysPeriod(now, n)
	}
	d, err := time.ParseDuration(expr)
	if err != nil || d <= 0 {
		return Period{}, fmt.Errorf("invalid --last duration %q: expected e.g. 24h, 7d, 2w, 1mo, 1y", expr)
	}
	if d < time.Hour {
		return Period{}, fmt.Errorf("minimum granularity is 1h; use 'netlog top' for real-time monitoring")
	}
	return Period{From: now.Add(-d), To: now}, nil
}

func resolveScopeFilter(scope string) (string, []any, error) {
	switch scope {
	case "", "wan":
		return " AND is_lan = ?", []any{0}, nil
	case "lan":
		return " AND is_lan = ?", []any{1}, nil
	case "all":
		return "", nil, nil
	default:
		return "", nil, fmt.Errorf("invalid scope %q: must be 'wan', 'lan', or 'all'", scope)
	}
}

func QuerySummary(ctx context.Context, db *sql.DB, p Period, limit int) (SummaryReport, error) {
	return QuerySummaryWithFilters(ctx, db, p, limit, "", "wan", "all")
}

func resolveProtoFilter(proto string) (string, []any, error) {
	switch proto {
	case "", "all":
		return "", nil, nil
	case "tcp":
		return " AND proto = ?", []any{"tcp"}, nil
	case "udp":
		return " AND proto = ?", []any{"udp"}, nil
	default:
		return "", nil, fmt.Errorf("invalid proto %q: must be 'tcp', 'udp', or 'all'", proto)
	}
}

func normalizeProtoList(raw string) string {
	if raw == "" {
		return ""
	}
	var hasTCP, hasUDP, hasUnknown bool
	for _, part := range strings.Split(raw, ",") {
		switch strings.ToLower(strings.TrimSpace(part)) {
		case "tcp":
			hasTCP = true
		case "udp":
			hasUDP = true
		case "unknown":
			hasUnknown = true
		}
	}
	switch {
	case hasTCP && hasUDP:
		return "tcp/udp"
	case hasTCP:
		return "tcp"
	case hasUDP:
		return "udp"
	case hasUnknown:
		return "unknown"
	default:
		return ""
	}
}

// QueryOptions configures filtering and sorting for summary queries.
type QueryOptions struct {
	Limit     int
	Iface     string
	Scope     string
	Proto     string
	SortBy    string
	SessionID *int64
}

// SortApps sorts AppUsage rows by total, rx, tx, or name.
func SortApps(apps []AppUsage, sortBy string) error {
	switch sortBy {
	case "", "total":
		sort.Slice(apps, func(i, j int) bool {
			if apps[i].TotalBytes != apps[j].TotalBytes {
				return apps[i].TotalBytes > apps[j].TotalBytes
			}
			return apps[i].App < apps[j].App
		})
	case "rx":
		sort.Slice(apps, func(i, j int) bool {
			if apps[i].RXBytes != apps[j].RXBytes {
				return apps[i].RXBytes > apps[j].RXBytes
			}
			return apps[i].App < apps[j].App
		})
	case "tx":
		sort.Slice(apps, func(i, j int) bool {
			if apps[i].TXBytes != apps[j].TXBytes {
				return apps[i].TXBytes > apps[j].TXBytes
			}
			return apps[i].App < apps[j].App
		})
	case "name":
		sort.Slice(apps, func(i, j int) bool {
			return apps[i].App < apps[j].App
		})
	default:
		return fmt.Errorf("invalid sort %q: must be total, rx, tx, or name", sortBy)
	}
	return nil
}

// ListAppNames returns distinct application names recorded in the database.
func ListAppNames(ctx context.Context, db *sql.DB) ([]string, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT DISTINCT app_name FROM traffic_daily
		UNION
		SELECT DISTINCT app_name FROM traffic_hourly
		ORDER BY app_name ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		names = append(names, name)
	}
	return names, rows.Err()
}

func QuerySummaryWithFilters(ctx context.Context, db *sql.DB, p Period, limit int, iface, scope, proto string) (SummaryReport, error) {
	return QuerySummaryWithOptions(ctx, db, p, QueryOptions{
		Limit: limit,
		Iface: iface,
		Scope: scope,
		Proto: proto,
	})
}

func QuerySummaryWithOptions(ctx context.Context, db *sql.DB, p Period, opts QueryOptions) (SummaryReport, error) {
	limit, iface, scope, proto := opts.Limit, opts.Iface, opts.Scope, opts.Proto
	if err := SortApps(nil, opts.SortBy); err != nil {
		return SummaryReport{}, err
	}
	scopeClause, scopeArgs, err := resolveScopeFilter(scope)
	if err != nil {
		return SummaryReport{}, err
	}
	protoClause, protoArgs, err := resolveProtoFilter(proto)
	if err != nil {
		return SummaryReport{}, err
	}

	startTS := p.From.UTC().Truncate(time.Hour).Unix()
	endTS := p.To.UTC().Truncate(time.Hour).Unix()

	const daySec int64 = 86400
	firstFullDay := (startTS / daySec) * daySec
	if startTS%daySec != 0 {
		firstFullDay += daySec
	}
	endDay := (endTS / daySec) * daySec
	lastFullDay := endDay - daySec
	if endTS >= endDay+daySec-3600 {
		lastFullDay = endDay
	}

	extraClause := scopeClause + protoClause
	var extraArgs []any
	extraArgs = append(extraArgs, scopeArgs...)
	extraArgs = append(extraArgs, protoArgs...)
	if iface != "" {
		extraClause += " AND iface = ?"
		extraArgs = append(extraArgs, iface)
	}
	if opts.SessionID != nil {
		extraClause += " AND session_id = ?"
		extraArgs = append(extraArgs, *opts.SessionID)
	}

	var rows *sql.Rows
	if opts.SessionID == nil && firstFullDay <= lastFullDay {
		// Use pre-aggregated daily rollups for full UTC days and hourly rows only at boundaries.
		query := fmt.Sprintf(`
			SELECT app_name, COALESCE(GROUP_CONCAT(DISTINCT proto), ''), COALESCE(SUM(rx), 0), COALESCE(SUM(tx), 0)
			FROM (
				SELECT app_name, proto, rx_bytes AS rx, tx_bytes AS tx
				FROM traffic_daily
				WHERE day_ts >= ? AND day_ts <= ?%s
				UNION ALL
				SELECT app_name, proto, rx_bytes AS rx, tx_bytes AS tx
				FROM traffic_hourly
				WHERE ((hour_ts >= ? AND hour_ts < ?) OR (hour_ts >= ? AND hour_ts <= ?))%s
			)
			GROUP BY app_name
			ORDER BY (SUM(rx) + SUM(tx)) DESC, app_name ASC`, extraClause, extraClause)
		args := make([]any, 0, 6+2*len(extraArgs))
		args = append(args, firstFullDay, lastFullDay)
		args = append(args, extraArgs...)
		args = append(args, startTS, firstFullDay, lastFullDay+daySec, endTS)
		args = append(args, extraArgs...)
		rows, err = db.QueryContext(ctx, query, args...)
	} else {
		query := fmt.Sprintf(`SELECT app_name, COALESCE(GROUP_CONCAT(DISTINCT proto), ''), COALESCE(SUM(rx_bytes),0), COALESCE(SUM(tx_bytes),0) FROM traffic_hourly WHERE hour_ts >= ? AND hour_ts <= ?%s GROUP BY app_name ORDER BY (SUM(rx_bytes) + SUM(tx_bytes)) DESC, app_name ASC`, extraClause)
		args := make([]any, 0, 2+len(extraArgs))
		args = append(args, startTS, endTS)
		args = append(args, extraArgs...)
		rows, err = db.QueryContext(ctx, query, args...)
	}
	if err != nil {
		return SummaryReport{}, err
	}
	defer rows.Close()

	var apps []AppUsage
	var totalRX, totalTX uint64

	for rows.Next() {
		var app, rawProtos string
		var rx, tx uint64
		if err := rows.Scan(&app, &rawProtos, &rx, &tx); err != nil {
			return SummaryReport{}, err
		}
		totalBytes := rx + tx
		totalRX += rx
		totalTX += tx
		apps = append(apps, AppUsage{
			App:        app,
			Proto:      normalizeProtoList(rawProtos),
			RXBytes:    rx,
			TXBytes:    tx,
			TotalBytes: totalBytes,
		})
	}
	if err := rows.Err(); err != nil {
		return SummaryReport{}, err
	}

	if apps == nil {
		apps = []AppUsage{}
	}
	if err := SortApps(apps, opts.SortBy); err != nil {
		return SummaryReport{}, err
	}

	truncatedApps := apps
	if limit > 0 && len(truncatedApps) > limit {
		truncatedApps = truncatedApps[:limit]
	}

	return SummaryReport{
		Period: p,
		Unit:   "bytes",
		Total: Totals{
			RXBytes:    totalRX,
			TXBytes:    totalTX,
			TotalBytes: totalRX + totalTX,
		},
		Apps: truncatedApps,
	}, nil
}

func QueryApp(ctx context.Context, db *sql.DB, appName string, p Period, groupBy string) (AppReport, error) {
	return QueryAppWithFilters(ctx, db, appName, p, groupBy, "", "wan", "all")
}

func QueryAppWithFilters(ctx context.Context, db *sql.DB, appName string, p Period, groupBy string, iface, scope, proto string) (AppReport, error) {
	return QueryAppWithOptions(ctx, db, appName, p, groupBy, QueryOptions{
		Iface: iface,
		Scope: scope,
		Proto: proto,
	})
}

func QueryAppWithOptions(ctx context.Context, db *sql.DB, appName string, p Period, groupBy string, opts QueryOptions) (AppReport, error) {
	switch groupBy {
	case "hour", "day", "week", "month":
	default:
		return AppReport{}, fmt.Errorf("invalid groupBy %q: must be 'hour', 'day', 'week', or 'month'", groupBy)
	}
	scopeClause, scopeArgs, err := resolveScopeFilter(opts.Scope)
	if err != nil {
		return AppReport{}, err
	}
	protoClause, protoArgs, err := resolveProtoFilter(opts.Proto)
	if err != nil {
		return AppReport{}, err
	}

	startTS := p.From.UTC().Truncate(time.Hour).Unix()
	endTS := p.To.UTC().Truncate(time.Hour).Unix()

	extraClause := scopeClause + protoClause
	args := []any{appName, startTS, endTS}
	args = append(args, scopeArgs...)
	args = append(args, protoArgs...)
	if opts.Iface != "" {
		extraClause += " AND iface = ?"
		args = append(args, opts.Iface)
	}
	if opts.SessionID != nil {
		extraClause += " AND session_id = ?"
		args = append(args, *opts.SessionID)
	}

	query := fmt.Sprintf(`SELECT hour_ts, SUM(rx_bytes), SUM(tx_bytes) FROM traffic_hourly WHERE app_name = ? AND hour_ts >= ? AND hour_ts <= ?%s GROUP BY hour_ts ORDER BY hour_ts ASC`, extraClause)
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return AppReport{}, err
	}
	defer rows.Close()

	loc := p.From.Location()
	type bucketKey struct {
		sec int64
	}
	bucketMap := make(map[bucketKey]*TimelinePoint)
	var bucketKeys []bucketKey

	var totalRX, totalTX uint64

	for rows.Next() {
		var hourTS int64
		var rx, tx uint64
		if err := rows.Scan(&hourTS, &rx, &tx); err != nil {
			return AppReport{}, err
		}
		totalRX += rx
		totalTX += tx

		t := time.Unix(hourTS, 0).In(loc)
		var bTime time.Time
		switch groupBy {
		case "hour":
			bTime = t
		case "day":
			bTime = startOfDay(t)
		case "week":
			bTime = startOfWeek(t)
		case "month":
			bTime = time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, loc)
		}

		bk := bucketKey{sec: bTime.Unix()}
		pt, exists := bucketMap[bk]
		if !exists {
			pt = &TimelinePoint{
				Timestamp: bTime,
			}
			bucketMap[bk] = pt
			bucketKeys = append(bucketKeys, bk)
		}
		pt.RXBytes += rx
		pt.TXBytes += tx
		pt.TotalBytes = pt.RXBytes + pt.TXBytes
	}
	if err := rows.Err(); err != nil {
		return AppReport{}, err
	}

	sort.Slice(bucketKeys, func(i, j int) bool {
		return bucketKeys[i].sec < bucketKeys[j].sec
	})

	points := make([]TimelinePoint, 0, len(bucketKeys))
	for _, bk := range bucketKeys {
		points = append(points, *bucketMap[bk])
	}

	if points == nil {
		points = []TimelinePoint{}
	}

	return AppReport{
		App:     appName,
		Period:  p,
		GroupBy: groupBy,
		Unit:    "bytes",
		Total: Totals{
			RXBytes:    totalRX,
			TXBytes:    totalTX,
			TotalBytes: totalRX + totalTX,
		},
		Points: points,
	}, nil
}

// QueryTimeline aggregates traffic across time buckets (hour, day, week, or month).
func QueryTimeline(ctx context.Context, db *sql.DB, p Period, groupBy string, opts QueryOptions) (TimelineReport, error) {
	switch groupBy {
	case "hour", "day", "week", "month":
	default:
		return TimelineReport{}, fmt.Errorf("invalid groupBy %q: must be 'hour', 'day', 'week', or 'month'", groupBy)
	}
	scopeClause, scopeArgs, err := resolveScopeFilter(opts.Scope)
	if err != nil {
		return TimelineReport{}, err
	}
	protoClause, protoArgs, err := resolveProtoFilter(opts.Proto)
	if err != nil {
		return TimelineReport{}, err
	}

	startTS := p.From.UTC().Truncate(time.Hour).Unix()
	endTS := p.To.UTC().Truncate(time.Hour).Unix()

	extraClause := scopeClause + protoClause
	var extraArgs []any
	extraArgs = append(extraArgs, scopeArgs...)
	extraArgs = append(extraArgs, protoArgs...)
	if opts.Iface != "" {
		extraClause += " AND iface = ?"
		extraArgs = append(extraArgs, opts.Iface)
	}
	if opts.SessionID != nil {
		extraClause += " AND session_id = ?"
		extraArgs = append(extraArgs, *opts.SessionID)
	}

	var query string
	var args []any
	if groupBy != "hour" && opts.SessionID == nil {
		const daySec int64 = 86400
		startDay := (startTS / daySec) * daySec
		endDay := (endTS / daySec) * daySec
		query = fmt.Sprintf(`SELECT day_ts, SUM(rx_bytes), SUM(tx_bytes) FROM traffic_daily WHERE day_ts >= ? AND day_ts <= ?%s GROUP BY day_ts ORDER BY day_ts ASC`, extraClause)
		args = append(args, startDay, endDay)
		args = append(args, extraArgs...)
	} else {
		query = fmt.Sprintf(`SELECT hour_ts, SUM(rx_bytes), SUM(tx_bytes) FROM traffic_hourly WHERE hour_ts >= ? AND hour_ts <= ?%s GROUP BY hour_ts ORDER BY hour_ts ASC`, extraClause)
		args = append(args, startTS, endTS)
		args = append(args, extraArgs...)
	}

	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return TimelineReport{}, err
	}
	defer rows.Close()

	loc := p.From.Location()
	singleDay := p.From.In(loc).Format("2006-01-02") == p.To.In(loc).Format("2006-01-02")
	type bucketAcc struct {
		sortTS int64
		bucket TimeBucket
	}
	accMap := make(map[int64]*bucketAcc)
	var keys []int64
	var totalRX, totalTX uint64

	for rows.Next() {
		var ts int64
		var rx, tx uint64
		if err := rows.Scan(&ts, &rx, &tx); err != nil {
			return TimelineReport{}, err
		}
		totalRX += rx
		totalTX += tx

		t := time.Unix(ts, 0).In(loc)
		var bTime time.Time
		var label string
		switch groupBy {
		case "hour":
			bTime = t
			if singleDay {
				label = t.Format("15:00")
			} else {
				label = t.Format("2006-01-02 15:00")
			}
		case "day":
			bTime = startOfDay(t)
			label = bTime.Format("2006-01-02")
		case "week":
			bTime = startOfWeek(t)
			yr, wk := bTime.ISOWeek()
			label = fmt.Sprintf("%04d-W%02d", yr, wk)
		case "month":
			bTime = time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, loc)
			label = bTime.Format("2006-01")
		}

		k := bTime.Unix()
		acc, exists := accMap[k]
		if !exists {
			acc = &bucketAcc{sortTS: k, bucket: TimeBucket{Label: label}}
			accMap[k] = acc
			keys = append(keys, k)
		}
		acc.bucket.RXBytes += rx
		acc.bucket.TXBytes += tx
		acc.bucket.TotalBytes = acc.bucket.RXBytes + acc.bucket.TXBytes
	}
	if err := rows.Err(); err != nil {
		return TimelineReport{}, err
	}

	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	buckets := make([]TimeBucket, 0, len(keys))
	for _, k := range keys {
		buckets = append(buckets, accMap[k].bucket)
	}

	return TimelineReport{
		Period:  p,
		GroupBy: groupBy,
		Unit:    "bytes",
		Total: Totals{
			RXBytes:    totalRX,
			TXBytes:    totalTX,
			TotalBytes: totalRX + totalTX,
		},
		Buckets: buckets,
	}, nil
}
