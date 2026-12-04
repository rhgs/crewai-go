package crewai_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/rhgs/crewai-go"
	"github.com/rhgs/crewai-go/llm/mock"
)

var unit = crewai.Usage{InputTokens: 100, OutputTokens: 20, CacheReadTokens: 40, ReasoningTokens: 5}

// times returns u summed n times, with Requests = n.
func times(u crewai.Usage, n int) crewai.Usage {
	var out crewai.Usage
	for i := 0; i < n; i++ {
		v := u
		v.Requests = 1
		out.Add(v)
	}
	return out
}

func TestUsage_Methods(t *testing.T) {
	var u crewai.Usage
	if !u.IsZero() {
		t.Fatal("zero value should be zero")
	}
	u.Add(crewai.Usage{InputTokens: 3, OutputTokens: 4, CacheWriteTokens: 9, Requests: 1})
	u.Add(crewai.Usage{InputTokens: 1, OutputTokens: 1, Requests: 1})
	if u.TotalTokens() != 9 {
		t.Errorf("TotalTokens = %d, want 9 (cache write excluded)", u.TotalTokens())
	}
	if u.Requests != 2 || u.CacheWriteTokens != 9 || u.IsZero() {
		t.Errorf("u = %+v", u)
	}
}

func TestReportUsage_NoCollectorAndNoOps(t *testing.T) {
	// No collector, zero usage and nil ctx must all be harmless.
	crewai.ReportUsage(context.Background(), unit)
	crewai.ReportUsage(context.TODO(), crewai.Usage{})
	var nilCtx context.Context
	crewai.ReportUsage(nilCtx, unit)

	var c *crewai.UsageCollector
	if !c.Total().IsZero() {
		t.Fatal("nil collector total should be zero")
	}
	if got := crewai.ContextWithUsage(context.Background(), nil); got != context.Background() {
		t.Fatal("ContextWithUsage(nil) should return ctx unchanged")
	}

	outer := &crewai.UsageCollector{}
	ctx := crewai.ContextWithUsage(context.Background(), outer)
	crewai.ReportUsage(ctx, crewai.Usage{})
	if !outer.Total().IsZero() {
		t.Fatal("zero usage must not count a request")
	}
}

func TestReportUsage_NestingAndRequestsDefault(t *testing.T) {
	app := &crewai.UsageCollector{}
	inner := &crewai.UsageCollector{}
	ctx := crewai.ContextWithUsage(context.Background(), app)
	ctx = crewai.ContextWithUsage(ctx, inner)

	crewai.ReportUsage(ctx, unit)
	crewai.ReportUsage(ctx, crewai.Usage{InputTokens: 1, Requests: 3})

	want := unit
	want.Requests = 1
	want.Add(crewai.Usage{InputTokens: 1, Requests: 3})
	if inner.Total() != want || app.Total() != want {
		t.Fatalf("inner=%+v app=%+v want %+v", inner.Total(), app.Total(), want)
	}
}

func TestReportUsage_Concurrent(t *testing.T) {
	c := &crewai.UsageCollector{}
	ctx := crewai.ContextWithUsage(context.Background(), c)
	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			crewai.ReportUsage(ctx, unit)
		}()
	}
	wg.Wait()
	if got := c.Total(); got != times(unit, 100) {
		t.Fatalf("got %+v", got)
	}
}

func TestReportUsage_NoAllocWithoutCollector(t *testing.T) {
	ctx := context.Background()
	if n := testing.AllocsPerRun(100, func() { crewai.ReportUsage(ctx, unit) }); n != 0 {
		t.Fatalf("allocs = %v, want 0", n)
	}
}

func TestCrewUsage_SequentialPerTaskAndAgent(t *testing.T) {
	llmA := &mock.LLM{Responses: []string{"a"}, Usage: unit}
	llmB := &mock.LLM{Responses: []string{"b"}, Usage: crewai.Usage{InputTokens: 7, OutputTokens: 3}}
	a := crewai.NewAgent("Researcher", "r", "", llmA)
	b := crewai.NewAgent("Writer", "w", "", llmB)
	t1 := crewai.NewTask("t1", "", a)
	t2 := crewai.NewTask("t2", "", b).WithContext(t1)
	crew := crewai.NewCrew([]*crewai.Agent{a, b}, []*crewai.Task{t1, t2})

	app := &crewai.UsageCollector{}
	out, err := crew.Kickoff(crewai.ContextWithUsage(context.Background(), app), nil)
	if err != nil {
		t.Fatal(err)
	}
	wantA := times(unit, llmA.Calls())
	wantB := times(crewai.Usage{InputTokens: 7, OutputTokens: 3}, llmB.Calls())
	if out.TasksOutput[0].Usage != wantA || out.TasksOutput[1].Usage != wantB {
		t.Fatalf("task usage = %+v / %+v", out.TasksOutput[0].Usage, out.TasksOutput[1].Usage)
	}
	total := wantA
	total.Add(wantB)
	if out.Usage != total || app.Total() != total {
		t.Fatalf("crew usage = %+v, app = %+v, want %+v", out.Usage, app.Total(), total)
	}
	if out.UsageByAgent["Researcher"] != wantA || out.UsageByAgent["Writer"] != wantB || len(out.UsageByAgent) != 2 {
		t.Fatalf("by agent = %+v", out.UsageByAgent)
	}
}

func TestCrewUsage_NoReportsLeavesZero(t *testing.T) {
	a := crewai.NewAgent("A", "", "", mock.New("x"))
	out, err := crewai.NewCrew([]*crewai.Agent{a}, []*crewai.Task{crewai.NewTask("t", "", a)}).Kickoff(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if !out.Usage.IsZero() || out.UsageByAgent != nil || !out.TasksOutput[0].Usage.IsZero() {
		t.Fatalf("usage = %+v by agent = %+v", out.Usage, out.UsageByAgent)
	}
}

func TestCrewUsage_ReActCountsEveryCall(t *testing.T) {
	llm := &mock.LLM{Responses: []string{
		"Thought: look\nAction: lookup\nAction Input: x",
		"Final Answer: done",
	}, Usage: unit}
	a := crewai.NewAgent("A", "", "", llm)
	a.Tools = []crewai.Tool{crewai.NewTool("lookup", "look up", func(context.Context, string) (string, error) {
		return "found", nil
	})}
	out, err := crewai.NewCrew([]*crewai.Agent{a}, []*crewai.Task{crewai.NewTask("t", "", a)}).Kickoff(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if llm.Calls() != 2 {
		t.Fatalf("calls = %d, want 2", llm.Calls())
	}
	if out.TasksOutput[0].Usage != times(unit, 2) || out.Usage != times(unit, 2) {
		t.Fatalf("usage = %+v", out.TasksOutput[0].Usage)
	}
}

func TestCrewUsage_HierarchicalManagerUnderItsRole(t *testing.T) {
	worker := &mock.LLM{Responses: []string{"work"}, Usage: unit}
	manager := &mock.LLM{Responses: []string{"Specialist"}, Usage: crewai.Usage{InputTokens: 50, OutputTokens: 1}}
	g := crewai.NewAgent("Generalist", "g", "", worker)
	s := crewai.NewAgent("Specialist", "s", "", worker)
	crew := crewai.NewCrew([]*crewai.Agent{g, s}, []*crewai.Task{crewai.NewTask("do", "", nil)})
	crew.Process = crewai.Hierarchical
	crew.ManagerLLM = manager

	out, err := crew.Kickoff(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	mgr := times(crewai.Usage{InputTokens: 50, OutputTokens: 1}, manager.Calls())
	work := times(unit, worker.Calls())
	if out.TasksOutput[0].Usage != work {
		t.Fatalf("task usage = %+v, want %+v (manager excluded)", out.TasksOutput[0].Usage, work)
	}
	if out.UsageByAgent["Specialist"] != work {
		t.Fatalf("by agent = %+v", out.UsageByAgent)
	}
	var mgrRole string
	for role := range out.UsageByAgent {
		if role != "Specialist" {
			mgrRole = role
		}
	}
	if mgrRole == "" || out.UsageByAgent[mgrRole] != mgr {
		t.Fatalf("manager usage missing: %+v", out.UsageByAgent)
	}
	total := work
	total.Add(mgr)
	if out.Usage != total {
		t.Fatalf("crew usage = %+v, want %+v", out.Usage, total)
	}
}

func TestCrewUsage_AsyncWaveAndStaged(t *testing.T) {
	run := func(t *testing.T, build func(a *crewai.Agent) *crewai.Crew) {
		t.Helper()
		llm := &mock.LLM{Responses: []string{"x"}, Usage: unit}
		a := crewai.NewAgent("A", "", "", llm)
		out, err := build(a).Kickoff(context.Background(), nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(out.TasksOutput) != 3 {
			t.Fatalf("tasks = %d", len(out.TasksOutput))
		}
		for i, to := range out.TasksOutput {
			if to.Usage != times(unit, 1) {
				t.Errorf("task %d usage = %+v", i, to.Usage)
			}
		}
		if out.Usage != times(unit, llm.Calls()) || out.UsageByAgent["A"] != out.Usage {
			t.Fatalf("crew usage = %+v (calls %d)", out.Usage, llm.Calls())
		}
	}
	t.Run("async", func(t *testing.T) {
		run(t, func(a *crewai.Agent) *crewai.Crew {
			ts := []*crewai.Task{crewai.NewTask("1", "", a), crewai.NewTask("2", "", a), crewai.NewTask("3", "", a)}
			for _, tk := range ts {
				tk.Async = true
			}
			return crewai.NewCrew([]*crewai.Agent{a}, ts)
		})
	})
	t.Run("staged", func(t *testing.T) {
		run(t, func(a *crewai.Agent) *crewai.Crew {
			c := crewai.NewCrew([]*crewai.Agent{a}, nil)
			c.Process = crewai.Staged
			c.Stages = []crewai.Stage{
				{Name: "s1", Tasks: []*crewai.Task{crewai.NewTask("1", "", a), crewai.NewTask("2", "", a)}},
				{Name: "s2", Tasks: []*crewai.Task{crewai.NewTask("3", "", a)}},
			}
			return c
		})
	})
}

func TestCrewUsage_FailedKickoffStillReachesAppCollector(t *testing.T) {
	llm := &mock.LLM{Usage: unit, Handler: func(context.Context, []crewai.Message) (string, error) {
		return "", errors.New("boom")
	}}
	a := crewai.NewAgent("A", "", "", llm)
	app := &crewai.UsageCollector{}
	_, err := crewai.NewCrew([]*crewai.Agent{a}, []*crewai.Task{crewai.NewTask("t", "", a)}).
		Kickoff(crewai.ContextWithUsage(context.Background(), app), nil)
	if err == nil {
		t.Fatal("want error")
	}
	if app.Total() != times(unit, llm.Calls()) || llm.Calls() == 0 {
		t.Fatalf("app usage = %+v (calls %d), want billed tokens counted (D-U6)", app.Total(), llm.Calls())
	}
}

func TestCrewUsage_StreamCountsOnce(t *testing.T) {
	llm := &mock.LLM{Responses: []string{"streamed answer"}, Usage: unit}
	a := crewai.NewAgent("A", "", "", llm)
	crew := crewai.NewCrew([]*crewai.Agent{a}, []*crewai.Task{crewai.NewTask("t", "", a)}).
		WithStream(func(crewai.StreamChunk) {})
	out, err := crew.Kickoff(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if out.Usage != times(unit, 1) {
		t.Fatalf("usage = %+v, want exactly one request", out.Usage)
	}
}

func TestMockUsage_ScriptedStreamReportsBeforeDone(t *testing.T) {
	llm := &mock.LLM{Usage: unit, StreamChunks: [][]crewai.StreamChunk{
		{{Delta: "a"}, {Done: true}},
		{{Delta: "no done"}},
	}}
	c := &crewai.UsageCollector{}
	ctx := crewai.ContextWithUsage(context.Background(), c)
	for i := 0; i < 2; i++ {
		ch := llm.CallStream(ctx, nil)
		for chunk := range ch {
			if chunk.Done && c.Total() != times(unit, 1) {
				t.Fatalf("usage not reported before Done: %+v", c.Total())
			}
		}
	}
	if c.Total() != times(unit, 2) {
		t.Fatalf("usage = %+v", c.Total())
	}
	if _, err := llm.CallWithTools(ctx, nil, nil); err != nil {
		t.Fatal(err)
	}
	if c.Total() != times(unit, 3) {
		t.Fatalf("CallWithTools not counted: %+v", c.Total())
	}
}

func TestUsage_EventAttrs(t *testing.T) {
	var mu sync.Mutex
	var completed []crewai.CrewEvent
	collect := func(ev crewai.CrewEvent) {
		if ev.Type == crewai.EventLLMCallCompleted {
			mu.Lock()
			completed = append(completed, ev)
			mu.Unlock()
		}
	}
	for _, tc := range []struct {
		name  string
		usage crewai.Usage
	}{{"with usage", unit}, {"without usage", crewai.Usage{}}} {
		completed = nil
		llm := &mock.LLM{Responses: []string{"x"}, Usage: tc.usage}
		a := crewai.NewAgent("A", "", "", llm)
		crew := crewai.NewCrew([]*crewai.Agent{a}, []*crewai.Task{crewai.NewTask("t", "", a)}).WithEvents(collect)
		if _, err := crew.Kickoff(context.Background(), nil); err != nil {
			t.Fatal(err)
		}
		if len(completed) == 0 {
			t.Fatalf("%s: no llm_call_completed event", tc.name)
		}
		attrs := completed[0].Attrs
		if tc.usage.IsZero() {
			if _, ok := attrs["input_tokens"]; ok {
				t.Errorf("%s: unexpected usage attrs %v", tc.name, attrs)
			}
			continue
		}
		if attrs["input_tokens"] != 100 || attrs["output_tokens"] != 20 || attrs["cache_read_tokens"] != 40 || attrs["reasoning_tokens"] != 5 {
			t.Errorf("%s: attrs = %v", tc.name, attrs)
		}
		if _, ok := attrs["cache_write_tokens"]; ok {
			t.Errorf("%s: zero field should be omitted: %v", tc.name, attrs)
		}
	}
}

func TestUsage_TraceRecord(t *testing.T) {
	llm := &mock.LLM{Responses: []string{"x"}, Usage: unit}
	a := crewai.NewAgent("A", "", "", llm)
	crew := crewai.NewCrew([]*crewai.Agent{a}, []*crewai.Task{crewai.NewTask("t", "", a)})
	crew.Tracer = crewai.NewTraceRecorder()
	if _, err := crew.Kickoff(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	recs := crew.Tracer.Records()
	if len(recs) != 1 || recs[0].Usage == nil || *recs[0].Usage != times(unit, 1) {
		t.Fatalf("records = %+v", recs)
	}
}

func TestUsage_FlowTotals(t *testing.T) {
	llm := &mock.LLM{Responses: []string{"x"}, Usage: unit}
	type st struct{}
	f := crewai.NewFlow[st]().
		Start("crew", func(ctx context.Context, _ *st) error {
			a := crewai.NewAgent("A", "", "", llm)
			_, err := crewai.NewCrew([]*crewai.Agent{a}, []*crewai.Task{crewai.NewTask("t", "", a)}).Kickoff(ctx, nil)
			return err
		}).
		Listen("direct", func(ctx context.Context, _ *st) error {
			_, err := llm.Call(ctx, nil)
			return err
		}, "crew")
	res, err := f.Run(context.Background(), st{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Usage != times(unit, 2) {
		t.Fatalf("flow usage = %+v, want crew + direct call", res.Usage)
	}
}

func TestUsage_DelegatedCoworkerReachesCallerCollector(t *testing.T) {
	coworkerLLM := &mock.LLM{Responses: []string{"Final Answer: peer"}, Usage: unit}
	coworker := crewai.NewAgent("Researcher", "r", "", coworkerLLM)
	coworker.AllowDelegation = true
	caller := crewai.NewAgent("Writer", "w", "", mock.New("unused"))
	tool := crewai.NewDelegationTool(crewai.NewCrew([]*crewai.Agent{caller, coworker}, nil))

	c := &crewai.UsageCollector{}
	ctx := crewai.ContextWithUsage(crewai.ContextWithAgentRole(context.Background(), caller.Role), c)
	if _, err := tool.Call(ctx, `{"coworker":"Researcher","request":"hi"}`); err != nil {
		t.Fatal(err)
	}
	if c.Total() != times(unit, coworkerLLM.Calls()) || coworkerLLM.Calls() == 0 {
		t.Fatalf("usage = %+v (calls %d)", c.Total(), coworkerLLM.Calls())
	}
}

func TestCrewUsage_NativeToolsAndStructuredRepair(t *testing.T) {
	t.Run("native tools", func(t *testing.T) {
		llm := &mock.LLM{Usage: unit, ToolCallResponses: []*crewai.ToolCallResponse{
			{ToolCalls: []crewai.ToolCall{{ID: "1", Function: crewai.ToolCallFunction{Name: "lookup", Arguments: []byte(`{}`)}}}},
			{Content: "done"},
		}}
		a := crewai.NewAgent("A", "", "", llm)
		a.ToolMode = crewai.ToolModeNative
		a.Tools = []crewai.Tool{crewai.NewTool("lookup", "look up", func(context.Context, string) (string, error) {
			return "found", nil
		})}
		out, err := crewai.NewCrew([]*crewai.Agent{a}, []*crewai.Task{crewai.NewTask("t", "", a)}).Kickoff(context.Background(), nil)
		if err != nil {
			t.Fatal(err)
		}
		if llm.Calls() < 2 || out.TasksOutput[0].Usage != times(unit, llm.Calls()) {
			t.Fatalf("usage = %+v (calls %d)", out.TasksOutput[0].Usage, llm.Calls())
		}
	})
	t.Run("structured repair", func(t *testing.T) {
		llm := &mock.LLM{Usage: unit, Responses: []string{"not json", `{"name":"Ann"}`}}
		a := crewai.NewAgent("A", "", "", llm)
		task := crewai.NewTask("extract", "JSON", a)
		task.Structured = &crewai.StructuredOutput{Schema: []byte(`{"type":"object","properties":{"name":{"type":"string"}},"required":["name"]}`)}
		out, err := crewai.NewCrew([]*crewai.Agent{a}, []*crewai.Task{task}).Kickoff(context.Background(), nil)
		if err != nil {
			t.Fatal(err)
		}
		if llm.Calls() != 2 || out.TasksOutput[0].Usage != times(unit, 2) {
			t.Fatalf("usage = %+v (calls %d), want the repair counted", out.TasksOutput[0].Usage, llm.Calls())
		}
	})
}

func TestCrewUsage_AgenticLoopEvaluatorUnderItsRole(t *testing.T) {
	worker := &mock.LLM{Usage: unit, Responses: []string{"Final Answer: the result"}}
	evalUsage := crewai.Usage{InputTokens: 9, OutputTokens: 2}
	judge := &mock.LLM{Usage: evalUsage, Responses: []string{`{"score": 90, "feedback": "ok"}`}}
	a := crewai.NewAgent("Worker", "", "", worker)
	evaluator := crewai.NewAgent("Judge", "", "", judge)
	task := crewai.NewTask("do", "a result", a)
	task.Loop = crewai.NewAgenticLoop(crewai.WithEvaluator(evaluator), crewai.WithSkipPlan())

	out, err := crewai.NewCrew([]*crewai.Agent{a}, []*crewai.Task{task}).Kickoff(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if judge.Calls() == 0 {
		t.Fatal("evaluator not called")
	}
	w := times(unit, worker.Calls())
	j := times(evalUsage, judge.Calls())
	total := w
	total.Add(j)
	if out.TasksOutput[0].Usage != total {
		t.Fatalf("task usage = %+v, want worker + evaluator %+v", out.TasksOutput[0].Usage, total)
	}
	if out.UsageByAgent["Worker"] != w || out.UsageByAgent["Judge"] != j {
		t.Fatalf("by agent = %+v", out.UsageByAgent)
	}
}
