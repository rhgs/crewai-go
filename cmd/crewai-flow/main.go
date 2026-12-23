// Command crewai-flow inspects the checkpoints of a FileFlowStore without
// changing it. It lists runs and checkpoints, prints one checkpoint and
// compares two.
//
// Usage:
//
//	crewai-flow runs   DIR [-after RUNID] [-limit N] [-json]
//	crewai-flow states DIR RUNID [-after SEQ] [-limit N] [-json]
//	crewai-flow state  DIR RUNID [SEQ] [-json] [-redact]
//	crewai-flow diff   DIR RUNID FROM TO [-json] [-redact]
//
// The store is opened read-only: nothing is created, written or deleted.
// Checkpoints hold the flow state as it was saved, secrets included; pass
// -redact to mask token-like values. Text output escapes control and
// bidirectional characters, so stored values cannot move the cursor or
// reorder what the terminal shows. Exit status is 0 on success, 1 on an
// error and 2 on a usage error.
//
// Install it with:
//
//	go install github.com/rhgs/crewai-go/cmd/crewai-flow@latest
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	crewai "github.com/rhgs/crewai-go"
)

const usageText = `usage:
  crewai-flow runs   DIR [-after RUNID] [-limit N] [-json]
  crewai-flow states DIR RUNID [-after SEQ] [-limit N] [-json]
  crewai-flow state  DIR RUNID [SEQ] [-json] [-redact]
  crewai-flow diff   DIR RUNID FROM TO [-json] [-redact]
`

// errUsage marks errors that exit with status 2.
var errUsage = errors.New("usage")

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

// run executes one command and returns the exit status.
func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	err := dispatch(ctx, args, stdout)
	switch {
	case err == nil:
		return 0
	case errors.Is(err, flag.ErrHelp):
		_, _ = io.WriteString(stdout, usageText)
		return 0
	case errors.Is(err, errUsage):
		_, _ = fmt.Fprintf(stderr, "crewai-flow: %s\n%s", escapeText(err.Error()), usageText)
		return 2
	default:
		_, _ = fmt.Fprintf(stderr, "crewai-flow: %s\n", escapeText(err.Error()))
		return 1
	}
}

func usageErr(format string, a ...any) error {
	return fmt.Errorf("%w: %s", errUsage, fmt.Sprintf(format, a...))
}

// options are the flags shared by every command; each command accepts
// only the ones it lists.
type options struct {
	json   bool
	redact bool
	after  string
	limit  int
}

// parse reads flags placed anywhere among the positional arguments and
// returns the positional ones. allowed names the flags the command takes.
func parse(name string, args []string, allowed ...string) (options, []string, error) {
	var o options
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	for _, f := range allowed {
		switch f {
		case "json":
			fs.BoolVar(&o.json, "json", false, "print JSON")
		case "redact":
			fs.BoolVar(&o.redact, "redact", false, "mask token-like values")
		case "after":
			fs.StringVar(&o.after, "after", "", "list entries after this one")
		case "limit":
			fs.IntVar(&o.limit, "limit", 0, "page size (default 50, max 500)")
		}
	}
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return o, nil, err
			}
			return o, nil, usageErr("%s: %v", name, err)
		}
		args = fs.Args()
		if len(args) == 0 {
			return o, pos, nil
		}
		pos = append(pos, args[0])
		args = args[1:]
	}
}

func dispatch(ctx context.Context, args []string, w io.Writer) error {
	if len(args) == 0 {
		return usageErr("missing command")
	}
	cmd, args := args[0], args[1:]
	switch cmd {
	case "runs":
		return cmdRuns(ctx, args, w)
	case "states":
		return cmdStates(ctx, args, w)
	case "state":
		return cmdState(ctx, args, w)
	case "diff":
		return cmdDiff(ctx, args, w)
	case "help", "-h", "-help", "--help":
		return flag.ErrHelp
	}
	return usageErr("unknown command %q", cmd)
}

func open(dir string) (*crewai.FileFlowStore, error) {
	return crewai.OpenFileFlowStore(dir, crewai.WithFlowReadOnly())
}

func seqArg(name, s string) (int, error) {
	n, err := strconv.Atoi(s)
	if err != nil || n <= 0 {
		return 0, usageErr("%s must be a positive checkpoint number, got %q", name, s)
	}
	return n, nil
}

func cmdRuns(ctx context.Context, args []string, w io.Writer) error {
	o, pos, err := parse("runs", args, "json", "after", "limit")
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return usageErr("runs takes DIR")
	}
	s, err := open(pos[0])
	if err != nil {
		return err
	}
	runs, err := s.Runs(ctx, o.after, o.limit)
	if err != nil {
		return err
	}
	if o.json {
		return writeJSON(w, runs)
	}
	var b strings.Builder
	for _, r := range runs {
		b.WriteString(escapeText(r))
		b.WriteByte('\n')
	}
	_, err = io.WriteString(w, b.String())
	return err
}

// stateSummary is one line of the states command.
type stateSummary struct {
	Seq        int                  `json:"seq"`
	Time       time.Time            `json:"time"`
	Status     crewai.FlowRunStatus `json:"status"`
	StepsDone  int                  `json:"steps_done"`
	StepsTotal int                  `json:"steps_total"`
	Pauses     int                  `json:"pauses,omitempty"`
	Errors     int                  `json:"errors,omitempty"`
}

func cmdStates(ctx context.Context, args []string, w io.Writer) error {
	o, pos, err := parse("states", args, "json", "after", "limit")
	if err != nil {
		return err
	}
	if len(pos) != 2 {
		return usageErr("states takes DIR RUNID")
	}
	after := 0
	if o.after != "" {
		if after, err = seqArg("-after", o.after); err != nil {
			return err
		}
	}
	s, err := open(pos[0])
	if err != nil {
		return err
	}
	cps, err := s.History(ctx, pos[1], after, o.limit)
	if err != nil {
		return err
	}
	if len(cps) == 0 && after == 0 {
		return fmt.Errorf("%w: run %s", crewai.ErrFlowNotFound, pos[1])
	}
	out := make([]stateSummary, len(cps))
	for i, cp := range cps {
		done := 0
		for _, st := range cp.Steps {
			if st.Status == "done" {
				done++
			}
		}
		out[i] = stateSummary{
			Seq: cp.Seq, Time: cp.Time, Status: cp.Status,
			StepsDone: done, StepsTotal: len(cp.Steps),
			Pauses: len(cp.Pauses), Errors: len(cp.Errors),
		}
	}
	if o.json {
		return writeJSON(w, out)
	}
	var b strings.Builder
	for _, x := range out {
		fmt.Fprintf(&b, "%d\t%s\t%s\t%d/%d steps done", x.Seq, x.Time.UTC().Format(time.RFC3339), escapeText(string(x.Status)), x.StepsDone, x.StepsTotal)
		if x.Pauses > 0 {
			fmt.Fprintf(&b, ", %d paused", x.Pauses)
		}
		if x.Errors > 0 {
			fmt.Fprintf(&b, ", %d failed", x.Errors)
		}
		b.WriteByte('\n')
	}
	_, err = io.WriteString(w, b.String())
	return err
}

func load(ctx context.Context, s *crewai.FileFlowStore, runID string, seq int, redact bool) (crewai.FlowCheckpoint, error) {
	cp, err := s.Load(ctx, runID, seq)
	if err != nil {
		return cp, err
	}
	if redact {
		return crewai.RedactFlowCheckpoint(cp)
	}
	return cp, nil
}

func cmdState(ctx context.Context, args []string, w io.Writer) error {
	o, pos, err := parse("state", args, "json", "redact")
	if err != nil {
		return err
	}
	if len(pos) != 2 && len(pos) != 3 {
		return usageErr("state takes DIR RUNID [SEQ]")
	}
	seq := 0
	if len(pos) == 3 {
		if seq, err = seqArg("SEQ", pos[2]); err != nil {
			return err
		}
	}
	s, err := open(pos[0])
	if err != nil {
		return err
	}
	cp, err := load(ctx, s, pos[1], seq, o.redact)
	if err != nil {
		return err
	}
	if o.json {
		return writeJSON(w, cp)
	}
	return writeCheckpoint(w, cp)
}

func writeCheckpoint(w io.Writer, cp crewai.FlowCheckpoint) error {
	var b strings.Builder
	fmt.Fprintf(&b, "Run: %s  seq %d (%s)  %s\n", escapeText(cp.RunID), cp.Seq, escapeText(string(cp.Status)), cp.Time.UTC().Format(time.RFC3339))
	b.WriteString("steps:\n")
	for _, st := range cp.Steps {
		fmt.Fprintf(&b, "  %s: %s", escapeText(st.Name), escapeText(st.Status))
		if len(st.Routes) > 0 {
			fmt.Fprintf(&b, " -> %s", escapeText(strings.Join(st.Routes, ", ")))
		}
		if e, ok := cp.Errors[st.Name]; ok {
			fmt.Fprintf(&b, " (%s)", escapeText(e))
		}
		b.WriteByte('\n')
	}
	for _, p := range cp.Pauses {
		fmt.Fprintf(&b, "paused: %s key %s", escapeText(p.Step), escapeText(p.Key))
		if p.Reason != "" {
			fmt.Fprintf(&b, ": %s", escapeText(p.Reason))
		}
		b.WriteByte('\n')
	}
	for _, f := range cp.Feedback {
		verdict := "denied"
		if f.Approved {
			verdict = "approved"
		}
		fmt.Fprintf(&b, "feedback: %s %s", escapeText(f.Key), verdict)
		if f.Reason != "" {
			fmt.Fprintf(&b, ": %s", escapeText(f.Reason))
		}
		b.WriteByte('\n')
	}
	writeUsage(&b, "usage: ", cp.Usage, false)
	b.WriteString("state:\n")
	var ind bytes.Buffer
	if err := json.Indent(&ind, cp.State, "  ", "  "); err != nil {
		fmt.Fprintf(&b, "  %s\n", escapeText(string(cp.State)))
	} else {
		fmt.Fprintf(&b, "  %s\n", escapeLines(ind.String()))
	}
	_, err := io.WriteString(w, b.String())
	return err
}

func writeUsage(b *strings.Builder, prefix string, u crewai.Usage, signed bool) {
	format := "%s%d tokens in %d requests\n"
	if signed {
		format = "%s%+d tokens in %+d requests\n"
	}
	fmt.Fprintf(b, format, prefix, u.TotalTokens(), u.Requests)
}

func cmdDiff(ctx context.Context, args []string, w io.Writer) error {
	o, pos, err := parse("diff", args, "json", "redact")
	if err != nil {
		return err
	}
	if len(pos) != 4 {
		return usageErr("diff takes DIR RUNID FROM TO")
	}
	from, err := seqArg("FROM", pos[2])
	if err != nil {
		return err
	}
	to, err := seqArg("TO", pos[3])
	if err != nil {
		return err
	}
	s, err := open(pos[0])
	if err != nil {
		return err
	}
	a, err := load(ctx, s, pos[1], from, o.redact)
	if err != nil {
		return err
	}
	b, err := load(ctx, s, pos[1], to, o.redact)
	if err != nil {
		return err
	}
	d, err := crewai.CompareFlowCheckpoints(a, b)
	if err != nil {
		return err
	}
	if o.json {
		return writeJSON(w, d)
	}
	return writeDiff(w, d)
}

func writeDiff(w io.Writer, d crewai.FlowCheckpointDiff) error {
	var b strings.Builder
	fmt.Fprintf(&b, "Run: %s  from seq %d (%s) to seq %d (%s)\n", escapeText(d.RunID), d.From, escapeText(string(d.FromStatus)), d.To, escapeText(string(d.ToStatus)))
	if d.GraphChanged {
		b.WriteString("graph: the step graph changed\n")
	}
	if len(d.State) == 0 {
		b.WriteString("state: no changes\n")
	}
	for _, c := range d.State {
		path := escapeText(c.Path)
		if path == "" {
			path = "(root)"
		}
		switch c.Kind {
		case crewai.FlowStateAdded:
			fmt.Fprintf(&b, "+ %s: %s\n", path, escapeText(string(c.After)))
		case crewai.FlowStateRemoved:
			fmt.Fprintf(&b, "- %s\n", path)
		default:
			fmt.Fprintf(&b, "~ %s: %s -> %s\n", path, escapeText(string(c.Before)), escapeText(string(c.After)))
		}
	}
	if len(d.Steps) > 0 {
		parts := make([]string, len(d.Steps))
		for i, st := range d.Steps {
			parts[i] = fmt.Sprintf("%s %s -> %s", escapeText(st.Name), orNone(st.Before), orNone(st.After))
		}
		fmt.Fprintf(&b, "steps: %s\n", strings.Join(parts, ", "))
	}
	writeUsage(&b, "usage: ", d.Usage, true)
	_, err := io.WriteString(w, b.String())
	return err
}

func orNone(s string) string {
	if s == "" {
		return "(none)"
	}
	return escapeText(s)
}

// writeJSON prints v as indented JSON, with C1 controls, bidirectional
// formatting characters and invalid UTF-8 escaped (encoding/json escapes
// C0 controls, U+2028 and U+2029 itself).
func writeJSON(w io.Writer, v any) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return err
	}
	_, err := w.Write(escapeJSON(buf.Bytes()))
	return err
}

// escapeJSON escapes unsafe runes in encoded JSON. They can only occur
// inside strings, where \uXXXX is valid.
func escapeJSON(b []byte) []byte {
	var out bytes.Buffer
	out.Grow(len(b))
	for len(b) > 0 {
		r, n := utf8.DecodeRune(b)
		switch {
		case r == utf8.RuneError && n == 1:
			out.WriteString(`\ufffd`)
		case unsafeRune(r) && r >= 0x80:
			fmt.Fprintf(&out, `\u%04x`, r)
		default:
			out.Write(b[:n])
		}
		b = b[n:]
	}
	return out.Bytes()
}

// unsafeRune reports runes a terminal may act on: C0 and C1 controls,
// DEL, and bidirectional formatting characters.
func unsafeRune(r rune) bool {
	switch {
	case r < 0x20, r == 0x7f, r >= 0x80 && r <= 0x9f:
		return true
	case r == 0x061c, r == 0x200e, r == 0x200f,
		r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069:
		return true
	}
	return false
}

// escapeText makes s safe to print on a terminal: unsafe runes become
// \xNN or \uNNNN and invalid UTF-8 bytes become \xNN. Newlines are
// escaped too, so one value stays on one line.
func escapeText(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		r, n := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == utf8.RuneError && n == 1:
			fmt.Fprintf(&b, `\x%02x`, s[i])
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\t':
			b.WriteString(`\t`)
		case unsafeRune(r) && r < 0x80:
			fmt.Fprintf(&b, `\x%02x`, r)
		case unsafeRune(r):
			fmt.Fprintf(&b, `\u%04x`, r)
		default:
			b.WriteString(s[i : i+n])
		}
		i += n
	}
	return b.String()
}

// escapeLines escapes each line of s and keeps the line breaks.
func escapeLines(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = escapeText(l)
	}
	return strings.Join(lines, "\n")
}
