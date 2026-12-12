package crewai_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/rhgs/crewai-go"
	"github.com/rhgs/crewai-go/llm/mock"
)

type approvalState struct {
	Log  []string `json:"log"`
	Note string   `json:"note"`
}

func flowEvents(types ...string) (crewai.EventFunc, func() []crewai.CrewEvent) {
	var mu sync.Mutex
	var got []crewai.CrewEvent
	return func(e crewai.CrewEvent) {
			if slices.Contains(types, e.Type) {
				mu.Lock()
				got = append(got, e)
				mu.Unlock()
			}
		}, func() []crewai.CrewEvent {
			mu.Lock()
			defer mu.Unlock()
			return slices.Clone(got)
		}
}

// approvalFlow: prepare -> approve (pauses until feedback "ok") -> publish.
func approvalFlow(store crewai.FlowStore, runs map[string]int, mu *sync.Mutex) *crewai.Flow[approvalState] {
	hit := func(name string) {
		mu.Lock()
		runs[name]++
		mu.Unlock()
	}
	return crewai.NewFlow[approvalState]().WithStore(store).
		Start("prepare", func(_ context.Context, s *approvalState) error {
			hit("prepare")
			s.Log = append(s.Log, "prepare")
			return nil
		}).
		Listen("approve", func(ctx context.Context, s *approvalState) error {
			hit("approve")
			fb, ok := crewai.FlowFeedbackFor(ctx, "ok")
			if !ok {
				return crewai.Pause("ok", "publish the draft?")
			}
			if !fb.Approved {
				return errors.New("rejected: " + fb.Reason)
			}
			s.Note = fb.Text
			s.Log = append(s.Log, "approve")
			return nil
		}, "prepare").
		Listen("publish", func(_ context.Context, s *approvalState) error {
			hit("publish")
			s.Log = append(s.Log, "publish")
			return nil
		}, "approve")
}

func TestPause_FlowStepPausesAndResumes(t *testing.T) {
	ctx := context.Background()
	store := crewai.NewMemoryFlowStore()
	runs := map[string]int{}
	var mu sync.Mutex
	onEvent, events := flowEvents(crewai.EventFlowPaused, crewai.EventFlowCompleted)
	f := approvalFlow(store, runs, &mu).WithEvents(onEvent)

	res, err := f.Run(ctx, approvalState{})
	if !errors.Is(err, crewai.ErrPaused) {
		t.Fatalf("err = %v", err)
	}
	var pe *crewai.PausedError
	if !errors.As(err, &pe) || pe.RunID != res.RunID || len(pe.Pauses) != 1 {
		t.Fatalf("paused error %+v", pe)
	}
	want := crewai.FlowPause{Step: "approve", Key: "ok", Reason: "publish the draft?"}
	if pe.Pauses[0] != want || !slices.Equal(res.Paused, []crewai.FlowPause{want}) {
		t.Fatalf("pauses %+v / %+v", pe.Pauses, res.Paused)
	}
	if !strings.Contains(err.Error(), "approve: ok (publish the draft?)") {
		t.Fatalf("message %q", err.Error())
	}
	cp, _ := store.Load(ctx, res.RunID, 0)
	if cp.Status != crewai.FlowPaused || len(cp.Pauses) != 1 || cp.Steps[1].Status != "pending" {
		t.Fatalf("checkpoint %+v", cp)
	}
	evs := events()
	if len(evs) != 2 || evs[0].Type != crewai.EventFlowPaused || evs[0].Task != "approve" ||
		evs[0].Attrs["key"] != "ok" || evs[1].Attrs["status"] != "paused" || evs[1].Err != "" {
		t.Fatalf("events %+v", evs)
	}

	// No decision, or one for another key: nothing runs, nothing is saved.
	for _, fb := range [][]crewai.FlowFeedback{nil, {{Key: "other", Approved: true}}} {
		res2, err := f.Resume(ctx, res.RunID, fb...)
		if !errors.As(err, &pe) || pe.Pauses[0].Key != "ok" || res2.Seq != res.Seq || runs["approve"] != 1 {
			t.Fatalf("resume without decision: %v %+v runs %v", err, res2, runs)
		}
	}

	res3, err := f.Resume(ctx, res.RunID, crewai.FlowFeedback{Key: "ok", Approved: true, Text: "ship it"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(res3.State.Log, ",") != "prepare,approve,publish" || res3.State.Note != "ship it" {
		t.Fatalf("state %+v", res3.State)
	}
	if runs["prepare"] != 1 || runs["approve"] != 2 || runs["publish"] != 1 || len(res3.Paused) != 0 {
		t.Fatalf("runs %v paused %v", runs, res3.Paused)
	}
	last, _ := store.Load(ctx, res.RunID, 0)
	if last.Status != crewai.FlowCompleted || len(last.Feedback) != 1 || last.Feedback[0].Text != "ship it" {
		t.Fatalf("final checkpoint %+v", last)
	}
}

func TestPause_DeniedStepFails(t *testing.T) {
	ctx := context.Background()
	runs := map[string]int{}
	var mu sync.Mutex
	f := approvalFlow(crewai.NewMemoryFlowStore(), runs, &mu)
	res, _ := f.Run(ctx, approvalState{})
	_, err := f.Resume(ctx, res.RunID, crewai.FlowFeedback{Key: "ok", Reason: "typos"})
	if err == nil || !strings.Contains(err.Error(), "rejected: typos") || runs["publish"] != 0 {
		t.Fatalf("err %v runs %v", err, runs)
	}
}

// A step that asks twice gets the first decision again when it re-runs. It
// changes the state only after both decisions: a paused step runs again
// from its start, and what it wrote before pausing is kept.
func TestPause_FeedbackAccumulates(t *testing.T) {
	ctx := context.Background()
	var calls atomic.Int32
	f := crewai.NewFlow[approvalState]().WithStore(crewai.NewMemoryFlowStore()).
		Start("two", func(ctx context.Context, s *approvalState) error {
			calls.Add(1)
			var got []string
			for _, key := range []string{"k1", "k2"} {
				fb, ok := crewai.FlowFeedbackFor(ctx, key)
				if !ok {
					return crewai.Pause(key, "need "+key)
				}
				got = append(got, fb.Text)
			}
			s.Log = got
			return nil
		})
	res, err := f.Run(ctx, approvalState{})
	if !errors.Is(err, crewai.ErrPaused) || res.Paused[0].Key != "k1" {
		t.Fatalf("first pause %v %+v", err, res.Paused)
	}
	res, err = f.Resume(ctx, res.RunID, crewai.FlowFeedback{Key: "k1", Text: "a"})
	if !errors.Is(err, crewai.ErrPaused) || res.Paused[0].Key != "k2" {
		t.Fatalf("second pause %v %+v", err, res.Paused)
	}
	res, err = f.Resume(ctx, res.RunID, crewai.FlowFeedback{Key: "k2", Text: "b"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(res.State.Log, ",") != "a,b" || calls.Load() != 3 {
		t.Fatalf("log %v calls %d", res.State.Log, calls.Load())
	}
}

func TestPause_ParallelStepsNeedEveryDecision(t *testing.T) {
	ctx := context.Background()
	step := func(key string) crewai.FlowStep[approvalState] {
		return func(ctx context.Context, s *approvalState) error {
			if _, ok := crewai.FlowFeedbackFor(ctx, key); !ok {
				return crewai.Pause(key, key)
			}
			return nil
		}
	}
	var joined atomic.Int32
	f := crewai.NewFlow[approvalState]().WithStore(crewai.NewMemoryFlowStore()).
		Start("x", step("kx")).
		Start("y", step("ky")).
		Listen("join", func(context.Context, *approvalState) error { joined.Add(1); return nil }, "x", "y")
	res, err := f.Run(ctx, approvalState{})
	if !errors.Is(err, crewai.ErrPaused) || len(res.Paused) != 2 {
		t.Fatalf("%v %+v", err, res.Paused)
	}
	_, err = f.Resume(ctx, res.RunID, crewai.FlowFeedback{Key: "kx", Approved: true})
	var pe *crewai.PausedError
	if !errors.As(err, &pe) || len(pe.Pauses) != 1 || pe.Pauses[0].Key != "ky" {
		t.Fatalf("partial feedback: %v", err)
	}
	_, err = f.Resume(ctx, res.RunID, crewai.FlowFeedback{Key: "kx"}, crewai.FlowFeedback{Key: "ky"})
	if err != nil || joined.Load() != 1 {
		t.Fatalf("%v joined %d", err, joined.Load())
	}
}

func TestPause_WithoutStoreAndWithContinueOnError(t *testing.T) {
	ctx := context.Background()
	pause := func(context.Context, *approvalState) error { return crewai.Pause("k", "r") }
	_, err := crewai.NewFlow[approvalState]().Start("a", pause).Run(ctx, approvalState{})
	if !errors.Is(err, crewai.ErrPaused) || !errors.Is(err, crewai.ErrFlowNoStore) {
		t.Fatalf("no store: %v", err)
	}
	_, err = crewai.NewFlow[approvalState]().WithFlowContinueOnError().WithStore(crewai.NewMemoryFlowStore()).
		Start("a", pause).Run(ctx, approvalState{})
	if !errors.Is(err, crewai.ErrPaused) {
		t.Fatalf("continue-on-error must still report the pause: %v", err)
	}
}

// A step failure in the same wave as a pause wins: the run is failed, and
// resuming re-runs both steps.
func TestPause_FailureWinsOverPause(t *testing.T) {
	ctx := context.Background()
	store := crewai.NewMemoryFlowStore()
	f := crewai.NewFlow[approvalState]().WithStore(store).
		Start("p", func(context.Context, *approvalState) error { return crewai.Pause("k", "r") }).
		Start("bad", func(context.Context, *approvalState) error { return errors.New("boom") })
	res, err := f.Run(ctx, approvalState{})
	if errors.Is(err, crewai.ErrPaused) || err == nil {
		t.Fatalf("%v", err)
	}
	cp, _ := store.Load(ctx, res.RunID, 0)
	if cp.Status != crewai.FlowFailed {
		t.Fatalf("status %s", cp.Status)
	}
}

// writeCrew builds a fresh crew each time a step runs, like a real step
// would: tool "write" needs approval through PausingApproval.
func writeCrew(n *atomic.Int32, rec *recorder, native bool) *crewai.Crew {
	var a *crewai.Agent
	if native {
		llm := &toolLLM{resps: []*crewai.ToolCallResponse{
			{ToolCalls: []crewai.ToolCall{toolCall("c1", "write", `{"path":"out.md"}`)}},
			{Content: "done"},
		}}
		a = crewai.NewAgent("Writer", "g", "b", llm)
		a.ToolMode = crewai.ToolModeNative
	} else {
		a = crewai.NewAgent("Writer", "g", "b", &mock.LLM{Handler: rec.handler(
			"Action: write\nAction Input: out.md", "Final Answer: done")})
	}
	a.WithTools(countingTool("write", n, nil))
	return crewai.NewCrew([]*crewai.Agent{a}, []*crewai.Task{crewai.NewTask("write it", "a file", a)}).
		WithHooks(crewai.RequireApproval([]string{"write"}, crewai.PausingApproval(func(t *crewai.ToolInvocation) string {
			return "write " + t.Input + "?"
		})))
}

func TestPause_ToolApprovalInsideCrew(t *testing.T) {
	for _, native := range []bool{false, true} {
		name := "react"
		if native {
			name = "native"
		}
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			var n atomic.Int32
			var lastRec *recorder
			var hookBlocked atomic.Int32
			f := crewai.NewFlow[approvalState]().WithStore(crewai.NewMemoryFlowStore()).
				WithEvents(func(e crewai.CrewEvent) {
					if e.Type == crewai.EventHookBlocked {
						hookBlocked.Add(1)
					}
				}).
				Start("write", func(ctx context.Context, s *approvalState) error {
					lastRec = &recorder{}
					out, err := writeCrew(&n, lastRec, native).Kickoff(ctx, nil)
					if err != nil {
						return err
					}
					s.Note = out.Final
					return nil
				})
			res, err := f.Run(ctx, approvalState{})
			if !errors.Is(err, crewai.ErrPaused) || errors.Is(err, crewai.ErrBlocked) {
				t.Fatalf("err = %v", err)
			}
			p := res.Paused[0]
			if n.Load() != 0 || p.Step != "write" || !strings.HasPrefix(p.Key, "approve:write:") ||
				!strings.HasPrefix(p.Reason, "write ") || p.Detail == "" {
				t.Fatalf("runs %d pause %+v", n.Load(), p)
			}
			if !native && len(lastRec.calls) != 1 {
				t.Fatalf("the model was called again after the pause (%d calls)", len(lastRec.calls))
			}
			if hookBlocked.Load() != 0 {
				t.Fatal("a pause must not emit hook_blocked")
			}

			res2, err := f.Resume(ctx, res.RunID, crewai.FlowFeedback{Key: p.Key, Approved: true})
			if err != nil {
				t.Fatal(err)
			}
			if n.Load() != 1 || res2.State.Note != "done" {
				t.Fatalf("runs %d note %q", n.Load(), res2.State.Note)
			}
		})
	}
}

func TestPause_DeniedToolShowsReasonToModel(t *testing.T) {
	ctx := context.Background()
	var n atomic.Int32
	var lastRec *recorder
	f := crewai.NewFlow[approvalState]().WithStore(crewai.NewMemoryFlowStore()).
		Start("write", func(ctx context.Context, s *approvalState) error {
			lastRec = &recorder{}
			_, err := writeCrew(&n, lastRec, false).Kickoff(ctx, nil)
			return err
		})
	res, _ := f.Run(ctx, approvalState{})
	if _, err := f.Resume(ctx, res.RunID, crewai.FlowFeedback{Key: res.Paused[0].Key, Reason: "too risky"}); err != nil {
		t.Fatal(err)
	}
	if n.Load() != 0 {
		t.Fatal("denied tool ran")
	}
	if got := lastContent(lastRec.calls[1]); got != `Observation: Tool "write" blocked: not approved: too risky` {
		t.Fatalf("observation %q", got)
	}
}

func TestPause_OutsideFlow(t *testing.T) {
	var n atomic.Int32
	_, err := writeCrew(&n, &recorder{}, false).Kickoff(context.Background(), nil)
	var pe *crewai.PausedError
	if !errors.As(err, &pe) || len(pe.Pauses) != 1 || pe.Pauses[0].Step != "" || pe.RunID != "" || n.Load() != 0 {
		t.Fatalf("err %v pe %+v runs %d", err, pe, n.Load())
	}
}

func TestPause_ApprovalKeyDependsOnInput(t *testing.T) {
	approve := crewai.PausingApproval(nil)
	key := func(in string) string {
		_, err := approve(context.Background(), &crewai.ToolInvocation{Agent: "A", Task: "t", Tool: "write", Input: in})
		var pe *crewai.PausedError
		if !errors.As(err, &pe) {
			t.Fatalf("%v", err)
		}
		if pe.Pauses[0].Reason != "approve write" || pe.Pauses[0].Detail != in {
			t.Fatalf("pause %+v", pe.Pauses[0])
		}
		return pe.Pauses[0].Key
	}
	if key("a") != key("a") || key("a") == key("b") {
		t.Fatal("key must be stable and depend on the input")
	}
}

func TestPause_FromHooksAndDelegation(t *testing.T) {
	ctx := context.Background()
	t.Run("model hook", func(t *testing.T) {
		a := crewai.NewAgent("A", "g", "b", mock.New("Final Answer: x"))
		c := crewai.NewCrew([]*crewai.Agent{a}, []*crewai.Task{crewai.NewTask("d", "e", a)}).
			WithHooks(crewai.Hooks{BeforeModelCall: func(context.Context, *crewai.ModelCall) error {
				return crewai.Pause("budget", "token budget reached")
			}})
		_, err := c.Kickoff(ctx, nil)
		if !errors.Is(err, crewai.ErrPaused) || errors.Is(err, crewai.ErrBlocked) {
			t.Fatalf("%v", err)
		}
	})
	t.Run("after model hook", func(t *testing.T) {
		a := crewai.NewAgent("A", "g", "b", mock.New("Final Answer: x"))
		c := crewai.NewCrew([]*crewai.Agent{a}, []*crewai.Task{crewai.NewTask("d", "e", a)}).
			WithHooks(crewai.Hooks{AfterModelCall: func(context.Context, *crewai.ModelCall) error {
				return crewai.Pause("review", "review the answer")
			}})
		if _, err := c.Kickoff(ctx, nil); !errors.Is(err, crewai.ErrPaused) {
			t.Fatalf("%v", err)
		}
	})
	t.Run("after tool hook", func(t *testing.T) {
		var n atomic.Int32
		rec := &recorder{}
		a := crewai.NewAgent("A", "g", "b", &mock.LLM{Handler: rec.handler("Action: read\nAction Input: x", "Final Answer: x")}).
			WithTools(countingTool("read", &n, nil))
		c := crewai.NewCrew([]*crewai.Agent{a}, []*crewai.Task{crewai.NewTask("d", "e", a)}).
			WithHooks(crewai.Hooks{AfterToolCall: func(context.Context, *crewai.ToolInvocation) error {
				return crewai.Pause("check", "check the result")
			}})
		_, err := c.Kickoff(ctx, nil)
		if !errors.Is(err, crewai.ErrPaused) || n.Load() != 1 || len(rec.calls) != 1 {
			t.Fatalf("%v runs %d calls %d", err, n.Load(), len(rec.calls))
		}
	})
	t.Run("delegated coworker", func(t *testing.T) {
		rec := &recorder{}
		boss := crewai.NewAgent("Boss", "g", "b", &mock.LLM{Handler: rec.handler(
			"Action: delegate_to_coworker\nAction Input: {\"coworker\":\"Worker\",\"request\":\"x\"}", "Final Answer: boss")})
		worker := crewai.NewAgent("Worker", "g", "b", mock.New("Final Answer: w"))
		worker.AllowDelegation = true
		c := crewai.NewCrew([]*crewai.Agent{boss, worker}, []*crewai.Task{crewai.NewTask("d", "e", boss)})
		boss.WithTools(crewai.NewDelegationTool(c))
		c.WithHooks(crewai.Hooks{BeforeModelCall: func(_ context.Context, mc *crewai.ModelCall) error {
			if mc.Agent == "Worker" {
				return crewai.Pause("w", "worker needs a decision")
			}
			return nil
		}})
		_, err := c.Kickoff(ctx, nil)
		if !errors.Is(err, crewai.ErrPaused) || len(rec.calls) != 1 {
			t.Fatalf("%v boss calls %d'", err, len(rec.calls))
		}
	})
	t.Run("manager", func(t *testing.T) {
		w := crewai.NewAgent("Writer", "g", "b", mock.New("Final Answer: text"))
		e := crewai.NewAgent("Editor", "g", "b", mock.New("Final Answer: edit"))
		c := crewai.NewCrew([]*crewai.Agent{w, e}, []*crewai.Task{crewai.NewTask("d", "e", nil)})
		c.Process = crewai.Hierarchical
		c.ManagerLLM = mock.New("Writer")
		c.WithHooks(crewai.Hooks{BeforeModelCall: func(_ context.Context, mc *crewai.ModelCall) error {
			if mc.Purpose == crewai.PurposeManager {
				return crewai.Pause("m", "pick")
			}
			return nil
		}})
		if _, err := c.Kickoff(ctx, nil); !errors.Is(err, crewai.ErrPaused) {
			t.Fatalf("no fallback to the first agent on pause: %v", err)
		}
	})
	t.Run("approver block keeps its reason", func(t *testing.T) {
		var n atomic.Int32
		rec := &recorder{}
		a := crewai.NewAgent("A", "g", "b", &mock.LLM{Handler: rec.handler("Action: write\nAction Input: x", "Final Answer: x")}).
			WithTools(countingTool("write", &n, nil))
		c := crewai.NewCrew([]*crewai.Agent{a}, []*crewai.Task{crewai.NewTask("d", "e", a)}).
			WithHooks(crewai.RequireApproval(nil, func(context.Context, *crewai.ToolInvocation) (bool, error) {
				return false, crewai.Block("office hours only", "custom")
			}))
		if _, err := c.Kickoff(ctx, nil); err != nil {
			t.Fatal(err)
		}
		if got := lastContent(rec.calls[1]); got != `Observation: Tool "write" blocked: office hours only` {
			t.Fatalf("observation %q", got)
		}
	})
}

func TestPause_EmptyKeyFailsStep(t *testing.T) {
	_, err := crewai.NewFlow[approvalState]().WithStore(crewai.NewMemoryFlowStore()).
		Start("a", func(context.Context, *approvalState) error { return crewai.Pause("", "r") }).
		Run(context.Background(), approvalState{})
	if err == nil || !strings.Contains(err.Error(), "pause without a key") {
		t.Fatalf("%v", err)
	}
}

func TestPausedError(t *testing.T) {
	err := crewai.Pause("k", "")
	if err.Error() != "crewai: paused: k" || !errors.Is(err, crewai.ErrPaused) || errors.Is(err, crewai.ErrBlocked) {
		t.Fatalf("%q", err.Error())
	}
	full := &crewai.PausedError{RunID: "r1", Pauses: []crewai.FlowPause{{Step: "s", Key: "a", Reason: "why"}, {Key: "b"}}}
	if full.Error() != "crewai: paused: run r1: s: a (why); b" {
		t.Fatalf("%q", full.Error())
	}
	if _, ok := crewai.FlowFeedbackFor(context.Background(), "k"); ok {
		t.Fatal("no feedback outside a resumed run")
	}
}

// An approval covers one call: the same call made again in the run pauses
// again with its own key.
func TestPause_ApprovalIsPerCall(t *testing.T) {
	ctx := context.Background()
	var n atomic.Int32
	f := crewai.NewFlow[approvalState]().WithStore(crewai.NewMemoryFlowStore()).
		Start("send", func(ctx context.Context, s *approvalState) error {
			a := crewai.NewAgent("A", "g", "b", mock.New(
				"Action: send\nAction Input: hi", "Action: send\nAction Input: hi", "Final Answer: sent"))
			a.WithTools(countingTool("send", &n, nil))
			c := crewai.NewCrew([]*crewai.Agent{a}, []*crewai.Task{crewai.NewTask("d", "e", a)}).
				WithHooks(crewai.RequireApproval(nil, crewai.PausingApproval(nil)))
			_, err := c.Kickoff(ctx, nil)
			return err
		})
	res, err := f.Run(ctx, approvalState{})
	if !errors.Is(err, crewai.ErrPaused) {
		t.Fatal(err)
	}
	first := res.Paused[0].Key
	res, err = f.Resume(ctx, res.RunID, crewai.FlowFeedback{Key: first, Approved: true})
	if !errors.Is(err, crewai.ErrPaused) || n.Load() != 1 || res.Paused[0].Key != first+"#2" {
		t.Fatalf("second identical call must pause again: %v runs %d %+v", err, n.Load(), res.Paused)
	}
	if _, err = f.Resume(ctx, res.RunID, crewai.FlowFeedback{Key: first + "#2", Approved: true}); err != nil {
		t.Fatal(err)
	}
	// The crew ran again from scratch: call 1 (approved) + calls 1 and 2.
	if n.Load() != 3 {
		t.Fatalf("runs %d", n.Load())
	}
}

func TestPause_NestedFlowDoesNotSeeParentFeedback(t *testing.T) {
	ctx := context.Background()
	var innerSaw atomic.Bool
	inner := crewai.NewFlow[approvalState]().
		Start("in", func(ctx context.Context, _ *approvalState) error {
			_, ok := crewai.FlowFeedbackFor(ctx, "k")
			innerSaw.Store(ok)
			return nil
		})
	outer := crewai.NewFlow[approvalState]().WithStore(crewai.NewMemoryFlowStore()).
		Start("out", func(ctx context.Context, s *approvalState) error {
			if _, ok := crewai.FlowFeedbackFor(ctx, "k"); !ok {
				return crewai.Pause("k", "r")
			}
			_, err := inner.Run(ctx, approvalState{})
			return err
		})
	res, _ := outer.Run(ctx, approvalState{})
	if _, err := outer.Resume(ctx, res.RunID, crewai.FlowFeedback{Key: "k", Approved: true}); err != nil {
		t.Fatal(err)
	}
	if innerSaw.Load() {
		t.Fatal("nested flow saw the parent's feedback")
	}
}
