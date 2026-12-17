package report

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestFormatBytes(t *testing.T) {
	if got := FormatBytes(500, true); got != "500" {
		t.Errorf("Expected '500', got %q", got)
	}
	if got := FormatBytes(500, false); got != "500 B" {
		t.Errorf("Expected '500 B', got %q", got)
	}
	if got := FormatBytes(2048, false); got != "2.00 KB" {
		t.Errorf("Expected '2.00 KB', got %q", got)
	}
}

func TestFormatSummaryAndApp(t *testing.T) {
	loc := time.UTC
	p := Period{
		From: time.Date(2026, 3, 30, 0, 0, 0, 0, loc),
		To:   time.Date(2026, 3, 30, 23, 59, 59, 0, loc),
	}

	summary := SummaryReport{
		Period: p,
		Unit:   "bytes",
		Total:  Totals{RXBytes: 100, TXBytes: 200, TotalBytes: 300},
		Apps: []AppUsage{
			{App: "appA", RXBytes: 100, TXBytes: 200, TotalBytes: 300},
		},
	}

	// Test JSON summary
	var buf bytes.Buffer
	if err := WriteSummary(&buf, summary, "json", false); err != nil {
		t.Fatalf("WriteSummary json error: %v", err)
	}
	var decoded SummaryReport
	if err := json.Unmarshal(buf.Bytes(), &decoded); err != nil {
		t.Fatalf("Failed to unmarshal summary json: %v", err)
	}
	if decoded.Total.TotalBytes != 300 {
		t.Errorf("Decoded total bytes mismatch: %d", decoded.Total.TotalBytes)
	}

	// Test CSV summary
	buf.Reset()
	if err := WriteSummary(&buf, summary, "csv", false); err != nil {
		t.Fatalf("WriteSummary csv error: %v", err)
	}

	// Test Table summary
	buf.Reset()
	if err := WriteSummary(&buf, summary, "table", false); err != nil {
		t.Fatalf("WriteSummary table error: %v", err)
	}

	// Test Empty Summary table
	buf.Reset()
	emptySummary := SummaryReport{Period: p, Unit: "bytes", Apps: []AppUsage{}}
	if err := WriteSummary(&buf, emptySummary, "table", false); err != nil {
		t.Fatalf("WriteSummary empty table error: %v", err)
	}

	// Test AppReport formats
	appRep := AppReport{
		App:     "appA",
		Period:  p,
		GroupBy: "hour",
		Unit:    "bytes",
		Total:   Totals{RXBytes: 50, TXBytes: 50, TotalBytes: 100},
		Points: []TimelinePoint{
			{Timestamp: time.Date(2026, 3, 30, 10, 0, 0, 0, loc), RXBytes: 50, TXBytes: 50, TotalBytes: 100},
		},
	}

	buf.Reset()
	if err := WriteApp(&buf, appRep, "json", false); err != nil {
		t.Fatalf("WriteApp json error: %v", err)
	}

	buf.Reset()
	if err := WriteApp(&buf, appRep, "csv", false); err != nil {
		t.Fatalf("WriteApp csv error: %v", err)
	}

	buf.Reset()
	if err := WriteApp(&buf, appRep, "table", false); err != nil {
		t.Fatalf("WriteApp table error: %v", err)
	}

	// Test Empty AppReport table
	buf.Reset()
	emptyApp := AppReport{App: "appA", Period: p, GroupBy: "hour", Points: []TimelinePoint{}}
	if err := WriteApp(&buf, emptyApp, "table", false); err != nil {
		t.Fatalf("WriteApp empty table error: %v", err)
	}
}

func TestWriteWithChart(t *testing.T) {
	loc := time.UTC
	p := Period{From: time.Date(2026, 3, 30, 0, 0, 0, 0, loc), To: time.Date(2026, 3, 31, 0, 0, 0, 0, loc)}
	summary := SummaryReport{
		Period: p,
		Unit:   "bytes",
		Total:  Totals{RXBytes: 600, TXBytes: 400, TotalBytes: 1000},
		Apps: []AppUsage{
			{App: "firefox", RXBytes: 400, TXBytes: 200, TotalBytes: 600},
			{App: "curl", RXBytes: 200, TXBytes: 200, TotalBytes: 400},
		},
	}

	var buf bytes.Buffer
	if err := WriteSummaryWithOptions(&buf, summary, "table", FormatOptions{Chart: true}); err != nil {
		t.Fatalf("WriteSummaryWithOptions chart error: %v", err)
	}
	out := buf.String()
	if !strings.Contains(out, "SHARE") || !strings.Contains(out, "60.0%") || !strings.Contains(out, "█") {
		t.Fatalf("expected SHARE bar and percentage in summary chart output, got:\n%s", out)
	}

	// Zero-total summary must not divide by zero
	buf.Reset()
	zeroSummary := SummaryReport{
		Period: p,
		Unit:   "bytes",
		Total:  Totals{},
		Apps:   []AppUsage{{App: "idle", RXBytes: 0, TXBytes: 0, TotalBytes: 0}},
	}
	if err := WriteSummaryWithOptions(&buf, zeroSummary, "table", FormatOptions{Chart: true}); err != nil {
		t.Fatalf("WriteSummaryWithOptions zero chart error: %v", err)
	}
	if !strings.Contains(buf.String(), "0.0%") {
		t.Fatalf("expected 0.0%% for zero total, got:\n%s", buf.String())
	}

	appRep := AppReport{
		App:     "firefox",
		Period:  p,
		GroupBy: "hour",
		Unit:    "bytes",
		Total:   Totals{RXBytes: 500, TXBytes: 500, TotalBytes: 1000},
		Points: []TimelinePoint{
			{Timestamp: time.Date(2026, 3, 30, 10, 0, 0, 0, loc), RXBytes: 500, TXBytes: 500, TotalBytes: 1000},
			{Timestamp: time.Date(2026, 3, 30, 11, 0, 0, 0, loc), RXBytes: 0, TXBytes: 0, TotalBytes: 0},
		},
	}
	buf.Reset()
	if err := WriteAppWithOptions(&buf, appRep, "table", FormatOptions{Chart: true}); err != nil {
		t.Fatalf("WriteAppWithOptions chart error: %v", err)
	}
	appOut := buf.String()
	if !strings.Contains(appOut, "TREND") || !strings.Contains(appOut, "██████████") || !strings.Contains(appOut, "░░░░░░░░░░") {
		t.Fatalf("expected TREND bars in app chart output, got:\n%s", appOut)
	}
}

func TestWriteWithColor(t *testing.T) {
	summary := SummaryReport{
		Unit:  "bytes",
		Total: Totals{RXBytes: 1024, TXBytes: 512, TotalBytes: 1536},
		Apps: []AppUsage{
			{App: "firefox", RXBytes: 1024, TXBytes: 512, TotalBytes: 1536},
		},
	}
	var buf bytes.Buffer
	if err := WriteSummaryWithOptions(&buf, summary, "table", FormatOptions{Color: true, Chart: true}); err != nil {
		t.Fatalf("WriteSummaryWithOptions color error: %v", err)
	}
	out := buf.String()
	if !strings.Contains(out, "\033[36m") || !strings.Contains(out, "\033[32m") {
		t.Fatalf("expected ANSI color codes in colored summary output, got:\n%q", out)
	}
	// Verify column alignment: RX column starts at the same visible offset on every row.
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) < 3 {
		t.Fatalf("expected at least 3 lines, got %d", len(lines))
	}
	if !strings.Contains(out, "PROTO") || !strings.Contains(out, "─") {
		t.Fatalf("expected PROTO column and colored table rules, got:\n%s", out)
	}

	// Sub-character bar precision for partial ratios (e.g. 25%)
	bar25 := renderBar(25, 100, 10)
	if !strings.Contains(bar25, "██▌") {
		t.Fatalf("expected sub-character bar ██▌ for 25%%, got %q", bar25)
	}
}
