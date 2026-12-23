package crewai

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeLLM is a scripted model. Its mixins add the optional interfaces so
// tests can build every ability combination.
type fakeLLM struct {
	name  string
	errs  []error // returned in order; nil = success; last one repeats
	text  string
	usage Usage
	calls atomic.Int32
}

func (f *fakeLLM) next(ctx context.Context) error {
	n := int(f.calls.Add(1)) - 1
	ReportUsage(ctx, f.usage)
	if len(f.errs) == 0 {
		return nil
	}
	return f.errs[min(n, len(f.errs)-1)]
}

func (f *fakeLLM) Model() string { return f.name }
func (f *fakeLLM) Call(ctx context.Context, _ []Message) (string, error) {
	if err := f.next(ctx); err != nil {
		return "", err
	}
	return f.text, nil
}

// Mixins add one optional interface each; combine them with *fakeLLM.
type mT struct{ f *fakeLLM }

func (m mT) CallWithTools(ctx context.Context, _ []Message, _ []ToolSpec) (*ToolCallResponse, error) {
	if err := m.f.next(ctx); err != nil {
		return nil, err
	}
	if m.f.text == "" {
		return nil, nil
	}
	return &ToolCallResponse{Content: m.f.text}, nil
}

type mW struct{ f *fakeLLM }

func (m mW) WebSearch(ctx context.Context, _ string, _ int) ([]SearchHit, error) {
	if err := m.f.next(ctx); err != nil {
		return nil, err
	}
	return []SearchHit{{Title: m.f.text}}, nil
}

// mS streams chunks; nil chunks streams text then Done.
type mS struct {
	f      *fakeLLM
	chunks []StreamChunk
}

func (m mS) CallStream(ctx context.Context, _ []Message) <-chan StreamChunk {
	ch := make(chan StreamChunk, 8)
	go func() {
		defer close(ch)
		if err := m.f.next(ctx); err != nil {
			ch <- StreamChunk{Err: err}
			return
		}
		if m.chunks != nil {
			for _, c := range m.chunks {
				ch <- c
			}
			return
		}
		ch <- StreamChunk{Delta: m.f.text}
		ch <- StreamChunk{Done: true}
	}()
	return ch
}

type fakeStream struct {
	*fakeLLM
	mS
}

func streamer(f *fakeLLM, chunks ...StreamChunk) fakeStream {
	if chunks == nil {
		return fakeStream{f, mS{f: f}}
	}
	return fakeStream{f, mS{f, chunks}}
}

type fakeAll struct {
	*fakeLLM
	mT
	mS
	mW
}

func all(f *fakeLLM) fakeAll { return fakeAll{f, mT{f}, mS{f: f}, mW{f}} }

func status(code int) error {
	return &ProviderError{Provider: "p", StatusCode: code, Err: fmt.Errorf("p: unexpected status %d", code)}
}

func newFB(t *testing.T, primary LLM, rest []LLM, opts ...FallbackOption) LLM {
	t.Helper()
	fb, err := NewFallbackLLM(primary, rest, opts...)
	if err != nil {
		t.Fatal(err)
	}
	return fb
}

func TestDefaultFallbackPolicy(t *testing.T) {
	net := &ProviderError{Provider: "p", Err: fmt.Errorf("p: sending request: %w", errors.New("connection refused"))}
	for _, tc := range []struct {
		err  error
		want bool
	}{
		{nil, false},
		{context.Canceled, false},
		{fmt.Errorf("x: %w", context.Canceled), false},
		{context.DeadlineExceeded, true},
		{ErrStreamResponseTooLarge, false},
		{Block("no", "test"), false},
		{Pause("k", "r"), false},
		{status(400), false},
		{status(413), false},
		{status(422), false},
		{status(401), true},
		{status(403), true},
		{status(404), true},
		{status(408), true},
		{status(429), true},
		{status(500), true},
		{status(503), true},
		{status(529), true},
		{net, true},
		{ErrEmptyResponse, true},
		{ErrStreamIncomplete, true},
		{errors.New("custom llm failure"), true},
	} {
		if got := DefaultFallbackPolicy(tc.err); got != tc.want {
			t.Errorf("DefaultFallbackPolicy(%v) = %v, want %v", tc.err, got, tc.want)
		}
	}
}

func TestFallback_Call(t *testing.T) {
	ctx := t.Context()
	msgs := []Message{UserMessage("hi")}

	t.Run("primary ok", func(t *testing.T) {
		a, b := &fakeLLM{name: "a", text: "A"}, &fakeLLM{name: "b", text: "B"}
		out, err := newFB(t, a, []LLM{b}).Call(ctx, msgs)
		if err != nil || out != "A" || b.calls.Load() != 0 {
			t.Fatalf("%q %v", out, err)
		}
	})
	t.Run("falls back in order", func(t *testing.T) {
		a := &fakeLLM{name: "a", errs: []error{status(503)}}
		b := &fakeLLM{name: "b", errs: []error{status(429)}}
		c := &fakeLLM{name: "c", text: "C"}
		fb := newFB(t, a, []LLM{b, c})
		if fb.Model() != "a" {
			t.Fatal(fb.Model())
		}
		out, err := fb.Call(ctx, msgs)
		if err != nil || out != "C" || a.calls.Load() != 1 || b.calls.Load() != 1 {
			t.Fatalf("%q %v", out, err)
		}
	})
	t.Run("policy refuses", func(t *testing.T) {
		a := &fakeLLM{name: "a", errs: []error{status(400)}}
		b := &fakeLLM{name: "b", text: "B"}
		_, err := newFB(t, a, []LLM{b}).Call(ctx, msgs)
		var pe *ProviderError
		var fe *FallbackError
		if !errors.As(err, &pe) || pe.StatusCode != 400 || errors.As(err, &fe) || b.calls.Load() != 0 {
			t.Fatalf("%T %v", err, err)
		}
	})
	t.Run("policy refuses on a later model", func(t *testing.T) {
		a := &fakeLLM{name: "a", errs: []error{status(503)}}
		b := &fakeLLM{name: "b", errs: []error{status(422)}}
		c := &fakeLLM{name: "c", text: "C"}
		_, err := newFB(t, a, []LLM{b, c}).Call(ctx, msgs)
		var fe *FallbackError
		if !errors.As(err, &fe) || len(fe.Attempts) != 2 || c.calls.Load() != 0 {
			t.Fatalf("%v", err)
		}
	})
	t.Run("all fail", func(t *testing.T) {
		a := &fakeLLM{name: "a", errs: []error{status(503)}}
		b := &fakeLLM{name: "b", errs: []error{errors.New("down")}}
		_, err := newFB(t, a, []LLM{b}).Call(ctx, msgs)
		var fe *FallbackError
		var pe *ProviderError
		if !errors.As(err, &fe) || len(fe.Attempts) != 2 || fe.Attempts[0].Model != "a" || !errors.As(err, &pe) ||
			err.Error() != "crewai: all models failed: a: p: unexpected status 503; b: down" {
			t.Fatalf("%v", err)
		}
	})
	t.Run("single model", func(t *testing.T) {
		a := &fakeLLM{name: "a", errs: []error{status(503)}}
		_, err := newFB(t, a, nil).Call(ctx, msgs)
		var fe *FallbackError
		if errors.As(err, &fe) || !errors.Is(err, err) || err.Error() != "p: unexpected status 503" {
			t.Fatalf("%v", err)
		}
	})
	t.Run("empty response", func(t *testing.T) {
		a, b := &fakeLLM{name: "a"}, &fakeLLM{name: "b", text: "B"}
		if out, err := newFB(t, a, []LLM{b}).Call(ctx, msgs); err != nil || out != "B" {
			t.Fatalf("%q %v", out, err)
		}
	})
	t.Run("cancelled ctx stops", func(t *testing.T) {
		cctx, cancel := context.WithCancel(ctx)
		cancel()
		a := &fakeLLM{name: "a", errs: []error{status(503)}}
		b := &fakeLLM{name: "b", text: "B"}
		if _, err := newFB(t, a, []LLM{b}).Call(cctx, msgs); err == nil || b.calls.Load() != 0 {
			t.Fatalf("%v", err)
		}
	})
	t.Run("custom policy", func(t *testing.T) {
		a := &fakeLLM{name: "a", errs: []error{status(400)}}
		b := &fakeLLM{name: "b", text: "B"}
		fb := newFB(t, a, []LLM{b}, WithFallbackPolicy(func(error) bool { return true }), WithFallbackPolicy(nil))
		if out, err := fb.Call(ctx, msgs); err != nil || out != "B" {
			t.Fatalf("%q %v", out, err)
		}
	})
}

func TestFallback_NilModel(t *testing.T) {
	if _, err := NewFallbackLLM(nil, nil); err == nil {
		t.Fatal("nil primary accepted")
	}
	if _, err := NewFallbackLLM(&fakeLLM{name: "a"}, []LLM{nil}); err == nil || !strings.Contains(err.Error(), "model 1") {
		t.Fatalf("%v", err)
	}
}

func TestFallback_Abilities(t *testing.T) {
	base := &fakeLLM{name: "x", text: "x"}
	type kinds struct{ t, s, w bool }
	build := func(k kinds) LLM {
		t, st, w := mT{base}, mS{f: base}, mW{base}
		switch k {
		case kinds{true, true, true}:
			return all(base)
		case kinds{true, true, false}:
			return struct {
				*fakeLLM
				mT
				mS
			}{base, t, st}
		case kinds{true, false, true}:
			return struct {
				*fakeLLM
				mT
				mW
			}{base, t, w}
		case kinds{false, true, true}:
			return struct {
				*fakeLLM
				mS
				mW
			}{base, st, w}
		case kinds{true, false, false}:
			return struct {
				*fakeLLM
				mT
			}{base, t}
		case kinds{false, true, false}:
			return streamer(base)
		case kinds{false, false, true}:
			return struct {
				*fakeLLM
				mW
			}{base, w}
		}
		return base
	}
	for _, k := range []kinds{{true, true, true}, {true, true, false}, {true, false, true}, {false, true, true}, {true, false, false}, {false, true, false}, {false, false, true}, {false, false, false}} {
		// The chain is the intersection: pair each combination with a
		// model that has everything, and with a plain one.
		fb := newFB(t, all(base), []LLM{build(k)})
		_, t1 := fb.(ToolCallingLLM)
		_, s1 := fb.(StreamingLLM)
		_, w1 := fb.(WebSearcher)
		if (kinds{t1, s1, w1}) != k {
			t.Errorf("%+v: got %+v", k, kinds{t1, s1, w1})
		}
		plain := newFB(t, build(k), []LLM{base})
		_, t2 := plain.(ToolCallingLLM)
		_, s2 := plain.(StreamingLLM)
		_, w2 := plain.(WebSearcher)
		if t2 || s2 || w2 {
			t.Errorf("%+v with a plain model claims abilities", k)
		}
	}
}

func TestFallback_ToolsAndSearch(t *testing.T) {
	ctx := t.Context()
	a := &fakeLLM{name: "a", errs: []error{status(503)}, text: "A"}
	b := &fakeLLM{name: "b", text: "B"}
	fb := newFB(t, all(a), []LLM{all(b)})
	resp, err := fb.(ToolCallingLLM).CallWithTools(ctx, nil, nil)
	if err != nil || resp.Content != "B" {
		t.Fatalf("%+v %v", resp, err)
	}
	hits, err := fb.(WebSearcher).WebSearch(ctx, "q", 1)
	if err != nil || hits[0].Title != "B" {
		t.Fatalf("%+v %v", hits, err)
	}
	empty := &fakeLLM{name: "e"} // nil tool response
	fb = newFB(t, all(empty), []LLM{all(b)})
	if resp, err := fb.(ToolCallingLLM).CallWithTools(ctx, nil, nil); err != nil || resp.Content != "B" {
		t.Fatalf("%+v %v", resp, err)
	}
}

func collect(ch <-chan StreamChunk) (string, error) {
	var b strings.Builder
	for c := range ch {
		if c.Err != nil {
			return b.String(), c.Err
		}
		b.WriteString(c.Delta)
	}
	return b.String(), nil
}

func TestFallback_Stream(t *testing.T) {
	ctx := t.Context()
	msgs := []Message{UserMessage("hi")}
	stream := func(primary, backup LLM) (string, error) {
		return collect(newFB(t, primary, []LLM{backup}).(StreamingLLM).CallStream(ctx, msgs))
	}
	b := func() fakeStream { return streamer(&fakeLLM{name: "b", text: "backup"}) }

	info := &modelCallInfo{}
	sctx := context.WithValue(ctx, modelCallKey{}, info)
	fb := newFB(t, streamer(&fakeLLM{name: "a", errs: []error{status(503)}}), []LLM{b()})
	if out, err := collect(fb.(StreamingLLM).CallStream(sctx, msgs)); err != nil || out != "backup" || info.served() != "b" {
		t.Fatalf("setup error: %q %v %q", out, err, info.served())
	}
	bare := fakeStream{&fakeLLM{name: "a"}, mS{chunks: []StreamChunk{}}}
	bare.mS.f = bare.fakeLLM
	if out, err := stream(bare, b()); err != nil || out != "backup" {
		t.Fatalf("bare close: %q %v", out, err)
	}
	mid := streamer(&fakeLLM{name: "a"}, StreamChunk{Delta: "par"}, StreamChunk{Err: status(503)})
	bb := b()
	if out, err := stream(mid, bb); out != "par" || !errors.Is(err, err) || err == nil || bb.calls.Load() != 0 {
		t.Fatalf("after first chunk: %q %v", out, err)
	}
	refused := streamer(&fakeLLM{name: "a", errs: []error{status(400)}})
	if _, err := stream(refused, b()); err == nil || err.Error() != "p: unexpected status 400" {
		t.Fatalf("refused: %v", err)
	}
	down := streamer(&fakeLLM{name: "b", errs: []error{status(500)}})
	var fe *FallbackError
	if _, err := stream(streamer(&fakeLLM{name: "a", errs: []error{status(503)}}), down); !errors.As(err, &fe) {
		t.Fatalf("all fail: %v", err)
	}

	cctx, cancel := context.WithCancel(ctx)
	cancel()
	ch := newFB(t, bare, []LLM{b()}).(StreamingLLM).CallStream(cctx, msgs)
	for range ch { // must close
	}
}

func TestFallback_Cooldown(t *testing.T) {
	ctx := t.Context()
	now := time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)
	a := &fakeLLM{name: "a", errs: []error{status(503), nil}, text: "A"}
	b := &fakeLLM{name: "b", text: "B"}
	fb := newFB(t, a, []LLM{b}, WithFallbackCooldown(time.Minute), WithFallbackCooldown(0))
	fb.(*fallbackLLM).now = func() time.Time { return now }

	if out, _ := fb.Call(ctx, nil); out != "B" {
		t.Fatal(out)
	}
	if out, _ := fb.Call(ctx, nil); out != "B" || a.calls.Load() != 1 {
		t.Fatalf("cooling primary was tried first: %q %d", out, a.calls.Load())
	}
	now = now.Add(61 * time.Second)
	if out, _ := fb.Call(ctx, nil); out != "A" || a.calls.Load() != 2 {
		t.Fatalf("after cooldown: %q", out)
	}

	// Every model cooling: still tried, in order.
	x := &fakeLLM{name: "x", errs: []error{status(503), status(503), nil}, text: "X"}
	y := &fakeLLM{name: "y", errs: []error{status(503), nil}, text: "Y"}
	fb = newFB(t, x, []LLM{y}, WithFallbackCooldown(time.Minute))
	fb.(*fallbackLLM).now = func() time.Time { return now }
	if _, err := fb.Call(ctx, nil); err == nil {
		t.Fatal("both down")
	}
	if out, err := fb.Call(ctx, nil); err != nil || out != "Y" {
		t.Fatalf("all cooling: %q %v", out, err)
	}
}

func TestFallback_Concurrent(t *testing.T) {
	a := &fakeLLM{name: "a", errs: []error{status(503), nil}, text: "A"}
	b := &fakeLLM{name: "b", text: "B"}
	fb := newFB(t, a, []LLM{b}, WithFallbackCooldown(time.Millisecond))
	var wg sync.WaitGroup
	for range 50 {
		wg.Go(func() {
			if out, err := fb.Call(t.Context(), nil); err != nil || out == "" {
				t.Error(out, err)
			}
		})
	}
	wg.Wait()
}

func TestFallback_EventsAndUsage(t *testing.T) {
	var mu sync.Mutex
	var events []CrewEvent
	ctx := ContextWithEvents(t.Context(), func(e CrewEvent) {
		mu.Lock()
		events = append(events, e)
		mu.Unlock()
	})
	a := &fakeLLM{name: "a", errs: []error{status(503)}, usage: Usage{InputTokens: 3}}
	b := &fakeLLM{name: "b", text: "B", usage: Usage{InputTokens: 5, OutputTokens: 2}}
	agent := &Agent{Role: "R", LLM: newFB(t, a, []LLM{b})}
	task := &Task{Name: "T"}
	err := withModelCallEvents(ctx, agent, task, PurposeReact, 2, func(ctx context.Context, llm LLM) error {
		_, err := llm.Call(ctx, nil)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	var fb, done *CrewEvent
	for i := range events {
		switch events[i].Type {
		case EventLLMFallback:
			fb = &events[i]
		case EventLLMCallCompleted:
			done = &events[i]
		}
	}
	if fb == nil || fb.Task != "T" || fb.Agent != "R" || fb.Iteration != 2 || fb.Attrs["from"] != "a" || fb.Attrs["to"] != "b" ||
		fb.Attrs["attempt"] != 2 || fb.Attrs["reason"] != "status 503" || fb.Attrs["purpose"] != PurposeReact {
		t.Fatalf("fallback event %+v", fb)
	}
	if done == nil || done.Attrs["served_by"] != "b" || done.Attrs["model"] != "a" || done.Attrs["input_tokens"] != 8 {
		t.Fatalf("completed event %+v", done)
	}

	// No served_by when the primary answers.
	events = nil
	_ = withModelCallEvents(ctx, &Agent{Role: "R", LLM: newFB(t, &fakeLLM{name: "a", text: "A"}, []LLM{b})}, task, PurposeReact, 0,
		func(ctx context.Context, llm LLM) error { _, err := llm.Call(ctx, nil); return err })
	for _, e := range events {
		if _, ok := e.Attrs["served_by"]; ok || e.Type == EventLLMFallback {
			t.Fatalf("%+v", e)
		}
	}
}

func TestFallbackReason(t *testing.T) {
	timeout := &ProviderError{Provider: "p", Err: fmt.Errorf("p: sending request: %w", context.DeadlineExceeded)}
	for _, tc := range []struct {
		err  error
		want string
	}{
		{status(503), "status 503"},
		{timeout, "timeout"},
		{&ProviderError{Provider: "p", Err: errors.New("dial")}, "network"},
		{&ProviderError{Provider: "p", Code: "overloaded_error", Message: "Overloaded"}, "provider error"},
		{ErrEmptyResponse, "empty response"},
		{ErrStreamIncomplete, "stream incomplete"},
		{errors.New("secret sk-123 text"), "error"},
	} {
		if got := fallbackReason(tc.err); got != tc.want {
			t.Errorf("%v: %q, want %q", tc.err, got, tc.want)
		}
	}
}

func TestFillToolCallIDs(t *testing.T) {
	call := func(id, name string) ToolCall { return ToolCall{ID: id, Function: ToolCallFunction{Name: name}} }
	in := []Message{
		UserMessage("q"),
		{Role: RoleAssistant, ToolCalls: []ToolCall{call("", "a"), call("", "b"), call("given", "c")}},
		{Role: RoleTool, ToolName: "b", Content: "rb"},
		{Role: RoleTool, ToolName: "zzz", Content: "unknown name takes the first open call"},
		{Role: RoleTool, ToolName: "c", ToolCallID: "given", Content: "rc"},
		{Role: RoleAssistant, ToolCalls: []ToolCall{call("", "a")}},
		{Role: RoleTool, ToolName: "a", Content: "ra"},
		{Role: RoleTool, ToolName: "a", Content: "no open call left"},
	}
	out := fillToolCallIDs(in)
	ids := []string{out[1].ToolCalls[0].ID, out[1].ToolCalls[1].ID, out[1].ToolCalls[2].ID, out[2].ToolCallID, out[3].ToolCallID, out[4].ToolCallID, out[5].ToolCalls[0].ID, out[6].ToolCallID, out[7].ToolCallID}
	want := []string{"call_fb_1_0", "call_fb_1_1", "given", "call_fb_1_1", "call_fb_1_0", "given", "call_fb_5_0", "call_fb_5_0", ""}
	if strings.Join(ids, ",") != strings.Join(want, ",") {
		t.Fatalf("got  %v\nwant %v", ids, want)
	}
	if in[1].ToolCalls[0].ID != "" || in[2].ToolCallID != "" {
		t.Fatal("input modified")
	}
	again := fillToolCallIDs(in)
	if again[1].ToolCalls[1].ID != out[1].ToolCalls[1].ID {
		t.Fatal("IDs not stable across turns")
	}
	full := []Message{{Role: RoleAssistant, ToolCalls: []ToolCall{call("x", "a")}}, {Role: RoleTool, ToolCallID: "x"}}
	if got := fillToolCallIDs(full); &got[0] != &full[0] {
		t.Fatal("complete history was copied")
	}
}
