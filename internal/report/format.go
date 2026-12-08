package report

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"text/tabwriter"
)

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
		if err := cw.Write([]string{"app", "rx_bytes", "tx_bytes", "total_bytes"}); err != nil {
			return err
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

		if _, err := fmt.Fprintln(tw, "APP\tRX\tTX\tTOTAL"); err != nil {
			return err
		}
		for _, app := range rep.Apps {
			if _, err := fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n",
				app.App,
				FormatBytes(app.RXBytes, rawBytes),
				FormatBytes(app.TXBytes, rawBytes),
				FormatBytes(app.TotalBytes, rawBytes),
			); err != nil {
				return err
			}
		}
		if _, err := fmt.Fprintf(tw, "TOTAL\t%s\t%s\t%s\n",
			FormatBytes(rep.Total.RXBytes, rawBytes),
			FormatBytes(rep.Total.TXBytes, rawBytes),
			FormatBytes(rep.Total.TotalBytes, rawBytes),
		); err != nil {
			return err
		}
		return nil

	default:
		return fmt.Errorf("invalid format %q: must be table, json, or csv", format)
	}
}

func WriteApp(w io.Writer, rep AppReport, format string, rawBytes bool) error {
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
		if err := cw.Write([]string{"timestamp", "rx_bytes", "tx_bytes", "total_bytes"}); err != nil {
			return err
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

		if _, err := fmt.Fprintln(tw, "TIMESTAMP\tRX\tTX\tTOTAL"); err != nil {
			return err
		}
		for _, pt := range rep.Points {
			tsStr := pt.Timestamp.Format("2006-01-02 15:04:05")
			if rep.GroupBy == "day" {
				tsStr = pt.Timestamp.Format("2006-01-02")
			}
			if _, err := fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n",
				tsStr,
				FormatBytes(pt.RXBytes, rawBytes),
				FormatBytes(pt.TXBytes, rawBytes),
				FormatBytes(pt.TotalBytes, rawBytes),
			); err != nil {
				return err
			}
		}
		if _, err := fmt.Fprintf(tw, "TOTAL\t%s\t%s\t%s\n",
			FormatBytes(rep.Total.RXBytes, rawBytes),
			FormatBytes(rep.Total.TXBytes, rawBytes),
			FormatBytes(rep.Total.TotalBytes, rawBytes),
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
