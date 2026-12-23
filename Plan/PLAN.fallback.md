# Plan — LLM fallback (secondary provider when the first one fails)

> **Languages:** **English** (current) · [Português](PLAN.fallback.pt-BR.md)

> **Status:** **In progress** — target **v1.6.0**. Plan #81 (merged); PR 1 typed provider errors #82 (merged); PR 2 fallback wrapper open.
> **Decisions:** D-L1–D-L14 **confirmed** (2026-12-23, §9).
> **Related:** `llm.go` (`LLM`), `toolcall.go` (`ToolCallingLLM`), `stream.go` (`StreamingLLM`), `websearch.go` (`WebSearcher`), `invoke.go` (`hookedModelCall`, `withModelCallEvents`), `usage.go` (`ReportUsage`), `llm/*` providers, `redact.go`.
> **Upstream reference:** CrewAI Python has no documented fallback setting on `LLM` or `Crew` (checked 2026-12-23). Users write a wrapper that catches the provider exception and calls a second `LLM`, or use a LiteLLM `Router` with `fallbacks` (DataRobot ships a CrewAI helper built on it). This plan makes the wrapper part of the library.
> **Constraints:** zero external dependencies; **v1.x is additive** — no change to the `LLM` interface or to any exported signature, and provider error **messages stay the same**. Quality gates: coverage ≥ 90% on touched packages, race-clean, docs EN + pt-BR, CHANGELOG.

---

## 0. Why

An agent has one `LLM`. When that provider has an outage, rate-limits the
key (429), runs out of quota or times out, the call fails and so does the
task, the Kickoff and any flow step around it. Today the only way around
it is a hand-written wrapper, and that wrapper cannot do the parts that
need the core: keep native tool calling and streaming working, emit an
event that says a fallback happened, or tell a transient failure from a
bad request.

Goal: configure an ordered list of models — e.g. OpenAI first, Anthropic
second, a local Ollama last — and have each call move to the next one when
the current one fails with an error worth retrying elsewhere.

## 1. Baseline (code truth as of v1.5.0)

- `LLM` is `Call(ctx, messages) (string, error)` + `Model() string`. Extra
  abilities are optional interfaces found by type assertion:
  `ToolCallingLLM` (`toolcall.go`, `structured.go`, `invoke.go`),
  `StreamingLLM` (`stream.go`), `WebSearcher` (`websearch.go`).
- Every model call goes through `hookedModelCall` → `withModelCallEvents`
  (`invoke.go`): hooks run once, `llm_call_started` / `llm_call_completed`
  carry `model = LLM.Model()`, usage is collected per call from
  `ReportUsage` on ctx.
- **Provider errors are untyped.** Providers return `fmt.Errorf` strings:
  `openai: unexpected status 503`, `openai: API error: <message>` (the
  status is lost on that path), `openai: sending request: <net error>`.
  Anthropic and Ollama do the same; xAI and OrcaRouter wrap the OpenAI
  client. Nothing exposes the status code or `Retry-After`, so code cannot
  tell 429/503 from 400.
- No retries anywhere: a failed call returns its error to the executor.
- `Agent.LLM`, `Crew.ManagerLLM`, evaluators and memory all take an `LLM`
  value, so a wrapper that is itself an `LLM` works everywhere.

## 2. Goals

1. **Ordered fallback**: `NewFallbackLLM(primary, fallbacks...)` is an
   `LLM` that tries each model in order until one succeeds.
2. **Safe by default**: move on only for errors another provider can fix
   (outage, rate limit, quota, timeout, network); never on caller
   cancellation; not on requests that are invalid everywhere (400/422)
   unless the app asks.
3. **Same abilities**: the wrapper offers native tool calling, streaming
   and web search when its models do, so agents keep their mode.
4. **Visible**: an `llm_fallback` event and the model that answered on
   `llm_call_completed`; a typed error listing every attempt when all
   fail.
5. **Typed provider errors** (`*ProviderError`: provider, status, code,
   `Retry-After`) so apps and the policy can classify failures.

Non-goals: load balancing, hedged (parallel) requests, per-provider retry
loops with backoff (see D-L5), choosing a model by cost or latency.

## 3. Public API sketch (root package)

```go
// Typed provider errors (PR 1). Returned (wrapped) by every llm/* client.
// Error() keeps today's text, so logs and string checks do not change.
type ProviderError struct {
    Provider   string        // "openai", "anthropic", "ollama", "xai", "orcarouter"
    Model      string
    StatusCode int           // HTTP status; 0 when no response arrived
    Code       string        // provider error type/code when present ("rate_limit_error", "insufficient_quota")
    Message    string        // provider message, as in today's error text
    RetryAfter time.Duration // parsed Retry-After; 0 when absent
    Err        error         // underlying error (network, decoding), if any
}
func (e *ProviderError) Error() string
func (e *ProviderError) Unwrap() error

// Fallback (PR 2)
type FallbackOption func(*fallbackConfig)

// NewFallbackLLM returns an LLM that sends each call to primary and, when
// it fails with an error the policy accepts, to the next model in order.
// The result implements ToolCallingLLM / StreamingLLM / WebSearcher only
// when every model does (D-L2). Model() is primary.Model().
func NewFallbackLLM(primary LLM, fallbacks []LLM, opts ...FallbackOption) (LLM, error)

// WithFallbackPolicy replaces DefaultFallbackPolicy.
func WithFallbackPolicy(next func(err error) bool) FallbackOption
// WithFallbackCooldown skips a model for d after it failed with an error
// the policy accepted (D-L6). 0 (default) disables it.
func WithFallbackCooldown(d time.Duration) FallbackOption

// DefaultFallbackPolicy: true for network errors and timeouts (not the
// caller's ctx), status 0/401/403/404/408/409/425/429/5xx, empty or nil
// responses, ErrStreamIncomplete, and errors from custom LLMs that are not
// *ProviderError; false for context.Canceled / DeadlineExceeded of the
// caller, 400/413/422, ErrStreamResponseTooLarge, ErrBlocked, ErrPaused.
func DefaultFallbackPolicy(err error) bool

// When every model fails, the error is a *FallbackError; errors.Is / As see
// every attempt's error through Unwrap() []error.
type FallbackError struct{ Attempts []FallbackAttempt }
type FallbackAttempt struct {
    Model string
    Err   error
}
```

Usage:

```go
primary := openai.New("gpt-4o-mini")
backup  := anthropic.New("claude-haiku-4-5")
local   := ollama.New("llama3.1")

llm, err := crewai.NewFallbackLLM(primary, []crewai.LLM{backup, local},
    crewai.WithFallbackCooldown(30*time.Second))
agent := crewai.NewAgent("Researcher", goal, backstory, llm)
```

## 4. Behaviour

### 4.1 One call

1. Build the order: models not cooling down first, in configured order;
   cooling ones after them (so a call is never refused because all are
   cooling).
2. Call the model with the caller's ctx and the same messages (and tool
   specs). Each provider reports its own usage through `ReportUsage`.
3. Success → return. Error → if ctx is done, return `ctx.Err()` at once.
   If the policy says no, return that error unchanged. Otherwise emit
   `llm_fallback`, start the cooldown and try the next model.
4. All failed → `*FallbackError` with every attempt.

### 4.2 Abilities (D-L2)

The executor decides the mode by type assertion, so the wrapper must not
claim an ability one of its models lacks. `NewFallbackLLM` returns one of
eight small types (tool calling × streaming × web search), each embedding
the shared core, chosen from the intersection of the models' abilities.
An agent with `NativeToolCalling` and a fallback chain that includes a
model without `ToolCallingLLM` fails the same way it does today
(`ErrNativeToolsUnsupported`) — the docs say to keep chains homogeneous.

### 4.3 Streaming (D-L7)

`CallStream` moves to the next model only while nothing has been sent to
the caller: a setup error or an `Err` chunk before the first content chunk.
After the first content chunk, an error ends the stream as it does today
(switching then would repeat or mix text).

### 4.4 Tool calling across providers (D-L8)

A fallback in the middle of a native tool loop sends the conversation,
including earlier `ToolCalls` and their IDs, to another provider. Each
client already converts `Message.ToolCalls` to its wire format; PR 2 adds
an httptest replay (OpenAI-made IDs sent to the Anthropic and Ollama
clients and back) and normalises IDs only if a provider rejects foreign
ones.

### 4.5 Hooks, events and usage (D-L9–D-L11)

- Hooks run once per logical call (before the first attempt, after the
  last); `ModelCall.Model` is the primary's name. A fallback is not a new
  model call from the hooks' point of view.
- `llm_fallback` event: `from`, `to`, `attempt`, `reason` (a short class
  such as `status 503`, `timeout`, `network`; never the provider message).
- `llm_call_completed` gains attr `served_by` when the model that answered
  is not the primary (internal ctx reporter, like the usage collector).
- Usage: whatever each attempt reported is counted (a failed attempt that
  reported tokens was billed). Totals per task/agent/crew are unchanged in
  shape.

## 5. File changes (expected)

| File | Change |
|---|---|
| `errors.go` / `provider_error.go` (new) | `ProviderError`, `Retry-After` parsing helper |
| `llm/openai`, `llm/anthropic`, `llm/ollama` | Return `*ProviderError` on HTTP/API/network failures, same text; keep the status on the `API error` path |
| `llm/xai`, `llm/orcarouter` | Set `Provider` on errors from the wrapped OpenAI client |
| `llm_fallback.go` (new) | `NewFallbackLLM`, options, policy, the eight ability types, `FallbackError` |
| `invoke.go`, `event.go` | `EventLLMFallback`, `served_by` reporter |
| tests | per-provider status/`Retry-After` tests (httptest); fallback: order, policy, cooldown, ctx cancel, all-fail, abilities, streaming before/after first chunk, tool-call replay across providers, events, usage, race |
| docs | `docs/llms.md` "Fallback" (EN/PT), README, SECURITY, CHANGELOG; `examples/llm_fallback` (offline, mock) |

## 6. Security & safety

- **Data goes to another provider.** A fallback sends the same prompt,
  tool output and state to a second company. It is opt-in, there is no
  default chain, and the docs and SECURITY say so: only list providers you
  may send that data to.
- Events carry the model names and a redacted reason class, never the
  provider message or request body.
- Cancellation is never retried: a cancelled Kickoff stops at the current
  attempt.
- 400/422 are not retried by default, so a prompt that a provider rejects
  (including for policy reasons) is not silently resent to the next one.
- A `RetryAfter` hint is reported, not slept on (no hidden waits).

## 7. Tests & gates

Policy table (every status, net errors, ctx errors, custom errors). Order
and cooldown with a fake clock. Abilities: each of the eight combinations
asserts the right interfaces. Streaming: failure before and after the first
chunk. Tool-call replay across providers (httptest). Events and usage per
attempt. Race on concurrent calls sharing one wrapper (cooldown state).
Provider errors: `errors.As(err, &pe)` with the right status for 429, 500,
an API error body, and a dial failure, and `err.Error()` unchanged.
Coverage ≥ 90%.

## 8. Implementation order

| PR | Content |
|---|---|
| **PR 0** | This plan |
| **PR 1** | `ProviderError` in every provider (no behaviour change) |
| **PR 2** | `NewFallbackLLM`, policy, cooldown, abilities, streaming, events, tests |
| **PR 3** | Docs (EN/PT), `examples/llm_fallback`, SECURITY, CHANGELOG v1.6.0, release |

## 9. Decisions (confirmed 2026-12-23)

| ID | Decision | Proposal | Alternatives |
|---|---|---|---|
| **D-L1** | Shape | An `LLM` wrapper, `NewFallbackLLM(primary, fallbacks, opts...)` — works for agents, manager, evaluator, anywhere an `LLM` goes | An `Agent.FallbackLLMs` field (agents only; touches the executor) |
| **D-L2** | Abilities | Intersection of the models' abilities, one concrete type per combination (honest type assertions) | Always claim everything and fail at call time; or a hidden capability check in the executor (wrong for user code that asserts) |
| **D-L3** | Where | Root package `crewai` (needs the internal event and reporter) | `llm/fallback` subpackage (no events) |
| **D-L4** | Default policy | Fall back on network/timeouts, 401/403/404/408/409/425/429/5xx, empty responses, untyped custom-LLM errors; not on caller ctx, 400/413/422, oversized streams | Fall back on any error except ctx (resends bad requests); only on 429/5xx (no help when a key is revoked) |
| **D-L5** | Same-model retries | None in this release; `RetryAfter` is exposed for apps that want it | `WithFallbackRetries(n, backoff)` honouring `Retry-After` (hidden sleeps; more to test) |
| **D-L6** | Cooldown | Optional `WithFallbackCooldown(d)`, off by default; cooling models are tried last, never skipped outright | Always on with a fixed time; a full circuit breaker (half-open probes) |
| **D-L7** | Streaming | Fall back only before the first content chunk | Buffer the whole stream to allow fallback later (defeats streaming) |
| **D-L8** | Tool-call IDs across providers | Send as they are; normalise only if a provider rejects them (found by the replay test) | Always rewrite IDs per provider |
| **D-L9** | Hooks | Once per logical call; `ModelCall.Model` = primary | Hooks per attempt (a block on attempt 2 is confusing; double edits) |
| **D-L10** | Events | New `llm_fallback` + `served_by` attr on `llm_call_completed` | One `llm_call_*` pair per attempt (changes event counts apps rely on) |
| **D-L11** | Usage | Count every attempt's reported usage; no per-model split yet | Only the answering model's usage (under-reports billing) |
| **D-L12** | Typed errors | `*ProviderError` in all providers, `Error()` text unchanged | Classify by parsing error strings (fragile) |
| **D-L13** | Declarative crews | Not in this release; build the wrapper in Go and pass it in the `Build` maps | `"llm": ["primary", "backup"]` in the config now |
| **D-L14** | Version | v1.6.0, additive | Patch release (new API ⇒ minor) |

### 9.1 Implementation notes (PR 1)

- The constructors live in `internal/providererr` (`Wrap`, `API`, `RetryAfter`), so the root package does not import `net/http` and gains no helper API.
- `ProviderError.Err` is the client's error with its old text; `Error()` returns it, so messages are byte-for-byte the same.
- Errors inside a stream that started with 200 OK (error events, bad chunks, read failures) have `StatusCode` 0, so a policy cannot mistake them for a successful status.
- xAI and OrcaRouter report their own names through a new `openai.WithProviderName` option instead of rewriting errors (stream errors included).
- Not ProviderErrors: missing credentials, request encoding, an empty `choices` list. The fallback policy treats untyped errors as worth a fallback (D-L4).
- OrcaRouter already offers gateway-side fallback (`orcarouter.WithFallbackModels`); `NewFallbackLLM` also covers provider-level failures of the gateway itself.

### 9.2 Implementation notes (PR 2)

- **Tool call IDs (D-L8).** The replay test found the case the plan feared: Ollama assigns no IDs, and OpenAI and Anthropic reject a tool result without one. For every model but the primary, `CallWithTools` sends a copy of the history with missing IDs filled (`call_fb_<message>_<call>`, stable across turns; results matched by tool name, else the first open call). Provider-assigned IDs are sent as they are; the caller's messages are never modified.
- When the policy refuses an error after an earlier fallback, the result is a `*FallbackError` with the attempts so far; a single attempt returns its error unchanged.
- `ErrEmptyResponse` (exported, so custom policies can match it) replaces an empty `Call` text or a nil `CallWithTools` response.
- `llm_fallback` carries the call's task, agent, iteration and purpose through an internal ctx value set by `withModelCallEvents`, which also reads back `served_by`. A fallback LLM used outside a Kickoff emits the event without those fields.
- `DeadlineExceeded` is a fallback reason (an HTTP client timeout looks like one); the caller's own deadline is caught by the ctx check before the policy runs.
- `invoke_guard_test.go` allows `llm_fallback.go`: its calls happen inside the model call `invoke.go` already wrapped.

## 10. Documentation plan

- `docs/llms.md` (EN/PT): "Fallback" — chain, policy table, cooldown,
  abilities, streaming rule, events, the data-sharing warning.
- README (EN/PT): "What's new in v1.6.0", one line in the LLM section.
- SECURITY (EN/PT): fallback sends data to every listed provider.
- `examples/llm_fallback`: mock primary failing with 503, mock backup
  answering; prints the `llm_fallback` event. Offline.
- CHANGELOG (EN/PT).

## 11. Versioning & compatibility

Additive: new types, functions, options, an event type and an attribute.
Provider errors become `*ProviderError` with the same `Error()` text;
`errors.Is` on existing wrapped errors (e.g. `context.Canceled` inside a
network error) keeps working through `Unwrap`. Go 1.26+ unchanged.

## 12. Out of scope / later

- Load balancing or hedged requests across providers.
- Per-model usage and cost breakdown.
- Fallback lists in declarative crew files (D-L13).
- Same-model retries with backoff (D-L5).

## 13. Summary

One wrapper, `NewFallbackLLM`, gives any agent an ordered list of models:
a call moves to the next model on outages, rate limits, quota and network
errors, keeps tool calling and streaming working, and reports what
happened through events and a typed error — after a small, behaviour-free
PR that gives every provider a typed error.
