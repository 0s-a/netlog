package report

import (
	"bytes"
	"encoding/json"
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
