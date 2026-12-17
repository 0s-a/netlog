package main

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/husam/netlog/internal/report"
	"github.com/spf13/cobra"
)

type bootSessionSummary struct {
	Offset     int       `json:"offset"`
	ID         int64     `json:"id"`
	BootID     string    `json:"boot_id"`
	Active     bool      `json:"active"`
	StartedAt  time.Time `json:"started_at"`
	EndedAt    time.Time `json:"ended_at"`
	Duration   string    `json:"duration"`
	RXBytes    uint64    `json:"rx_bytes"`
	TXBytes    uint64    `json:"tx_bytes"`
	TotalBytes uint64    `json:"total_bytes"`
}

func newSessionsCmd(nowFn func() time.Time, out io.Writer, opts *rootOptions) *cobra.Command {
	var f filterOptions
	var by string
	var chart bool

	cmd := &cobra.Command{
		Use:                "sessions [offset]",
		Aliases:            []string{"boot-sessions"},
		Short:              "List device boot sessions or inspect one session by offset (e.g. 0, -1)",
		DisableFlagParsing: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			var flagArgs []string
			var posArgs []string
			for _, a := range args {
				if isNegativeIntArg(a) {
					posArgs = append(posArgs, a)
					continue
				}
				flagArgs = append(flagArgs, a)
			}
			if err := cmd.Flags().Parse(flagArgs); err != nil {
				return usageErr(err)
			}
			if help, _ := cmd.Flags().GetBool("help"); help {
				return cmd.Help()
			}
			posArgs = append(posArgs, cmd.Flags().Args()...)
			if len(posArgs) > 1 {
				return usageErr(fmt.Errorf("accepts at most 1 arg(s), received %d", len(posArgs)))
			}
			args = posArgs

			format, err := resolveFormat(cmd, opts)
			if err != nil {
				return err
			}

			store, err := openDB(cmd, opts)
			if err != nil {
				return err
			}
			defer store.Close()

			now := nowFn()
			if len(args) == 1 {
				sid, period, err := resolveSessionByOffset(cmd, now, store, args[0])
				if err != nil {
					return err
				}
				qOpts := report.QueryOptions{
					Limit:     f.Limit,
					Iface:     f.Iface,
					Scope:     f.Scope,
					Proto:     f.Proto,
					SortBy:    f.SortBy,
					SessionID: sid,
				}
				if by != "" {
					tl, err := report.QueryTimeline(cmd.Context(), store.DB(), period, by, qOpts)
					if err != nil {
						return usageErrIfValidation(err)
					}
					return report.WriteTimelineWithOptions(out, tl, format, resolveFormatOptions(out, opts, chart))
				}
				summary, err := report.QuerySummaryWithOptions(cmd.Context(), store.DB(), period, qOpts)
				if err != nil {
					return usageErrIfValidation(err)
				}
				return report.WriteSummaryWithOptions(out, summary, format, resolveFormatOptions(out, opts, chart))
			}

			limit := f.Limit
			if limit == 0 && !cmd.Flags().Changed("limit") {
				limit = 20
			}
			sessions, err := store.ListBootSessions(cmd.Context(), limit)
			if err != nil {
				return err
			}

			curBootID := readBootID()
			items := make([]bootSessionSummary, 0, len(sessions))
			for idx, bs := range sessions {
				start := time.Unix(bs.StartedAt, 0).In(now.Location())
				end := time.Unix(bs.EndedAt, 0).In(now.Location())
				active := curBootID != "" && bs.BootID == curBootID
				if active && now.After(end) {
					end = now
				}
				rx, tx := bs.RXBytes, bs.TXBytes
				if f.Iface != "" || (f.Scope != "" && f.Scope != "all") || (f.Proto != "" && f.Proto != "all") {
					sid := bs.ID
					summary, err := report.QuerySummaryWithOptions(cmd.Context(), store.DB(), report.Period{From: start, To: end}, report.QueryOptions{
						Iface:     f.Iface,
						Scope:     f.Scope,
						Proto:     f.Proto,
						SessionID: &sid,
					})
					if err != nil {
						return usageErrIfValidation(err)
					}
					rx, tx = summary.Total.RXBytes, summary.Total.TXBytes
				}
				dur := end.Sub(start).Truncate(time.Second)
				if dur < 0 {
					dur = 0
				}
				items = append(items, bootSessionSummary{
					Offset:     -idx,
					ID:         bs.ID,
					BootID:     bs.BootID,
					Active:     active,
					StartedAt:  start,
					EndedAt:    end,
					Duration:   dur.String(),
					RXBytes:    rx,
					TXBytes:    tx,
					TotalBytes: rx + tx,
				})
			}

			return writeBootSessions(out, items, format, opts)
		},
	}

	addFilterFlags(cmd, &f, true)
	cmd.Flags().StringVar(&by, "by", "", "aggregate single-session timeline by 'hour', 'day', 'week', or 'month'")
	cmd.Flags().BoolVarP(&chart, "chart", "c", false, "include percentage share or trend bars in single-session output")
	_ = cmd.RegisterFlagCompletionFunc("by", completeFixedValues("hour", "day", "week", "month"))
	return cmd
}

func isNegativeIntArg(s string) bool {
	if len(s) < 2 || s[0] != '-' {
		return false
	}
	for i := 1; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func readBootID() string {
	raw, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(raw))
}

func writeBootSessions(out io.Writer, items []bootSessionSummary, format string, opts *rootOptions) error {
	switch format {
	case "json":
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(items)
	case "csv":
		cw := csv.NewWriter(out)
		if !opts.NoHeader {
			if err := cw.Write([]string{"offset", "boot_id", "active", "started_at", "ended_at", "duration", "rx_bytes", "tx_bytes", "total_bytes"}); err != nil {
				return err
			}
		}
		for _, it := range items {
			if err := cw.Write([]string{
				strconv.Itoa(it.Offset),
				it.BootID,
				strconv.FormatBool(it.Active),
				it.StartedAt.Format(time.RFC3339),
				it.EndedAt.Format(time.RFC3339),
				it.Duration,
				strconv.FormatUint(it.RXBytes, 10),
				strconv.FormatUint(it.TXBytes, 10),
				strconv.FormatUint(it.TotalBytes, 10),
			}); err != nil {
				return err
			}
		}
		cw.Flush()
		return cw.Error()
	case "table":
		if len(items) == 0 {
			_, err := fmt.Fprintln(out, "No boot sessions recorded yet.")
			return err
		}
		useColor := !resolveNoColor(out, opts)
		color := func(code, s string) string {
			if !useColor || s == "" {
				return s
			}
			return code + s + "\033[0m"
		}
		var rows [][]string
		if !opts.NoHeader {
			rows = append(rows, []string{
				color("\033[1;37m", "OFFSET"),
				color("\033[1;37m", "BOOT ID"),
				color("\033[1;37m", "STARTED"),
				color("\033[1;37m", "DURATION"),
				color("\033[1;37m", "RX"),
				color("\033[1;37m", "TX"),
				color("\033[1;37m", "TOTAL"),
			})
		}
		for _, it := range items {
			shortID := it.BootID
			if len(shortID) > 8 {
				shortID = shortID[:8]
			}
			dur := it.Duration
			if it.Active {
				dur += " " + color("\033[32m", "(active)")
			}
			rows = append(rows, []string{
				strconv.Itoa(it.Offset),
				shortID,
				it.StartedAt.Format("2006-01-02 15:04"),
				dur,
				color("\033[36m", report.FormatBytes(it.RXBytes, opts.RawBytes)),
				color("\033[32m", report.FormatBytes(it.TXBytes, opts.RawBytes)),
				color("\033[1m", report.FormatBytes(it.TotalBytes, opts.RawBytes)),
			})
		}
		return writeSimpleAlignedTable(out, rows)
	default:
		return usageErr(fmt.Errorf("invalid --format %q: must be table, json, or csv", format))
	}
}

func writeSimpleAlignedTable(w io.Writer, rows [][]string) error {
	if len(rows) == 0 {
		return nil
	}
	cols := len(rows[0])
	widths := make([]int, cols)
	for _, row := range rows {
		for c := 0; c < len(row) && c < cols; c++ {
			if l := stripANSILen(row[c]); l > widths[c] {
				widths[c] = l
			}
		}
	}
	for _, row := range rows {
		for c := 0; c < len(row); c++ {
			if c > 0 {
				if _, err := io.WriteString(w, "  "); err != nil {
					return err
				}
			}
			if _, err := io.WriteString(w, row[c]); err != nil {
				return err
			}
			if c < len(row)-1 {
				if pad := widths[c] - stripANSILen(row[c]); pad > 0 {
					if _, err := io.WriteString(w, strings.Repeat(" ", pad)); err != nil {
						return err
					}
				}
			}
		}
		if _, err := io.WriteString(w, "\n"); err != nil {
			return err
		}
	}
	return nil
}

func stripANSILen(s string) int {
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
