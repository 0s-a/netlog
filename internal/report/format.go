package report

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"text/tabwriter"
)

// FormatOptions controls table/chart rendering flags for report writers.
type FormatOptions struct {
	RawBytes bool
	Chart    bool
	NoHeader bool
	NoColor  bool
}

func renderBar(value, max uint64, width int) string {
	if width <= 0 {
		return ""
	}
	if max == 0 || value == 0 {
		return strings.Repeat("░", width)
	}
	filled := int(math.Round((float64(value) / float64(max)) * float64(width)))
	if filled > width {
		filled = width
	}
	if filled < 1 {
		filled = 1
	}
	return strings.Repeat("█", filled) + strings.Repeat("░", width-filled)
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
		defer cw.Flush()
		if !opts.NoHeader {
			if err := cw.Write([]string{"app", "rx_bytes", "tx_bytes", "total_bytes"}); err != nil {
				return err
			}
		}
		for _, app := range rep.Apps {
			record := []string{
				app.App,
				strconv.FormatUint(app.RXBytes, 10),
				strconv.FormatUint(app.TXBytes, 10),
				strconv.FormatUint(app.TotalBytes, 10),
			}
			if err := cw.Write(record); err != nil {
				return err
			}
		}
		return nil

	case "table":
		if len(rep.Apps) == 0 {
			_, err := fmt.Fprintln(w, "No traffic data recorded for this period.")
			return err
		}
		tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
		defer tw.Flush()

		if opts.Chart {
			if !opts.NoHeader {
				if _, err := fmt.Fprintln(tw, "APP\tRX\tTX\tTOTAL\tSHARE"); err != nil {
					return err
				}
			}
			for _, app := range rep.Apps {
				pct := 0.0
				if rep.Total.TotalBytes > 0 {
					pct = (float64(app.TotalBytes) / float64(rep.Total.TotalBytes)) * 100.0
				}
				share := fmt.Sprintf("%s %5.1f%%", renderBar(app.TotalBytes, rep.Total.TotalBytes, 10), pct)
				if _, err := fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n",
					app.App,
					FormatBytes(app.RXBytes, opts.RawBytes),
					FormatBytes(app.TXBytes, opts.RawBytes),
					FormatBytes(app.TotalBytes, opts.RawBytes),
					share,
				); err != nil {
					return err
				}
			}
			totalPct := 0.0
			if rep.Total.TotalBytes > 0 {
				totalPct = 100.0
			}
			if _, err := fmt.Fprintf(tw, "TOTAL\t%s\t%s\t%s\t%s %5.1f%%\n",
				FormatBytes(rep.Total.RXBytes, opts.RawBytes),
				FormatBytes(rep.Total.TXBytes, opts.RawBytes),
				FormatBytes(rep.Total.TotalBytes, opts.RawBytes),
				renderBar(rep.Total.TotalBytes, rep.Total.TotalBytes, 10),
				totalPct,
			); err != nil {
				return err
			}
			return nil
		}

		if !opts.NoHeader {
			if _, err := fmt.Fprintln(tw, "APP\tRX\tTX\tTOTAL"); err != nil {
				return err
			}
		}
		for _, app := range rep.Apps {
			if _, err := fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n",
				app.App,
				FormatBytes(app.RXBytes, opts.RawBytes),
				FormatBytes(app.TXBytes, opts.RawBytes),
				FormatBytes(app.TotalBytes, opts.RawBytes),
			); err != nil {
				return err
			}
		}
		if _, err := fmt.Fprintf(tw, "TOTAL\t%s\t%s\t%s\n",
			FormatBytes(rep.Total.RXBytes, opts.RawBytes),
			FormatBytes(rep.Total.TXBytes, opts.RawBytes),
			FormatBytes(rep.Total.TotalBytes, opts.RawBytes),
		); err != nil {
			return err
		}
		return nil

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
		defer cw.Flush()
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
		return nil

	case "table":
		if len(rep.Points) == 0 {
			_, err := fmt.Fprintf(w, "No traffic data recorded for application %q in this period.\n", rep.App)
			return err
		}
		tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
		defer tw.Flush()

		var maxPt uint64
		if opts.Chart {
			for _, pt := range rep.Points {
				if pt.TotalBytes > maxPt {
					maxPt = pt.TotalBytes
				}
			}
			if !opts.NoHeader {
				if _, err := fmt.Fprintln(tw, "TIMESTAMP\tRX\tTX\tTOTAL\tTREND"); err != nil {
					return err
				}
			}
		} else {
			if !opts.NoHeader {
				if _, err := fmt.Fprintln(tw, "TIMESTAMP\tRX\tTX\tTOTAL"); err != nil {
					return err
				}
			}
		}
		for _, pt := range rep.Points {
			tsStr := pt.Timestamp.Format("2006-01-02 15:04:05")
			if rep.GroupBy == "day" {
				tsStr = pt.Timestamp.Format("2006-01-02")
			}
			if opts.Chart {
				if _, err := fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n",
					tsStr,
					FormatBytes(pt.RXBytes, opts.RawBytes),
					FormatBytes(pt.TXBytes, opts.RawBytes),
					FormatBytes(pt.TotalBytes, opts.RawBytes),
					renderBar(pt.TotalBytes, maxPt, 10),
				); err != nil {
					return err
				}
				continue
			}
			if _, err := fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n",
				tsStr,
				FormatBytes(pt.RXBytes, opts.RawBytes),
				FormatBytes(pt.TXBytes, opts.RawBytes),
				FormatBytes(pt.TotalBytes, opts.RawBytes),
			); err != nil {
				return err
			}
		}
		if opts.Chart {
			if _, err := fmt.Fprintf(tw, "TOTAL\t%s\t%s\t%s\t\n",
				FormatBytes(rep.Total.RXBytes, opts.RawBytes),
				FormatBytes(rep.Total.TXBytes, opts.RawBytes),
				FormatBytes(rep.Total.TotalBytes, opts.RawBytes),
			); err != nil {
				return err
			}
			return nil
		}
		if _, err := fmt.Fprintf(tw, "TOTAL\t%s\t%s\t%s\n",
			FormatBytes(rep.Total.RXBytes, opts.RawBytes),
			FormatBytes(rep.Total.TXBytes, opts.RawBytes),
			FormatBytes(rep.Total.TotalBytes, opts.RawBytes),
		); err != nil {
			return err
		}
		return nil

	default:
		return fmt.Errorf("invalid format %q: must be table, json, or csv", format)
	}
}

func timeFormat(groupBy string) string {
	if groupBy == "day" {
		return "2006-01-02"
	}
	return "2006-01-02T15:04:05Z07:00"
}
