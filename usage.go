package crewai

import (
	"context"
	"maps"
	"sync"
)

// Usage is the token count a provider reported for one or more LLM calls
// (Plan/PLAN.usage.md). Fields the provider does not report stay 0. Counts
// come from the provider; crewai-go never estimates tokens client-side.
type Usage struct {
	// InputTokens is the prompt size the provider billed, including any
	// cached portion (CacheReadTokens is a subset of it).
	InputTokens int `json:"input_tokens,omitempty"`
	// OutputTokens is the completion size, including any reasoning portion
	// (ReasoningTokens is a subset of it).
	OutputTokens int `json:"output_tokens,omitempty"`
	// CacheReadTokens is the part of InputTokens served from the provider's
	// prompt cache (OpenAI cached_tokens, Anthropic cache_read_input_tokens).
	CacheReadTokens int `json:"cache_read_tokens,omitempty"`
	// CacheWriteTokens is prompt-cache creation billed on top of
	// InputTokens (Anthropic cache_creation_input_tokens).
	CacheWriteTokens int `json:"cache_write_tokens,omitempty"`
	// ReasoningTokens is the part of OutputTokens spent on hidden reasoning
	// (OpenAI completion_tokens_details.reasoning_tokens).
	ReasoningTokens int `json:"reasoning_tokens,omitempty"`
	// Requests counts the LLM calls that reported usage. ReportUsage sets
	// it to 1 when a provider leaves it 0.
	Requests int `json:"requests,omitempty"`
}

// TotalTokens returns InputTokens + OutputTokens, matching each provider's
// own "total" (D-U3). CacheWriteTokens is reported separately because
// Anthropic bills it on top of the input; add it yourself when pricing.
func (u Usage) TotalTokens() int { return u.InputTokens + u.OutputTokens }

// IsZero reports whether no field is set.
func (u Usage) IsZero() bool { return u == Usage{} }

// Add sums o into u field by field.
func (u *Usage) Add(o Usage) {
	u.InputTokens += o.InputTokens
	u.OutputTokens += o.OutputTokens
	u.CacheReadTokens += o.CacheReadTokens
	u.CacheWriteTokens += o.CacheWriteTokens
	u.ReasoningTokens += o.ReasoningTokens
	u.Requests += o.Requests
}

// UsageCollector accumulates the Usage reported on a context. The zero value
// is ready to use. Safe for concurrent use: Async waves and parallel stages
// report into the same collector.
type UsageCollector struct {
	mu    sync.Mutex
	total Usage
	// byAgent is non-nil only for collectors created by the core with
	// per-agent tracking (the Kickoff collector).
	byAgent map[string]Usage
}

// Total returns the usage accumulated so far.
func (c *UsageCollector) Total() Usage {
	if c == nil {
		return Usage{}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.total
}

func newAgentUsageCollector() *UsageCollector {
	return &UsageCollector{byAgent: map[string]Usage{}}
}

func (c *UsageCollector) add(u Usage, agent string) {
	c.mu.Lock()
	c.total.Add(u)
	if c.byAgent != nil {
		a := c.byAgent[agent]
		a.Add(u)
		c.byAgent[agent] = a
	}
	c.mu.Unlock()
}

// agentTotals returns a copy of the per-agent totals, or nil when nothing
// was reported.
func (c *UsageCollector) agentTotals() map[string]Usage {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.byAgent) == 0 {
		return nil
	}
	return maps.Clone(c.byAgent)
}

// usageNode links the collectors attached to a context, innermost first.
type usageNode struct {
	c      *UsageCollector
	parent *usageNode
}

type usageKey struct{}

// ContextWithUsage attaches c to ctx. Collectors nest: a ReportUsage on the
// returned context (or any child of it) reaches c and every collector
// attached further up the chain (call → task → crew → app). Kickoff and
// Flow.Run attach their own collectors; attach one yourself to observe
// usage outside them, or across several kickoffs. A nil c returns ctx.
func ContextWithUsage(ctx context.Context, c *UsageCollector) context.Context {
	if c == nil {
		return ctx
	}
	parent, _ := ctx.Value(usageKey{}).(*usageNode)
	return context.WithValue(ctx, usageKey{}, &usageNode{c: c, parent: parent})
}

// ReportUsage records u against every UsageCollector attached to ctx. LLM
// implementations call it once per completed request, after decoding the
// provider's response, with the ctx they received; that is the whole
// contract (D-U1). Wrappers that forward ctx need no change. It is a no-op
// when no collector is attached or u is zero. Safe for concurrent use.
//
// The agent role on ctx (ContextWithAgentRole) attributes the tokens in
// CrewOutput.UsageByAgent.
func ReportUsage(ctx context.Context, u Usage) {
	if ctx == nil || u.IsZero() {
		return
	}
	node, _ := ctx.Value(usageKey{}).(*usageNode)
	if node == nil {
		return
	}
	if u.Requests == 0 {
		u.Requests = 1
	}
	agent := agentRoleFromCtx(ctx)
	for n := node; n != nil; n = n.parent {
		if n.c != nil {
			n.c.add(u, agent)
		}
	}
}

// usageAttrs writes the non-zero fields of u into attrs (D-U5).
func usageAttrs(attrs map[string]any, u Usage) {
	if u.IsZero() || attrs == nil {
		return
	}
	set := func(k string, v int) {
		if v != 0 {
			attrs[k] = v
		}
	}
	set("input_tokens", u.InputTokens)
	set("output_tokens", u.OutputTokens)
	set("cache_read_tokens", u.CacheReadTokens)
	set("cache_write_tokens", u.CacheWriteTokens)
	set("reasoning_tokens", u.ReasoningTokens)
}
