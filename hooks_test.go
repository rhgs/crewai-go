package crewai_test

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

// recorder captures the messages each model call received.
type recorder struct {
	mu    sync.Mutex
	calls [][]crewai.Message
}

func (r *recorder) handler(responses ...string) func(context.Context, []crewai.Message) (string, error) {
	return func(_ context.Context, msgs []crewai.Message) (string, error) {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.calls = append(r.calls, slices.Clone(msgs))
		i := len(r.calls) - 1
		if i >= len(responses) {
			i = len(responses) - 1
		}
		return responses[i], nil
	}
}

func lastContent(msgs []crewai.Message) string { return msgs[len(msgs)-1].Content }

func hookEvents(ev *[]crewai.CrewEvent, mu *sync.Mutex) crewai.EventFunc {
	return func(e crewai.CrewEvent) {
		if e.Type != crewai.EventHookBlocked {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		*ev = append(*ev, e)
	}
}

func countingTool(name string, n *atomic.Int32, gotInput *string) crewai.Tool {
	return crewai.NewTool(name, "test tool", func(_ context.Context, in string) (string, error) {
		n.Add(1)
		if gotInput != nil {
			*gotInput = in
		}
		return "result:" + in, nil
	})
}

func TestHooks_ModelEditAppliesToThisCallOnly(t *testing.T) {
	rec := &recorder{}
	llm := &mock.LLM{Handler: rec.handler("Action: echo\nAction Input: x", "Final Answer: ok")}
	a := crewai.NewAgent("A", "g", "b", llm).WithTools(echoTool())
	c := crewai.NewCrew([]*crewai.Agent{a}, []*crewai.Task{crewai.NewTask("d", "e", a)}).
		WithHooks(crewai.Hooks{BeforeModelCall: func(_ context.Context, mc *crewai.ModelCall) error {
			if mc.Iteration == 0 {
				mc.Messages = append(mc.Messages, crewai.UserMessage("INJECTED"))
			}
			return nil
		}})
	if _, err := c.Kickoff(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if len(rec.calls) != 2 {
		t.Fatalf("calls = %d", len(rec.calls))
	}
	if lastContent(rec.calls[0]) != "INJECTED" {
		t.Fatalf("first call did not see the edit: %q", lastContent(rec.calls[0]))
	}
	for _, m := range rec.calls[1] {
		if m.Content == "INJECTED" {
			t.Fatal("edit leaked into the next iteration")
		}
	}
}

func TestHooks_AfterModelEditsResponse(t *testing.T) {
	a := crewai.NewAgent("A", "g", "b", mock.New("Final Answer: secret-123"))
	var saw crewai.ModelCall
	c := crewai.NewCrew([]*crewai.Agent{a}, []*crewai.Task{crewai.NewTask("d", "e", a)}).
		WithHooks(crewai.Hooks{AfterModelCall: func(_ context.Context, mc *crewai.ModelCall) error {
			saw = *mc
			mc.Response = strings.ReplaceAll(mc.Response, "secret-123", "[hidden]")
			return nil
		}})
	out, err := c.Kickoff(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if out.Final != "[hidden]" {
		t.Fatalf("final = %q", out.Final)
	}
	if saw.Agent != "A" || saw.Purpose != crewai.PurposeAnswer || saw.Model == "" || saw.Task == "" || saw.Err != nil {
		t.Fatalf("after hook saw %+v", saw)
	}
}

func TestHooks_ModelBlock(t *testing.T) {
	plain := errors.New("policy backend down")
	cases := []struct {
		name       string
		hook       crewai.ModelHook
		wantSource string
		wantIs     error
	}{
		{"block", func(context.Context, *crewai.ModelCall) error { return crewai.Block("no models today", "policy") }, "policy", nil},
		{"plain error", func(context.Context, *crewai.ModelCall) error { return plain }, "", plain},
		{"panic", func(context.Context, *crewai.ModelCall) error { panic("boom") }, "panic", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var mu sync.Mutex
			var blocks []crewai.CrewEvent
			ev := &llmEvents{}
			var afterSaw *crewai.ModelCall
			a := crewai.NewAgent("A", "g", "b", mock.New("Final Answer: x"))
			c := crewai.NewCrew([]*crewai.Agent{a}, []*crewai.Task{crewai.NewTask("d", "e", a)}).
				WithHooks(crewai.Hooks{
					BeforeModelCall: tc.hook,
					AfterModelCall: func(_ context.Context, mc *crewai.ModelCall) error {
						cp := *mc
						afterSaw = &cp
						return errors.New("ignored: call already blocked")
					},
				}).
				WithEvents(func(e crewai.CrewEvent) { ev.collect(e); hookEvents(&blocks, &mu)(e) })
			_, err := c.Kickoff(context.Background(), nil)
			if !errors.Is(err, crewai.ErrBlocked) {
				t.Fatalf("err = %v, want ErrBlocked", err)
			}
			var be *crewai.BlockedError
			if !errors.As(err, &be) || be.Source != tc.wantSource {
				t.Fatalf("blocked error = %#v", be)
			}
			if tc.wantIs != nil && !errors.Is(err, tc.wantIs) {
				t.Fatalf("err %v does not wrap the hook error", err)
			}
			if ev.starts != 0 {
				t.Fatal("a blocked call must not reach the LLM")
			}
			if afterSaw == nil || !afterSaw.Blocked || !errors.Is(afterSaw.Err, crewai.ErrBlocked) {
				t.Fatalf("after hook saw %+v", afterSaw)
			}
			if len(blocks) != 1 || blocks[0].Attrs["point"] != crewai.HookBeforeModelCall || blocks[0].Agent != "A" {
				t.Fatalf("hook_blocked events = %+v", blocks)
			}
		})
	}
}

func TestHooks_AfterModelErrorFailsCall(t *testing.T) {
	a := crewai.NewAgent("A", "g", "b", mock.New("Final Answer: x"))
	c := crewai.NewCrew([]*crewai.Agent{a}, []*crewai.Task{crewai.NewTask("d", "e", a)}).
		WithHooks(crewai.Hooks{AfterModelCall: func(context.Context, *crewai.ModelCall) error {
			return crewai.Block("unsafe output", "filter")
		}})
	_, err := c.Kickoff(context.Background(), nil)
	if !errors.Is(err, crewai.ErrBlocked) || !strings.Contains(err.Error(), "unsafe output") {
		t.Fatalf("err = %v", err)
	}
}

func TestHooks_ToolBlockReAct(t *testing.T) {
	var n atomic.Int32
	rec := &recorder{}
	llm := &mock.LLM{Handler: rec.handler("Action: send\nAction Input: hi", "Final Answer: done")}
	a := crewai.NewAgent("A", "g", "b", llm).WithTools(countingTool("send", &n, nil))
	var mu sync.Mutex
	var blocks []crewai.CrewEvent
	var after crewai.ToolInvocation
	c := crewai.NewCrew([]*crewai.Agent{a}, []*crewai.Task{crewai.NewTask("d", "e", a)}).
		WithHooks(crewai.Hooks{
			BeforeToolCall: func(_ context.Context, ti *crewai.ToolInvocation) error {
				return crewai.Block("needs approval: sk-0123456789abcdefghijklmn", "approval")
			},
			AfterToolCall: func(_ context.Context, ti *crewai.ToolInvocation) error {
				after = *ti
				return nil
			},
		}).
		WithEvents(hookEvents(&blocks, &mu))
	out, err := c.Kickoff(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if out.Final != "done" || n.Load() != 0 {
		t.Fatalf("final=%q tool runs=%d", out.Final, n.Load())
	}
	want := `Observation: Tool "send" blocked: needs approval: sk-0123456789abcdefghijklmn`
	if got := lastContent(rec.calls[1]); got != want {
		t.Fatalf("observation = %q", got)
	}
	if !after.Blocked || after.Tool != "send" || after.Input != "hi" || after.Native || after.Agent != "A" {
		t.Fatalf("after hook saw %+v", after)
	}
	if len(blocks) != 1 || blocks[0].Tool != "send" || blocks[0].Attrs["source"] != "approval" ||
		strings.Contains(blocks[0].Attrs["reason"].(string), "sk-0123456789abcdefghijklmn") {
		t.Fatalf("hook_blocked = %+v (reason must be redacted)", blocks)
	}
}

func TestHooks_ToolInputAndOutputEdits(t *testing.T) {
	var n atomic.Int32
	var got string
	rec := &recorder{}
	llm := &mock.LLM{Handler: rec.handler("Action: echo\nAction Input: raw", "Final Answer: done")}
	a := crewai.NewAgent("A", "g", "b", llm).WithTools(countingTool("echo", &n, &got))
	c := crewai.NewCrew([]*crewai.Agent{a}, []*crewai.Task{crewai.NewTask("d", "e", a)}).
		WithHooks(crewai.Hooks{
			BeforeToolCall: func(_ context.Context, ti *crewai.ToolInvocation) error {
				ti.Input = "edited"
				return nil
			},
			AfterToolCall: func(_ context.Context, ti *crewai.ToolInvocation) error {
				if ti.Output != "result:edited" {
					return errors.New("unexpected output " + ti.Output)
				}
				ti.Output = strings.Repeat("x", crewai.MaxToolOutputBytes+100)
				return nil
			},
		})
	if _, err := c.Kickoff(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if got != "edited" {
		t.Fatalf("tool input = %q", got)
	}
	obs := lastContent(rec.calls[1])
	if len(obs) > crewai.MaxToolOutputBytes+200 {
		t.Fatalf("edited output not re-truncated: %d bytes", len(obs))
	}
}

func TestHooks_AfterToolErrorWithholdsResult(t *testing.T) {
	var n atomic.Int32
	rec := &recorder{}
	llm := &mock.LLM{Handler: rec.handler("Action: read\nAction Input: f", "Final Answer: done")}
	a := crewai.NewAgent("A", "g", "b", llm).WithTools(countingTool("read", &n, nil))
	c := crewai.NewCrew([]*crewai.Agent{a}, []*crewai.Task{crewai.NewTask("d", "e", a)}).
		WithHooks(crewai.Hooks{AfterToolCall: func(context.Context, *crewai.ToolInvocation) error {
			panic("scanner crashed")
		}})
	if _, err := c.Kickoff(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if n.Load() != 1 {
		t.Fatalf("tool runs = %d", n.Load())
	}
	if got := lastContent(rec.calls[1]); got != `Observation: Tool "read" blocked: hook panicked` {
		t.Fatalf("observation = %q", got)
	}
}

// toolLLM is a ToolCallingLLM that records the specs it received.
type toolLLM struct {
	mu    sync.Mutex
	resps []*crewai.ToolCallResponse
	specs [][]crewai.ToolSpec
	msgs  [][]crewai.Message
}

func (l *toolLLM) Call(context.Context, []crewai.Message) (string, error) { return "", nil }
func (l *toolLLM) Model() string                                          { return "tool-llm" }
func (l *toolLLM) CallWithTools(_ context.Context, msgs []crewai.Message, specs []crewai.ToolSpec) (*crewai.ToolCallResponse, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.specs = append(l.specs, specs)
	l.msgs = append(l.msgs, slices.Clone(msgs))
	r := l.resps[0]
	l.resps = l.resps[1:]
	return r, nil
}

func TestHooks_NativeTools(t *testing.T) {
	t.Run("block records ToolTrace.Blocked", func(t *testing.T) {
		var n atomic.Int32
		llm := &toolLLM{resps: []*crewai.ToolCallResponse{
			{ToolCalls: []crewai.ToolCall{toolCall("c1", "send", `{"to":"x"}`)}},
			{Content: "done"},
		}}
		a := crewai.NewAgent("A", "g", "b", llm).WithTools(countingTool("send", &n, nil))
		a.ToolMode = crewai.ToolModeNative
		var saw crewai.ToolInvocation
		c := crewai.NewCrew([]*crewai.Agent{a}, []*crewai.Task{crewai.NewTask("d", "e", a)}).
			WithHooks(crewai.Hooks{BeforeToolCall: func(_ context.Context, ti *crewai.ToolInvocation) error {
				saw = *ti
				return crewai.Block("", "")
			}})
		out, err := c.Kickoff(context.Background(), nil)
		if err != nil {
			t.Fatal(err)
		}
		if n.Load() != 0 || !saw.Native || saw.CallID != "c1" || saw.Input != `{"to":"x"}` {
			t.Fatalf("runs=%d saw=%+v", n.Load(), saw)
		}
		tr := out.TasksOutput[0].ToolTraces
		if len(tr) != 1 || !tr[0].Blocked || tr[0].Failed || tr[0].Output != `Tool "send" blocked: blocked by policy` {
			t.Fatalf("traces = %+v", tr)
		}
		if got := lastContent(llm.msgs[1]); got != tr[0].Output {
			t.Fatalf("tool message = %q", got)
		}
	})
	t.Run("edited args are validated again", func(t *testing.T) {
		var n atomic.Int32
		llm := &toolLLM{resps: []*crewai.ToolCallResponse{
			{ToolCalls: []crewai.ToolCall{toolCall("c1", "send", `{}`)}},
			{Content: "done"},
		}}
		a := crewai.NewAgent("A", "g", "b", llm).WithTools(countingTool("send", &n, nil))
		a.ToolMode = crewai.ToolModeNative
		c := crewai.NewCrew([]*crewai.Agent{a}, []*crewai.Task{crewai.NewTask("d", "e", a)}).
			WithHooks(crewai.Hooks{BeforeToolCall: func(_ context.Context, ti *crewai.ToolInvocation) error {
				ti.Input = strings.Repeat("[", crewai.MaxToolArgsDepth+1)
				return nil
			}})
		out, err := c.Kickoff(context.Background(), nil)
		if err != nil {
			t.Fatal(err)
		}
		tr := out.TasksOutput[0].ToolTraces
		if n.Load() != 0 || len(tr) != 1 || !tr[0].Failed || !strings.HasPrefix(tr[0].Output, "Error:") {
			t.Fatalf("runs=%d traces=%+v", n.Load(), tr)
		}
	})
	t.Run("before model filters tools, after model edits response", func(t *testing.T) {
		var n atomic.Int32
		var got string
		llm := &toolLLM{resps: []*crewai.ToolCallResponse{
			{ToolCalls: []crewai.ToolCall{toolCall("c1", "send", `{"a":1}`)}},
			{Content: "done"},
		}}
		a := crewai.NewAgent("A", "g", "b", llm).WithTools(countingTool("send", &n, &got), echoTool())
		a.ToolMode = crewai.ToolModeNative
		c := crewai.NewCrew([]*crewai.Agent{a}, []*crewai.Task{crewai.NewTask("d", "e", a)}).
			WithHooks(crewai.Hooks{
				BeforeModelCall: func(_ context.Context, mc *crewai.ModelCall) error {
					mc.Tools = slices.DeleteFunc(mc.Tools, func(s crewai.ToolSpec) bool { return s.Function.Name == "echo" })
					return nil
				},
				AfterModelCall: func(_ context.Context, mc *crewai.ModelCall) error {
					if mc.Purpose != crewai.PurposeTools || mc.Response != "" {
						return errors.New("unexpected call")
					}
					if len(mc.ToolResponse.ToolCalls) > 0 {
						mc.ToolResponse.ToolCalls[0].Function.Arguments = json.RawMessage(`{"a":2}`)
					}
					return nil
				},
			})
		if _, err := c.Kickoff(context.Background(), nil); err != nil {
			t.Fatal(err)
		}
		if len(llm.specs[0]) != 1 || llm.specs[0][0].Function.Name != "send" {
			t.Fatalf("specs sent = %+v", llm.specs[0])
		}
		if got != `{"a":2}` {
			t.Fatalf("tool input = %q", got)
		}
	})
	t.Run("a filtered tool cannot run even if the model calls it", func(t *testing.T) {
		var n atomic.Int32
		llm := &toolLLM{resps: []*crewai.ToolCallResponse{
			{ToolCalls: []crewai.ToolCall{toolCall("c1", "send", `{}`)}},
			{Content: "done"},
		}}
		a := crewai.NewAgent("A", "g", "b", llm).WithTools(countingTool("send", &n, nil), echoTool())
		a.ToolMode = crewai.ToolModeNative
		c := crewai.NewCrew([]*crewai.Agent{a}, []*crewai.Task{crewai.NewTask("d", "e", a)}).
			WithHooks(crewai.Hooks{BeforeModelCall: func(_ context.Context, mc *crewai.ModelCall) error {
				mc.Tools = slices.DeleteFunc(mc.Tools, func(s crewai.ToolSpec) bool { return s.Function.Name == "send" })
				return nil
			}})
		out, err := c.Kickoff(context.Background(), nil)
		if err != nil {
			t.Fatal(err)
		}
		tr := out.TasksOutput[0].ToolTraces
		want := `Error: tool "send" does not exist. Available tools: echo.`
		if n.Load() != 0 || len(tr) != 1 || !tr[0].Failed || tr[0].Output != want {
			t.Fatalf("runs=%d traces=%+v", n.Load(), tr)
		}
	})
	t.Run("after model dropping the response fails", func(t *testing.T) {
		llm := &toolLLM{resps: []*crewai.ToolCallResponse{{Content: "done"}}}
		a := crewai.NewAgent("A", "g", "b", llm).WithTools(echoTool())
		a.ToolMode = crewai.ToolModeNative
		c := crewai.NewCrew([]*crewai.Agent{a}, []*crewai.Task{crewai.NewTask("d", "e", a)}).
			WithHooks(crewai.Hooks{AfterModelCall: func(_ context.Context, mc *crewai.ModelCall) error {
				mc.ToolResponse = nil
				return nil
			}})
		if _, err := c.Kickoff(context.Background(), nil); err == nil || !strings.Contains(err.Error(), "nil response") {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestHooks_OnionOrder(t *testing.T) {
	var mu sync.Mutex
	var order []string
	mark := func(name string) crewai.Hooks {
		rec := func(point string) {
			mu.Lock()
			defer mu.Unlock()
			order = append(order, point+":"+name)
		}
		return crewai.Hooks{
			BeforeModelCall: func(context.Context, *crewai.ModelCall) error { rec("bm"); return nil },
			AfterModelCall:  func(context.Context, *crewai.ModelCall) error { rec("am"); return nil },
			BeforeToolCall:  func(context.Context, *crewai.ToolInvocation) error { rec("bt"); return nil },
			AfterToolCall:   func(context.Context, *crewai.ToolInvocation) error { rec("at"); return nil },
		}
	}
	a := crewai.NewAgent("A", "g", "b", mock.New("Action: echo\nAction Input: x", "Final Answer: ok")).WithTools(echoTool())
	c := crewai.NewCrew([]*crewai.Agent{a}, []*crewai.Task{crewai.NewTask("d", "e", a)}).
		WithHooks(mark("crew1")).WithHooks(mark("crew2"))
	ctx := crewai.ContextWithHooks(context.Background(), mark("ctx"))
	ctx = crewai.ContextWithHooks(ctx, crewai.Hooks{}) // empty: no-op
	if _, err := c.Kickoff(ctx, nil); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"bm:ctx", "bm:crew1", "bm:crew2", "am:crew2", "am:crew1", "am:ctx",
		"bt:ctx", "bt:crew1", "bt:crew2", "at:crew2", "at:crew1", "at:ctx",
		"bm:ctx", "bm:crew1", "bm:crew2", "am:crew2", "am:crew1", "am:ctx",
	}
	if !slices.Equal(order, want) {
		t.Fatalf("order =\n%v\nwant\n%v", order, want)
	}
}

func TestHooks_ManagerBlockFailsClosed(t *testing.T) {
	w1 := crewai.NewAgent("Writer", "g", "b", mock.New("Final Answer: text"))
	w2 := crewai.NewAgent("Editor", "g", "b", mock.New("Final Answer: edit"))
	c := crewai.NewCrew([]*crewai.Agent{w1, w2}, []*crewai.Task{crewai.NewTask("d", "e", nil)})
	c.Process = crewai.Hierarchical
	c.ManagerLLM = mock.New("Writer")
	c.WithHooks(crewai.Hooks{BeforeModelCall: func(_ context.Context, mc *crewai.ModelCall) error {
		if mc.Purpose == crewai.PurposeManager {
			return crewai.Block("no manager", "test")
		}
		return nil
	}})
	_, err := c.Kickoff(context.Background(), nil)
	if !errors.Is(err, crewai.ErrBlocked) {
		t.Fatalf("err = %v, want ErrBlocked (no fallback to the first agent)", err)
	}
}

func TestHooks_ConcurrentAsync(t *testing.T) {
	var models, tools atomic.Int32
	hooks := crewai.Hooks{
		BeforeModelCall: func(context.Context, *crewai.ModelCall) error { models.Add(1); return nil },
		AfterToolCall:   func(context.Context, *crewai.ToolInvocation) error { tools.Add(1); return nil },
	}
	var agents []*crewai.Agent
	var tasks []*crewai.Task
	for _, role := range []string{"A", "B", "C", "D"} {
		a := crewai.NewAgent(role, "g", "b", mock.New("Action: echo\nAction Input: x", "Final Answer: ok")).WithTools(echoTool())
		agents = append(agents, a)
		tasks = append(tasks, crewai.NewTask("d "+role, "e", a))
	}
	c := crewai.NewCrew(agents, tasks).WithAsyncAll().WithHooks(hooks)
	if _, err := c.Kickoff(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if models.Load() != 8 || tools.Load() != 4 {
		t.Fatalf("model hooks=%d tool hooks=%d", models.Load(), tools.Load())
	}
}

func TestBlockedError(t *testing.T) {
	cases := []struct {
		err  error
		want string
	}{
		{crewai.Block("r", "s"), "crewai: blocked by hook (s): r"},
		{crewai.Block("", ""), "crewai: blocked by hook"},
		{crewai.Block("only reason", ""), "crewai: blocked by hook: only reason"},
	}
	for _, tc := range cases {
		if tc.err.Error() != tc.want {
			t.Errorf("Error() = %q, want %q", tc.err.Error(), tc.want)
		}
		if !errors.Is(tc.err, crewai.ErrBlocked) {
			t.Errorf("%v is not ErrBlocked", tc.err)
		}
	}
}

// Structured native gather: a filtered tool cannot run, and native
// arguments are bounds-checked on this path too, with or without hooks.
func TestHooks_GatherNativeEnforcement(t *testing.T) {
	deep := strings.Repeat("[", crewai.MaxToolArgsDepth+1)
	cases := []struct {
		name  string
		args  string
		hooks []crewai.Hooks
		want  string
	}{
		{"deep args, no hooks", deep, nil, "Error:"},
		{"filtered tool", `{}`, []crewai.Hooks{{BeforeModelCall: func(_ context.Context, mc *crewai.ModelCall) error {
			if mc.Purpose == crewai.PurposeGather {
				mc.Tools = nil
			}
			return nil
		}}}, `Error: tool "send" does not exist.`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var n atomic.Int32
			llm := &toolLLM{resps: []*crewai.ToolCallResponse{
				{ToolCalls: []crewai.ToolCall{toolCall("c1", "send", tc.args)}},
				{Content: "summary"},
				{ToolCalls: []crewai.ToolCall{toolCall("c2", "emit_result", `{"name":"go"}`)}},
			}}
			a := crewai.NewAgent("A", "g", "b", llm).WithTools(countingTool("send", &n, nil))
			a.ToolMode = crewai.ToolModeNative
			task := crewai.NewTask("d", "e", a)
			so, err := crewai.NewStructuredOutput(json.RawMessage(nameSchema), crewai.WithAllowTools(), crewai.WithToolCall())
			if err != nil {
				t.Fatal(err)
			}
			task.Structured = so
			c := crewai.NewCrew([]*crewai.Agent{a}, []*crewai.Task{task}).WithHooks(tc.hooks...)
			if _, err := c.Kickoff(context.Background(), nil); err != nil {
				t.Fatal(err)
			}
			if n.Load() != 0 {
				t.Fatalf("tool ran %d times", n.Load())
			}
			if got := lastContent(llm.msgs[1]); !strings.HasPrefix(got, tc.want) {
				t.Fatalf("tool message = %q, want prefix %q", got, tc.want)
			}
		})
	}
}
