package crewai

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// pState is a JSON-encodable flow state.
type pState struct {
	Log   []string `json:"log"`
	Count int      `json:"count"`
}

// stepRuns counts how many times each step function ran, across Run and
// Resume, the way a side effect would.
type stepRuns struct {
	mu sync.Mutex
	n  map[string]int
}

func (r *stepRuns) hit(name string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.n == nil {
		r.n = map[string]int{}
	}
	r.n[name]++
	return r.n[name]
}

func (r *stepRuns) get(name string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.n[name]
}

// linearFlow builds a -> b -> c. fail, when set, decides whether a step
// fails on its k-th run.
func linearFlow(runs *stepRuns, fail func(name string, k int) error) *Flow[pState] {
	step := func(name string) FlowStep[pState] {
		return func(_ context.Context, s *pState) error {
			k := runs.hit(name)
			if fail != nil {
				if err := fail(name, k); err != nil {
					return err
				}
			}
			s.Log = append(s.Log, name)
			s.Count++
			return nil
		}
	}
	return NewFlow[pState]().
		Start("a", step("a")).
		Listen("b", step("b"), "a").
		Listen("c", step("c"), "b")
}

func traceNames(tr []FlowStepTrace) string {
	names := make([]string, len(tr))
	for i, t := range tr {
		names[i] = t.Name
		if t.Skipped {
			names[i] += "(skip)"
		}
	}
	return strings.Join(names, ",")
}

func historyStatuses(t *testing.T, st FlowStore, runID string) []FlowRunStatus {
	t.Helper()
	h, err := st.History(context.Background(), runID, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	out := make([]FlowRunStatus, len(h))
	for i, cp := range h {
		if cp.Seq != i+1 {
			t.Fatalf("seq %d at %d", cp.Seq, i)
		}
		out[i] = cp.Status
	}
	return out
}

func TestFlowStore_CheckpointsEveryBarrier(t *testing.T) {
	var runs stepRuns
	st := NewMemoryFlowStore()
	var events []CrewEvent
	var mu sync.Mutex
	f := linearFlow(&runs, nil).WithStore(st).WithEvents(func(ev CrewEvent) {
		mu.Lock()
		events = append(events, ev)
		mu.Unlock()
	})
	res, err := f.Run(context.Background(), pState{})
	if err != nil {
		t.Fatal(err)
	}
	if res.RunID == "" || res.Seq != 5 {
		t.Fatalf("run id %q seq %d", res.RunID, res.Seq)
	}
	got := historyStatuses(t, st, res.RunID)
	want := []FlowRunStatus{FlowRunning, FlowRunning, FlowRunning, FlowRunning, FlowCompleted}
	if !slices.Equal(got, want) {
		t.Fatalf("statuses %v", got)
	}
	first, err := st.Load(context.Background(), res.RunID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if string(first.State) != `{"log":null,"count":0}` {
		t.Fatalf("initial state %s", first.State)
	}
	for _, s := range first.Steps {
		if s.Status != "pending" {
			t.Fatalf("initial step %+v", s)
		}
	}
	last, _ := st.Load(context.Background(), res.RunID, 0)
	if last.Version != flowCheckpointVersion || last.Fingerprint != f.fingerprint() || len(last.Traces) != 3 {
		t.Fatalf("last %+v", last)
	}
	n := 0
	for _, ev := range events {
		if ev.Type == EventFlowCheckpointed {
			n++
			if ev.KickoffID != res.RunID {
				t.Fatalf("event run id %q", ev.KickoffID)
			}
		}
	}
	if n != 5 {
		t.Fatalf("%d checkpoint events", n)
	}
}

func TestFlowResume_AfterFailure(t *testing.T) {
	var runs stepRuns
	boom := errors.New("boom")
	f := linearFlow(&runs, func(name string, k int) error {
		if name == "b" && k == 1 {
			return boom
		}
		return nil
	}).WithStore(NewMemoryFlowStore())
	res, err := f.Run(context.Background(), pState{})
	if !errors.Is(err, boom) {
		t.Fatalf("%v", err)
	}
	cp, _ := f.store.Load(context.Background(), res.RunID, 0)
	if cp.Status != FlowFailed || cp.Errors["b"] != "boom" {
		t.Fatalf("checkpoint %+v", cp)
	}
	res2, err := f.Resume(context.Background(), res.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(res2.State.Log, ",") != "a,b,c" || res2.State.Count != 3 {
		t.Fatalf("state %+v", res2.State)
	}
	if traceNames(res2.Steps) != "a,b,c" {
		t.Fatalf("traces %s", traceNames(res2.Steps))
	}
	if runs.get("a") != 1 || runs.get("b") != 2 || runs.get("c") != 1 {
		t.Fatalf("runs %v", runs.n)
	}
	if res2.RunID != res.RunID || len(res2.Errors) != 0 {
		t.Fatalf("result %+v", res2)
	}
	if _, err := f.Resume(context.Background(), res.RunID); !errors.Is(err, ErrFlowCompleted) {
		t.Fatalf("resume completed: %v", err)
	}
}

func TestFlowResume_AfterCancel(t *testing.T) {
	var runs stepRuns
	ctx, cancel := context.WithCancel(context.Background())
	f := linearFlow(&runs, func(name string, _ int) error {
		if name == "a" {
			cancel()
		}
		return nil
	}).WithStore(NewMemoryFlowStore())
	res, err := f.Run(ctx, pState{})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("%v", err)
	}
	got := historyStatuses(t, f.store, res.RunID)
	if got[len(got)-1] != FlowInterrupted {
		t.Fatalf("statuses %v", got)
	}
	var events []string
	f.WithEvents(func(ev CrewEvent) {
		if ev.Type == EventFlowResumed {
			events = append(events, ev.Attrs["status"].(string))
		}
	})
	res2, err := f.Resume(context.Background(), res.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(res2.State.Log, ",") != "a,b,c" || runs.get("a") != 1 {
		t.Fatalf("state %+v runs %v", res2.State, runs.n)
	}
	if !slices.Equal(events, []string{"interrupted"}) {
		t.Fatalf("resumed events %v", events)
	}
}

// flakyStore fails every Save after the first ok saves, like a process
// that dies: the latest checkpoint stays "running".
type flakyStore struct {
	*MemoryFlowStore
	ok    int32
	saves atomic.Int32
}

func (s *flakyStore) Save(ctx context.Context, cp FlowCheckpoint) error {
	if s.saves.Add(1) > s.ok {
		return errors.New("disk full")
	}
	return s.MemoryFlowStore.Save(ctx, cp)
}

func TestFlowResume_AfterCrash(t *testing.T) {
	var runs stepRuns
	mem := NewMemoryFlowStore()
	f := linearFlow(&runs, nil).WithStore(&flakyStore{MemoryFlowStore: mem, ok: 2})
	res, err := f.Run(context.Background(), pState{})
	if !errors.Is(err, ErrFlowStore) || !strings.Contains(err.Error(), "disk full") {
		t.Fatalf("%v", err)
	}
	// Checkpoint 2 (after a) is the last one; b ran but was not saved.
	if res.Seq != 2 || runs.get("b") != 1 || runs.get("c") != 0 {
		t.Fatalf("seq %d runs %v", res.Seq, runs.n)
	}
	cp, _ := mem.Load(context.Background(), res.RunID, 0)
	if cp.Status != FlowRunning {
		t.Fatalf("status %s", cp.Status)
	}
	f.WithStore(mem)
	res2, err := f.Resume(context.Background(), res.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(res2.State.Log, ",") != "a,b,c" {
		t.Fatalf("state %+v", res2.State)
	}
	// At-least-once: b ran again because its barrier was never saved.
	if runs.get("a") != 1 || runs.get("b") != 2 || runs.get("c") != 1 {
		t.Fatalf("runs %v", runs.n)
	}
}

func TestFlowStore_SaveErrorFailsEvenWithContinueOnError(t *testing.T) {
	var runs stepRuns
	f := linearFlow(&runs, nil).WithFlowContinueOnError().
		WithStore(&flakyStore{MemoryFlowStore: NewMemoryFlowStore(), ok: 0})
	var completedErr string
	f.WithEvents(func(ev CrewEvent) {
		if ev.Type == EventFlowCompleted {
			completedErr = ev.Err
		}
	})
	_, err := f.Run(context.Background(), pState{})
	if !errors.Is(err, ErrFlowStore) {
		t.Fatalf("%v", err)
	}
	if runs.get("a") != 0 {
		t.Fatal("no step may run before the first checkpoint is saved")
	}
	if completedErr == "" {
		t.Fatal("flow_completed must carry the store error")
	}
}

type badState struct {
	C chan int
}

func TestFlowStore_UnencodableState(t *testing.T) {
	ran := false
	f := NewFlow[badState]().WithStore(NewMemoryFlowStore()).
		Start("a", func(context.Context, *badState) error { ran = true; return nil })
	_, err := f.Run(context.Background(), badState{C: make(chan int)})
	if !errors.Is(err, ErrFlowStore) || ran {
		t.Fatalf("err %v ran %v", err, ran)
	}
}

func TestFlowResume_Errors(t *testing.T) {
	ctx := context.Background()
	var runs stepRuns
	f := linearFlow(&runs, nil)
	if _, err := f.Resume(ctx, "x"); !errors.Is(err, ErrFlowNoStore) {
		t.Fatalf("no store: %v", err)
	}
	st := NewMemoryFlowStore()
	f.WithStore(st)
	if _, err := f.Resume(ctx, "nope"); !errors.Is(err, ErrFlowNotFound) || !errors.Is(err, ErrFlowStore) {
		t.Fatalf("unknown: %v", err)
	}
	if _, err := f.Resume(ctx, "../etc"); !errors.Is(err, ErrFlowStore) {
		t.Fatalf("bad id: %v", err)
	}

	// Interrupted run, then the graph changes.
	cctx, cancel := context.WithCancel(ctx)
	g := linearFlow(&runs, func(name string, _ int) error {
		if name == "a" {
			cancel()
		}
		return nil
	}).WithStore(st)
	res, _ := g.Run(cctx, pState{})
	changed := linearFlow(&runs, nil).WithStore(st).
		Listen("d", func(context.Context, *pState) error { return nil }, "c")
	if _, err := changed.Resume(ctx, res.RunID); !errors.Is(err, ErrFlowMismatch) {
		t.Fatalf("mismatch: %v", err)
	}
	renamed := NewFlow[pState]().WithStore(st).
		Start("a", func(context.Context, *pState) error { return nil }).
		Listen("b", func(context.Context, *pState) error { return nil }, "a").
		Listen("x", func(context.Context, *pState) error { return nil }, "b")
	if _, err := renamed.Resume(ctx, res.RunID); !errors.Is(err, ErrFlowMismatch) {
		t.Fatalf("renamed: %v", err)
	}
	// Invalid graphs fail validation before loading.
	empty := NewFlow[pState]().WithStore(st)
	if _, err := empty.Resume(ctx, res.RunID); !errors.Is(err, ErrFlowNoStart) {
		t.Fatalf("invalid flow: %v", err)
	}
}

// tamperStore returns a modified latest checkpoint.
type tamperStore struct {
	*MemoryFlowStore
	edit func(*FlowCheckpoint)
}

func (s tamperStore) Load(ctx context.Context, runID string, seq int) (FlowCheckpoint, error) {
	cp, err := s.MemoryFlowStore.Load(ctx, runID, seq)
	if err == nil {
		s.edit(&cp)
	}
	return cp, err
}

func TestFlowResume_CorruptCheckpoints(t *testing.T) {
	cases := map[string]struct {
		edit func(*FlowCheckpoint)
		want error
	}{
		"version":      {func(cp *FlowCheckpoint) { cp.Version = 99 }, ErrFlowMismatch},
		"steps count":  {func(cp *FlowCheckpoint) { cp.Steps = cp.Steps[:1] }, ErrFlowMismatch},
		"step name":    {func(cp *FlowCheckpoint) { cp.Steps[0].Name = "zz" }, ErrFlowMismatch},
		"step status":  {func(cp *FlowCheckpoint) { cp.Steps[0].Status = "weird" }, ErrFlowMismatch},
		"state":        {func(cp *FlowCheckpoint) { cp.State = json.RawMessage(`{"log":5}`) }, ErrFlowStore},
		"state syntax": {func(cp *FlowCheckpoint) { cp.State = json.RawMessage(`{`) }, ErrFlowStore},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			var runs stepRuns
			ctx, cancel := context.WithCancel(context.Background())
			mem := NewMemoryFlowStore()
			f := linearFlow(&runs, func(n string, _ int) error {
				if n == "a" {
					cancel()
				}
				return nil
			}).WithStore(mem)
			res, _ := f.Run(ctx, pState{})
			f.WithStore(tamperStore{mem, tc.edit})
			if _, err := f.Resume(context.Background(), res.RunID); !errors.Is(err, tc.want) {
				t.Fatalf("got %v want %v", err, tc.want)
			}
		})
	}
}

func TestFlowResume_RouterSelectionRestored(t *testing.T) {
	var runs stepRuns
	ctx, cancel := context.WithCancel(context.Background())
	f := NewFlow[pState]().WithStore(NewMemoryFlowStore()).
		Router("route", func(_ context.Context, s *pState) ([]string, error) {
			runs.hit("route")
			cancel()
			return []string{"left"}, nil
		}).
		Listen("left", func(_ context.Context, s *pState) error {
			runs.hit("left")
			s.Log = append(s.Log, "left")
			return nil
		}, "route").
		Listen("right", func(_ context.Context, s *pState) error {
			runs.hit("right")
			s.Log = append(s.Log, "right")
			return nil
		}, "route")
	res, err := f.Run(ctx, pState{})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("%v", err)
	}
	cp, _ := f.store.Load(context.Background(), res.RunID, 0)
	if !slices.Equal(cp.Steps[0].Routes, []string{"left"}) {
		t.Fatalf("routes %+v", cp.Steps[0])
	}
	res2, err := f.Resume(context.Background(), res.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(res2.State.Log, ",") != "left" || runs.get("route") != 1 || runs.get("right") != 0 {
		t.Fatalf("state %v runs %v", res2.State.Log, runs.n)
	}
	if traceNames(res2.Steps) != "route,left,right(skip)" {
		t.Fatalf("traces %s", traceNames(res2.Steps))
	}
}

func TestFlowResume_SkippedBecauseOfFailureRunsAgain(t *testing.T) {
	var runs stepRuns
	f := linearFlow(&runs, func(name string, k int) error {
		if name == "b" && k == 1 {
			return errors.New("flaky")
		}
		return nil
	}).WithFlowContinueOnError().WithStore(NewMemoryFlowStore())
	ctx, cancel := context.WithCancel(context.Background())
	// Continue-on-error records the failure and skips c; cancel stops the
	// run before it completes so it stays resumable.
	f.Listen("stop", func(context.Context, *pState) error { cancel(); return nil }, "a")
	res, err := f.Run(ctx, pState{})
	if err != nil {
		t.Fatalf("continue-on-error returns nil: %v", err)
	}
	cp, _ := f.store.Load(context.Background(), res.RunID, 0)
	if cp.Status != FlowInterrupted {
		t.Fatalf("status %s", cp.Status)
	}
	res2, err := f.Resume(context.Background(), res.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if runs.get("b") != 2 || runs.get("c") != 1 || len(res2.Errors) != 0 {
		t.Fatalf("runs %v errors %v", runs.n, res2.Errors)
	}
}

func TestFlowResume_UsageAddsUp(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	step := func(cancelAfter bool) FlowStep[pState] {
		return func(ctx context.Context, _ *pState) error {
			ReportUsage(ctx, Usage{InputTokens: 10, OutputTokens: 1, Requests: 1})
			if cancelAfter {
				cancel()
			}
			return nil
		}
	}
	f := NewFlow[pState]().WithStore(NewMemoryFlowStore()).
		Start("a", step(true)).
		Listen("b", step(false), "a")
	res, _ := f.Run(ctx, pState{})
	if res.Usage.InputTokens != 10 {
		t.Fatalf("first usage %+v", res.Usage)
	}
	res2, err := f.Resume(context.Background(), res.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if res2.Usage.InputTokens != 20 || res2.Usage.Requests != 2 {
		t.Fatalf("resumed usage %+v", res2.Usage)
	}
	last, _ := f.store.Load(context.Background(), res.RunID, 0)
	if last.Usage.InputTokens != 20 {
		t.Fatalf("checkpoint usage %+v", last.Usage)
	}
}

func TestFlowResume_ParallelWaveAndNilCtx(t *testing.T) {
	var runs stepRuns
	ctx, cancel := context.WithCancel(context.Background())
	f := NewFlow[pState]().WithStore(NewMemoryFlowStore()).
		Start("x", func(context.Context, *pState) error { runs.hit("x"); cancel(); return nil }).
		Start("y", func(context.Context, *pState) error { runs.hit("y"); return nil }).
		Listen("join", func(_ context.Context, s *pState) error {
			runs.hit("join")
			s.Count = 42
			return nil
		}, "x", "y")
	res, _ := f.Run(ctx, pState{})
	res2, err := f.Resume(nil, res.RunID) //nolint:staticcheck
	if err != nil {
		t.Fatal(err)
	}
	if res2.State.Count != 42 || runs.get("x") != 1 || runs.get("y") != 1 || runs.get("join") != 1 {
		t.Fatalf("state %+v runs %v", res2.State, runs.n)
	}
	if traceNames(res2.Steps) != "x,y,join" {
		t.Fatalf("traces %s", traceNames(res2.Steps))
	}
}

func TestFlowResume_SingleFlight(t *testing.T) {
	block := make(chan struct{})
	started := make(chan struct{})
	f := NewFlow[pState]().WithStore(NewMemoryFlowStore()).
		Start("a", func(context.Context, *pState) error {
			close(started)
			<-block
			return nil
		})
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = f.Run(context.Background(), pState{})
	}()
	<-started
	if _, err := f.Resume(context.Background(), "abc"); !errors.Is(err, ErrFlowRunning) {
		t.Fatalf("%v", err)
	}
	close(block)
	<-done
}

func TestFlowStore_NoStoreUnchanged(t *testing.T) {
	var runs stepRuns
	res, err := linearFlow(&runs, nil).Run(context.Background(), pState{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Seq != 0 || res.RunID == "" {
		t.Fatalf("seq %d id %q", res.Seq, res.RunID)
	}
}

func TestMemoryFlowStore(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryFlowStore()
	cp := func(seq int) FlowCheckpoint {
		return FlowCheckpoint{RunID: "r1", Seq: seq, State: json.RawMessage(`{}`),
			Steps:  []FlowStepStatus{{Name: "a", Status: "done", Routes: []string{"x"}}},
			Errors: map[string]string{"a": "e"}}
	}
	if err := st.Save(ctx, cp(2)); !errors.Is(err, ErrFlowConflict) {
		t.Fatalf("gap: %v", err)
	}
	for i := 1; i <= 7; i++ {
		if err := st.Save(ctx, cp(i)); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.Save(ctx, cp(7)); !errors.Is(err, ErrFlowConflict) {
		t.Fatalf("dup: %v", err)
	}
	if err := st.Save(ctx, FlowCheckpoint{RunID: "a/b", Seq: 1}); !errors.Is(err, ErrFlowStore) {
		t.Fatalf("bad id: %v", err)
	}
	if err := st.Save(ctx, FlowCheckpoint{RunID: strings.Repeat("a", 129), Seq: 1}); !errors.Is(err, ErrFlowStore) {
		t.Fatalf("long id: %v", err)
	}
	h, _ := st.History(ctx, "r1", 2, 3)
	if len(h) != 3 || h[0].Seq != 3 || h[2].Seq != 5 {
		t.Fatalf("page %+v", h)
	}
	h, _ = st.History(ctx, "r1", 5, 0)
	if len(h) != 2 {
		t.Fatalf("tail %d", len(h))
	}
	if h, _ := st.History(ctx, "none", 0, 0); h == nil || len(h) != 0 {
		t.Fatalf("unknown run %v", h)
	}
	got, err := st.Load(ctx, "r1", 4)
	if err != nil || got.Seq != 4 {
		t.Fatalf("load 4: %v %+v", err, got)
	}
	// Returned checkpoints are copies.
	got.State[0] = 'X'
	got.Steps[0].Routes[0] = "mutated"
	got.Errors["a"] = "mutated"
	again, _ := st.Load(ctx, "r1", 4)
	if string(again.State) != "{}" || again.Steps[0].Routes[0] != "x" || again.Errors["a"] != "e" {
		t.Fatalf("store shares memory: %+v", again)
	}
	if _, err := st.Load(ctx, "r1", 99); !errors.Is(err, ErrFlowNotFound) {
		t.Fatalf("missing seq: %v", err)
	}
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if err := st.Save(cctx, cp(8)); !errors.Is(err, context.Canceled) {
		t.Fatalf("save ctx: %v", err)
	}
	if _, err := st.Load(cctx, "r1", 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("load ctx: %v", err)
	}
	if _, err := st.History(cctx, "r1", 0, 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("history ctx: %v", err)
	}
	if e := errFlowStore("save", ErrFlowStore); e != ErrFlowStore {
		t.Fatalf("double wrap: %v", e)
	}
	if flowHistoryLimit(1000) != 500 || flowHistoryLimit(-1) != 50 || flowHistoryLimit(7) != 7 {
		t.Fatal("history limits")
	}
}

func TestFlowFingerprint(t *testing.T) {
	noop := func(context.Context, *pState) error { return nil }
	route := func(context.Context, *pState) ([]string, error) { return nil, nil }
	a := NewFlow[pState]().Start("a", noop).Listen("b", noop, "a").fingerprint()
	same := NewFlow[pState]().Start("a", func(context.Context, *pState) error { return errors.New("x") }).Listen("b", noop, "a").fingerprint()
	if a != same {
		t.Fatal("step bodies must not change the fingerprint")
	}
	for name, other := range map[string]string{
		"dep":   NewFlow[pState]().Start("a", noop).Listen("b", noop).fingerprint(),
		"kind":  NewFlow[pState]().Start("a", noop).Router("b", route, "a").fingerprint(),
		"start": NewFlow[pState]().Listen("a", noop).Listen("b", noop, "a").fingerprint(),
		"name":  NewFlow[pState]().Start("a", noop).Listen("bb", noop, "a").fingerprint(),
		"order": NewFlow[pState]().Listen("b", noop, "a").Start("a", noop).fingerprint(),
	} {
		if other == a {
			t.Fatalf("%s change not detected", name)
		}
	}
}

// hangStore blocks every Save until its ctx ends, like a store whose
// network call never returns.
type hangStore struct{ *MemoryFlowStore }

func (hangStore) Save(ctx context.Context, _ FlowCheckpoint) error {
	<-ctx.Done()
	return ctx.Err()
}

func TestFlowStore_SaveIsBounded(t *testing.T) {
	old := flowSaveTimeout
	flowSaveTimeout = 50 * time.Millisecond
	defer func() { flowSaveTimeout = old }()
	var runs stepRuns
	f := linearFlow(&runs, nil).WithStore(hangStore{NewMemoryFlowStore()})
	done := make(chan error, 1)
	go func() {
		_, err := f.Run(context.Background(), pState{})
		done <- err
	}()
	select {
	case err := <-done:
		if !errors.Is(err, ErrFlowStore) || !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("%v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a hanging store kept Run from returning")
	}
}

func TestFlowStore_FinalSaveErrorKeepsStepError(t *testing.T) {
	var runs stepRuns
	boom := errors.New("boom")
	// Saves 1 (initial) and 2 (after a) succeed; the final "failed"
	// checkpoint after b's error does not.
	f := linearFlow(&runs, func(name string, _ int) error {
		if name == "b" {
			return boom
		}
		return nil
	}).WithStore(&flakyStore{MemoryFlowStore: NewMemoryFlowStore(), ok: 2})
	_, err := f.Run(context.Background(), pState{})
	if !errors.Is(err, ErrFlowStore) || !errors.Is(err, boom) {
		t.Fatalf("want both errors, got %v", err)
	}
}

// Two Flow values (two processes) resuming the same run: the one that
// saves second gets ErrFlowConflict and stops.
func TestFlowResume_ConcurrentResumesConflict(t *testing.T) {
	st := NewMemoryFlowStore()
	ctx, cancel := context.WithCancel(context.Background())
	first := NewFlow[pState]().WithStore(st).
		Start("a", func(context.Context, *pState) error { cancel(); return nil }).
		Listen("b", func(context.Context, *pState) error { return nil }, "a")
	res, _ := first.Run(ctx, pState{})

	entered := make(chan struct{})
	release := make(chan struct{})
	var bRuns atomic.Int32
	slow := NewFlow[pState]().WithStore(st).
		Start("a", func(context.Context, *pState) error { return nil }).
		Listen("b", func(context.Context, *pState) error {
			bRuns.Add(1)
			close(entered)
			<-release
			return nil
		}, "a")
	fast := NewFlow[pState]().WithStore(st).
		Start("a", func(context.Context, *pState) error { return nil }).
		Listen("b", func(context.Context, *pState) error { bRuns.Add(1); return nil }, "a")

	slowErr := make(chan error, 1)
	go func() {
		_, err := slow.Resume(context.Background(), res.RunID)
		slowErr <- err
	}()
	<-entered
	if _, err := fast.Resume(context.Background(), res.RunID); err != nil {
		t.Fatalf("fast resume: %v", err)
	}
	close(release)
	err := <-slowErr
	if !errors.Is(err, ErrFlowConflict) || !errors.Is(err, ErrFlowStore) {
		t.Fatalf("slow resume: %v", err)
	}
	// At-least-once: both processes ran b.
	if bRuns.Load() != 2 {
		t.Fatalf("b ran %d times", bRuns.Load())
	}
}

func TestFlowFingerprint_LengthPrefixed(t *testing.T) {
	noop := func(context.Context, *pState) error { return nil }
	// Under a separator-based encoding these two graphs could collide.
	a := NewFlow[pState]().Start("a\x00", noop).Start("b", noop).fingerprint()
	b := NewFlow[pState]().Start("a", noop).Start("\x00b", noop).fingerprint()
	if a == b {
		t.Fatal("fingerprints collide")
	}
}
