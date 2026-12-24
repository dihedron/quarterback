// Package logbook is the logbook object of the command line: sidera
// logbook list | show | diff, over the run records of spec §11.
package logbook

import (
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/dihedron/sidera/internal/exitcode"
	rec "github.com/dihedron/sidera/internal/logbook"
	"github.com/dihedron/sidera/internal/output"
)

// Stdout is where the commands print; tests replace it.
var Stdout io.Writer = os.Stdout

// Logbook groups the verbs on the logbook.
type Logbook struct {
	List List `command:"list" description:"List the run records, newest first"`
	Show Show `command:"show" description:"Print the events of a run"`
	Diff Diff `command:"diff" description:"Compare the operation outcomes of two runs"`
}

// Dir is the option every verb shares.
type Dir struct {
	Dir string `long:"dir" value-name:"DIR" description:"Directory of the run records" default:".sidera/runs"`
}

// List lists the records.
type List struct {
	Dir
}

// Execute prints one line per run.
func (c *List) Execute([]string) error {
	runs, err := rec.List(c.Dir.Dir)
	if err != nil {
		return err
	}
	if len(runs) == 0 {
		_, err := fmt.Fprintf(Stdout, "no run records in %s\n", c.Dir.Dir)
		return err
	}
	tw := tabwriter.NewWriter(Stdout, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "RUN ID\tSTARTED\tDURATION\tSTATUS\tMODE\tCOURSE\tHOSTS\tCHANGED\tFAILED")
	for _, s := range runs {
		var changed, failed int
		for _, t := range s.Hosts {
			changed += t.Changed
			failed += t.Failed + t.Unreachable
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%d\t%d\t%d\n", s.RunID, s.Start.UTC().Format(time.RFC3339),
			(time.Duration(s.DurationMS) * time.Millisecond).String(), s.Status, dash(s.Mode), dash(s.Course), len(s.Hosts), changed, failed)
	}
	return tw.Flush()
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// Show prints the events of a run, as the run printed them.
type Show struct {
	Dir
	Output string `long:"output" short:"o" description:"Rendering: human, plain or json (default: human on a terminal, plain elsewhere)" choice:"human" choice:"plain" choice:"json"`
	Args   struct {
		RunID string `positional-arg-name:"RUN_ID" description:"The run, as logbook list names it" required:"yes"`
	} `positional-args:"yes" required:"yes"`
}

// Execute renders the stored stream.
func (c *Show) Execute([]string) error {
	events, err := rec.Events(c.Dir.Dir, c.Args.RunID)
	if err != nil {
		return err
	}
	sink, err := output.New(c.Output, Stdout)
	if err != nil {
		return exitcode.With(exitcode.Usage, err)
	}
	for _, e := range events {
		if err := sink.Write(e); err != nil {
			return err
		}
	}
	return sink.Close()
}

// Diff compares two runs.
type Diff struct {
	Dir
	ExitCode bool `long:"exit-code" description:"Exit with status 1 when the runs differ"`
	Args     struct {
		A string `positional-arg-name:"RUN_A" description:"The first run" required:"yes"`
		B string `positional-arg-name:"RUN_B" description:"The run to compare with it" required:"yes"`
	} `positional-args:"yes" required:"yes"`
}

// Execute prints the operations whose outcome differs, then the hosts whose
// totals differ.
func (c *Diff) Execute([]string) error {
	a, err := rec.Events(c.Dir.Dir, c.Args.A)
	if err != nil {
		return err
	}
	b, err := rec.Events(c.Dir.Dir, c.Args.B)
	if err != nil {
		return err
	}
	diffs := rec.Diff(a, b)
	if len(diffs) == 0 {
		_, err := fmt.Fprintln(Stdout, "no differences")
		return err
	}
	var lines []string
	for _, d := range diffs {
		lines = append(lines, d.String())
	}
	sa, sb := rec.Summarize(a), rec.Summarize(b)
	hosts := map[string]bool{}
	for h := range sa.Hosts {
		hosts[h] = true
	}
	for h := range sb.Hosts {
		hosts[h] = true
	}
	var totals []string
	for h := range hosts {
		ta, tb := rec.Totals{}, rec.Totals{}
		if t := sa.Hosts[h]; t != nil {
			ta = *t
		}
		if t := sb.Hosts[h]; t != nil {
			tb = *t
		}
		if ta != tb {
			totals = append(totals, fmt.Sprintf("%s: %s -> %s", h, totalsString(ta), totalsString(tb)))
		}
	}
	slices.Sort(totals)
	out := strings.Join(lines, "\n") + "\n"
	if len(totals) > 0 {
		out += "\n" + strings.Join(totals, "\n") + "\n"
	}
	if _, err := io.WriteString(Stdout, out); err != nil {
		return err
	}
	if c.ExitCode {
		return exitcode.With(exitcode.Failed, nil)
	}
	return nil
}

func totalsString(t rec.Totals) string {
	return fmt.Sprintf("ok=%d changed=%d failed=%d unreachable=%d skipped=%d", t.OK, t.Changed, t.Failed, t.Unreachable, t.Skipped)
}
