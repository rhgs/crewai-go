package crewai_test

// Tests for the v1.3.0 hooks review fixes (Plan/PLAN.hooks.md §9.3).

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/rhgs/crewai-go"
	"github.com/rhgs/crewai-go/llm/mock"
)

func reactCrew(llm crewai.LLM, tools ...crewai.Tool) (*crewai.Crew, *crewai.Agent) {
	a := crewai.NewAgent("A", "g", "b", llm).WithTools(tools...)
	return crewai.NewCrew([]*crewai.Agent{a}, []*crewai.Task{crewai.NewTask("d", "e", a)}), a
}

type panicErr struct{}

func (panicErr) Error() string { panic("Error() exploded") }

// Fail-closed holds for a typed-nil *BlockedError, a plain error (whose text
// stays out of the model's observation) and an error whose Error panics.
func TestHooksReview_FailClosedEdgeCases(t *testing.T) {
	cases := []struct {
		name       string
		hook       crewai.ToolHook
		wantSource string
	}{
		{"typed nil", func(context.Context, *crewai.ToolInvocation) error {
			var be *crewai.BlockedError
			return be
		}, "nil-error"},
		{"plain error", func(context.Context, *crewai.ToolInvocation) error {
			return errors.New("dial tcp 10.0.0.5:5432: connection refused")
		}, ""},
		{"panicking Error", func(context.Context, *crewai.ToolInvocation) error { return panicErr{} }, "panic"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var n atomic.Int32
			rec := &recorder{}
			llm := &mock.LLM{Handler: rec.handler("Action: send\nAction Input: x", "Final Answer: done")}
			c, _ := reactCrew(llm, countingTool("send", &n, nil))
			var mu sync.Mutex
			var blocks []crewai.CrewEvent
			c.WithHooks(crewai.Hooks{BeforeToolCall: tc.hook}).WithEvents(hookEvents(&blocks, &mu))
			if _, err := c.Kickoff(context.Background(), nil); err != nil {
				t.Fatal(err)
			}
			if n.Load() != 0 {
				t.Fatal("tool ran: hook failed open")
			}
			obs := lastContent(rec.calls[1])
			if strings.Contains(obs, "10.0.0.5") {
				t.Fatalf("hook error text leaked to the model: %q", obs)
			}
			if len(blocks) != 1 || blocks[0].Attrs["source"] != nilIfEmpty(tc.wantSource) {
				t.Fatalf("events = %+v", blocks)
			}
			if tc.name == "plain error" && !strings.Contains(blocks[0].Err, "connection refused") {
				t.Fatalf("event should carry the redacted cause, got %q", blocks[0].Err)
			}
		})
	}
}

func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// A plain error blocking a model call keeps its text in the Kickoff error
// (app side) and stays matchable.
func TestHooksReview_PlainModelErrorInKickoffError(t *testing.T) {
	c, _ := reactCrew(mock.New("Final Answer: x"))
	cause := errors.New("quota service unavailable")
	c.WithHooks(crewai.Hooks{BeforeModelCall: func(context.Context, *crewai.ModelCall) error { return cause }})
	_, err := c.Kickoff(context.Background(), nil)
	if !errors.Is(err, crewai.ErrBlocked) || !errors.Is(err, cause) || !strings.Contains(err.Error(), "quota service unavailable") {
		t.Fatalf("err = %v", err)
	}
}

// Delegation: the delegate tool and the coworker's calls reach the hooks
// with DelegatedBy; ForAgents follows delegation; a block inside the
// coworker fails the whole Kickoff and its reason never reaches the
// delegating model.
func TestHooksReview_Delegation(t *testing.T) {
	setup := func(bossLLM crewai.LLM, workerTool crewai.Tool) *crewai.Crew {
		worker := crewai.NewAgent("Worker", "g", "b", mock.New("Action: fetch\nAction Input: u", "Final Answer: w")).WithTools(workerTool)
		worker.AllowDelegation = true
		boss := crewai.NewAgent("Boss", "g", "b", bossLLM)
		c := crewai.NewCrew([]*crewai.Agent{boss, worker}, []*crewai.Task{crewai.NewTask("d", "e", boss)})
		boss.WithTools(crewai.NewDelegationTool(c))
		return c
	}
	delegate := `Action: delegate_to_coworker
Action Input: {"coworker":"Worker","request":"fetch it"}`

	t.Run("ForAgents follows delegation", func(t *testing.T) {
		var n atomic.Int32
		var mu sync.Mutex
		var seen []string
		c := setup(mock.New(delegate, "Final Answer: boss done"), countingTool("fetch", &n, nil))
		c.WithHooks(crewai.ForAgents([]string{"Boss"}, crewai.Hooks{BeforeToolCall: func(_ context.Context, ti *crewai.ToolInvocation) error {
			mu.Lock()
			seen = append(seen, ti.Tool+"@"+ti.Agent+"<"+strings.Join(ti.DelegatedBy, ","))
			mu.Unlock()
			if ti.Tool == "fetch" {
				return crewai.Block("not for the boss's coworkers", "scope")
			}
			return nil
		}}))
		out, err := c.Kickoff(context.Background(), nil)
		if err != nil {
			t.Fatal(err)
		}
		want := []string{"delegate_to_coworker@Boss<", "fetch@Worker<Boss"}
		if !slices.Equal(seen, want) || n.Load() != 0 || out.Final != "boss done" {
			t.Fatalf("seen=%v runs=%d final=%q", seen, n.Load(), out.Final)
		}
	})

	t.Run("block inside coworker fails the kickoff", func(t *testing.T) {
		var n atomic.Int32
		rec := &recorder{}
		bossLLM := &mock.LLM{Handler: rec.handler(delegate, "Final Answer: boss done")}
		c := setup(bossLLM, countingTool("fetch", &n, nil))
		c.WithHooks(crewai.Hooks{BeforeModelCall: func(_ context.Context, mc *crewai.ModelCall) error {
			if mc.Agent == "Worker" {
				if !slices.Equal(mc.DelegatedBy, []string{"Boss"}) {
					return errors.New("missing DelegatedBy")
				}
				return crewai.Block("secret-filter-rule-42", "dlp")
			}
			return nil
		}})
		_, err := c.Kickoff(context.Background(), nil)
		if !errors.Is(err, crewai.ErrBlocked) {
			t.Fatalf("err = %v, want ErrBlocked", err)
		}
		if len(rec.calls) != 1 {
			t.Fatalf("boss model was called again (%d calls): the block reason could reach it", len(rec.calls))
		}
	})
}

func TestHooksReview_MemoryToolsIntercepted(t *testing.T) {
	a := crewai.NewAgent("A", "g", "b", mock.New("Action: recall_memory\nAction Input: go", "Final Answer: ok"))
	c := crewai.NewCrew([]*crewai.Agent{a}, []*crewai.Task{crewai.NewTask("d", "e", a)})
	c.Memory = true
	c.EnableMemoryTools = true
	var seen atomic.Value
	c.WithHooks(crewai.Hooks{BeforeToolCall: func(_ context.Context, ti *crewai.ToolInvocation) error {
		seen.Store(ti.Tool)
		return nil
	}})
	if _, err := c.Kickoff(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if seen.Load() != "recall_memory" {
		t.Fatalf("seen = %v", seen.Load())
	}
}

// ReAct (the default tool mode): ModelCall.Tools lists the tools and
// filtering them is enforced.
func TestHooksReview_ReActToolFilterEnforced(t *testing.T) {
	var n atomic.Int32
	rec := &recorder{}
	llm := &mock.LLM{Handler: rec.handler("Action: send\nAction Input: x", "Final Answer: done")}
	c, _ := reactCrew(llm, countingTool("send", &n, nil), echoTool())
	var offered []string
	c.WithHooks(crewai.Hooks{BeforeModelCall: func(_ context.Context, mc *crewai.ModelCall) error {
		if mc.Iteration == 0 {
			for _, s := range mc.Tools {
				offered = append(offered, s.Function.Name)
			}
		}
		mc.Tools = slices.DeleteFunc(mc.Tools, func(s crewai.ToolSpec) bool { return s.Function.Name == "send" })
		return nil
	}})
	if _, err := c.Kickoff(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(offered, []string{"send", "echo"}) {
		t.Fatalf("ModelCall.Tools on ReAct = %v", offered)
	}
	want := `Observation: Error: tool "send" does not exist. Available tools: echo.`
	if n.Load() != 0 || lastContent(rec.calls[1]) != want {
		t.Fatalf("runs=%d observation=%q", n.Load(), lastContent(rec.calls[1]))
	}
}

// After hooks see failed calls; their errors are ignored there, so the
// caller still gets the real error.
func TestHooksReview_AfterHooksOnFailedCalls(t *testing.T) {
	t.Run("model", func(t *testing.T) {
		boom := errors.New("provider 503")
		llm := &mock.LLM{Handler: func(context.Context, []crewai.Message) (string, error) { return "", boom }}
		c, _ := reactCrew(llm)
		var saw error
		c.WithHooks(crewai.Hooks{AfterModelCall: func(_ context.Context, mc *crewai.ModelCall) error {
			saw = mc.Err
			return errors.New("after hook error")
		}})
		_, err := c.Kickoff(context.Background(), nil)
		if !errors.Is(saw, boom) || !errors.Is(err, boom) || errors.Is(err, crewai.ErrBlocked) {
			t.Fatalf("saw=%v err=%v", saw, err)
		}
	})
	t.Run("manager failure still falls back", func(t *testing.T) {
		w1 := crewai.NewAgent("Writer", "g", "b", mock.New("Final Answer: text"))
		w2 := crewai.NewAgent("Editor", "g", "b", mock.New("Final Answer: edit"))
		c := crewai.NewCrew([]*crewai.Agent{w1, w2}, []*crewai.Task{crewai.NewTask("d", "e", nil)})
		c.Process = crewai.Hierarchical
		c.ManagerLLM = &mock.LLM{Handler: func(context.Context, []crewai.Message) (string, error) { return "", errors.New("down") }}
		c.WithHooks(crewai.Hooks{AfterModelCall: func(_ context.Context, mc *crewai.ModelCall) error {
			if mc.Purpose == crewai.PurposeManager {
				return errors.New("x")
			}
			return nil
		}})
		out, err := c.Kickoff(context.Background(), nil)
		if err != nil || out.Final != "text" {
			t.Fatalf("final=%v err=%v", out, err)
		}
	})
	t.Run("tool", func(t *testing.T) {
		failing := crewai.NewTool("bad", "fails", func(context.Context, string) (string, error) { return "", errors.New("disk full") })
		c, _ := reactCrew(mock.New("Action: bad\nAction Input: x", "Final Answer: ok"), failing)
		var saw error
		c.WithHooks(crewai.Hooks{AfterToolCall: func(_ context.Context, ti *crewai.ToolInvocation) error {
			saw = ti.Err
			return nil
		}})
		if _, err := c.Kickoff(context.Background(), nil); err != nil {
			t.Fatal(err)
		}
		if saw == nil || saw.Error() != "disk full" {
			t.Fatalf("after hook saw %v", saw)
		}
	})
}

// On a tool call a before hook blocked, after-hook errors are ignored: one
// event, and the model sees the before hook's reason.
func TestHooksReview_AfterErrorOnBlockedTool(t *testing.T) {
	rec := &recorder{}
	llm := &mock.LLM{Handler: rec.handler("Action: echo\nAction Input: x", "Final Answer: ok")}
	c, _ := reactCrew(llm, echoTool())
	var mu sync.Mutex
	var blocks []crewai.CrewEvent
	c.WithHooks(crewai.Hooks{
		BeforeToolCall: func(context.Context, *crewai.ToolInvocation) error { return crewai.Block("first", "a") },
		AfterToolCall:  func(context.Context, *crewai.ToolInvocation) error { return crewai.Block("second", "b") },
	}).WithEvents(hookEvents(&blocks, &mu))
	if _, err := c.Kickoff(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if len(blocks) != 1 || lastContent(rec.calls[1]) != `Observation: Tool "echo" blocked: first` {
		t.Fatalf("events=%d observation=%q", len(blocks), lastContent(rec.calls[1]))
	}
}

// Hooks cannot change the descriptive fields of a call.
func TestHooksReview_DescriptiveFieldsRestored(t *testing.T) {
	var n atomic.Int32
	llm := &toolLLM{resps: []*crewai.ToolCallResponse{
		{ToolCalls: []crewai.ToolCall{toolCall("c1", "send", `{}`)}},
		{Content: "done"},
	}}
	a := crewai.NewAgent("A", "g", "b", llm).WithTools(countingTool("send", &n, nil))
	a.ToolMode = crewai.ToolModeNative
	var after crewai.ToolInvocation
	c := crewai.NewCrew([]*crewai.Agent{a}, []*crewai.Task{crewai.NewTask("d", "e", a)}).
		WithHooks(crewai.Hooks{
			BeforeToolCall: func(_ context.Context, ti *crewai.ToolInvocation) error {
				ti.Native, ti.Tool, ti.Agent = false, "other", "Z" // discarded
				ti.Input = strings.Repeat("[", crewai.MaxToolArgsDepth+1)
				return nil
			},
			AfterToolCall: func(_ context.Context, ti *crewai.ToolInvocation) error { after = *ti; return nil },
		})
	out, err := c.Kickoff(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if n.Load() != 0 || !after.Native || after.Tool != "send" || after.Agent != "A" {
		t.Fatalf("runs=%d after=%+v (Native=false must not skip arg checks)", n.Load(), after)
	}
	if tr := out.TasksOutput[0].ToolTraces; len(tr) != 1 || !tr[0].Failed {
		t.Fatalf("traces = %+v", tr)
	}
}

// ToolTrace.Args records the input after a hook edit (a redacting hook
// redacts the trace too).
func TestHooksReview_TraceArgsAfterEdit(t *testing.T) {
	var got string
	var n atomic.Int32
	llm := &toolLLM{resps: []*crewai.ToolCallResponse{
		{ToolCalls: []crewai.ToolCall{toolCall("c1", "send", `{"key":"sk-secret"}`)}},
		{Content: "done"},
	}}
	a := crewai.NewAgent("A", "g", "b", llm).WithTools(countingTool("send", &n, &got))
	a.ToolMode = crewai.ToolModeNative
	c := crewai.NewCrew([]*crewai.Agent{a}, []*crewai.Task{crewai.NewTask("d", "e", a)}).
		WithHooks(crewai.Hooks{BeforeToolCall: func(_ context.Context, ti *crewai.ToolInvocation) error {
			ti.Input = strings.ReplaceAll(ti.Input, "sk-secret", "[redacted]")
			return nil
		}})
	out, err := c.Kickoff(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	tr := out.TasksOutput[0].ToolTraces
	if got != `{"key":"[redacted]"}` || len(tr) != 1 || string(tr[0].Args) != got {
		t.Fatalf("tool input=%q traces=%+v", got, tr)
	}
}

// After hooks see and may filter facts; blocked results drop them.
func TestHooksReview_FactsEditable(t *testing.T) {
	src := crewai.NewFactSourceTool("lookup", "facts", func(context.Context, string) (string, error) {
		return "two facts", nil
	}, func(context.Context, string) []crewai.Fact {
		return []crewai.Fact{{Claim: "keep", PayloadHash: "h1"}, {Claim: "drop: injected", PayloadHash: "h2"}}
	})
	c, _ := reactCrew(mock.New("Action: lookup\nAction Input: x", "Final Answer: ok"), src)
	c.WithHooks(crewai.Hooks{AfterToolCall: func(_ context.Context, ti *crewai.ToolInvocation) error {
		ti.Facts = slices.DeleteFunc(ti.Facts, func(f crewai.Fact) bool { return strings.HasPrefix(f.Claim, "drop") })
		return nil
	}})
	out, err := c.Kickoff(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Facts) != 1 || out.Facts[0].Claim != "keep" {
		t.Fatalf("facts = %+v", out.Facts)
	}
}

// Removing emit_result from a structured tool-call capture blocks instead
// of accepting a capture that was not offered.
func TestHooksReview_EmitResultFiltered(t *testing.T) {
	llm := &toolLLM{resps: []*crewai.ToolCallResponse{
		{ToolCalls: []crewai.ToolCall{toolCall("c1", "emit_result", `{"name":"go"}`)}},
	}}
	a := crewai.NewAgent("A", "g", "b", llm)
	a.ToolMode = crewai.ToolModeNative
	task := crewai.NewTask("d", "e", a)
	so, err := crewai.NewStructuredOutput(json.RawMessage(nameSchema), crewai.WithToolCall())
	if err != nil {
		t.Fatal(err)
	}
	task.Structured = so
	c := crewai.NewCrew([]*crewai.Agent{a}, []*crewai.Task{task}).
		WithHooks(crewai.Hooks{BeforeModelCall: func(_ context.Context, mc *crewai.ModelCall) error {
			mc.Tools = nil
			return nil
		}})
	if _, err := c.Kickoff(context.Background(), nil); !errors.Is(err, crewai.ErrBlocked) {
		t.Fatalf("err = %v, want ErrBlocked", err)
	}
}

// Tool hooks fire on both structured gather paths, and bad native args in
// gather never reach them.
func TestHooksReview_GatherToolHooks(t *testing.T) {
	t.Run("react gather", func(t *testing.T) {
		var seen atomic.Int32
		llm := mock.New("Action: echo\nAction Input: x", "Final Answer: found", `{"name":"go"}`)
		a := crewai.NewAgent("A", "g", "b", llm).WithTools(echoTool())
		task := crewai.NewTask("d", "e", a)
		so, _ := crewai.NewStructuredOutput(json.RawMessage(nameSchema), crewai.WithAllowTools())
		task.Structured = so
		c := crewai.NewCrew([]*crewai.Agent{a}, []*crewai.Task{task}).
			WithHooks(crewai.Hooks{BeforeToolCall: func(context.Context, *crewai.ToolInvocation) error { seen.Add(1); return nil }})
		if _, err := c.Kickoff(context.Background(), nil); err != nil {
			t.Fatal(err)
		}
		if seen.Load() != 1 {
			t.Fatalf("tool hooks = %d", seen.Load())
		}
	})
	t.Run("native gather", func(t *testing.T) {
		var seen atomic.Int32
		llm := &toolLLM{resps: []*crewai.ToolCallResponse{
			{ToolCalls: []crewai.ToolCall{
				toolCall("c1", "echo", `{}`),
				toolCall("c2", "echo", strings.Repeat("[", crewai.MaxToolArgsDepth+1)),
			}},
			{Content: "summary"},
			{ToolCalls: []crewai.ToolCall{toolCall("c3", "emit_result", `{"name":"go"}`)}},
		}}
		a := crewai.NewAgent("A", "g", "b", llm).WithTools(echoTool())
		a.ToolMode = crewai.ToolModeNative
		task := crewai.NewTask("d", "e", a)
		so, _ := crewai.NewStructuredOutput(json.RawMessage(nameSchema), crewai.WithAllowTools(), crewai.WithToolCall())
		task.Structured = so
		c := crewai.NewCrew([]*crewai.Agent{a}, []*crewai.Task{task}).
			WithHooks(crewai.Hooks{BeforeToolCall: func(context.Context, *crewai.ToolInvocation) error { seen.Add(1); return nil }})
		if _, err := c.Kickoff(context.Background(), nil); err != nil {
			t.Fatal(err)
		}
		if seen.Load() != 1 {
			t.Fatalf("tool hooks = %d, want 1 (the over-deep call must not reach them)", seen.Load())
		}
	})
}

func TestHooksReview_IterationValues(t *testing.T) {
	var mu sync.Mutex
	var model, tool []int
	c, _ := reactCrew(mock.New("Action: echo\nAction Input: a", "Action: echo\nAction Input: b", "Final Answer: ok"), echoTool())
	c.WithHooks(crewai.Hooks{
		BeforeModelCall: func(_ context.Context, mc *crewai.ModelCall) error {
			mu.Lock()
			defer mu.Unlock()
			model = append(model, mc.Iteration)
			return nil
		},
		BeforeToolCall: func(_ context.Context, ti *crewai.ToolInvocation) error {
			mu.Lock()
			defer mu.Unlock()
			tool = append(tool, ti.Iteration)
			return nil
		},
	})
	if _, err := c.Kickoff(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(model, []int{0, 1, 2}) || !slices.Equal(tool, []int{0, 1}) {
		t.Fatalf("model=%v tool=%v", model, tool)
	}
}

// ContextWithHooks works outside Kickoff (Agent.Execute).
func TestHooksReview_OutsideKickoff(t *testing.T) {
	a := crewai.NewAgent("A", "g", "b", mock.New("Final Answer: raw"))
	ctx := crewai.ContextWithHooks(context.Background(), crewai.Hooks{AfterModelCall: func(_ context.Context, mc *crewai.ModelCall) error {
		mc.Response = "Final Answer: edited"
		return nil
	}})
	out, err := a.Execute(ctx, crewai.NewTask("d", "e", a))
	if err != nil || out != "edited" {
		t.Fatalf("out=%q err=%v", out, err)
	}
}

// A blocked tool call emits no tool_invoked progress event.
func TestHooksReview_NoProgressForBlockedTool(t *testing.T) {
	c, _ := reactCrew(mock.New("Action: echo\nAction Input: x", "Final Answer: ok"), echoTool())
	var invoked atomic.Int32
	c.WithProgress(func(p crewai.Progress) {
		if p.Event == "tool_invoked" {
			invoked.Add(1)
		}
	}).WithHooks(crewai.Hooks{BeforeToolCall: func(context.Context, *crewai.ToolInvocation) error {
		return crewai.Block("no", "")
	}})
	if _, err := c.Kickoff(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if invoked.Load() != 0 {
		t.Fatalf("tool_invoked = %d", invoked.Load())
	}
}

// Fast path cost: with no hooks, a model call costs one allocation more
// than calling through withModelCallEvents directly would (the ModelCall);
// reported by the benchmarks below rather than asserted.
func BenchmarkKickoffNoHooks(b *testing.B) { benchKickoff(b, nil) }
func BenchmarkKickoffWithHooks(b *testing.B) {
	benchKickoff(b, []crewai.Hooks{{BeforeModelCall: func(context.Context, *crewai.ModelCall) error { return nil }, BeforeToolCall: func(context.Context, *crewai.ToolInvocation) error { return nil }}})
}

func benchKickoff(b *testing.B, hooks []crewai.Hooks) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		c, _ := reactCrew(mock.New("Action: echo\nAction Input: x", "Final Answer: ok"), echoTool())
		c.WithHooks(hooks...)
		if _, err := c.Kickoff(context.Background(), nil); err != nil {
			b.Fatal(err)
		}
	}
}
