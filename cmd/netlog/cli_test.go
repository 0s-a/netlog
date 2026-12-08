package main

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/husam/netlog/internal/report"
	"github.com/husam/netlog/internal/storage"
)

func seedTestDB(t *testing.T) string {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "netlog.db")
	store, err := storage.OpenWrite(dbPath)
	if err != nil {
		t.Fatalf("OpenWrite: %v", err)
	}
	defer store.Close()

	ctx := context.Background()
	now := time.Now().Truncate(time.Hour)
	hourTS := storage.HourBucket(now)

	records := []storage.TrafficRecord{
		{
			HourTS:  hourTS,
			AppName: "firefox",
			RXBytes: 1000,
			TXBytes: 500,
		},
		{
			HourTS:  hourTS,
			AppName: "curl",
			RXBytes: 200,
			TXBytes: 100,
		},
	}

	if err := store.UpsertBatch(ctx, records); err != nil {
		t.Fatalf("UpsertBatch: %v", err)
	}

	return dbPath
}

func TestCLI_TodayJSON(t *testing.T) {
	dbPath := seedTestDB(t)
	var buf bytes.Buffer
	nowFn := func() time.Time { return time.Now() }

	rootCmd := NewRootCmd(nowFn, &buf)
	rootCmd.SetArgs([]string{"today", "--db", dbPath, "--json"})

	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("today command failed: %v", err)
	}

	var summary report.SummaryReport
	if err := json.Unmarshal(buf.Bytes(), &summary); err != nil {
		t.Fatalf("failed to unmarshal JSON output %q: %v", buf.String(), err)
	}

	if len(summary.Apps) != 2 {
		t.Fatalf("expected 2 apps in summary, got %d", len(summary.Apps))
	}
}

func TestCLI_ReportCSV(t *testing.T) {
	dbPath := seedTestDB(t)
	var buf bytes.Buffer
	nowFn := func() time.Time { return time.Now() }

	rootCmd := NewRootCmd(nowFn, &buf)
	rootCmd.SetArgs([]string{"report", "--db", dbPath, "--days", "7", "--csv"})

	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("report command failed: %v", err)
	}

	output := buf.String()
	if !strings.Contains(output, "app,rx_bytes,tx_bytes,total_bytes") {
		t.Fatalf("expected CSV header, got %q", output)
	}
	if !strings.Contains(output, "firefox") || !strings.Contains(output, "curl") {
		t.Fatalf("expected firefox and curl in CSV output, got %q", output)
	}
}

func TestCLI_AppHourlyJSON(t *testing.T) {
	dbPath := seedTestDB(t)
	var buf bytes.Buffer
	nowFn := func() time.Time { return time.Now() }

	rootCmd := NewRootCmd(nowFn, &buf)
	rootCmd.SetArgs([]string{"app", "firefox", "--db", dbPath, "--by", "hour", "--json"})

	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("app command failed: %v", err)
	}

	var appRep report.AppReport
	if err := json.Unmarshal(buf.Bytes(), &appRep); err != nil {
		t.Fatalf("failed to unmarshal AppReport JSON %q: %v", buf.String(), err)
	}

	if appRep.App != "firefox" {
		t.Fatalf("expected app name 'firefox', got %q", appRep.App)
	}
}

func TestCLI_FlagValidationErrors(t *testing.T) {
	var buf bytes.Buffer
	nowFn := func() time.Time { return time.Now() }

	// Test conflicting --json and --csv
	rootCmd := NewRootCmd(nowFn, &buf)
	rootCmd.SetArgs([]string{"today", "--json", "--csv"})
	if err := rootCmd.Execute(); err == nil {
		t.Fatal("expected error for conflicting --json and --csv, got nil")
	}

	// Test conflicting --days and --month in report
	rootCmd2 := NewRootCmd(nowFn, &buf)
	rootCmd2.SetArgs([]string{"report", "--days", "7", "--month", "2026-12"})
	if err := rootCmd2.Execute(); err == nil {
		t.Fatal("expected error for conflicting --days and --month, got nil")
	}
}
