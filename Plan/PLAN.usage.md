# Plan — Token usage accounting

> **Languages:** **English** (current) · [Português](PLAN.usage.pt-BR.md)

> **Status:** **Shipped in v1.2.0** (2026-12-04): PR 1 core #61, PR 2 providers #62, PR 3 streaming #63, PR 4 docs + release. Open spike (§9.2: gateways accepting `stream_options`) is covered by the `WithStreamUsage(false)` opt-out.
> **Decisions:** D-U1–D-U10 proposed (§9) — confirm before Phase 1 code.
> **Related:** `llm.go` (`LLM`), `stream.go` (`ContextWithStream` pattern, D-S3), `event.go` (`EventLLMCallCompleted`), `executor.go` / `structured.go` / `loop.go` / `toolcall.go` / `crew.go` (call sites), `trace.go` (`TaskTraceRecord`), providers under `llm/*`.
> **Upstream reference:** CrewAI Python exposes `token_usage` / `usage_metrics` on agent and crew results, aggregated across all LLM calls including Anthropic cache tokens (releases 1.15.x, 2026).
> **Constraints:** zero external dependencies; **v1.x is additive** — no change to `LLM`, `ToolCallingLLM`, `StreamingLLM` or any exported signature. Quality gates: coverage ≥ 90% on touched packages, race-clean, docs EN + pt-BR, CHANGELOG.

---

## 0. Why

| Capability | Today (v1.1.0) | Gap |
|---|---|---|
| **Cost visibility** | None. No type, field or event carries token counts. | Apps cannot budget, alert or bill per crew/task/agent. |
| **Providers** | OpenAI, Anthropic and Ollama all receive `usage` (or `prompt_eval_count` / `eval_count`) on the wire and drop it — their response structs do not even decode it. | The data is free; we throw it away. |
| **Parity** | CrewAI Python has had `usage_metrics` for a long time. | Most visible feature gap for users coming from Python. |

**Non-goals (this plan):**
- Changing `LLM.Call`'s signature or adding methods to existing interfaces.
- Pricing / currency conversion (model price tables go stale; apps own them — D-U8).
- Budget enforcement (abort when a limit is hit). Possible follow-up built on this plan (§13).
- Client-side token estimation (tokenizers are model-specific and would need dependencies). We report what the provider reports.
- OpenTelemetry export (out of core, as before).

---

## 1. Baseline (code truth as of v1.1.0)

### 1.1 Interfaces

```go
type LLM interface {
    Call(ctx context.Context, messages []Message) (string, error)
    Model() string
}
// ToolCallingLLM.CallWithTools(...) (*ToolCallResponse, error)
// StreamingLLM.CallStream(...) <-chan StreamChunk
// WebSearcher.WebSearch(...) ([]SearchHit, error)
```

No return value has room for usage, and changing any of them breaks v1.

### 1.2 Where the core calls an LLM

More than 15 call sites, not all behind one helper:

| File | Calls | Through an event wrapper? |
|---|---|---|
| `executor.go` | `callLLMTextEvent`, `callLLMPlainEvent` | Yes (`llm_call_*`) |
| `toolcall.go` | `CallWithTools` (native loop), `callLLMTextEvent` | Partly |
| `structured.go` | `a.LLM.Call` (ReAct structured), `CallWithTools` (emit_result), `callLLMPlainEvent` | Partly |
| `loop.go` | `a.LLM.Call` (agentic loop), evaluator `Call` + repair | **No** |
| `crew.go` | hierarchical manager `manager.LLM.Call` | **No** |
| `stream.go` | `CallStream` / `Call` fallback | via `callLLMText` |

Any design that hooks only the event wrappers misses the loop, the evaluator and the manager.

### 1.3 Providers on the wire

| Provider | Non-stream | Stream |
|---|---|---|
| OpenAI-compatible (`llm/openai`; `xai`, `orcarouter` delegate) | `usage.{prompt_tokens, completion_tokens, total_tokens}`, `prompt_tokens_details.cached_tokens`, `completion_tokens_details.reasoning_tokens` | Only with `stream_options: {"include_usage": true}` → final chunk with empty `choices` and `usage` |
| Anthropic (`llm/anthropic`) | `usage.{input_tokens, output_tokens, cache_creation_input_tokens, cache_read_input_tokens}` | `message_start.message.usage` (input) + `message_delta.usage` (output, cumulative) |
| Ollama (`llm/ollama`) | `prompt_eval_count`, `eval_count` | Same fields on the final `done: true` object |
| Mock (`llm/mock`) | — | — (gets a configurable usage for tests) |

`stream_options` is already a reserved key in `WithExtraBody`, so setting it from the client is consistent.

---

## 2. Goals

1. Every token the provider reports for a call made inside `Kickoff` (or `Flow.Run`) is counted, whatever the call site.
2. Totals per **task**, per **agent** and per **crew** on the existing output types.
3. Per-call usage on the `llm_call_completed` event.
4. Third-party `LLM` implementations can report usage with one function call, without implementing a new interface.
5. Zero cost when nothing reads usage: no extra allocation on the hot path beyond one context lookup.

---

## 3. Public API sketch (root package)

### 3.1 Types

```go
// Usage is the token count a provider reported for one or more LLM calls.
// Fields the provider does not report stay 0.
type Usage struct {
    InputTokens       int `json:"input_tokens,omitempty"`
    OutputTokens      int `json:"output_tokens,omitempty"`
    CacheReadTokens   int `json:"cache_read_tokens,omitempty"`   // subset of InputTokens (OpenAI cached_tokens, Anthropic cache_read)
    CacheWriteTokens  int `json:"cache_write_tokens,omitempty"`  // Anthropic cache_creation_input_tokens
    ReasoningTokens   int `json:"reasoning_tokens,omitempty"`    // subset of OutputTokens (OpenAI reasoning)
    Requests          int `json:"requests,omitempty"`            // LLM calls that reported usage
}

func (u Usage) TotalTokens() int    // InputTokens + OutputTokens (+ CacheWriteTokens, see D-U3)
func (u *Usage) Add(o Usage)        // field-wise sum
func (u Usage) IsZero() bool
```

### 3.2 Reporting (providers and custom LLMs) — D-U1

```go
// ReportUsage records u against every usage collector attached to ctx.
// Providers call it once per completed request, after decoding the
// response. It is a no-op when no collector is attached. Safe for
// concurrent use.
func ReportUsage(ctx context.Context, u Usage)
```

This is the whole contract for implementers: **pass the `ctx` you were given and call `ReportUsage`**. Wrappers that delegate (`xai`, `orcarouter`, user decorators) need no change, because they already forward `ctx`.

### 3.3 Collecting (apps and the core) — D-U2

```go
// UsageCollector accumulates Usage. The zero value is ready to use.
// Safe for concurrent use.
type UsageCollector struct { /* mu sync.Mutex; total Usage */ }

func (c *UsageCollector) Total() Usage

// ContextWithUsage attaches c to ctx. Collectors nest: a report reaches
// every collector on the chain (call → task → crew → app).
func ContextWithUsage(ctx context.Context, c *UsageCollector) context.Context
```

Apps outside `Kickoff` (direct `llm.Call`, `Flow` steps that call an LLM themselves) attach their own collector. Inside `Kickoff` the core attaches collectors automatically (§4).

### 3.4 Results — D-U4

```go
type TaskOutput struct {
    // ... existing fields ...
    Usage Usage // tokens of every LLM call made for this task (incl. retries, repairs, guardrail evaluator)
}

type CrewOutput struct {
    // ... existing fields ...
    Usage        Usage            // whole Kickoff, incl. the hierarchical manager and failed tasks' calls
    UsageByAgent map[string]Usage // keyed by Agent.Role; manager under its role
}
```

Adding fields to exported structs is additive under the v1 contract (callers using keyed literals are unaffected).

### 3.5 Events — D-U5

`EventLLMCallCompleted` gains usage in `Attrs` (no new struct field):

```go
Attrs: {"input_tokens": 812, "output_tokens": 95, "cache_read_tokens": 512}
```

Only non-zero fields are set. Usage numbers are metadata, not bodies, so they are always on (unlike `WithTraceBodies`).

---

## 4. Core integration

### 4.1 Collector chain

```
app ctx ──(optional app collector)
  └─ Kickoff: crew collector            → CrewOutput.Usage
       ├─ per agent collector (map)     → CrewOutput.UsageByAgent
       └─ per task collector            → TaskOutput.Usage
            └─ per call collector       → llm_call_completed Attrs (event wrappers only)
```

`ReportUsage` walks the chain on `ctx` and adds `u` to each collector. Each collector holds a mutex; reports are rare (one per request), so contention is negligible even with Async waves.

### 4.2 Where collectors are attached

| Point | Collector |
|---|---|
| `Kickoff` entry | crew |
| task execution entry (sequential, staged, async waves, hierarchical delegation) | task + agent |
| hierarchical manager call | agent (manager role), no task |
| `callLLMTextEvent` / `callLLMPlainEvent` | per call (for the event only) |

Because the task collector sits on `ctx`, the non-wrapped call sites in `loop.go`, `structured.go` and `crew.go` are counted automatically. No call site needs editing for totals; only the event wrappers change, to read the per-call collector.

### 4.3 Failure and retry semantics — D-U6

- Usage is counted when the provider reports it, **even if the call later fails** (parse error, guardrail rejection, repair). Tokens were billed.
- A failed task still contributes to `CrewOutput.Usage` and `UsageByAgent`, but has no `TaskOutput` (unchanged behavior), so its usage is only visible in the crew totals and events.
- HTTP errors with no usage body report nothing.

### 4.4 Streaming — D-U7

- `llm/openai`: `CallStream` sends `stream_options: {"include_usage": true}` and reports the final usage chunk. Gateways that reject the field: covered by an opt-out option (`WithStreamUsage(false)`), default on.
- `llm/anthropic`: combine `message_start` input usage with the last `message_delta` output usage; report once at `message_stop`.
- `llm/ollama`: report from the `done: true` object.
- Report happens **before** the terminal `Done` chunk is sent, so a caller that stops reading at `Done` still sees the totals.
- Cancelled or incomplete streams: report whatever usage was received (may be zero).

### 4.5 Other consumers

- **Trace export:** `TaskTraceRecord` gains `Usage *Usage \`json:"usage,omitempty"\``.
- **WebSearch:** OpenAI / Anthropic web search calls report usage too (they invoke the model). Ollama's pure search endpoint reports nothing.
- **Embeddings:** `EmbeddingFunc` is app-provided; the core does not count it. Apps can call `ReportUsage` inside their embedder (documented).
- **Flow:** `FlowResult` gains `Usage Usage` (collector attached in `Run`; crews kicked off from steps nest automatically).

---

## 5. Provider implementation notes

| Provider | Change |
|---|---|
| `llm/openai` | Decode `usage` in `chatResponse` and `webSearchChatResponse`; map `cached_tokens` → `CacheReadTokens`, `reasoning_tokens` → `ReasoningTokens`; stream: `include_usage` + final chunk. |
| `llm/anthropic` | Decode `usage` in `messagesResponse` and web search; stream events as in §4.4. |
| `llm/ollama` | Decode `prompt_eval_count` / `eval_count`. |
| `llm/xai`, `llm/orcarouter` | No change (delegate with `ctx`); tests only. |
| `llm/mock` | `Usage` field (the mock is configured by fields): reports a fixed usage per call (for core tests). |

All decoding is tolerant: missing or `null` fields mean 0, never an error.

---

## 6. File changes (expected)

| File | Change |
|---|---|
| `usage.go` (new) | `Usage`, `UsageCollector`, `ContextWithUsage`, `ReportUsage` |
| `crew.go` | `CrewOutput.Usage` / `UsageByAgent`, `TaskOutput.Usage`; attach collectors at Kickoff, task entry, manager call |
| `executor.go` | per-call collector + event `Attrs` |
| `flow.go` | `FlowResult.Usage` |
| `trace.go` | `TaskTraceRecord.Usage` |
| `llm/openai/*.go`, `llm/anthropic/*.go`, `llm/ollama/*.go`, `llm/mock/mock.go` | decode + report |
| `docs/llms.md`, `docs/crews.md` (+ pt-BR), `README*.md`, `CHANGELOG*.md`, `doc.go` | docs |
| `examples/usage` (new) | mock-based, offline example printing per-task and crew totals |

---

## 7. Security & safety

- Usage carries no prompt or output content, so it is safe in events and traces by default.
- `ReportUsage` must never panic on a nil or foreign context value; a malformed collector type on `ctx` is ignored.
- No new network fields except `stream_options.include_usage` on OpenAI streams (opt-out available).

---

## 8. Tests & gates

### 8.1 Unit / hermetic
- `Usage.Add` / `TotalTokens` / `IsZero`; collector concurrency (`-race`, 100 goroutines).
- Nesting: one report reaches call, task, agent and crew collectors exactly once.
- Each provider: fixture responses with full, partial and missing usage (non-stream and stream). Anthropic cache fields; OpenAI cached and reasoning tokens; Ollama counts.
- Core paths with the mock `Usage` field: sequential, staged, async waves, hierarchical (manager counted under its role), ReAct, native tools, structured output with repair, agentic loop with evaluator, guardrail retry, failed task.
- Event `Attrs` present only when usage is non-zero.
- No collector attached: zero allocations added on the `Call` path (benchmark).

### 8.2 Quality gates (every PR)
gofmt, vet, `test -race`, coverage ≥ 90% on touched packages, govulncheck clean, docs EN + pt-BR.

### 8.3 Acceptance
A crew mixing ReAct, native tools, structured output and the agentic loop reports `CrewOutput.Usage` equal to the sum of the mock's per-call usage, and each `TaskOutput.Usage` equals the calls made for that task.

---

## 9. Decisions

### 9.1 Proposed (confirm before Phase 1)

| ID | Topic | Options | Proposal |
|---|---|---|---|
| **D-U1** | How providers report | (A) context sink `ReportUsage(ctx, u)` (B) optional interface `UsageLLM` returning usage per call (C) `LastUsage()` method on the client | **A** — no interface change, survives wrappers, concurrency-safe. (C) is racy under Async waves; (B) needs a parallel method for every call style. |
| **D-U2** | Collector shape | (A) concrete `*UsageCollector` (B) interface `UsageSink` | **A** — simplest; an app needing custom handling reads `Total()` or listens to events. |
| **D-U3** | `TotalTokens` and cache | (A) input + output (B) input + output + cache write | **A**, with `CacheReadTokens` documented as a subset of input and `CacheWriteTokens` reported separately (Anthropic bills it on top). Matches each provider's own "total". |
| **D-U4** | Agent key | (A) `Agent.Role` (B) pointer identity (C) new `Agent.ID` | **A** — roles are already the human key in events and outputs; duplicates aggregate (documented). |
| **D-U5** | Event shape | (A) `Attrs` keys (B) new `CrewEvent.Usage` field | **A** — keeps `CrewEvent` stable; JSON stays flat. |
| **D-U6** | Failed calls | (A) count what the provider reported (B) count only successful outputs | **A** — reflects billing. |
| **D-U7** | OpenAI stream usage | (A) on by default + opt-out (B) off by default | **A** — otherwise streaming crews show zero usage; opt-out for gateways that reject `stream_options`. |
| **D-U8** | Cost / pricing | (A) out of core (B) price table in core | **A** — prices change; apps multiply `Usage` by their own table. |
| **D-U9** | Flow totals | (A) `FlowResult.Usage` (B) none | **A** — cheap, same collector. |
| **D-U10** | Trace export | (A) `TaskTraceRecord.Usage` always (B) only with bodies | **A** — metadata, not bodies. |

### 9.2 Open (spike during Phase 1)
- Do all OpenAI-compatible gateways we document (OrcaRouter, Groq, Ollama `/v1`) accept `stream_options`? Determines whether D-U7's default stays on.
- Anthropic streams via OrcaRouter: same `message_delta.usage` shape?

---

## 10. Implementation order

1. **PR 1 — core:** `usage.go`, collectors on Kickoff / task / manager / call, output fields, event `Attrs`, trace, flow, mock `Usage` field; core tests.
2. **PR 2 — providers non-stream:** OpenAI, Anthropic, Ollama (+ web search).
3. **PR 3 — providers stream:** `include_usage`, Anthropic stream events, Ollama final object; `WithStreamUsage`.
4. **PR 4 — docs & release:** guides EN + pt-BR, `examples/usage`, CHANGELOG, README "What's new", cut **v1.2.0**.

Each PR is independently releasable: PR 1 alone already works for custom LLMs calling `ReportUsage`.

---

## 11. Documentation plan

- `docs/llms.md`: "Token usage" section — reading totals, `ReportUsage` for custom LLMs, provider support table, streaming notes and opt-out.
- `docs/crews.md`: `CrewOutput.Usage` / `UsageByAgent`, `TaskOutput.Usage`, failure semantics.
- `docs/concurrency.md`: collectors are concurrency-safe; Async waves aggregate correctly.
- pt-BR mirrors of all of the above.

---

## 12. Versioning & compatibility

Additive only: new types, functions, struct fields, an event attribute and a provider option. No signature or default changes, except that OpenAI streaming requests start sending `stream_options.include_usage` (D-U7) — a wire addition with an opt-out, called out in the CHANGELOG. Ships as **v1.2.0**.

---

## 13. Out of scope / later

- **Budgets:** `Crew.MaxTokens` / per-task limits that cancel the context when exceeded (built on the same collector chain).
- Cost helpers with app-supplied price tables.
- Per-tool attribution (which tool call caused which LLM tokens).
- Usage for MCP servers that call LLMs internally (not observable from here).

---

## 14. Summary

Providers already receive token counts and drop them. This plan adds a context-based reporting channel (`ReportUsage`) that every provider and custom LLM can use without any interface change, collectors that the core attaches per call, task, agent and crew, and the results on `TaskOutput`, `CrewOutput`, `FlowResult`, events and traces. It fits the v1 additive contract and ships as v1.2.0 in four small PRs.
