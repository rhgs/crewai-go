package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	crewai "github.com/rhgs/crewai-go"
)

const secret = "sk-proj-abcdefghijklmnopqrstuvwxyz0123456789"

type fixtureState struct {
	Status string   `json:"status"`
	Note   string   `json:"note,omitempty"`
	Tmp    string   `json:"tmp,omitempty"`
	Log    []string `json:"log"`
}

// fixture runs a two-step flow that pauses after the first step and is
// resumed, so the store holds checkpoints 1..n of one run.
func fixture(t *testing.T) (dir, runID string, last int) {
	t.Helper()
	dir = t.TempDir()
	store, err := crewai.OpenFileFlowStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	f := crewai.NewFlow[fixtureState]().WithStore(store).
		Start("draft", func(_ context.Context, s *fixtureState) error {
			s.Status, s.Tmp, s.Note = "draft", "x", "key "+secret+" \x1b[31mred \u202eevil"
			s.Log = append(s.Log, "draft")
			return nil
		}).
		Listen("approve", func(ctx context.Context, s *fixtureState) error {
			if _, ok := crewai.FlowFeedbackFor(ctx, "ok"); !ok {
				return crewai.Pause("ok", "approve the draft")
			}
			s.Status, s.Tmp = "approved", ""
			s.Log = append(s.Log, "approve")
			return nil
		}, "draft")
	res, err := f.Run(t.Context(), fixtureState{})
	if !errors.Is(err, crewai.ErrPaused) {
		t.Fatalf("run: %v", err)
	}
	res, err = f.Resume(t.Context(), res.RunID, crewai.FlowFeedback{Key: "ok", Approved: true, Reason: "fine"})
	if err != nil {
		t.Fatal(err)
	}
	return dir, res.RunID, res.Seq
}

// treeHash fingerprints every path, mode, size, time and content under dir.
func treeHash(t *testing.T, dir string) string {
	t.Helper()
	h := sha256.New()
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		fi, err := os.Lstat(p)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		h.Write([]byte(rel + "|" + fi.Mode().String() + "|" + fi.ModTime().Format(time.RFC3339Nano) + "|"))
		if fi.Mode().IsRegular() {
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			h.Write(b)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func exec(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var o, e bytes.Buffer
	code = run(t.Context(), args, &o, &e)
	return code, o.String(), e.String()
}

func TestCommands(t *testing.T) {
	dir, runID, last := fixture(t)
	stale := filepath.Join(dir, runID, ".tmp-stale")
	_ = os.WriteFile(stale, []byte("old"), 0o600)
	old := time.Now().Add(-48 * time.Hour)
	_ = os.Chtimes(stale, old, old)
	before := treeHash(t, dir)
	n := strconv.Itoa(last)

	code, out, errOut := exec(t, "runs", dir)
	if code != 0 || out != runID+"\n" || errOut != "" {
		t.Fatalf("runs: %d %q %q", code, out, errOut)
	}
	code, out, _ = exec(t, "runs", "-json", dir, "-limit", "1")
	var runs []string
	if code != 0 || json.Unmarshal([]byte(out), &runs) != nil || len(runs) != 1 || runs[0] != runID {
		t.Fatalf("runs -json: %d %q", code, out)
	}
	if code, out, _ = exec(t, "runs", dir, "-after", runID); code != 0 || out != "" {
		t.Fatalf("runs -after: %d %q", code, out)
	}

	code, out, _ = exec(t, "states", dir, runID)
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if code != 0 || len(lines) != last || !strings.HasPrefix(lines[0], "1\t") ||
		!strings.Contains(out, "paused\t1/2 steps done, 1 paused") || !strings.Contains(lines[last-1], "completed\t2/2 steps done") {
		t.Fatalf("states: %d\n%s", code, out)
	}
	code, out, _ = exec(t, "states", dir, runID, "-after", "1", "-limit", "1", "-json")
	var sums []stateSummary
	if code != 0 || json.Unmarshal([]byte(out), &sums) != nil || len(sums) != 1 || sums[0].Seq != 2 || sums[0].StepsTotal != 2 {
		t.Fatalf("states -json: %d %q", code, out)
	}
	if code, out, _ = exec(t, "states", dir, runID, "-after", n); code != 0 || out != "" {
		t.Fatalf("states past the end: %d %q", code, out)
	}

	code, out, _ = exec(t, "state", dir, runID)
	for _, want := range []string{
		"Run: " + runID + "  seq " + n + " (completed)",
		"  approve: done\n", "feedback: ok approved: fine\n",
		`"status": "approved"`, secret, `\u202eevil`,
	} {
		if code != 0 || !strings.Contains(out, want) {
			t.Fatalf("state lacks %q: %d\n%s", want, code, out)
		}
	}
	code, out, _ = exec(t, "states", dir, runID, "-json")
	_ = json.Unmarshal([]byte(out), &sums)
	paused := ""
	for _, x := range sums {
		if x.Status == crewai.FlowPaused {
			paused = strconv.Itoa(x.Seq)
		}
	}
	code, out, _ = exec(t, "state", dir, runID, paused, "-redact")
	if code != 0 || strings.Contains(out, secret) || !strings.Contains(out, "[REDACTED]") || !strings.Contains(out, "paused: approve key ok: approve the draft") {
		t.Fatalf("state -redact: %d\n%s", code, out)
	}
	code, out, _ = exec(t, "state", "-json", dir, runID, "1")
	var cp crewai.FlowCheckpoint
	if code != 0 || json.Unmarshal([]byte(out), &cp) != nil || cp.Seq != 1 || cp.RunID != runID {
		t.Fatalf("state -json: %d %q", code, out)
	}

	code, out, _ = exec(t, "diff", dir, runID, "1", n)
	for _, want := range []string{
		"Run: " + runID + "  from seq 1 (running) to seq " + n + " (completed)\n",
		`~ /log: null -> ["draft","approve"]`,
		`~ /status: "" -> "approved"`,
		`+ /note: "key ` + secret,
		"steps: draft pending -> done, approve pending -> done\n",
		"usage: +0 tokens in +0 requests\n",
	} {
		if code != 0 || !strings.Contains(out, want) {
			t.Fatalf("diff lacks %q: %d\n%s", want, code, out)
		}
	}
	code, out, _ = exec(t, "diff", dir, runID, paused, n)
	if code != 0 || !strings.Contains(out, "- /tmp\n") || !strings.Contains(out, "from seq "+paused+" (paused)") {
		t.Fatalf("diff 2: %d\n%s", code, out)
	}
	if code, out, _ = exec(t, "diff", dir, runID, n, n); code != 0 || !strings.Contains(out, "state: no changes\n") || strings.Contains(out, "steps:") {
		t.Fatalf("diff same: %d\n%s", code, out)
	}
	code, out, _ = exec(t, "diff", dir, runID, "1", n, "-json", "-redact")
	var d crewai.FlowCheckpointDiff
	if code != 0 || json.Unmarshal([]byte(out), &d) != nil || d.To != last || len(d.State) == 0 || strings.Contains(out, secret) {
		t.Fatalf("diff -json: %d %q", code, out)
	}

	if after := treeHash(t, dir); after != before {
		t.Fatal("the store changed")
	}
}

func TestEscaping(t *testing.T) {
	dir, runID, last := fixture(t)
	for _, args := range [][]string{
		{"state", dir, runID},
		{"state", dir, runID, "-json"},
		{"diff", dir, runID, "1", strconv.Itoa(last)},
		{"diff", dir, runID, "1", strconv.Itoa(last), "-json"},
	} {
		code, out, _ := exec(t, args...)
		if code != 0 {
			t.Fatalf("%v: %d", args, code)
		}
		for _, r := range out {
			if r != '\n' && unsafeRune(r) {
				t.Fatalf("%v: raw %U in output:\n%s", args, r, out)
			}
		}
		if !strings.Contains(out, `\u202e`) {
			t.Fatalf("%v: bidi not escaped:\n%s", args, out)
		}
	}
}

func TestEscapeFunctions(t *testing.T) {
	in := "a\tb\nc\x1b[0m\x7f\u0085\u200f\u2066\xffé"
	if got, want := escapeText(in), `a\tb\nc\x1b[0m\x7f\u0085\u200f\u2066\xffé`; got != want {
		t.Fatalf("escapeText = %q, want %q", got, want)
	}
	if got, want := escapeLines("x\x1b\ny"), "x\\x1b\ny"; got != want {
		t.Fatalf("escapeLines = %q", got)
	}
	if got, want := string(escapeJSON([]byte("\"\u0085\u202e\xffé\"\n"))), `"\u0085\u202e\ufffdé"`+"\n"; got != want {
		t.Fatalf("escapeJSON = %q, want %q", got, want)
	}
	var buf bytes.Buffer
	if err := writeJSON(&buf, map[string]string{"k": "\u202e<b>"}); err != nil || !json.Valid(buf.Bytes()) || !strings.Contains(buf.String(), `"\u202e<b>"`) {
		t.Fatalf("writeJSON = %q %v", buf.String(), err)
	}
}

func TestErrors(t *testing.T) {
	dir, runID, _ := fixture(t)
	missing := filepath.Join(t.TempDir(), "nope")
	for _, tc := range []struct {
		args []string
		code int
		want string
	}{
		{nil, 2, "missing command"},
		{[]string{"nuke"}, 2, `unknown command "nuke"`},
		{[]string{"runs"}, 2, "runs takes DIR"},
		{[]string{"runs", dir, "extra"}, 2, "runs takes DIR"},
		{[]string{"runs", dir, "-redact"}, 2, "flag provided but not defined: -redact"},
		{[]string{"runs", dir, "-limit", "x"}, 2, "invalid value"},
		{[]string{"states", dir}, 2, "states takes DIR RUNID"},
		{[]string{"states", dir, runID, "-after", "0"}, 2, "-after must be a positive"},
		{[]string{"state", dir}, 2, "state takes DIR RUNID [SEQ]"},
		{[]string{"state", dir, runID, "x"}, 2, `SEQ must be a positive checkpoint number, got "x"`},
		{[]string{"diff", dir, runID, "1"}, 2, "diff takes DIR RUNID FROM TO"},
		{[]string{"diff", dir, runID, "a", "2"}, 2, "FROM must be"},
		{[]string{"diff", dir, runID, "1", "-2"}, 2, "flag provided but not defined"},
		{[]string{"diff", dir, runID, "1", "0"}, 2, "TO must be"},
		{[]string{"runs", missing}, 1, "flow store"},
		{[]string{"states", dir, "unknown"}, 1, "run unknown"},
		{[]string{"state", dir, "unknown"}, 1, "not found"},
		{[]string{"state", dir, "bad/id"}, 1, "invalid run id"},
		{[]string{"diff", dir, runID, "1", "99"}, 1, "seq 99"},
		{[]string{"diff", dir, "\x1b[2J", "1", "2"}, 1, `\x1b[2J`},
	} {
		code, out, errOut := exec(t, tc.args...)
		if code != tc.code || out != "" || !strings.Contains(errOut, tc.want) {
			t.Errorf("%q: %d %q %q", tc.args, code, out, errOut)
		}
		if strings.ContainsRune(errOut, 0x1b) {
			t.Errorf("%q: raw escape in stderr", tc.args)
		}
		if tc.code == 2 && !strings.Contains(errOut, "usage:") {
			t.Errorf("%q: no usage text", tc.args)
		}
	}
	if _, err := os.Stat(missing); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("runs created the store root")
	}
	for _, args := range [][]string{{"help"}, {"-h"}, {"runs", "-h"}} {
		if code, out, _ := exec(t, args...); code != 0 || !strings.HasPrefix(out, "usage:") {
			t.Errorf("%q: %d %q", args, code, out)
		}
	}
}

func TestRedactInvalidState(t *testing.T) {
	dir := t.TempDir()
	run := filepath.Join(dir, "r1")
	_ = os.Mkdir(run, 0o700)
	cp := `{"v":1,"run_id":"r1","seq":1,"status":"running","state":` + strings.Repeat("[", 70) + strings.Repeat("]", 70) + `}`
	_ = os.WriteFile(filepath.Join(run, "0000000001.json"), []byte(cp), 0o600)
	if code, _, errOut := exec(t, "state", dir, "r1", "-redact"); code != 1 || !strings.Contains(errOut, "redact state") {
		t.Fatalf("%d %q", code, errOut)
	}
	if code, out, _ := exec(t, "state", dir, "r1"); code != 0 || !strings.Contains(out, "[\n    [") {
		t.Fatalf("%d %q", code, out)
	}
}
