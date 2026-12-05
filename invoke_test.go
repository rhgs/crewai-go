package crewai_test

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/rhgs/crewai-go"
	"github.com/rhgs/crewai-go/llm/mock"
)

// llmEvents collects llm_call_completed events (Plan/PLAN.hooks.md PR 1:
// every model call goes through a choke point and emits llm_call_*).
type llmEvents struct {
	mu     sync.Mutex
	starts int
	done   []crewai.CrewEvent
}

func (e *llmEvents) collect(ev crewai.CrewEvent) {
	e.mu.Lock()
	defer e.mu.Unlock()
	switch ev.Type {
	case crewai.EventLLMCallStarted:
		e.starts++
	case crewai.EventLLMCallCompleted:
		e.done = append(e.done, ev)
	}
}

func (e *llmEvents) purposes() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	var out []string
	for _, ev := range e.done {
		p, _ := ev.Attrs["purpose"].(string)
		out = append(out, p)
	}
	return out
}

func echoTool() crewai.Tool {
	return crewai.NewTool("echo", "Echoes the input.", func(_ context.Context, in string) (string, error) {
		return "echo:" + in, nil
	})
}

func toolCall(id, name, args string) crewai.ToolCall {
	return crewai.ToolCall{ID: id, Function: crewai.ToolCallFunction{Name: name, Arguments: json.RawMessage(args)}}
}

const nameSchema = `{"type":"object","properties":{"name":{"type":"string"}},"required":["name"]}`

func TestModelCallPurposes(t *testing.T) {
	usage := crewai.Usage{InputTokens: 10, OutputTokens: 2}
	cases := []struct {
		name  string
		setup func() *crewai.Crew
		want  []string
	}{
		{
			name: "answer",
			setup: func() *crewai.Crew {
				llm := mock.New("Final Answer: hi")
				llm.Usage = usage
				a := crewai.NewAgent("A", "g", "b", llm)
				return crewai.NewCrew([]*crewai.Agent{a}, []*crewai.Task{crewai.NewTask("d", "e", a)})
			},
			want: []string{"answer"},
		},
		{
			name: "react",
			setup: func() *crewai.Crew {
				llm := mock.New("Action: echo\nAction Input: x", "Final Answer: ok")
				llm.Usage = usage
				a := crewai.NewAgent("A", "g", "b", llm).WithTools(echoTool())
				return crewai.NewCrew([]*crewai.Agent{a}, []*crewai.Task{crewai.NewTask("d", "e", a)})
			},
			want: []string{"react", "react"},
		},
		{
			name: "native tools",
			setup: func() *crewai.Crew {
				llm := &mock.LLM{Usage: usage, ToolCallResponses: []*crewai.ToolCallResponse{
					{ToolCalls: []crewai.ToolCall{toolCall("c1", "echo", `{"q":1}`)}},
					{Content: "done"},
				}}
				a := crewai.NewAgent("A", "g", "b", llm).WithTools(echoTool())
				a.ToolMode = crewai.ToolModeNative
				return crewai.NewCrew([]*crewai.Agent{a}, []*crewai.Task{crewai.NewTask("d", "e", a)})
			},
			want: []string{"tools", "tools"},
		},
		{
			name: "structured react gather + JSON capture",
			setup: func() *crewai.Crew {
				llm := mock.New("Action: echo\nAction Input: x", "Final Answer: found it", `{"name":"go"}`)
				llm.Usage = usage
				a := crewai.NewAgent("A", "g", "b", llm).WithTools(echoTool())
				task := crewai.NewTask("d", "e", a)
				so, err := crewai.NewStructuredOutput(json.RawMessage(nameSchema), crewai.WithAllowTools())
				if err != nil {
					t.Fatal(err)
				}
				task.Structured = so
				return crewai.NewCrew([]*crewai.Agent{a}, []*crewai.Task{task})
			},
			want: []string{"gather", "gather", "structured"},
		},
		{
			name: "structured native gather + tool-call capture",
			setup: func() *crewai.Crew {
				llm := &mock.LLM{Usage: usage, ToolCallResponses: []*crewai.ToolCallResponse{
					{ToolCalls: []crewai.ToolCall{toolCall("c1", "echo", `{}`)}},
					{Content: "summary"},
					{ToolCalls: []crewai.ToolCall{toolCall("c2", "emit_result", `{"name":"go"}`)}},
				}}
				a := crewai.NewAgent("A", "g", "b", llm).WithTools(echoTool())
				a.ToolMode = crewai.ToolModeNative
				task := crewai.NewTask("d", "e", a)
				so, err := crewai.NewStructuredOutput(json.RawMessage(nameSchema), crewai.WithAllowTools(), crewai.WithToolCall())
				if err != nil {
					t.Fatal(err)
				}
				task.Structured = so
				return crewai.NewCrew([]*crewai.Agent{a}, []*crewai.Task{task})
			},
			want: []string{"gather", "gather", "structured"},
		},
		{
			name: "agentic loop plan / evaluate (+repair) / rewrite",
			setup: func() *crewai.Crew {
				llm := mock.New(
					"1. echo",                             // plan
					"Final Answer: draft",                 // execute (ReAct, has tools)
					"not json",                            // evaluate
					`{"score": 10, "feedback": "longer"}`, // evaluate repair
					"better draft",                        // rewrite
					`{"score": 95, "feedback": "ok"}`,     // evaluate
				)
				llm.Usage = usage
				a := crewai.NewAgent("A", "g", "b", llm).WithTools(echoTool())
				task := crewai.NewTask("d", "e", a)
				task.Loop = &crewai.AgenticLoop{MaxRefinements: 2, RefineRewriteOnly: true}
				return crewai.NewCrew([]*crewai.Agent{a}, []*crewai.Task{task})
			},
			want: []string{"plan", "react", "evaluate", "evaluate", "rewrite", "evaluate"},
		},
		{
			name: "hierarchical manager",
			setup: func() *crewai.Crew {
				w1 := crewai.NewAgent("Writer", "g", "b", mock.New("Final Answer: text"))
				w2 := crewai.NewAgent("Editor", "g", "b", mock.New("Final Answer: edit"))
				mgr := mock.New("Writer")
				mgr.Usage = usage
				c := crewai.NewCrew([]*crewai.Agent{w1, w2}, []*crewai.Task{crewai.NewTask("d", "e", nil)})
				c.Process = crewai.Hierarchical
				c.ManagerLLM = mgr
				return c
			},
			want: []string{"manager", "answer"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ev := &llmEvents{}
			// Every model call also reaches the hooks (Plan/PLAN.hooks.md §7.1).
			var hookMu sync.Mutex
			var hooked []string
			ctx := crewai.ContextWithHooks(context.Background(), crewai.Hooks{
				BeforeModelCall: func(_ context.Context, c *crewai.ModelCall) error {
					hookMu.Lock()
					defer hookMu.Unlock()
					hooked = append(hooked, c.Purpose)
					return nil
				},
			})
			out, err := tc.setup().WithEvents(ev.collect).Kickoff(ctx, nil)
			if err != nil {
				t.Fatalf("kickoff: %v", err)
			}
			if got := ev.purposes(); !slices.Equal(got, tc.want) {
				t.Fatalf("purposes = %v, want %v", got, tc.want)
			}
			if !slices.Equal(hooked, tc.want) {
				t.Fatalf("hooked purposes = %v, want %v", hooked, tc.want)
			}
			if ev.starts != len(tc.want) {
				t.Fatalf("llm_call_started = %d, want %d", ev.starts, len(tc.want))
			}
			// Calls made with a usage-reporting mock carry it (D-U5); the
			// hierarchical workers' mocks report none.
			for _, e := range ev.done {
				if e.Agent == "Writer" || e.Agent == "Editor" {
					continue
				}
				if e.Attrs["input_tokens"] != 10 {
					t.Fatalf("%v call without usage attrs: %v", e.Attrs["purpose"], e.Attrs)
				}
			}
			if out.Usage.Requests != len(tc.want) && tc.name != "hierarchical manager" {
				t.Fatalf("usage requests = %d, want %d", out.Usage.Requests, len(tc.want))
			}
		})
	}
}

func TestModelCallWithTools_NilResponse(t *testing.T) {
	llm := &mock.LLM{ToolCallResponses: []*crewai.ToolCallResponse{nil}}
	a := crewai.NewAgent("A", "g", "b", llm).WithTools(echoTool())
	a.ToolMode = crewai.ToolModeNative
	ev := &llmEvents{}
	c := crewai.NewCrew([]*crewai.Agent{a}, []*crewai.Task{crewai.NewTask("d", "e", a)}).WithEvents(ev.collect)
	_, err := c.Kickoff(context.Background(), nil)
	if err == nil || !strings.Contains(err.Error(), "nil response") {
		t.Fatalf("err = %v, want nil-response error", err)
	}
	if len(ev.done) != 1 || ev.done[0].Err == "" {
		t.Fatalf("want one failed llm_call_completed, got %+v", ev.done)
	}
}

func TestModelCall_ManagerWithoutLLMFallsBack(t *testing.T) {
	w1 := crewai.NewAgent("Writer", "g", "b", mock.New("Final Answer: text"))
	w2 := crewai.NewAgent("Editor", "g", "b", mock.New("Final Answer: edit"))
	c := crewai.NewCrew([]*crewai.Agent{w1, w2}, []*crewai.Task{crewai.NewTask("d", "e", nil)})
	c.Process = crewai.Hierarchical
	c.ManagerAgent = &crewai.Agent{Role: "Boss"} // no LLM
	ev := &llmEvents{}
	out, err := c.WithEvents(ev.collect).Kickoff(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if out.Final != "text" {
		t.Fatalf("final = %q, want the first agent's answer", out.Final)
	}
	if len(ev.done) == 0 || ev.done[0].Agent != "Boss" || ev.done[0].Err == "" {
		t.Fatalf("want a failed manager call first, got %+v", ev.done)
	}
	if !strings.Contains(ev.done[0].Err, crewai.ErrNoLLM.Error()) {
		t.Fatalf("manager error = %q", ev.done[0].Err)
	}
}
