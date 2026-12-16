package report

import (
	"context"
	"database/sql"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func TestPeriods(t *testing.T) {
	loc := time.UTC
	now := time.Date(2026, 3, 30, 15, 30, 0, 0, loc)

	// TodayPeriod
	tp := TodayPeriod(now)
	if tp.From.Year() != 2026 || tp.From.Month() != 3 || tp.From.Day() != 30 || tp.From.Hour() != 0 {
		t.Errorf("TodayPeriod From invalid: %v", tp.From)
	}

	// DaysPeriod
	dp, err := DaysPeriod(now, 3)
	if err != nil {
		t.Errorf("DaysPeriod error: %v", err)
	}
	if dp.From.Day() != 28 {
		t.Errorf("Expected From day 28, got %v", dp.From)
	}

	_, err = DaysPeriod(now, 0)
	if err == nil {
		t.Error("Expected error for days <= 0, got nil")
	}

	// MonthPeriod
	mp, err := MonthPeriod("2026-03", loc)
	if err != nil {
		t.Errorf("MonthPeriod error: %v", err)
	}
	if mp.From.Day() != 1 || mp.To.Day() != 31 {
		t.Errorf("MonthPeriod bounds invalid: %v to %v", mp.From, mp.To)
	}

	_, err = MonthPeriod("invalid", loc)
	if err == nil {
		t.Error("Expected error for invalid month format, got nil")
	}

	// DateRangePeriod
	drp, err := DateRangePeriod("2026-03-01", "2026-03-05", loc)
	if err != nil {
		t.Errorf("DateRangePeriod error: %v", err)
	}
	if drp.From.Day() != 1 || drp.To.Day() != 5 {
		t.Errorf("DateRangePeriod bounds invalid: %v to %v", drp.From, drp.To)
	}

	_, err = DateRangePeriod("2026-03-05", "2026-03-01", loc)
	if err == nil {
		t.Error("Expected error when to < from, got nil")
	}
}

func setupTestDB(t *testing.T) *sql.DB {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("failed to open test db: %v", err)
	}

	_, err = db.Exec(`
		CREATE TABLE traffic_hourly (
			hour_ts INTEGER NOT NULL,
			app_name TEXT NOT NULL,
			iface TEXT NOT NULL DEFAULT '',
			is_lan INTEGER NOT NULL DEFAULT 0,
			proto TEXT NOT NULL DEFAULT 'unknown',
			rx_bytes INTEGER NOT NULL,
			tx_bytes INTEGER NOT NULL,
			PRIMARY KEY (hour_ts, app_name, iface, is_lan, proto)
		) WITHOUT ROWID;
		CREATE TABLE traffic_daily (
			day_ts INTEGER NOT NULL,
			app_name TEXT NOT NULL,
			iface TEXT NOT NULL DEFAULT '',
			is_lan INTEGER NOT NULL DEFAULT 0,
			proto TEXT NOT NULL DEFAULT 'unknown',
			rx_bytes INTEGER NOT NULL,
			tx_bytes INTEGER NOT NULL,
			PRIMARY KEY (day_ts, app_name, iface, is_lan, proto)
		) WITHOUT ROWID;
	`)
	if err != nil {
		t.Fatalf("failed to create table: %v", err)
	}

	return db
}

func TestQuerySummary(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	ctx := context.Background()
	loc := time.UTC

	t1 := time.Date(2026, 3, 30, 10, 0, 0, 0, loc)
	t2 := time.Date(2026, 3, 30, 11, 0, 0, 0, loc)

	ts1 := t1.Unix()
	ts2 := t2.Unix()

	_, err := db.Exec(`INSERT INTO traffic_hourly (hour_ts, app_name, rx_bytes, tx_bytes) VALUES (?, ?, ?, ?)`, ts1, "appA", 100, 200)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`INSERT INTO traffic_hourly (hour_ts, app_name, rx_bytes, tx_bytes) VALUES (?, ?, ?, ?)`, ts2, "appA", 50, 50)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`INSERT INTO traffic_hourly (hour_ts, app_name, rx_bytes, tx_bytes) VALUES (?, ?, ?, ?)`, ts1, "appB", 1000, 2000)
	if err != nil {
		t.Fatal(err)
	}

	_, err = db.Exec(`INSERT INTO traffic_daily (day_ts, app_name, rx_bytes, tx_bytes) VALUES (?, ?, ?, ?)`,
		time.Date(2026, 3, 30, 0, 0, 0, 0, loc).Unix(), "appA", 150, 250)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`INSERT INTO traffic_daily (day_ts, app_name, rx_bytes, tx_bytes) VALUES (?, ?, ?, ?)`,
		time.Date(2026, 3, 30, 0, 0, 0, 0, loc).Unix(), "appB", 1000, 2000)
	if err != nil {
		t.Fatal(err)
	}

	p := Period{
		From: time.Date(2026, 3, 30, 0, 0, 0, 0, loc),
		To:   time.Date(2026, 3, 30, 23, 59, 59, 0, loc),
	}

	rep, err := QuerySummary(ctx, db, p, 1)
	if err != nil {
		t.Fatalf("QuerySummary error: %v", err)
	}

	// Total should reflect ALL apps (appB: 3000, appA: 400 => total 3400)
	if rep.Total.TotalBytes != 3400 {
		t.Errorf("Expected total 3400, got %d", rep.Total.TotalBytes)
	}

	// Apps should be sorted descending by total bytes (appB first) and limited to 1
	if len(rep.Apps) != 1 {
		t.Fatalf("Expected 1 app due to limit, got %d", len(rep.Apps))
	}
	if rep.Apps[0].App != "appB" {
		t.Errorf("Expected top app 'appB', got %q", rep.Apps[0].App)
	}
}

func TestQueryApp(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	ctx := context.Background()
	loc := time.UTC

	t1 := time.Date(2026, 3, 30, 10, 0, 0, 0, loc)
	t2 := time.Date(2026, 3, 30, 11, 0, 0, 0, loc)
	t3 := time.Date(2026, 3, 31, 10, 0, 0, 0, loc)

	_, _ = db.Exec(`INSERT INTO traffic_hourly (hour_ts, app_name, rx_bytes, tx_bytes) VALUES (?, ?, ?, ?)`, t1.Unix(), "appA", 100, 100)
	_, _ = db.Exec(`INSERT INTO traffic_hourly (hour_ts, app_name, rx_bytes, tx_bytes) VALUES (?, ?, ?, ?)`, t2.Unix(), "appA", 200, 200)
	_, _ = db.Exec(`INSERT INTO traffic_hourly (hour_ts, app_name, rx_bytes, tx_bytes) VALUES (?, ?, ?, ?)`, t3.Unix(), "appA", 300, 300)

	p := Period{
		From: time.Date(2026, 3, 30, 0, 0, 0, 0, loc),
		To:   time.Date(2026, 3, 31, 23, 59, 59, 0, loc),
	}

	// Group by hour
	repHour, err := QueryApp(ctx, db, "appA", p, "hour")
	if err != nil {
		t.Fatalf("QueryApp hour error: %v", err)
	}
	if len(repHour.Points) != 3 {
		t.Errorf("Expected 3 hourly points, got %d", len(repHour.Points))
	}

	// Group by day
	repDay, err := QueryApp(ctx, db, "appA", p, "day")
	if err != nil {
		t.Fatalf("QueryApp day error: %v", err)
	}
	if len(repDay.Points) != 2 {
		t.Errorf("Expected 2 daily points, got %d", len(repDay.Points))
	}
	if repDay.Points[0].TotalBytes != 600 {
		t.Errorf("Expected day 1 total 600, got %d", repDay.Points[0].TotalBytes)
	}
}

func TestQueryProtoFiltering(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	ctx := context.Background()
	loc := time.UTC
	t1 := time.Date(2026, 3, 30, 10, 0, 0, 0, loc)
	p := TodayPeriod(t1)

	dayTS := time.Date(2026, 3, 30, 0, 0, 0, 0, loc).Unix()
	_, err := db.Exec(`INSERT INTO traffic_hourly (hour_ts, app_name, iface, is_lan, proto, rx_bytes, tx_bytes) VALUES
		(?, 'firefox', 'wlan0', 0, 'tcp', 1000, 200),
		(?, 'firefox', 'wlan0', 0, 'udp', 500, 100)`, t1.Unix(), t1.Unix())
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`INSERT INTO traffic_daily (day_ts, app_name, iface, is_lan, proto, rx_bytes, tx_bytes) VALUES
		(?, 'firefox', 'wlan0', 0, 'tcp', 1000, 200),
		(?, 'firefox', 'wlan0', 0, 'udp', 500, 100)`, dayTS, dayTS)
	if err != nil {
		t.Fatal(err)
	}

	allRep, err := QuerySummaryWithFilters(ctx, db, p, 0, "", "wan", "all")
	if err != nil {
		t.Fatal(err)
	}
	if len(allRep.Apps) != 1 || allRep.Total.TotalBytes != 1800 {
		t.Fatalf("expected 1 grouped app with 1800 bytes for proto=all, got %+v", allRep)
	}

	tcpRep, err := QuerySummaryWithFilters(ctx, db, p, 0, "", "wan", "tcp")
	if err != nil {
		t.Fatal(err)
	}
	if tcpRep.Total.TotalBytes != 1200 {
		t.Fatalf("expected 1200 bytes for proto=tcp, got %d", tcpRep.Total.TotalBytes)
	}

	udpRep, err := QuerySummaryWithFilters(ctx, db, p, 0, "", "wan", "udp")
	if err != nil {
		t.Fatal(err)
	}
	if udpRep.Total.TotalBytes != 600 {
		t.Fatalf("expected 600 bytes for proto=udp, got %d", udpRep.Total.TotalBytes)
	}

	if _, err := QuerySummaryWithFilters(ctx, db, p, 0, "", "wan", "icmp"); err == nil {
		t.Fatal("expected error for invalid proto")
	}
}
