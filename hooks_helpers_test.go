package crewai_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rhgs/crewai-go"
	"github.com/rhgs/crewai-go/llm/mock"
)

func TestForTools(t *testing.T) {
	var before, after, model atomic.Int32
	h := crewai.ForTools([]string{"send"}, crewai.Hooks{
		BeforeModelCall: func(context.Context, *crewai.ModelCall) error { model.Add(1); return nil },
		BeforeToolCall:  func(context.Context, *crewai.ToolInvocation) error { before.Add(1); return nil },
		AfterToolCall:   func(context.Context, *crewai.ToolInvocation) error { after.Add(1); return nil },
	})
	ctx := context.Background()
	for _, name := range []string{"send", "echo", "send"} {
		ti := &crewai.ToolInvocation{Tool: name}
		_ = h.BeforeToolCall(ctx, ti)
		_ = h.AfterToolCall(ctx, ti)
	}
	_ = h.BeforeModelCall(ctx, &crewai.ModelCall{})
	if before.Load() != 2 || after.Load() != 2 || model.Load() != 1 {
		t.Fatalf("before=%d after=%d model=%d", before.Load(), after.Load(), model.Load())
	}
	if h.AfterModelCall != nil {
		t.Fatal("nil points must stay nil")
	}
	if none := crewai.ForTools(nil, crewai.Hooks{BeforeToolCall: func(context.Context, *crewai.ToolInvocation) error {
		return errors.New("should not run")
	}}); none.BeforeToolCall(ctx, &crewai.ToolInvocation{Tool: "send"}) != nil {
		t.Fatal("empty names must match no tool")
	}
}

func TestForAgents(t *testing.T) {
	var calls atomic.Int32
	count := func() error { calls.Add(1); return nil }
	h := crewai.ForAgents([]string{"Writer"}, crewai.Hooks{
		BeforeModelCall: func(context.Context, *crewai.ModelCall) error { return count() },
		AfterModelCall:  func(context.Context, *crewai.ModelCall) error { return count() },
		BeforeToolCall:  func(context.Context, *crewai.ToolInvocation) error { return count() },
		AfterToolCall:   func(context.Context, *crewai.ToolInvocation) error { return count() },
	})
	w := crewai.NewAgent("Writer", "g", "b", mock.New("Action: echo\nAction Input: x", "Final Answer: w")).WithTools(echoTool())
	r := crewai.NewAgent("Reviewer", "g", "b", mock.New("Action: echo\nAction Input: x", "Final Answer: r")).WithTools(echoTool())
	c := crewai.NewCrew([]*crewai.Agent{w, r}, []*crewai.Task{crewai.NewTask("a", "e", w), crewai.NewTask("b", "e", r)}).WithHooks(h)
	if _, err := c.Kickoff(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	// Writer only: 2 model calls x 2 points + 1 tool call x 2 points.
	if calls.Load() != 6 {
		t.Fatalf("calls = %d, want 6", calls.Load())
	}
}

func TestRequireApproval(t *testing.T) {
	boom := errors.New("approval service down")
	cases := []struct {
		name       string
		tools      []string
		tool       string
		approve    crewai.ApproveFunc
		wantReason string // "" = allowed
		wantIs     error
	}{
		{"approved", []string{"send"}, "send", func(context.Context, *crewai.ToolInvocation) (bool, error) { return true, nil }, "", nil},
		{"denied", []string{"send"}, "send", func(context.Context, *crewai.ToolInvocation) (bool, error) { return false, nil }, "not approved", nil},
		{"error blocks", []string{"send"}, "send", func(context.Context, *crewai.ToolInvocation) (bool, error) { return true, boom }, "approval failed", boom},
		{"other tool passes", []string{"send"}, "echo", nil, "", nil},
		{"nil approver blocks", []string{"send"}, "send", nil, "no approver configured", nil},
		{"empty list = every tool", nil, "echo", func(context.Context, *crewai.ToolInvocation) (bool, error) { return false, nil }, "not approved", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := crewai.RequireApproval(tc.tools, tc.approve)
			err := h.BeforeToolCall(context.Background(), &crewai.ToolInvocation{Tool: tc.tool})
			if tc.wantReason == "" {
				if err != nil {
					t.Fatalf("err = %v", err)
				}
				return
			}
			var be *crewai.BlockedError
			if !errors.As(err, &be) || be.Reason != tc.wantReason || be.Source != crewai.ApprovalSource {
				t.Fatalf("err = %#v", err)
			}
			if tc.wantIs != nil && !errors.Is(err, tc.wantIs) {
				t.Fatalf("err %v does not wrap %v", err, tc.wantIs)
			}
		})
	}
}

// A cancelled Kickoff unblocks a waiting approver, and the call is blocked
// even if the approver answers true after the cancel.
func TestRequireApproval_Cancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	approve := func(ctx context.Context, _ *crewai.ToolInvocation) (bool, error) {
		cancel()
		<-ctx.Done()
		return true, nil
	}
	h := crewai.RequireApproval([]string{"send"}, approve)
	done := make(chan error, 1)
	go func() { done <- h.BeforeToolCall(ctx, &crewai.ToolInvocation{Tool: "send"}) }()
	select {
	case err := <-done:
		if !errors.Is(err, crewai.ErrBlocked) || !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("approval did not unblock on cancel")
	}
}

func TestRequireApproval_EndToEnd(t *testing.T) {
	var n atomic.Int32
	rec := &recorder{}
	llm := &mock.LLM{Handler: rec.handler("Action: send\nAction Input: hi", "Final Answer: done")}
	a := crewai.NewAgent("A", "g", "b", llm).WithTools(countingTool("send", &n, nil))
	c := crewai.NewCrew([]*crewai.Agent{a}, []*crewai.Task{crewai.NewTask("d", "e", a)}).
		WithHooks(crewai.RequireApproval([]string{"send"}, func(_ context.Context, ti *crewai.ToolInvocation) (bool, error) {
			return ti.Input == "approved input", nil
		}))
	out, err := c.Kickoff(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if n.Load() != 0 || out.Final != "done" {
		t.Fatalf("runs=%d final=%q", n.Load(), out.Final)
	}
	if got := lastContent(rec.calls[1]); got != `Observation: Tool "send" blocked: not approved` {
		t.Fatalf("observation = %q", got)
	}
}

// D-H12: after hooks see the assembled streamed text; deltas already sent
// are not recalled, but the task output uses the edited response.
func TestHooks_StreamingAfterHook(t *testing.T) {
	llm := &mock.LLM{StreamChunks: [][]crewai.StreamChunk{
		{{Delta: "Final Answer: secret "}, {Delta: "text"}, {Done: true}},
	}}
	a := crewai.NewAgent("A", "g", "b", llm)
	var streamed strings.Builder
	var mu sync.Mutex
	var saw string
	c := crewai.NewCrew([]*crewai.Agent{a}, []*crewai.Task{crewai.NewTask("d", "e", a)}).
		WithStream(func(ch crewai.StreamChunk) {
			mu.Lock()
			defer mu.Unlock()
			streamed.WriteString(ch.Delta)
		}).
		WithHooks(crewai.Hooks{AfterModelCall: func(_ context.Context, mc *crewai.ModelCall) error {
			saw = mc.Response
			mc.Response = "Final Answer: [redacted]"
			return nil
		}})
	out, err := c.Kickoff(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if saw != "Final Answer: secret text" {
		t.Fatalf("after hook saw %q", saw)
	}
	if out.Final != "[redacted]" {
		t.Fatalf("final = %q", out.Final)
	}
	if !strings.Contains(streamed.String(), "secret text") {
		t.Fatalf("streamed = %q (deltas are not recalled)", streamed.String())
	}
}
