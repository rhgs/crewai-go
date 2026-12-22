package crewai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func fileCP(runID string, seq int) FlowCheckpoint {
	return FlowCheckpoint{Version: flowCheckpointVersion, RunID: runID, Seq: seq,
		Status: FlowRunning, State: json.RawMessage(`{"n":1}`)}
}

func openTestFlowStore(t *testing.T, opts ...FileFlowStoreOption) *FileFlowStore {
	t.Helper()
	s, err := OpenFileFlowStore(t.TempDir(), opts...)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestFileFlowStore_ResumeAcrossInstances(t *testing.T) {
	dir := t.TempDir()
	st, err := OpenFileFlowStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	var runs stepRuns
	ctx, cancel := context.WithCancel(context.Background())
	f := linearFlow(&runs, func(name string, _ int) error {
		if name == "b" {
			cancel()
		}
		return nil
	}).WithStore(st)
	res, err := f.Run(ctx, pState{})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("%v", err)
	}

	// A new process: new store instance, new Flow value.
	st2, err := OpenFileFlowStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	g := linearFlow(&runs, nil).WithStore(st2)
	res2, err := g.Resume(context.Background(), res.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(res2.State.Log, ",") != "a,b,c" || runs.get("a") != 1 || runs.get("b") != 1 {
		t.Fatalf("state %v runs %v", res2.State.Log, runs.n)
	}
	h, err := st2.History(context.Background(), res.RunID, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(h) != res2.Seq || h[len(h)-1].Status != FlowCompleted {
		t.Fatalf("history %d seq %d", len(h), res2.Seq)
	}
}

func TestFileFlowStore_Permissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX modes")
	}
	s, err := OpenFileFlowStore(filepath.Join(t.TempDir(), "flows"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Save(context.Background(), fileCP("r1", 1)); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]fs.FileMode{
		s.Root():                      0o700,
		filepath.Join(s.Root(), "r1"): 0o700,
		filepath.Join(s.Root(), "r1", flowCheckpointName(1)): 0o600,
	} {
		fi, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if fi.Mode().Perm() != want {
			t.Fatalf("%s mode %v want %v", path, fi.Mode().Perm(), want)
		}
	}
	entries, _ := os.ReadDir(filepath.Join(s.Root(), "r1"))
	if len(entries) != 1 {
		t.Fatalf("temporary files left: %v", entries)
	}
}

func TestFileFlowStore_Conflicts(t *testing.T) {
	ctx := context.Background()
	s := openTestFlowStore(t)
	if err := s.Save(ctx, fileCP("r1", 2)); !errors.Is(err, ErrFlowConflict) {
		t.Fatalf("gap: %v", err)
	}
	if err := s.Save(ctx, fileCP("r1", 0)); !errors.Is(err, ErrFlowConflict) {
		t.Fatalf("zero: %v", err)
	}
	if err := s.Save(ctx, fileCP("r1", 1)); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(ctx, fileCP("r1", 1)); !errors.Is(err, ErrFlowConflict) {
		t.Fatalf("dup: %v", err)
	}
	dir := filepath.Join(s.Root(), "r1")
	if err := publishFile(dir, flowCheckpointName(1), []byte("{}")); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("link over existing: %v", err)
	}
}

// Two store instances (two processes) racing on the same run: every seq is
// won by exactly one writer.
func TestFileFlowStore_ConcurrentWriters(t *testing.T) {
	dir := t.TempDir()
	a, _ := OpenFileFlowStore(dir)
	b, _ := OpenFileFlowStore(dir)
	const seqs = 40
	var wins [seqs + 1]atomic.Int32
	var wg sync.WaitGroup
	for _, s := range []*FileFlowStore{a, b, a, b} {
		wg.Add(1)
		go func(s *FileFlowStore) {
			defer wg.Done()
			for seq := 1; seq <= seqs; seq++ {
				err := s.Save(context.Background(), fileCP("race", seq))
				switch {
				case err == nil:
					wins[seq].Add(1)
				case errors.Is(err, ErrFlowConflict):
				default:
					t.Errorf("seq %d: %v", seq, err)
				}
			}
		}(s)
	}
	wg.Wait()
	for seq := 1; seq <= seqs; seq++ {
		if n := wins[seq].Load(); n > 1 {
			t.Fatalf("seq %d saved %d times", seq, n)
		}
	}
	h, err := a.History(context.Background(), "race", 0, 500)
	if err != nil {
		t.Fatal(err)
	}
	for i, cp := range h {
		if cp.Seq != i+1 {
			t.Fatalf("gap at %d: %d", i, cp.Seq)
		}
	}
}

func TestFileFlowStore_SizeCap(t *testing.T) {
	ctx := context.Background()
	s := openTestFlowStore(t, WithFlowMaxCheckpointBytes(200))
	big := fileCP("r1", 1)
	big.State = json.RawMessage(`"` + strings.Repeat("x", 300) + `"`)
	if err := s.Save(ctx, big); !errors.Is(err, ErrFlowStore) {
		t.Fatalf("save big: %v", err)
	}
	// A file that grew past the cap on disk is refused before decoding.
	dir := filepath.Join(s.Root(), "r1")
	_ = os.MkdirAll(dir, 0o700)
	data, _ := json.Marshal(big)
	if err := os.WriteFile(filepath.Join(dir, flowCheckpointName(1)), data, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Load(ctx, "r1", 0); !errors.Is(err, ErrFlowStore) || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("load big: %v", err)
	}
	if def := openTestFlowStore(t, WithFlowMaxCheckpointBytes(0)); def.maxBytes != DefaultMaxFlowCheckpointBytes {
		t.Fatalf("default cap %d", def.maxBytes)
	}
}

func TestFileFlowStore_CorruptFiles(t *testing.T) {
	ctx := context.Background()
	s := openTestFlowStore(t)
	dir := filepath.Join(s.Root(), "r1")
	_ = os.MkdirAll(dir, 0o700)
	write := func(seq int, body string) {
		if err := os.WriteFile(filepath.Join(dir, flowCheckpointName(seq)), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(1, `{"v":1,"run_id":"r1","seq":1`)
	if _, err := s.Load(ctx, "r1", 0); !errors.Is(err, ErrFlowStore) {
		t.Fatalf("truncated: %v", err)
	}
	if _, err := s.History(ctx, "r1", 0, 0); !errors.Is(err, ErrFlowStore) {
		t.Fatalf("history truncated: %v", err)
	}
	write(1, `{"v":1,"run_id":"other","seq":1}`)
	if _, err := s.Load(ctx, "r1", 1); !errors.Is(err, ErrFlowStore) {
		t.Fatalf("wrong run: %v", err)
	}
	write(1, `{"v":1,"run_id":"r1","seq":7}`)
	if _, err := s.Load(ctx, "r1", 1); !errors.Is(err, ErrFlowStore) {
		t.Fatalf("wrong seq: %v", err)
	}
}

func TestFileFlowStore_PruneAndHistory(t *testing.T) {
	ctx := context.Background()
	s := openTestFlowStore(t, WithFlowKeep(2))
	for i := 1; i <= 5; i++ {
		if err := s.Save(ctx, fileCP("r1", i)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Load(ctx, "r1", 1); !errors.Is(err, ErrFlowNotFound) {
		t.Fatalf("pruned: %v", err)
	}
	h, _ := s.History(ctx, "r1", 0, 0)
	if len(h) != 2 || h[0].Seq != 4 || h[1].Seq != 5 {
		t.Fatalf("kept %+v", h)
	}
	// Saving continues after the kept tail.
	if err := s.Save(ctx, fileCP("r1", 6)); err != nil {
		t.Fatal(err)
	}

	all := openTestFlowStore(t, WithFlowKeep(0))
	for i := 1; i <= 7; i++ {
		_ = all.Save(ctx, fileCP("r2", i))
	}
	// Foreign files and directories are ignored.
	dir := filepath.Join(all.Root(), "r2")
	_ = os.WriteFile(filepath.Join(dir, ".tmp-123"), []byte("x"), 0o600)
	_ = os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("x"), 0o600)
	_ = os.WriteFile(filepath.Join(dir, "00000000x1.json"), []byte("x"), 0o600)
	_ = os.WriteFile(filepath.Join(dir, "0000000000.json"), []byte("x"), 0o600)
	_ = os.Mkdir(filepath.Join(dir, flowCheckpointName(99)), 0o700)
	page, err := all.History(ctx, "r2", 2, 3)
	if err != nil || len(page) != 3 || page[0].Seq != 3 || page[2].Seq != 5 {
		t.Fatalf("page %v %+v", err, page)
	}
	latest, err := all.Load(ctx, "r2", 0)
	if err != nil || latest.Seq != 7 {
		t.Fatalf("latest %v %+v", err, latest)
	}
	if h, err := all.History(ctx, "missing", 0, 0); err != nil || len(h) != 0 || h == nil {
		t.Fatalf("missing run %v %v", h, err)
	}
	if _, err := all.Load(ctx, "missing", 0); !errors.Is(err, ErrFlowNotFound) {
		t.Fatalf("missing load %v", err)
	}
}

func TestFileFlowStore_Rejects(t *testing.T) {
	if _, err := OpenFileFlowStore("  "); !errors.Is(err, ErrFlowStore) {
		t.Fatalf("empty root: %v", err)
	}
	file := filepath.Join(t.TempDir(), "f")
	_ = os.WriteFile(file, []byte("x"), 0o600)
	if _, err := OpenFileFlowStore(filepath.Join(file, "sub")); !errors.Is(err, ErrFlowStore) {
		t.Fatalf("root under a file: %v", err)
	}
	s := openTestFlowStore(t)
	ctx := context.Background()
	for _, id := range []string{"", "..", "a/b", `a\b`, "a b"} {
		if err := s.Save(ctx, fileCP(id, 1)); !errors.Is(err, ErrFlowStore) {
			t.Fatalf("save %q: %v", id, err)
		}
		if _, err := s.Load(ctx, id, 0); !errors.Is(err, ErrFlowStore) {
			t.Fatalf("load %q: %v", id, err)
		}
		if _, err := s.History(ctx, id, 0, 0); !errors.Is(err, ErrFlowStore) {
			t.Fatalf("history %q: %v", id, err)
		}
	}
	bad := fileCP("r1", 1)
	bad.State = json.RawMessage(`{`)
	if err := s.Save(ctx, bad); !errors.Is(err, ErrFlowStore) {
		t.Fatalf("invalid state json: %v", err)
	}
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if err := s.Save(cctx, fileCP("r1", 1)); !errors.Is(err, context.Canceled) {
		t.Fatalf("save ctx: %v", err)
	}
	if _, err := s.Load(cctx, "r1", 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("load ctx: %v", err)
	}
	if _, err := s.History(cctx, "r1", 0, 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("history ctx: %v", err)
	}
	// The run directory is a file: listing and saving fail cleanly.
	_ = os.WriteFile(filepath.Join(s.Root(), "clash"), []byte("x"), 0o600)
	if err := s.Save(ctx, fileCP("clash", 1)); !errors.Is(err, ErrFlowStore) {
		t.Fatalf("clash save: %v", err)
	}
	if _, err := s.Load(ctx, "clash", 0); !errors.Is(err, ErrFlowStore) {
		t.Fatalf("clash load: %v", err)
	}
}

func TestParseFlowCheckpointName(t *testing.T) {
	if seq, ok := parseFlowCheckpointName(flowCheckpointName(42)); !ok || seq != 42 {
		t.Fatalf("%d %v", seq, ok)
	}
	for _, name := range []string{"42.json", "0000000042.txt", "000000004a.json", "0000000000.json", ".tmp-1"} {
		if _, ok := parseFlowCheckpointName(name); ok {
			t.Fatalf("%q accepted", name)
		}
	}
}

func FuzzFileFlowStoreLoad(f *testing.F) {
	good, _ := json.Marshal(fileCP("r1", 1))
	f.Add(good)
	f.Add([]byte(`{"v":1,"run_id":"r1","seq":1,"steps":[{"name":"a","routes":["x"]}]}`))
	f.Add([]byte(`{`))
	f.Add([]byte(`null`))
	dir := f.TempDir()
	s, err := OpenFileFlowStore(dir, WithFlowMaxCheckpointBytes(1<<16))
	if err != nil {
		f.Fatal(err)
	}
	run := filepath.Join(dir, "r1")
	_ = os.MkdirAll(run, 0o700)
	f.Fuzz(func(t *testing.T, data []byte) {
		if err := os.WriteFile(filepath.Join(run, flowCheckpointName(1)), data, 0o600); err != nil {
			t.Fatal(err)
		}
		cp, err := s.Load(context.Background(), "r1", 0)
		if err == nil && (cp.RunID != "r1" || cp.Seq != 1) {
			t.Fatalf("accepted foreign checkpoint %+v", cp)
		}
	})
}

func TestFileFlowStore_RemovesStaleTemps(t *testing.T) {
	s := openTestFlowStore(t)
	ctx := context.Background()
	if err := s.Save(ctx, fileCP("r1", 1)); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(s.Root(), "r1")
	stale := filepath.Join(dir, ".tmp-stale")
	fresh := filepath.Join(dir, ".tmp-fresh")
	_ = os.WriteFile(stale, []byte("old state"), 0o600)
	_ = os.WriteFile(fresh, []byte("in progress"), 0o600)
	old := time.Now().Add(-2 * staleTempAge)
	if err := os.Chtimes(stale, old, old); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(ctx, fileCP("r1", 2)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(stale); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("stale temp kept: %v", err)
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Fatalf("fresh temp removed: %v", err)
	}
}

func TestFileFlowStore_ErrorsHideRoot(t *testing.T) {
	s := openTestFlowStore(t)
	_ = os.WriteFile(filepath.Join(s.Root(), "clash"), []byte("x"), 0o600)
	for _, err := range []error{
		s.Save(context.Background(), fileCP("clash", 1)),
		func() error { _, err := s.Load(context.Background(), "clash", 0); return err }(),
	} {
		if err == nil || strings.Contains(err.Error(), s.Root()) {
			t.Fatalf("error reveals the root: %v", err)
		}
	}
	if got := s.rel("/elsewhere/file"); got != "file" {
		t.Fatalf("rel outside root: %q", got)
	}
	le := s.fsErr("x", &os.LinkError{Op: "link", Old: filepath.Join(s.Root(), "a"), New: filepath.Join(s.Root(), "b"), Err: fs.ErrExist})
	if strings.Contains(le.Error(), s.Root()) || !errors.Is(le, fs.ErrExist) {
		t.Fatalf("link error: %v", le)
	}
}

func TestFileFlowStore_LoadRefusesSymlink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on Windows")
	}
	s := openTestFlowStore(t)
	ctx := context.Background()
	if err := s.Save(ctx, fileCP("r1", 1)); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(s.Root(), "r1")
	if err := os.Symlink(filepath.Join(dir, flowCheckpointName(1)), filepath.Join(dir, flowCheckpointName(5))); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Load(ctx, "r1", 5); !errors.Is(err, ErrFlowStore) || errors.Is(err, ErrFlowNotFound) {
		t.Fatalf("symlink load: %v", err)
	}
	if cp, err := s.Load(ctx, "r1", 0); err != nil || cp.Seq != 1 {
		t.Fatalf("latest ignores the symlink: %v %+v", err, cp)
	}
}

// The name of the next checkpoint is taken by something the listing does
// not count (here a directory): the hard link fails and Save reports a
// conflict instead of overwriting.
func TestFileFlowStore_LinkConflict(t *testing.T) {
	s := openTestFlowStore(t)
	ctx := context.Background()
	if err := s.Save(ctx, fileCP("r1", 1)); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(s.Root(), "r1", flowCheckpointName(2)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(ctx, fileCP("r1", 2)); !errors.Is(err, ErrFlowConflict) {
		t.Fatalf("%v", err)
	}
}

func TestFileFlowStore_ReadOnly(t *testing.T) {
	ctx := context.Background()
	missing := filepath.Join(t.TempDir(), "nope")
	if _, err := OpenFileFlowStore(missing, WithFlowReadOnly()); !errors.Is(err, ErrFlowStore) || !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("missing root: %v", err)
	}
	if _, err := os.Stat(missing); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("read-only open created the root: %v", err)
	}
	file := filepath.Join(t.TempDir(), "f")
	_ = os.WriteFile(file, nil, 0o600)
	if _, err := OpenFileFlowStore(file, WithFlowReadOnly()); !errors.Is(err, ErrFlowStore) {
		t.Fatalf("file root: %v", err)
	}

	w := openTestFlowStore(t)
	if err := w.Save(ctx, fileCP("r1", 1)); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(w.Root(), "r1")
	stale := filepath.Join(dir, ".tmp-stale")
	_ = os.WriteFile(stale, []byte("old"), 0o600)
	old := time.Now().Add(-2 * staleTempAge)
	_ = os.Chtimes(stale, old, old)

	r, err := OpenFileFlowStore(w.Root(), WithFlowReadOnly())
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Save(ctx, fileCP("r1", 2)); !errors.Is(err, ErrFlowStore) || !strings.Contains(err.Error(), "read-only") {
		t.Fatalf("save: %v", err)
	}
	if err := r.Save(ctx, fileCP("new", 1)); !errors.Is(err, ErrFlowStore) {
		t.Fatalf("save new run: %v", err)
	}
	if _, err := os.Stat(filepath.Join(w.Root(), "new")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("read-only save created a run directory")
	}
	if _, err := os.Stat(stale); err != nil {
		t.Fatalf("read-only store removed a temp file: %v", err)
	}
	if cp, err := r.Load(ctx, "r1", 0); err != nil || cp.Seq != 1 {
		t.Fatalf("load: %+v %v", cp, err)
	}
	if h, err := r.History(ctx, "r1", 0, 0); err != nil || len(h) != 1 {
		t.Fatalf("history: %v %v", h, err)
	}
}

func TestFileFlowStore_Runs(t *testing.T) {
	ctx := context.Background()
	s := openTestFlowStore(t)
	for _, id := range []string{"c", "a", "b-2", "B_1"} {
		if err := s.Save(ctx, fileCP(id, 1)); err != nil {
			t.Fatal(err)
		}
	}
	root := s.Root()
	_ = os.WriteFile(filepath.Join(root, "file"), nil, 0o600)
	_ = os.Mkdir(filepath.Join(root, "bad name"), 0o700)
	_ = os.Mkdir(filepath.Join(root, ".hidden"), 0o700)
	if runtime.GOOS != "windows" {
		if err := os.Symlink(filepath.Join(root, "a"), filepath.Join(root, "link")); err != nil {
			t.Fatal(err)
		}
	}

	all, err := s.Runs(ctx, "", 0)
	if err != nil || strings.Join(all, ",") != "B_1,a,b-2,c" {
		t.Fatalf("runs: %v %v", all, err)
	}
	page, _ := s.Runs(ctx, "", 2)
	next, _ := s.Runs(ctx, page[len(page)-1], 2)
	if strings.Join(page, ",") != "B_1,a" || strings.Join(next, ",") != "b-2,c" {
		t.Fatalf("pages: %v %v", page, next)
	}
	if end, err := s.Runs(ctx, "c", 2); err != nil || end == nil || len(end) != 0 {
		t.Fatalf("past the end: %#v %v", end, err)
	}

	empty := openTestFlowStore(t)
	if got, err := empty.Runs(ctx, "", 0); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("empty store: %#v %v", got, err)
	}
	gone := openTestFlowStore(t)
	_ = os.Remove(gone.Root())
	if _, err := gone.Runs(ctx, "", 0); !errors.Is(err, ErrFlowStore) || strings.Contains(err.Error(), gone.Root()) {
		t.Fatalf("missing root: %v", err)
	}
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.Runs(cctx, "", 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled: %v", err)
	}
}

func TestFileFlowStore_RunsLimit(t *testing.T) {
	ctx := context.Background()
	s := openTestFlowStore(t)
	for i := range 520 {
		if err := os.Mkdir(filepath.Join(s.Root(), fmt.Sprintf("r%04d", i)), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if got, _ := s.Runs(ctx, "", 0); len(got) != 50 {
		t.Fatalf("default limit: %d", len(got))
	}
	if got, _ := s.Runs(ctx, "", 10000); len(got) != 500 {
		t.Fatalf("max limit: %d", len(got))
	}
}
