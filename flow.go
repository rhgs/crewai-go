package crewai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sort"
	"sync"
	"time"
)

// Flow is an event-driven workflow over user-defined state S (D-F1, D-F3).
// Steps are registered with Start / Listen / Router (D-F2). The library
// never locks S — callers own synchronization of shared state (D-F5).
type Flow[S any] struct {
	nodes           []flowNode[S]
	continueOnError bool
	events          EventFunc
	store           FlowStore
	runMu           sync.Mutex
}

// FlowStep mutates state and returns an error to abort (or record, when
// continue-on-error is set).
type FlowStep[S any] func(ctx context.Context, state *S) error

// FlowRouter mutates state and returns the exact names of next steps
// (D-F6). Unknown names fail the run.
type FlowRouter[S any] func(ctx context.Context, state *S) ([]string, error)

// FlowStepTrace is a metadata-only record of one step (D-C4, D-F12).
type FlowStepTrace struct {
	Name       string `json:"name"`
	DurationMs int64  `json:"duration_ms,omitempty"`
	Err        string `json:"err,omitempty"`
	Skipped    bool   `json:"skipped,omitempty"`
}

// FlowResult is the outcome of Flow.Run.
type FlowResult[S any] struct {
	State    S
	Steps    []FlowStepTrace
	Errors   map[string]error
	Duration time.Duration
	// Usage is the token count of every LLM call made while the flow ran,
	// including crews kicked off from its steps (D-U9). After Resume it
	// includes the usage recorded before the resume.
	Usage Usage
	// RunID identifies the run (its KickoffID). Pass it to Resume (D-P4).
	RunID string
	// Paused lists the decisions a paused run waits for; the run's error
	// is then a *PausedError (errors.Is(err, ErrPaused)).
	Paused []FlowPause
	// Seq is the last checkpoint saved for the run; 0 without a store.
	Seq int
}

type flowKind uint8

const (
	kindListen flowKind = iota
	kindRouter
)

type flowNode[S any] struct {
	name   string
	deps   []string
	start  bool
	kind   flowKind
	listen FlowStep[S]
	router FlowRouter[S]
}

type flowStatus uint8

const (
	stPending flowStatus = iota
	stDone
	stFailed
	stSkipped
)

// NewFlow builds an empty Flow. Register steps before Run.
func NewFlow[S any]() *Flow[S] { return &Flow[S]{} }

// Start registers a zero-dep listen step and marks it as a start (D-F4).
func (f *Flow[S]) Start(name string, fn FlowStep[S]) *Flow[S] {
	f.nodes = append(f.nodes, flowNode[S]{name: name, start: true, kind: kindListen, listen: fn})
	return f
}

// Listen registers a step that runs after all deps complete (D-F10).
// A Listen with no deps is also a start (D-F4).
func (f *Flow[S]) Listen(name string, fn FlowStep[S], deps ...string) *Flow[S] {
	f.nodes = append(f.nodes, flowNode[S]{name: name, deps: append([]string(nil), deps...), kind: kindListen, listen: fn})
	return f
}

// Router registers a routing step. After it succeeds, only dependents
// named in the returned slice are enabled (D-F6).
func (f *Flow[S]) Router(name string, fn FlowRouter[S], deps ...string) *Flow[S] {
	f.nodes = append(f.nodes, flowNode[S]{name: name, deps: append([]string(nil), deps...), kind: kindRouter, router: fn})
	return f
}

// WithFlowContinueOnError records per-step errors in FlowResult.Errors
// instead of aborting at the next barrier (D-F8, D-F11). Dependents of a
// failed step are skipped.
func (f *Flow[S]) WithFlowContinueOnError() *Flow[S] {
	f.continueOnError = true
	return f
}

// WithEvents registers a lifecycle sink (flow_started / flow_step_* /
// flow_completed). Same contract as Crew.WithEvents (D-F7, D-C4).
func (f *Flow[S]) WithEvents(fn EventFunc) *Flow[S] {
	f.events = fn
	return f
}

// WithStore attaches a FlowStore. Run then checkpoints the run at every
// barrier, and Resume can continue it later, in this or another process
// (D-P1). It may be called any time before Run or Resume; nil detaches.
func (f *Flow[S]) WithStore(s FlowStore) *Flow[S] {
	f.store = s
	return f
}

// Run executes the flow. Only one Run may be in flight per *Flow (D-F9).
// Parallel ready steps share *S (user-owned sync, D-F5). Traces fold by
// registration order at each barrier (D-F12). ctx is checked at the next
// barrier — in-flight steps are not hard-cancelled (D-F11).
//
// With a store (WithStore), the initial state and every barrier are saved
// as checkpoints under FlowResult.RunID; a checkpoint that cannot be saved
// fails the run with an error matching ErrFlowStore (D-P11), even with
// WithFlowContinueOnError.
func (f *Flow[S]) Run(ctx context.Context, initial S) (*FlowResult[S], error) {
	if !f.runMu.TryLock() {
		return nil, ErrFlowRunning
	}
	defer f.runMu.Unlock()

	if ctx == nil {
		ctx = context.Background()
	}
	index, err := f.validate()
	if err != nil {
		return nil, err
	}
	n := len(f.nodes)
	r := &flowRun[S]{
		id:        newKickoffID(),
		state:     initial,
		status:    make([]flowStatus, n),
		routerSel: make([]map[string]bool, n),
		traces:    make([]FlowStepTrace, 0, n),
		errs:      map[string]error{},
		feedback:  map[string]FlowFeedback{},
	}
	return f.execute(ctx, index, r, nil)
}

// Resume continues the run runID from its latest checkpoint in the
// Flow's store. Steps that finished are not run again; steps that were
// running, pending or failed are (a step interrupted by a crash runs
// again from its start, so steps should be idempotent). The state is
// decoded from the checkpoint into a fresh S.
//
// A paused run needs feedback for every open pause (FlowResult.Paused,
// PausedError.Pauses), matched by key; feedback for other keys is ignored.
// If a pause has none, Resume runs nothing and returns a *PausedError with
// the pauses still open. Feedback is kept in the checkpoints for the rest
// of the run, so a step that pauses twice gets both decisions when it runs
// again; steps read it with FlowFeedbackFor (D-P5, D-P8).
//
// Resume returns ErrFlowNoStore without a store, an error matching
// ErrFlowNotFound for an unknown run, ErrFlowMismatch when the step graph
// changed since the checkpoint (D-P9) and ErrFlowCompleted for a finished
// run. Usage in the result includes the usage recorded before the resume.
func (f *Flow[S]) Resume(ctx context.Context, runID string, feedback ...FlowFeedback) (*FlowResult[S], error) {
	if !f.runMu.TryLock() {
		return nil, ErrFlowRunning
	}
	defer f.runMu.Unlock()

	if ctx == nil {
		ctx = context.Background()
	}
	if f.store == nil {
		return nil, ErrFlowNoStore
	}
	index, err := f.validate()
	if err != nil {
		return nil, err
	}
	if err := validFlowRunID(runID); err != nil {
		return nil, err
	}
	cp, err := f.store.Load(ctx, runID, 0)
	if err != nil {
		return nil, errFlowStore("load", err)
	}
	r, err := f.restore(cp, index)
	if err != nil {
		return nil, err
	}
	if cp.Status == FlowPaused {
		open := map[string]bool{}
		for _, p := range cp.Pauses {
			open[p.Key] = true
		}
		for _, fb := range feedback {
			if open[fb.Key] {
				r.feedback[fb.Key] = fb
			}
		}
		var missing []FlowPause
		for _, p := range cp.Pauses {
			if _, ok := r.feedback[p.Key]; !ok {
				missing = append(missing, p)
			}
		}
		if len(missing) > 0 {
			res := &FlowResult[S]{State: r.state, Steps: r.traces, Errors: r.errs,
				Usage: r.base, RunID: r.id, Seq: r.seq, Paused: cp.Pauses}
			return res, &PausedError{RunID: r.id, Pauses: missing}
		}
	}
	return f.execute(ctx, index, r, &cp)
}

// flowRun is the mutable state of one run between barriers: everything a
// checkpoint records.
type flowRun[S any] struct {
	id        string
	state     S
	status    []flowStatus
	routerSel []map[string]bool
	traces    []FlowStepTrace
	errs      map[string]error
	seq       int   // last checkpoint saved
	base      Usage // usage recorded before a resume
	pauses    []FlowPause
	feedback  map[string]FlowFeedback // decisions given so far, by key
}

// restore rebuilds a run from a checkpoint. Failed steps, and skipped ones
// (which may have been skipped because of a failure), go back to pending;
// their traces are dropped so the new attempt records fresh ones.
func (f *Flow[S]) restore(cp FlowCheckpoint, index map[string]int) (*flowRun[S], error) {
	if cp.Version != flowCheckpointVersion {
		return nil, fmt.Errorf("%w: checkpoint version %d", ErrFlowMismatch, cp.Version)
	}
	if cp.Fingerprint != f.fingerprint() {
		return nil, fmt.Errorf("%w: step graph changed since run %s was saved", ErrFlowMismatch, cp.RunID)
	}
	if cp.Status == FlowCompleted {
		return nil, fmt.Errorf("%w: run %s", ErrFlowCompleted, cp.RunID)
	}
	n := len(f.nodes)
	if len(cp.Steps) != n {
		return nil, fmt.Errorf("%w: %d steps recorded, flow has %d", ErrFlowMismatch, len(cp.Steps), n)
	}
	r := &flowRun[S]{
		id:        cp.RunID,
		status:    make([]flowStatus, n),
		routerSel: make([]map[string]bool, n),
		errs:      map[string]error{},
		seq:       cp.Seq,
		base:      cp.Usage,
		feedback:  map[string]FlowFeedback{},
	}
	for _, fb := range cp.Feedback {
		r.feedback[fb.Key] = fb
	}
	if err := json.Unmarshal(cp.State, &r.state); err != nil {
		return nil, errFlowStore("decode state", err)
	}
	rerun := map[string]bool{}
	for _, st := range cp.Steps {
		i, ok := index[st.Name]
		if !ok {
			return nil, fmt.Errorf("%w: unknown step %q", ErrFlowMismatch, st.Name)
		}
		status, err := parseFlowStatus(st.Status)
		if err != nil {
			return nil, err
		}
		switch status {
		case stFailed, stSkipped:
			status = stPending
			rerun[st.Name] = true
		case stDone:
			if f.nodes[i].kind == kindRouter {
				sel := make(map[string]bool, len(st.Routes))
				for _, name := range st.Routes {
					sel[name] = true
				}
				r.routerSel[i] = sel
			}
		}
		r.status[i] = status
	}
	r.traces = make([]FlowStepTrace, 0, n)
	for _, tr := range cp.Traces {
		if !rerun[tr.Name] {
			r.traces = append(r.traces, tr)
		}
	}
	return r, nil
}

// execute runs the barrier loop for a new (from == nil) or resumed run.
func (f *Flow[S]) execute(ctx context.Context, index map[string]int, r *flowRun[S], from *FlowCheckpoint) (*FlowResult[S], error) {
	ctx = ContextWithKickoffID(ctx, r.id)
	if f.events != nil {
		ctx = ContextWithEvents(ctx, f.events)
	}
	usage := &UsageCollector{}
	ctx = ContextWithUsage(ctx, usage)
	total := func() Usage {
		u := r.base
		u.Add(usage.Total())
		return u
	}

	start := time.Now()
	emitEvent(ctx, CrewEvent{Type: EventFlowStarted, KickoffID: r.id})
	if from != nil {
		emitEvent(ctx, CrewEvent{Type: EventFlowResumed, KickoffID: r.id,
			Attrs: map[string]any{"seq": from.Seq, "status": string(from.Status)}})
	}

	ctx = contextWithFeedback(ctx, r.feedback)
	r.pauses = nil
	var runErr, storeErr error
	cancelled := false
	if from == nil {
		// The first checkpoint also proves the state can be encoded,
		// before any step runs.
		storeErr = f.checkpoint(ctx, r, FlowRunning, total())
	}
	for storeErr == nil {
		if err := ctx.Err(); err != nil {
			runErr = err
			cancelled = true
			break
		}
		ready, skip := f.collectReady(index, r.status, r.routerSel)
		if len(ready) == 0 && len(skip) == 0 {
			break
		}
		skipSet := map[int]bool{}
		for _, i := range skip {
			r.status[i] = stSkipped
			skipSet[i] = true
		}
		var out []flowStepOut
		if len(ready) > 0 {
			out = f.runWave(ctx, &r.state, ready)
			ready, out = f.takePauses(ctx, r, ready, out)
		}
		waveErr := f.foldWave(ctx, ready, skip, skipSet, out, r.status, r.routerSel, index, &r.traces, r.errs)
		if waveErr != nil && !f.continueOnError {
			runErr = waveErr
			break
		}
		if waveErr != nil && runErr == nil {
			runErr = waveErr
		}
		if len(r.pauses) > 0 {
			break // stop at this barrier and wait for decisions (D-P6)
		}
		storeErr = f.checkpoint(ctx, r, FlowRunning, total())
	}
	failed := runErr != nil && !cancelled && !f.continueOnError
	paused := len(r.pauses) > 0 && !failed && !cancelled
	if storeErr == nil && f.store != nil {
		final := FlowCompleted
		switch {
		case cancelled:
			final = FlowInterrupted
		case failed:
			final = FlowFailed
		case paused:
			final = FlowPaused
		}
		storeErr = f.checkpoint(ctx, r, final, total())
	}

	res := &FlowResult[S]{
		State:    r.state,
		Steps:    r.traces,
		Errors:   r.errs,
		Duration: time.Since(start),
		Usage:    total(),
		RunID:    r.id,
		Seq:      r.seq,
		Paused:   r.pauses,
	}
	if paused {
		pe := &PausedError{RunID: r.id, Pauses: r.pauses}
		if f.store == nil {
			// Nothing to resume from: say so, but still report the pause.
			runErr = errors.Join(pe, ErrFlowNoStore)
		} else {
			runErr = pe
		}
	}
	runErrBeforeStore := runErr
	if storeErr != nil {
		// Fail closed even with continue-on-error: the run is no longer
		// durable (D-P11).
		runErr = storeErr
	}
	ev := CrewEvent{Type: EventFlowCompleted, KickoffID: r.id, DurationMs: res.Duration.Milliseconds()}
	if paused {
		ev.Attrs = map[string]any{"status": string(FlowPaused)}
	} else if runErr != nil && (storeErr != nil || !f.continueOnError) {
		ev.Err = redactString(runErr.Error())
	}
	emitEvent(ctx, ev)
	if storeErr != nil {
		// Keep the step or ctx error too, so errors.Is still finds it.
		if prev := runErrBeforeStore; prev != nil {
			return res, errors.Join(storeErr, prev)
		}
		return res, storeErr
	}
	if f.continueOnError && !paused {
		return res, nil
	}
	return res, runErr
}

// takePauses removes the steps of a wave that paused (their error matches
// ErrPaused) from ready/out before the fold: they stay pending and run
// again on resume (D-P5). Their pauses are recorded on r with the step
// name and reported as flow_paused events (key and redacted reason only).
func (f *Flow[S]) takePauses(ctx context.Context, r *flowRun[S], ready []int, out []flowStepOut) ([]int, []flowStepOut) {
	keepReady := ready[:0:0]
	keepOut := out[:0:0]
	for k, i := range ready {
		pe := pausedOf(out[k].err)
		if pe != nil && !slices.ContainsFunc(pe.Pauses, func(p FlowPause) bool { return p.Key != "" }) {
			// No key, no way to answer it: the step fails.
			out[k].err = fmt.Errorf("crewai: pause without a key: %w", out[k].err)
			pe = nil
		}
		if pe == nil {
			keepReady = append(keepReady, i)
			keepOut = append(keepOut, out[k])
			continue
		}
		name := f.nodes[i].name
		for _, p := range pe.Pauses {
			if p.Key == "" {
				continue
			}
			p.Step = name
			r.pauses = append(r.pauses, p)
			emitEvent(ctx, CrewEvent{Type: EventFlowPaused, Task: name,
				Attrs: map[string]any{"key": p.Key, "reason": redactString(p.Reason)}})
		}
	}
	return keepReady, keepOut
}

// feedbackList returns the feedback sorted by key, for checkpoints.
func feedbackList(fb map[string]FlowFeedback) []FlowFeedback {
	if len(fb) == 0 {
		return nil
	}
	out := make([]FlowFeedback, 0, len(fb))
	for _, k := range slices.Sorted(maps.Keys(fb)) {
		out = append(out, fb[k])
	}
	return out
}

// FlowSaveTimeout bounds one FlowStore.Save. Saves ignore cancellation of
// the run's ctx, so an interrupted run still records where it stopped, but
// a store that hangs cannot keep Run or Resume from returning.
const FlowSaveTimeout = 30 * time.Second

// flowSaveTimeout is FlowSaveTimeout; tests shorten it.
var flowSaveTimeout = FlowSaveTimeout

// checkpoint saves the run as checkpoint r.seq+1 when a store is set. The
// save ignores ctx cancellation (bounded by FlowSaveTimeout), so an interrupted run still records where
// it stopped.
func (f *Flow[S]) checkpoint(ctx context.Context, r *flowRun[S], status FlowRunStatus, usage Usage) error {
	if f.store == nil {
		return nil
	}
	state, err := json.Marshal(r.state)
	if err != nil {
		return errFlowStore("encode state", err)
	}
	steps := make([]FlowStepStatus, len(f.nodes))
	for i, n := range f.nodes {
		st := FlowStepStatus{Name: n.name, Status: flowStatusNames[r.status[i]]}
		if n.kind == kindRouter && r.status[i] == stDone {
			st.Routes = slices.Sorted(maps.Keys(r.routerSel[i]))
		}
		steps[i] = st
	}
	var errs map[string]string
	if len(r.errs) > 0 {
		errs = make(map[string]string, len(r.errs))
		for name, e := range r.errs {
			errs[name] = redactString(e.Error())
		}
	}
	cp := FlowCheckpoint{
		Version:     flowCheckpointVersion,
		RunID:       r.id,
		Seq:         r.seq + 1,
		Time:        time.Now().UTC(),
		Status:      status,
		Fingerprint: f.fingerprint(),
		State:       state,
		Steps:       steps,
		Traces:      slices.Clone(r.traces),
		Errors:      errs,
		Usage:       usage,
		Pauses:      slices.Clone(r.pauses),
		Feedback:    feedbackList(r.feedback),
	}
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), flowSaveTimeout)
	defer cancel()
	if err := f.store.Save(saveCtx, cp); err != nil {
		return errFlowStore("save", err)
	}
	r.seq = cp.Seq
	emitEvent(ctx, CrewEvent{Type: EventFlowCheckpointed, KickoffID: r.id,
		Attrs: map[string]any{"seq": cp.Seq, "status": string(status)}})
	return nil
}

func (f *Flow[S]) validate() (map[string]int, error) {
	index := make(map[string]int, len(f.nodes))
	hasStart := false
	for i, n := range f.nodes {
		if n.name == "" {
			return nil, fmt.Errorf("%w: empty name", ErrFlowUnknownStep)
		}
		if _, dup := index[n.name]; dup {
			return nil, fmt.Errorf("%w: %s", ErrFlowDuplicateStep, n.name)
		}
		index[n.name] = i
		if n.start && len(n.deps) > 0 {
			return nil, fmt.Errorf("%w: %s", ErrFlowStartDeps, n.name)
		}
		if n.kind == kindListen && n.listen == nil {
			return nil, fmt.Errorf("crewai: flow step %q: nil function", n.name)
		}
		if n.kind == kindRouter && n.router == nil {
			return nil, fmt.Errorf("crewai: flow router %q: nil function", n.name)
		}
		if len(n.deps) == 0 {
			hasStart = true
		}
	}
	if !hasStart {
		return nil, ErrFlowNoStart
	}
	for _, n := range f.nodes {
		seen := map[string]bool{}
		for _, d := range n.deps {
			if d == n.name {
				return nil, fmt.Errorf("%w: %s depends on itself", ErrFlowCycle, n.name)
			}
			if _, ok := index[d]; !ok {
				return nil, fmt.Errorf("%w: %s depends on %s", ErrFlowUnknownStep, n.name, d)
			}
			if seen[d] {
				continue
			}
			seen[d] = true
		}
	}
	if err := f.detectCycle(index); err != nil {
		return nil, err
	}
	return index, nil
}

func (f *Flow[S]) detectCycle(index map[string]int) error {
	n := len(f.nodes)
	indeg := make([]int, n)
	adj := make([][]int, n)
	for i, node := range f.nodes {
		for _, d := range node.deps {
			j := index[d]
			adj[j] = append(adj[j], i)
			indeg[i]++
		}
	}
	var ready []int
	for i := 0; i < n; i++ {
		if indeg[i] == 0 {
			ready = append(ready, i)
		}
	}
	seen := 0
	for len(ready) > 0 {
		i := ready[0]
		ready = ready[1:]
		seen++
		for _, j := range adj[i] {
			indeg[j]--
			if indeg[j] == 0 {
				ready = append(ready, j)
			}
		}
	}
	if seen != n {
		return ErrFlowCycle
	}
	return nil
}

func (f *Flow[S]) collectReady(index map[string]int, status []flowStatus, routerSel []map[string]bool) (ready, skip []int) {
	for i, node := range f.nodes {
		if status[i] != stPending {
			continue
		}
		depsFinished, depsOK, gated := f.depsState(node, index, status, routerSel)
		if !depsFinished {
			continue
		}
		if !depsOK || !gated {
			skip = append(skip, i)
			continue
		}
		ready = append(ready, i)
	}
	return ready, skip
}

func (f *Flow[S]) depsState(node flowNode[S], index map[string]int, status []flowStatus, routerSel []map[string]bool) (finished, ok, gated bool) {
	ok = true
	gated = true
	for _, d := range node.deps {
		j := index[d]
		switch status[j] {
		case stPending:
			return false, false, false
		case stFailed, stSkipped:
			ok = false
		case stDone:
			if f.nodes[j].kind == kindRouter {
				if routerSel[j] == nil || !routerSel[j][node.name] {
					gated = false
				}
			}
		}
	}
	return true, ok, gated
}

type flowStepOut struct {
	dur   time.Duration
	err   error
	route []string
}

func (f *Flow[S]) runWave(ctx context.Context, state *S, ready []int) []flowStepOut {
	out := make([]flowStepOut, len(ready))
	var wg sync.WaitGroup
	for k, i := range ready {
		wg.Add(1)
		go func(k, i int) {
			defer wg.Done()
			defer func() {
				if r := recover(); r != nil {
					out[k].err = fmt.Errorf("panic: %v", r)
				}
			}()
			node := f.nodes[i]
			ctx := contextWithApprovalCounter(ctx)
			emitEvent(ctx, CrewEvent{Type: EventFlowStepStarted, Task: node.name})
			t0 := time.Now()
			var err error
			var route []string
			if node.kind == kindRouter {
				route, err = node.router(ctx, state)
			} else {
				err = node.listen(ctx, state)
			}
			out[k] = flowStepOut{dur: time.Since(t0), err: err, route: route}
		}(k, i)
	}
	wg.Wait()
	return out
}

func (f *Flow[S]) foldWave(
	ctx context.Context,
	ready, skip []int,
	skipSet map[int]bool,
	out []flowStepOut,
	status []flowStatus,
	routerSel []map[string]bool,
	index map[string]int,
	traces *[]FlowStepTrace,
	errs map[string]error,
) error {
	readyPos := make(map[int]int, len(ready))
	for k, i := range ready {
		readyPos[i] = k
	}
	combined := append(append([]int{}, skip...), ready...)
	sort.Ints(combined)

	var first error
	for _, i := range combined {
		node := f.nodes[i]
		if skipSet[i] {
			tr := FlowStepTrace{Name: node.name, Skipped: true}
			*traces = append(*traces, tr)
			continue
		}
		k := readyPos[i]
		tr := FlowStepTrace{Name: node.name, DurationMs: out[k].dur.Milliseconds()}
		if out[k].err != nil {
			status[i] = stFailed
			errs[node.name] = out[k].err
			tr.Err = redactString(out[k].err.Error())
			if first == nil {
				first = fmt.Errorf("crewai: flow step %q: %w", node.name, out[k].err)
			}
		} else {
			status[i] = stDone
			if node.kind == kindRouter {
				sel := map[string]bool{}
				for _, name := range out[k].route {
					j, ok := index[name]
					if !ok {
						err := fmt.Errorf("%w: %s", ErrFlowUnknownStep, name)
						status[i] = stFailed
						errs[node.name] = err
						tr.Err = redactString(err.Error())
						if first == nil {
							first = err
						}
						sel = nil
						break
					}
					depends := false
					for _, d := range f.nodes[j].deps {
						if d == node.name {
							depends = true
							break
						}
					}
					if !depends {
						err := fmt.Errorf("%w: %s is not a listener of %s", ErrFlowUnknownStep, name, node.name)
						status[i] = stFailed
						errs[node.name] = err
						tr.Err = redactString(err.Error())
						if first == nil {
							first = err
						}
						sel = nil
						break
					}
					sel[name] = true
				}
				routerSel[i] = sel
			}
		}
		*traces = append(*traces, tr)
		ev := CrewEvent{
			Type:       EventFlowStepCompleted,
			Task:       node.name,
			DurationMs: tr.DurationMs,
			Err:        tr.Err,
		}
		emitEvent(ctx, ev)
	}
	return first
}
