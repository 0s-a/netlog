package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

func newManCmd(out io.Writer) *cobra.Command {
	var dir string

	cmd := &cobra.Command{
		Use:    "man",
		Short:  "Generate roff man pages for netlog",
		Hidden: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return err
			}
			count, err := generateManPages(cmd.Root(), dir)
			if err != nil {
				return err
			}
			_, err = fmt.Fprintf(out, "Generated %d man page(s) in %s\n", count, dir)
			return err
		},
	}

	cmd.Flags().StringVar(&dir, "dir", "man", "output directory for generated man pages")
	return cmd
}

func generateManPages(cmd *cobra.Command, dir string) (int, error) {
	if cmd.Hidden {
		return 0, nil
	}
	name := strings.ReplaceAll(cmd.CommandPath(), " ", "-")
	path := filepath.Join(dir, name+".1")
	if err := writeManPage(cmd, path); err != nil {
		return 0, err
	}
	count := 1
	for _, sub := range cmd.Commands() {
		if sub.Hidden || !sub.IsAvailableCommand() {
			continue
		}
		n, err := generateManPages(sub, dir)
		if err != nil {
			return count, err
		}
		count += n
	}
	return count, nil
}

func writeManPage(cmd *cobra.Command, path string) error {
	var b strings.Builder
	title := strings.ToUpper(strings.ReplaceAll(cmd.CommandPath(), " ", "\\-"))
	now := time.Now().UTC()
	if sde := os.Getenv("SOURCE_DATE_EPOCH"); sde != "" {
		if sec, err := strconv.ParseInt(sde, 10, 64); err == nil {
			now = time.Unix(sec, 0).UTC()
		}
	}
	date := now.Format("2006-01-02")

	fmt.Fprintf(&b, ".TH %q 1 %q %q %q\n", title, date, "netlog "+Version, "User Commands")
	fmt.Fprintf(&b, ".SH NAME\n%s \\- %s\n", strings.ReplaceAll(cmd.CommandPath(), " ", "\\-"), escapeRoff(cmd.Short))
	fmt.Fprintf(&b, ".SH SYNOPSIS\n.B %s\n", escapeRoff(cmd.UseLine()))
	if cmd.Long != "" {
		fmt.Fprintf(&b, ".SH DESCRIPTION\n%s\n", escapeRoff(cmd.Long))
	} else {
		fmt.Fprintf(&b, ".SH DESCRIPTION\n%s.\n", escapeRoff(cmd.Short))
	}

	writeFlagSection := func(heading string, fs *pflag.FlagSet) {
		var lines []string
		fs.VisitAll(func(fl *pflag.Flag) {
			if fl.Hidden {
				return
			}
			var opt string
			if fl.Shorthand != "" {
				opt = fmt.Sprintf("\\fB\\-%s\\fR, \\fB\\-\\-%s\\fR", fl.Shorthand, fl.Name)
			} else {
				opt = fmt.Sprintf("\\fB\\-\\-%s\\fR", fl.Name)
			}
			if fl.Value.Type() != "bool" {
				opt += fmt.Sprintf("=\\fI%s\\fR", fl.Value.Type())
			}
			lines = append(lines, fmt.Sprintf(".TP\n%s\n%s\n", opt, escapeRoff(fl.Usage)))
		})
		if len(lines) > 0 {
			fmt.Fprintf(&b, ".SH %s\n%s", heading, strings.Join(lines, ""))
		}
	}

	writeFlagSection("OPTIONS", cmd.NonInheritedFlags())
	writeFlagSection("GLOBAL OPTIONS", cmd.InheritedFlags())

	var seeAlso []string
	if cmd.HasParent() {
		seeAlso = append(seeAlso, fmt.Sprintf(".BR %s (1)", strings.ReplaceAll(cmd.Parent().CommandPath(), " ", "-")))
	}
	for _, sub := range cmd.Commands() {
		if sub.Hidden || !sub.IsAvailableCommand() {
			continue
		}
		seeAlso = append(seeAlso, fmt.Sprintf(".BR %s (1)", strings.ReplaceAll(sub.CommandPath(), " ", "-")))
	}
	if len(seeAlso) > 0 {
		fmt.Fprintf(&b, ".SH SEE ALSO\n%s\n", strings.Join(seeAlso, ",\n"))
	}

	return os.WriteFile(path, []byte(b.String()), 0o644)
}

func escapeRoff(s string) string {
	s = strings.ReplaceAll(s, "\\", "\\\\")
	s = strings.ReplaceAll(s, "-", "\\-")
	return s
}
