package report

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// FormatOptions controls table/chart rendering flags for report writers.
type FormatOptions struct {
	RawBytes bool
	Chart    bool
	NoHeader bool
	Color    bool
}

func colorize(enabled bool, code, s string) string {
	if !enabled || s == "" {
		return s
	}
	return code + s + "\033[0m"
}

func visibleRuneLen(s string) int {
	n := 0
	for i := 0; i < len(s); {
		if s[i] == '\033' && i+1 < len(s) && s[i+1] == '[' {
			j := i + 2
			for j < len(s) && ((s[j] >= '0' && s[j] <= '9') || s[j] == ';') {
				j++
			}
			if j < len(s) && s[j] == 'm' {
				i = j + 1
				continue
			}
		}
		_, size := utf8.DecodeRuneInString(s[i:])
		n++
		i += size
	}
	return n
}

func writeAlignedTable(w io.Writer, rows [][]string) error {
	return WriteAlignedTableStyled(w, rows, false)
}

func WriteAlignedTableStyled(w io.Writer, rows [][]string, withRules bool, rightAlign ...bool) error {
	if len(rows) == 0 {
		return nil
	}
	cols := len(rows[0])
	widths := make([]int, cols)
	for _, row := range rows {
		for c := 0; c < len(row) && c < cols; c++ {
			if l := visibleRuneLen(row[c]); l > widths[c] {
				widths[c] = l
			}
		}
	}
	totalWidth := (cols - 1) * 2
	for _, cw := range widths {
		totalWidth += cw
	}
	writeRule := func() error {
		if !withRules || totalWidth <= 0 {
			return nil
		}
		_, err := io.WriteString(w, "\033[90m"+strings.Repeat("─", totalWidth)+"\033[0m\n")
		return err
	}

	for rIdx, row := range rows {
		if withRules && rIdx == len(rows)-1 && len(rows) > 2 {
			if err := writeRule(); err != nil {
				return err
			}
		}
		for c := 0; c < len(row); c++ {
			if c > 0 {
				if _, err := io.WriteString(w, "  "); err != nil {
					return err
				}
			}
			pad := 0
			if c < cols {
				pad = widths[c] - visibleRuneLen(row[c])
			}
			isRight := c < len(rightAlign) && rightAlign[c]
			if isRight && pad > 0 {
				if _, err := io.WriteString(w, strings.Repeat(" ", pad)); err != nil {
					return err
				}
			}
			if _, err := io.WriteString(w, row[c]); err != nil {
				return err
			}
			if !isRight && c < len(row)-1 && pad > 0 {
				if _, err := io.WriteString(w, strings.Repeat(" ", pad)); err != nil {
					return err
				}
			}
		}
		if _, err := io.WriteString(w, "\n"); err != nil {
			return err
		}
		if withRules && rIdx == 0 && len(rows) > 1 {
			if err := writeRule(); err != nil {
				return err
			}
		}
	}
	return nil
}

var partialBlocks = []rune{' ', '▏', '▎', '▍', '▌', '▋', '▊', '▉'}

func renderBar(value, max uint64, width int) string {
	if width <= 0 {
		return ""
	}
	if max == 0 || value == 0 {
		return strings.Repeat("░", width)
	}
	ratio := float64(value) / float64(max)
	if ratio > 1 {
		ratio = 1
	}
	eighths := int(math.Round(ratio * float64(width*8)))
	if eighths < 1 {
		eighths = 1
	}
	if eighths > width*8 {
		eighths = width * 8
	}
	full := eighths / 8
	rem := eighths % 8

	var sb strings.Builder
	sb.Grow(width * 3)
	for i := 0; i < full; i++ {
		sb.WriteRune('█')
	}
	if full < width {
		if rem > 0 {
			sb.WriteRune(partialBlocks[rem])
			for i := full + 1; i < width; i++ {
				sb.WriteRune('░')
			}
		} else {
			for i := full; i < width; i++ {
				sb.WriteRune('░')
			}
		}
	}
	return sb.String()
}

func FormatBytes(b uint64, raw bool) string {
	if raw {
		return strconv.FormatUint(b, 10)
	}
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := uint64(unit), 0
	for n := b / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	units := []string{"KB", "MB", "GB", "TB", "PB", "EB"}
	return fmt.Sprintf("%.2f %s", float64(b)/float64(div), units[exp])
}

func WriteSummary(w io.Writer, rep SummaryReport, format string, rawBytes bool) error {
	return WriteSummaryWithOptions(w, rep, format, FormatOptions{RawBytes: rawBytes})
}

func WriteSummaryWithOptions(w io.Writer, rep SummaryReport, format string, opts FormatOptions) error {
	if format == "" {
		format = "table"
	}

	switch format {
	case "json":
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(rep)

	case "csv":
		cw := csv.NewWriter(w)
		if !opts.NoHeader {
			if err := cw.Write([]string{"app", "proto", "rx_bytes", "tx_bytes", "total_bytes"}); err != nil {
				return err
			}
		}
		for _, app := range rep.Apps {
			record := []string{
				app.App,
				app.Proto,
				strconv.FormatUint(app.RXBytes, 10),
				strconv.FormatUint(app.TXBytes, 10),
				strconv.FormatUint(app.TotalBytes, 10),
			}
			if err := cw.Write(record); err != nil {
				return err
			}
		}
		cw.Flush()
		return cw.Error()

	case "table":
		if len(rep.Apps) == 0 {
			_, err := fmt.Fprintln(w, "No traffic data recorded for this period.")
			return err
		}
		var rows [][]string
		protoOrDash := func(p string) string {
			if p == "" {
				return "-"
			}
			return p
		}

		if opts.Chart {
			if !opts.NoHeader {
				rows = append(rows, []string{
					colorize(opts.Color, "\033[1;37m", "APP"),
					colorize(opts.Color, "\033[1;37m", "PROTO"),
					colorize(opts.Color, "\033[1;37m", "RX"),
					colorize(opts.Color, "\033[1;37m", "TX"),
					colorize(opts.Color, "\033[1;37m", "TOTAL"),
					colorize(opts.Color, "\033[1;37m", "SHARE"),
				})
			}
			for _, app := range rep.Apps {
				pct := 0.0
				if rep.Total.TotalBytes > 0 {
					pct = (float64(app.TotalBytes) / float64(rep.Total.TotalBytes)) * 100.0
				}
				bar := colorize(opts.Color, "\033[36m", renderBar(app.TotalBytes, rep.Total.TotalBytes, 10))
				share := fmt.Sprintf("%s %5.1f%%", bar, pct)
				rows = append(rows, []string{
					app.App,
					colorize(opts.Color, "\033[90m", protoOrDash(app.Proto)),
					colorize(opts.Color, "\033[36m", FormatBytes(app.RXBytes, opts.RawBytes)),
					colorize(opts.Color, "\033[32m", FormatBytes(app.TXBytes, opts.RawBytes)),
					colorize(opts.Color, "\033[1m", FormatBytes(app.TotalBytes, opts.RawBytes)),
					share,
				})
			}
			totalPct := 0.0
			if rep.Total.TotalBytes > 0 {
				totalPct = 100.0
			}
			totalBar := colorize(opts.Color, "\033[1;36m", renderBar(rep.Total.TotalBytes, rep.Total.TotalBytes, 10))
			rows = append(rows, []string{
				colorize(opts.Color, "\033[1m", "TOTAL"),
				"",
				colorize(opts.Color, "\033[1;36m", FormatBytes(rep.Total.RXBytes, opts.RawBytes)),
				colorize(opts.Color, "\033[1;32m", FormatBytes(rep.Total.TXBytes, opts.RawBytes)),
				colorize(opts.Color, "\033[1;37m", FormatBytes(rep.Total.TotalBytes, opts.RawBytes)),
				fmt.Sprintf("%s %5.1f%%", totalBar, totalPct),
			})
			return WriteAlignedTableStyled(w, rows, opts.Color && !opts.NoHeader, false, false, true, true, true, false)
		}

		if !opts.NoHeader {
			rows = append(rows, []string{
				colorize(opts.Color, "\033[1;37m", "APP"),
				colorize(opts.Color, "\033[1;37m", "PROTO"),
				colorize(opts.Color, "\033[1;37m", "RX"),
				colorize(opts.Color, "\033[1;37m", "TX"),
				colorize(opts.Color, "\033[1;37m", "TOTAL"),
			})
		}
		for _, app := range rep.Apps {
			rows = append(rows, []string{
				app.App,
				colorize(opts.Color, "\033[90m", protoOrDash(app.Proto)),
				colorize(opts.Color, "\033[36m", FormatBytes(app.RXBytes, opts.RawBytes)),
				colorize(opts.Color, "\033[32m", FormatBytes(app.TXBytes, opts.RawBytes)),
				colorize(opts.Color, "\033[1m", FormatBytes(app.TotalBytes, opts.RawBytes)),
			})
		}
		rows = append(rows, []string{
			colorize(opts.Color, "\033[1m", "TOTAL"),
			"",
			colorize(opts.Color, "\033[1;36m", FormatBytes(rep.Total.RXBytes, opts.RawBytes)),
			colorize(opts.Color, "\033[1;32m", FormatBytes(rep.Total.TXBytes, opts.RawBytes)),
			colorize(opts.Color, "\033[1;37m", FormatBytes(rep.Total.TotalBytes, opts.RawBytes)),
		})
		return WriteAlignedTableStyled(w, rows, opts.Color && !opts.NoHeader, false, false, true, true, true)

	default:
		return fmt.Errorf("invalid format %q: must be table, json, or csv", format)
	}
}

func WriteApp(w io.Writer, rep AppReport, format string, rawBytes bool) error {
	return WriteAppWithOptions(w, rep, format, FormatOptions{RawBytes: rawBytes})
}

func WriteAppWithOptions(w io.Writer, rep AppReport, format string, opts FormatOptions) error {
	if format == "" {
		format = "table"
	}

	switch format {
	case "json":
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(rep)

	case "csv":
		cw := csv.NewWriter(w)
		if !opts.NoHeader {
			if err := cw.Write([]string{"timestamp", "rx_bytes", "tx_bytes", "total_bytes"}); err != nil {
				return err
			}
		}
		for _, pt := range rep.Points {
			tsStr := pt.Timestamp.Format(timeFormat(rep.GroupBy))
			record := []string{
				tsStr,
				strconv.FormatUint(pt.RXBytes, 10),
				strconv.FormatUint(pt.TXBytes, 10),
				strconv.FormatUint(pt.TotalBytes, 10),
			}
			if err := cw.Write(record); err != nil {
				return err
			}
		}
		cw.Flush()
		return cw.Error()

	case "table":
		if len(rep.Points) == 0 {
			_, err := fmt.Fprintf(w, "No traffic data recorded for application %q in this period.\n", rep.App)
			return err
		}
		var rows [][]string

		var maxPt uint64
		if opts.Chart {
			for _, pt := range rep.Points {
				if pt.TotalBytes > maxPt {
					maxPt = pt.TotalBytes
				}
			}
			if !opts.NoHeader {
				rows = append(rows, []string{
					colorize(opts.Color, "\033[1;37m", "TIMESTAMP"),
					colorize(opts.Color, "\033[1;37m", "RX"),
					colorize(opts.Color, "\033[1;37m", "TX"),
					colorize(opts.Color, "\033[1;37m", "TOTAL"),
					colorize(opts.Color, "\033[1;37m", "TREND"),
				})
			}
		} else {
			if !opts.NoHeader {
				rows = append(rows, []string{
					colorize(opts.Color, "\033[1;37m", "TIMESTAMP"),
					colorize(opts.Color, "\033[1;37m", "RX"),
					colorize(opts.Color, "\033[1;37m", "TX"),
					colorize(opts.Color, "\033[1;37m", "TOTAL"),
				})
			}
		}
		for _, pt := range rep.Points {
			tsStr := formatTimelineTimestamp(pt.Timestamp, rep.GroupBy)
			if opts.Chart {
				rows = append(rows, []string{
					tsStr,
					colorize(opts.Color, "\033[36m", FormatBytes(pt.RXBytes, opts.RawBytes)),
					colorize(opts.Color, "\033[32m", FormatBytes(pt.TXBytes, opts.RawBytes)),
					colorize(opts.Color, "\033[1m", FormatBytes(pt.TotalBytes, opts.RawBytes)),
					colorize(opts.Color, "\033[36m", renderBar(pt.TotalBytes, maxPt, 10)),
				})
				continue
			}
			rows = append(rows, []string{
				tsStr,
				colorize(opts.Color, "\033[36m", FormatBytes(pt.RXBytes, opts.RawBytes)),
				colorize(opts.Color, "\033[32m", FormatBytes(pt.TXBytes, opts.RawBytes)),
				colorize(opts.Color, "\033[1m", FormatBytes(pt.TotalBytes, opts.RawBytes)),
			})
		}
		if opts.Chart {
			rows = append(rows, []string{
				colorize(opts.Color, "\033[1m", "TOTAL"),
				colorize(opts.Color, "\033[1;36m", FormatBytes(rep.Total.RXBytes, opts.RawBytes)),
				colorize(opts.Color, "\033[1;32m", FormatBytes(rep.Total.TXBytes, opts.RawBytes)),
				colorize(opts.Color, "\033[1;37m", FormatBytes(rep.Total.TotalBytes, opts.RawBytes)),
				"",
			})
			return WriteAlignedTableStyled(w, rows, opts.Color && !opts.NoHeader, false, true, true, true, false)
		}
		rows = append(rows, []string{
			colorize(opts.Color, "\033[1m", "TOTAL"),
			colorize(opts.Color, "\033[1;36m", FormatBytes(rep.Total.RXBytes, opts.RawBytes)),
			colorize(opts.Color, "\033[1;32m", FormatBytes(rep.Total.TXBytes, opts.RawBytes)),
			colorize(opts.Color, "\033[1;37m", FormatBytes(rep.Total.TotalBytes, opts.RawBytes)),
		})
		return WriteAlignedTableStyled(w, rows, opts.Color && !opts.NoHeader, false, true, true, true)

	default:
		return fmt.Errorf("invalid format %q: must be table, json, or csv", format)
	}
}

func formatTimelineTimestamp(t time.Time, groupBy string) string {
	switch groupBy {
	case "day":
		return t.Format("2006-01-02")
	case "week":
		yr, wk := t.ISOWeek()
		return fmt.Sprintf("%04d-W%02d", yr, wk)
	case "month":
		return t.Format("2006-01")
	default:
		return t.Format("2006-01-02 15:04:05")
	}
}

// WriteTimelineWithOptions formats a TimelineReport as table, json, or csv.
func WriteTimelineWithOptions(w io.Writer, rep TimelineReport, format string, opts FormatOptions) error {
	if format == "" {
		format = "table"
	}

	switch format {
	case "json":
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(rep)

	case "csv":
		cw := csv.NewWriter(w)
		if !opts.NoHeader {
			if err := cw.Write([]string{"period", "rx_bytes", "tx_bytes", "total_bytes"}); err != nil {
				return err
			}
		}
		for _, b := range rep.Buckets {
			if err := cw.Write([]string{
				b.Label,
				strconv.FormatUint(b.RXBytes, 10),
				strconv.FormatUint(b.TXBytes, 10),
				strconv.FormatUint(b.TotalBytes, 10),
			}); err != nil {
				return err
			}
		}
		cw.Flush()
		return cw.Error()

	case "table":
		if len(rep.Buckets) == 0 {
			_, err := fmt.Fprintln(w, "No traffic data recorded for this period.")
			return err
		}
		var rows [][]string
		var maxBucket uint64
		if opts.Chart {
			for _, b := range rep.Buckets {
				if b.TotalBytes > maxBucket {
					maxBucket = b.TotalBytes
				}
			}
			if !opts.NoHeader {
				rows = append(rows, []string{
					colorize(opts.Color, "\033[1;37m", "PERIOD"),
					colorize(opts.Color, "\033[1;37m", "RX"),
					colorize(opts.Color, "\033[1;37m", "TX"),
					colorize(opts.Color, "\033[1;37m", "TOTAL"),
					colorize(opts.Color, "\033[1;37m", "TREND"),
				})
			}
		} else if !opts.NoHeader {
			rows = append(rows, []string{
				colorize(opts.Color, "\033[1;37m", "PERIOD"),
				colorize(opts.Color, "\033[1;37m", "RX"),
				colorize(opts.Color, "\033[1;37m", "TX"),
				colorize(opts.Color, "\033[1;37m", "TOTAL"),
			})
		}
		for _, b := range rep.Buckets {
			row := []string{
				b.Label,
				colorize(opts.Color, "\033[36m", FormatBytes(b.RXBytes, opts.RawBytes)),
				colorize(opts.Color, "\033[32m", FormatBytes(b.TXBytes, opts.RawBytes)),
				colorize(opts.Color, "\033[1m", FormatBytes(b.TotalBytes, opts.RawBytes)),
			}
			if opts.Chart {
				pct := 0.0
				if rep.Total.TotalBytes > 0 {
					pct = (float64(b.TotalBytes) / float64(rep.Total.TotalBytes)) * 100.0
				}
				bar := colorize(opts.Color, "\033[36m", renderBar(b.TotalBytes, maxBucket, 10))
				row = append(row, fmt.Sprintf("%s %5.1f%%", bar, pct))
			}
			rows = append(rows, row)
		}
		totRow := []string{
			colorize(opts.Color, "\033[1m", "TOTAL"),
			colorize(opts.Color, "\033[1;36m", FormatBytes(rep.Total.RXBytes, opts.RawBytes)),
			colorize(opts.Color, "\033[1;32m", FormatBytes(rep.Total.TXBytes, opts.RawBytes)),
			colorize(opts.Color, "\033[1;37m", FormatBytes(rep.Total.TotalBytes, opts.RawBytes)),
		}
		if opts.Chart {
			totRow = append(totRow, "")
		}
		rows = append(rows, totRow)
		return WriteAlignedTableStyled(w, rows, opts.Color && !opts.NoHeader, false, true, true, true, false)

	default:
		return fmt.Errorf("invalid format %q: must be table, json, or csv", format)
	}
}

func timeFormat(groupBy string) string {
	switch groupBy {
	case "day":
		return "2006-01-02"
	case "week":
		return "2006-01-02"
	case "month":
		return "2006-01"
	default:
		return "2006-01-02T15:04:05Z07:00"
	}
}
