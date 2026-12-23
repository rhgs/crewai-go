package crewai

import (
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ErrEmptyResponse is returned by a fallback LLM in place of an empty
// completion (Call returned "" or CallWithTools returned nil), so the next
// model can be tried.
var ErrEmptyResponse = errors.New("crewai: LLM returned an empty response")

// FallbackAttempt is one model's failure inside a FallbackError.
type FallbackAttempt struct {
	Model string
	Err   error
}

// FallbackError is returned when every model a fallback LLM tried failed.
// errors.Is and errors.As see each attempt's error.
type FallbackError struct {
	Attempts []FallbackAttempt
}

// Error implements error.
func (e *FallbackError) Error() string {
	var b strings.Builder
	b.WriteString("crewai: all models failed")
	for i, a := range e.Attempts {
		if i == 0 {
			b.WriteString(": ")
		} else {
			b.WriteString("; ")
		}
		b.WriteString(a.Model)
		b.WriteString(": ")
		b.WriteString(a.Err.Error())
	}
	return b.String()
}

// Unwrap returns every attempt's error.
func (e *FallbackError) Unwrap() []error {
	out := make([]error, len(e.Attempts))
	for i, a := range e.Attempts {
		out[i] = a.Err
	}
	return out
}

// DefaultFallbackPolicy reports whether err is worth trying the next model
// with (D-L4). It says yes to network errors and timeouts, empty responses,
// incomplete streams, provider errors other than 400/413/422 (so outages,
// rate limits, quota, revoked keys and unknown models move on), and to
// errors of custom LLMs that are not *ProviderError. It says no to
// context.Canceled, oversized streams, blocks and pauses from hooks, and
// 400/413/422 (a request every provider would reject).
//
// The fallback LLM checks the caller's ctx before asking the policy: once
// it is done, no other model is tried.
func DefaultFallbackPolicy(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, ErrStreamResponseTooLarge) ||
		errors.Is(err, ErrBlocked) || errors.Is(err, ErrPaused) {
		return false
	}
	var pe *ProviderError
	if errors.As(err, &pe) {
		switch pe.StatusCode {
		case 400, 413, 422:
			return false
		}
	}
	return true
}

// FallbackOption configures NewFallbackLLM.
type FallbackOption func(*fallbackLLM)

// WithFallbackPolicy replaces DefaultFallbackPolicy. next reports whether
// an error is worth trying the next model with. nil keeps the default.
func WithFallbackPolicy(next func(err error) bool) FallbackOption {
	return func(f *fallbackLLM) {
		if next != nil {
			f.policy = next
		}
	}
}

// WithFallbackCooldown moves a model to the end of the order for d after
// it fails with an error the policy accepts (D-L6); a success ends its
// cooldown. A model cooling down is still tried after the others, never
// skipped. d <= 0 (default) disables it.
func WithFallbackCooldown(d time.Duration) FallbackOption {
	return func(f *fallbackLLM) {
		if d > 0 {
			f.cooldown = d
		}
	}
}

// NewFallbackLLM returns an LLM that sends each call to primary and, when
// it fails with an error the policy accepts, to the fallbacks in order
// (D-L1). Use it anywhere an LLM goes: Agent.LLM, a manager, an evaluator.
//
// The result implements ToolCallingLLM, StreamingLLM and WebSearcher only
// when every model does (D-L2), so an agent keeps the mode the chain can
// serve. Model returns primary.Model(). A stream moves to the next model
// only before its first content chunk (D-L7).
//
// When the caller's ctx is done or the policy refuses an error, that
// error is returned; when more than one model was tried, the error is a
// *FallbackError listing every attempt. Each model reports its own usage.
// Moving to the next model emits an llm_fallback event, and
// llm_call_completed gets a served_by attribute when a fallback answered.
//
// Every listed provider may receive the same prompts and data.
func NewFallbackLLM(primary LLM, fallbacks []LLM, opts ...FallbackOption) (LLM, error) {
	models := append([]LLM{primary}, fallbacks...)
	for i, m := range models {
		if m == nil {
			return nil, fmt.Errorf("crewai: NewFallbackLLM: model %d is nil", i)
		}
	}
	f := &fallbackLLM{
		models: models,
		policy: DefaultFallbackPolicy,
		now:    time.Now,
		until:  make([]time.Time, len(models)),
	}
	for _, o := range opts {
		o(f)
	}
	tools, stream, search := true, true, true
	for _, m := range models {
		_, t := m.(ToolCallingLLM)
		_, s := m.(StreamingLLM)
		_, w := m.(WebSearcher)
		tools, stream, search = tools && t, stream && s, search && w
	}
	t, s, w := fbTools{f}, fbStream{f}, fbSearch{f}
	switch {
	case tools && stream && search:
		return fbTSW{f, t, s, w}, nil
	case tools && stream:
		return fbTS{f, t, s}, nil
	case tools && search:
		return fbTW{f, t, w}, nil
	case stream && search:
		return fbSW{f, s, w}, nil
	case tools:
		return fbT{f, t}, nil
	case stream:
		return fbS{f, s}, nil
	case search:
		return fbW{f, w}, nil
	}
	return f, nil
}

// fallbackLLM is the shared core; the fb* types add the optional
// interfaces the chain supports.
type fallbackLLM struct {
	models   []LLM
	policy   func(error) bool
	cooldown time.Duration
	now      func() time.Time

	mu    sync.Mutex
	until []time.Time // cooldown end per model
}

type fbTools struct{ f *fallbackLLM }
type fbStream struct{ f *fallbackLLM }
type fbSearch struct{ f *fallbackLLM }

type fbT struct {
	*fallbackLLM
	fbTools
}
type fbS struct {
	*fallbackLLM
	fbStream
}
type fbW struct {
	*fallbackLLM
	fbSearch
}
type fbTS struct {
	*fallbackLLM
	fbTools
	fbStream
}
type fbTW struct {
	*fallbackLLM
	fbTools
	fbSearch
}
type fbSW struct {
	*fallbackLLM
	fbStream
	fbSearch
}
type fbTSW struct {
	*fallbackLLM
	fbTools
	fbStream
	fbSearch
}

// Model implements LLM.
func (f *fallbackLLM) Model() string { return f.models[0].Model() }

// Call implements LLM.
func (f *fallbackLLM) Call(ctx context.Context, messages []Message) (string, error) {
	var out string
	err := f.run(ctx, func(_ int, m LLM) error {
		var err error
		out, err = m.Call(ctx, messages)
		if err == nil && out == "" {
			err = ErrEmptyResponse
		}
		return err
	})
	return out, err
}

// CallWithTools implements ToolCallingLLM.
func (t fbTools) CallWithTools(ctx context.Context, messages []Message, tools []ToolSpec) (*ToolCallResponse, error) {
	var out *ToolCallResponse
	err := t.f.run(ctx, func(i int, m LLM) error {
		msgs := messages
		if i != 0 {
			msgs = fillToolCallIDs(messages)
		}
		var err error
		out, err = m.(ToolCallingLLM).CallWithTools(ctx, msgs, tools)
		if err == nil && out == nil {
			err = ErrEmptyResponse
		}
		return err
	})
	return out, err
}

// WebSearch implements WebSearcher.
func (w fbSearch) WebSearch(ctx context.Context, query string, max int) ([]SearchHit, error) {
	var out []SearchHit
	err := w.f.run(ctx, func(_ int, m LLM) error {
		var err error
		out, err = m.(WebSearcher).WebSearch(ctx, query, max)
		return err
	})
	return out, err
}

// fillToolCallIDs returns messages with an ID on every tool call and tool
// result that lacks one (D-L8). Providers such as Ollama do not assign IDs,
// but OpenAI and Anthropic reject a tool result without one, so a fallback
// in the middle of a tool loop needs them. IDs depend only on message
// positions, so they stay the same on every turn of the loop. messages is
// not modified; it is returned as is when nothing is missing.
func fillToolCallIDs(messages []Message) []Message {
	missing := false
	for _, m := range messages {
		if m.Role == RoleTool && m.ToolCallID == "" {
			missing = true
		}
		for _, tc := range m.ToolCalls {
			missing = missing || tc.ID == ""
		}
	}
	if !missing {
		return messages
	}
	out := slices.Clone(messages)
	type pending struct{ name, id string }
	var open []pending // calls of the last assistant turn not answered yet
	for i := range out {
		m := &out[i]
		if len(m.ToolCalls) > 0 {
			m.ToolCalls = slices.Clone(m.ToolCalls)
			open = open[:0]
			for j := range m.ToolCalls {
				tc := &m.ToolCalls[j]
				if tc.ID == "" {
					tc.ID = fmt.Sprintf("call_fb_%d_%d", i, j)
				}
				open = append(open, pending{tc.Function.Name, tc.ID})
			}
			continue
		}
		if m.Role != RoleTool || m.ToolCallID != "" {
			continue
		}
		// Match by tool name, else the first open call.
		k := slices.IndexFunc(open, func(p pending) bool { return p.name == m.ToolName })
		if k < 0 && len(open) > 0 {
			k = 0
		}
		if k >= 0 {
			m.ToolCallID = open[k].id
			open = slices.Delete(open, k, k+1)
		}
	}
	return out
}

// order returns the model indexes to try: those not cooling down in
// configured order, then the cooling ones.
func (f *fallbackLLM) order() []int {
	out := make([]int, 0, len(f.models))
	if f.cooldown <= 0 {
		for i := range f.models {
			out = append(out, i)
		}
		return out
	}
	now := f.now()
	f.mu.Lock()
	defer f.mu.Unlock()
	var cooling []int
	for i := range f.models {
		if now.Before(f.until[i]) {
			cooling = append(cooling, i)
		} else {
			out = append(out, i)
		}
	}
	return append(out, cooling...)
}

func (f *fallbackLLM) mark(i int, failed bool) {
	if f.cooldown <= 0 {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if failed {
		f.until[i] = f.now().Add(f.cooldown)
	} else {
		f.until[i] = time.Time{}
	}
}

// run tries the models in order with call until one succeeds.
func (f *fallbackLLM) run(ctx context.Context, call func(i int, m LLM) error) error {
	var attempts []FallbackAttempt
	order := f.order()
	for n, i := range order {
		m := f.models[i]
		err := call(i, m)
		if err == nil {
			f.mark(i, false)
			if i != 0 {
				reportServedBy(ctx, m.Model())
			}
			return nil
		}
		attempts = append(attempts, FallbackAttempt{Model: m.Model(), Err: err})
		if ctx.Err() != nil || !f.policy(err) {
			return fallbackResult(attempts)
		}
		f.mark(i, true)
		if n+1 < len(order) {
			emitFallback(ctx, m.Model(), f.models[order[n+1]].Model(), n+2, err)
		}
	}
	return fallbackResult(attempts)
}

func fallbackResult(attempts []FallbackAttempt) error {
	if len(attempts) == 1 {
		return attempts[0].Err
	}
	return &FallbackError{Attempts: attempts}
}

// CallStream implements StreamingLLM. A model is abandoned only while
// nothing has reached the caller: a setup error, an Err chunk or a bare
// close before the first content chunk. After that the stream is the
// model's, errors included.
func (s fbStream) CallStream(ctx context.Context, messages []Message) <-chan StreamChunk {
	f := s.f
	out := make(chan StreamChunk, DefaultStreamChanBuffer)
	send := func(c StreamChunk) bool {
		select {
		case out <- c:
			return true
		case <-ctx.Done():
			return false
		}
	}
	go func() {
		defer close(out)
		var attempts []FallbackAttempt
		order := f.order()
		for n, i := range order {
			m := f.models[i]
			ch := m.(StreamingLLM).CallStream(ctx, messages)
			first, ok := <-ch
			err := first.Err
			switch {
			case !ok && ctx.Err() == nil:
				err = ErrStreamIncomplete
			case !ok:
				err = ctx.Err()
			}
			if err == nil {
				f.mark(i, false)
				if i != 0 {
					reportServedBy(ctx, m.Model())
				}
				if !send(first) {
					return
				}
				for c := range ch {
					if !send(c) {
						return
					}
				}
				return
			}
			attempts = append(attempts, FallbackAttempt{Model: m.Model(), Err: err})
			if ctx.Err() != nil || !f.policy(err) {
				send(StreamChunk{Err: fallbackResult(attempts)})
				return
			}
			f.mark(i, true)
			if n+1 < len(order) {
				emitFallback(ctx, m.Model(), f.models[order[n+1]].Model(), n+2, err)
			}
		}
		send(StreamChunk{Err: fallbackResult(attempts)})
	}()
	return out
}

// fallbackReason classifies err for the llm_fallback event. It never
// includes provider text.
func fallbackReason(err error) string {
	var pe *ProviderError
	var ne net.Error
	switch {
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &ne) && ne.Timeout():
		return "timeout"
	case errors.Is(err, ErrEmptyResponse):
		return "empty response"
	case errors.Is(err, ErrStreamIncomplete):
		return "stream incomplete"
	case errors.As(err, &pe) && pe.StatusCode != 0:
		return "status " + strconv.Itoa(pe.StatusCode)
	case errors.As(err, &pe) && pe.Err != nil && pe.Message == "":
		return "network"
	case errors.As(err, &pe):
		return "provider error"
	}
	return "error"
}

// modelCallInfo describes the model call in progress, for events emitted
// below withModelCallEvents (llm_fallback, served_by).
type modelCallInfo struct {
	task, agent, purpose string
	iteration            int

	mu       sync.Mutex
	servedBy string
}

type modelCallKey struct{}

func modelCallFromCtx(ctx context.Context) *modelCallInfo {
	info, _ := ctx.Value(modelCallKey{}).(*modelCallInfo)
	return info
}

func reportServedBy(ctx context.Context, model string) {
	if info := modelCallFromCtx(ctx); info != nil {
		info.mu.Lock()
		info.servedBy = model
		info.mu.Unlock()
	}
}

func (i *modelCallInfo) served() string {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.servedBy
}

func emitFallback(ctx context.Context, from, to string, attempt int, err error) {
	ev := CrewEvent{
		Type: EventLLMFallback,
		Attrs: map[string]any{
			"from":    from,
			"to":      to,
			"attempt": attempt,
			"reason":  fallbackReason(err),
		},
	}
	if info := modelCallFromCtx(ctx); info != nil {
		ev.Task, ev.Agent, ev.Iteration = info.task, info.agent, info.iteration
		ev.Attrs["purpose"] = info.purpose
	}
	emitEvent(ctx, ev)
}
