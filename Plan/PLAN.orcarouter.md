# Plan — OrcaRouter Provider (`llm/orcarouter`)

> **Languages:** **English** (current) · [Português](PLAN.orcarouter.pt-BR.md)

> **Status:** Implemented (unreleased)
> **Scope:** Add OrcaRouter (https://www.orcarouter.ai) as a first-class
> provider option, as a thin wrapper over `llm/openai` (the same pattern as
> `llm/xai`), plus two small additive hooks in `llm/openai` (static headers and
> gateway `extra_body` fields). Zero new dependencies.

---

## 1. Why OrcaRouter

OrcaRouter is an OpenAI-compatible AI gateway: one key and one base URL in
front of 200+ models (OpenAI, Anthropic, Google, DeepSeek, Qwen, Z.AI, …),
with **zero token markup**, automatic routing (`orcarouter/auto`), fallback
chains, session affinity, and optional privacy/security controls.

For crewai-go it means users can run the same agents against many vendors
without changing code, and can opt into model auto-selection or a fallback
chain with two extra options.

### 1.1 Verified provider facts

| Item | Value |
|---|---|
| OpenAI-compatible base URL | `https://api.orcarouter.ai/v1` |
| Chat endpoint | `POST /chat/completions` (standard OpenAI shape) |
| Anthropic-protocol base URL | `https://api.orcarouter.ai/v1` (`POST /v1/messages`; the client appends `/messages`) |
| Auth | `Authorization: Bearer sk-orca-...` |
| API key prefix | `sk-orca-` |
| Model naming | `vendor/model` (e.g. `anthropic/claude-opus-4.8`, `openai/gpt-6.2-sol`) |
| Auto routing | `orcarouter/auto` |
| Fallback chain | `extra_body.models` (max 5) + `extra_body.route: "fallback"` |
| Session affinity | header `X-OrcaRouter-Session-Id` |
| Response metadata | `X-Orca-*` headers (resolved model, fallback level/model, session tier) |
| Streaming | SSE on Chat Completions (fallback only before the first byte) |
| Tool calling | OpenAI `tools` / `tool_calls` wire format |
| Web search | `web_search_options` (search-capable models) |
| Structured output | `response_format` (JSON schema) — out of scope for this plan |

Sources: <https://docs.orcarouter.ai/integrations/overview>,
<https://docs.orcarouter.ai/routing/model-fallbacks>,
<https://docs.orcarouter.ai/routing/session-affinity>,
<https://docs.orcarouter.ai/compatibility/openai-sdk>.

---

## 2. Goals and Constraints

### 2.1 Goals

1. `llm/orcarouter` package with `New(model)` and `NewAuto()`, defaulting to
   `ORCAROUTER_API_KEY` and `https://api.orcarouter.ai/v1`.
2. Implement `LLM`, `ToolCallingLLM`, `StreamingLLM` and `WebSearcher` by
   delegating to `llm/openai` (no duplicated HTTP code).
3. Typed helpers for the OrcaRouter-specific knobs that are useful to agents:
   session affinity (`WithSessionID`) and fallback chains
   (`WithFallbackModels`).
4. Reuse every safety property of the OpenAI client: response size cap,
   no error-body echo, context on all I/O, injectable `*http.Client`.
5. Hermetic tests (`httptest`), bilingual docs, example, changelog.

### 2.2 Constraints (must be preserved)

| Constraint | Enforcement |
|---|---|
| Zero external dependencies | `go.mod` unchanged. |
| LLM-agnostic core | Only a new `llm/*` subpackage; no core changes. |
| English comments, no accents | Godoc, errors, identifiers. |
| Hermetic tests | `httptest.NewServer`; no real network. |
| Functional options | Same style as `llm/openai` / `llm/xai`. |
| Backward compatibility | `llm/openai` additions are additive; existing requests are byte-identical when the new options are unused. |
| Credential safety | Never echo response bodies; static headers cannot override `Authorization`. |
| Bilingual docs | `README`, `docs/llms.md`, `PLAN` in EN + PT. |

### 2.3 Non-goals (v1)

- Images / video / TTS / audio endpoints.
- OpenAI Responses API and Gemini native protocol.
- Fetching the model catalog (`GET /v1/models`).
- Routing DSL, named routers, guardrails, firewall, BYOK administration.
- Response-header observability (`X-Orca-*` into `Trace`/events) — see open
  decisions.

---

## 3. Design

### 3.1 Shape

Mirror `llm/xai`: a `Client` struct wrapping `*openai.Client`, exposing only
the OrcaRouter-specific defaults and options, delegating every call.

```
llm/orcarouter  ──delegates──▶  llm/openai  ──HTTP──▶  api.orcarouter.ai/v1
```

### 3.2 Additive hooks in `llm/openai`

Two gateway-generic capabilities are missing from the OpenAI client today:

```go
// WithHeader sets a static HTTP header sent with every request. The
// Authorization header cannot be overridden (ignored).
func WithHeader(key, value string) Option

// WithHeaders merges static HTTP headers sent with every request.
func WithHeaders(headers map[string]string) Option

// WithExtraBody merges gateway-specific fields into the JSON request body.
// Core protocol keys (model, messages, temperature, tools, stream, and
// their variants) are reserved and silently ignored in extras.
func WithExtraBody(fields map[string]any) Option
```

Implementation notes:

- Headers are applied **after** `Content-Type` and `Authorization`, and a
  case-insensitive check drops any `Authorization` override.
- `WithExtraBody` merges by marshaling the typed request to JSON, decoding into
  `map[string]any`, merging extras (reserved keys skipped), then re-marshaling.
  A shared helper `encodeRequest(payload any, extra map[string]any)` keeps the
  four call sites (Call, CallWithTools, CallStream, WebSearch) consistent.
- When no headers/extras are configured, the fast path is unchanged (no
  marshal→map round-trip) to keep existing behavior and allocations stable.

OrcaRouter expects the fallback chain **nested** under a top-level `extra_body`
object (OpenAPI `OrcaExtraBody`), so the wrapper passes
`WithExtraBody(map[string]any{"extra_body": ...})` instead of flattening
`models`/`route` at the root.

These hooks are useful beyond OrcaRouter (OpenRouter's `HTTP-Referer`/`X-Title`,
Azure `api-version`, LiteLLM metadata), so they belong in `llm/openai`.

### 3.3 `llm/orcarouter` API

```go
// Package orcarouter implements crewai.LLM for OrcaRouter, an
// OpenAI-compatible AI gateway (https://www.orcarouter.ai).
package orcarouter

const (
    // DefaultBaseURL is the OpenAI-compatible OrcaRouter endpoint.
    DefaultBaseURL = "https://api.orcarouter.ai/v1"

    // AutoModel lets OrcaRouter pick a model per request.
    AutoModel = "orcarouter/auto"
)

type Client struct {
    inner *openai.Client
}

// New creates a client for a vendor/model id (e.g. "anthropic/claude-opus-4.8").
// If no key is passed, ORCAROUTER_API_KEY is used.
func New(model string, opts ...Option) *Client

// NewAuto is New(orcarouter.AutoModel, opts...).
func NewAuto(opts ...Option) *Client

// Options
func WithAPIKey(key string) Option
func WithBaseURL(url string) Option
func WithTemperature(t float64) Option
func WithHTTPClient(h *http.Client) Option
func WithHeaders(headers map[string]string) Option
func WithSessionID(id string) Option                 // X-OrcaRouter-Session-Id
func WithFallbackModels(models ...string) Option     // extra_body.models + route=fallback

// Delegation
func (c *Client) Call(ctx, messages) (string, error)
func (c *Client) CallWithTools(ctx, messages, tools) (*crewai.ToolCallResponse, error)
func (c *Client) CallStream(ctx, messages) <-chan crewai.StreamChunk
func (c *Client) WebSearch(ctx, query string, max int) ([]crewai.SearchHit, error)
func (c *Client) Model() string
```

Compile-time assertions:

```go
var (
    _ crewai.LLM            = (*Client)(nil)
    _ crewai.ToolCallingLLM = (*Client)(nil)
    _ crewai.StreamingLLM   = (*Client)(nil)
    _ crewai.WebSearcher    = (*Client)(nil)
)
```

### 3.4 Anthropic protocol (documented path, no new package)

Claude models can already be reached through `llm/anthropic` by pointing the
base URL at OrcaRouter (the client appends `/messages`):

```go
llm := anthropic.New("anthropic/claude-opus-4.8",
    anthropic.WithBaseURL("https://api.orcarouter.ai/v1"),
    anthropic.WithAPIKey(os.Getenv("ORCAROUTER_API_KEY")))
```

v1 documents this; a dedicated `NewAnthropic` constructor inside
`llm/orcarouter` is deferred (open decision O-4) to avoid two clients in one
package with different wire protocols.

### 3.5 Usage

```go
// Auto-routed, with a fallback chain and session affinity.
llm := orcarouter.NewAuto(
    orcarouter.WithFallbackModels(
        "openai/gpt-6.2-sol",
        "anthropic/claude-opus-4.8",
        "google/gemini-4-carbon",
    ),
    orcarouter.WithSessionID("crew-42"),
)

agent := crewai.NewAgent("Researcher", "Find the answer", "Be precise", llm)
```

Request body produced (excerpt):

```json
{
  "model": "orcarouter/auto",
  "messages": [ ... ],
  "temperature": 0.7,
  "extra_body": {
    "models": ["openai/gpt-6.2-sol", "anthropic/claude-opus-4.8", "google/gemini-4-carbon"],
    "route": "fallback"
  }
}
```

Header: `X-OrcaRouter-Session-Id: crew-42`.

### 3.6 Mapping table

| crewai-go | OrcaRouter |
|---|---|
| `orcarouter.New("openai/gpt-6.2-sol")` | `model: "openai/gpt-6.2-sol"` |
| `orcarouter.NewAuto()` | `model: "orcarouter/auto"` |
| `WithFallbackModels(a,b,c)` | `extra_body.models`, `extra_body.route="fallback"` (≤5, extra ignored) |
| `WithSessionID(id)` | `X-OrcaRouter-Session-Id: id` |
| `WithHeaders(...)` | arbitrary headers (Authorization protected) |
| `CallWithTools` | `tools` / `tool_calls` (unchanged OpenAI shape) |
| `CallStream` | `stream:true` + SSE (`choices[].delta.content`) |
| `WebSearch` | `web_search_options` (requires a search-capable model) |

### 3.7 Error handling and security

- Missing credentials → `orcarouter: missing credentials (set ORCAROUTER_API_KEY, use WithAPIKey)`.
- Delegated errors keep the `openai:` prefix; the OrcaRouter wrapper does not
  re-wrap them (so `errors.Is`/string matching stays stable).
- Never echo the response body on non-200 (inherited from `llm/openai`).
- Cap response reads with `crewai.MaxProviderResponseBytes` (inherited).
- `WithHeader("Authorization", ...)` is ignored, preventing accidental
  credential replacement/leakage.
- Session IDs are opaque; they are hashed upstream and never logged by us.
- Document that fallback chains reduce transparency about which model answered;
  `X-Orca-Fallback-Model` is the upstream source of truth (not surfaced in v1).

---

## 4. File Changes

| File | Change | Description |
|---|---|---|
| `llm/orcarouter/orcarouter.go` | **New** | `Client`, constants, options, delegation, compile-time assertions. |
| `llm/orcarouter/orcarouter_test.go` | **New** | Hermetic tests: defaults, auth, path, model, session header, fallback body, tool calls, streaming, web search, missing key. |
| `llm/orcarouter/coverage_test.go` | **New** | Option coverage and error paths (parity with `llm/xai`). |
| `llm/openai/openai.go` | **Modified** | Add `WithHeader`, `WithHeaders`, `WithExtraBody`, `encodeRequest` helper; apply headers in the four request builders. |
| `llm/openai/headers_test.go` | **New** | Headers applied; `Authorization` override ignored; extras merged; reserved keys ignored; no-extras fast path unchanged. |
| `examples/orcarouter/main.go` | **New** | Auto-routed agent with a tool, `ORCAROUTER_API_KEY`, `ORCAROUTER_MODEL` override. |
| `docs/llms.md` | **Modified** | OrcaRouter section (OpenAI + Anthropic protocol, auto, fallback, session). |
| `docs/pt-BR/llms.md` | **Modified** | Portuguese mirror. |
| `README.md` | **Modified** | Import list, snippet, provider table row. |
| `README.pt-BR.md` | **Modified** | Portuguese mirror. |
| `doc.go` | **Modified** | Provider list (`llm/orcarouter` delegates to the OpenAI-compatible client). |
| `CHANGELOG.md` | **Modified** | Entry under `[Unreleased]` → `### Added`. |
| `CHANGELOG.pt-BR.md` | **Modified** | Portuguese mirror. |
| `Plan/PLAN.md` | **Modified** | Roadmap line: provider shipped. |
| `Plan/PLAN.pt-BR.md` | **Modified** | Portuguese mirror. |

No changes to `load.go`: declarative crews already receive LLM instances via
`WithLLMMap`, so an OrcaRouter client can be registered under any name.

---

## 5. Test Plan

All tests use `httptest.NewServer`; no real network.

### 5.1 `llm/orcarouter`

| Test | Description |
|---|---|
| `TestDefaultBaseURL` | No `WithBaseURL` → request hits `api.orcarouter.ai/v1/chat/completions` (assert via `httptest` only where a URL override is used; default asserted by constant/struct test). |
| `TestEnvAPIKey` | `t.Setenv("ORCAROUTER_API_KEY", "sk-orca-x")` → `Authorization: Bearer sk-orca-x`. |
| `TestMissingKey` | No key → error mentioning `ORCAROUTER_API_KEY`. |
| `TestNewAuto` | `Model() == "orcarouter/auto"` and body `model == "orcarouter/auto"`. |
| `TestSessionID` | `WithSessionID("conv-1")` → `X-OrcaRouter-Session-Id: conv-1`. |
| `TestFallbackModels` | `WithFallbackModels("a","b")` → `extra_body.models == ["a","b"]`, `extra_body.route == "fallback"`. |
| `TestFallbackModelsCap` | More than 5 models → truncated to 5 (client-side, mirrors provider rule). |
| `TestCallWithTools` | Tool definitions forwarded; `tool_calls` normalized to `crewai.ToolCall`. |
| `TestCallStream` | SSE chunks mapped to `StreamChunk` and `Done`. |
| `TestWebSearch` | Delegates and parses `url_citation` annotations. |
| `TestHeaders` | Custom header present; `Authorization` override ignored. |
| `TestModel` | `Model()` returns the configured id. |

### 5.2 `llm/openai` (new hooks)

| Test | Description |
|---|---|
| `TestWithHeader` | Header present on `Call`, `CallWithTools`, `CallStream`, `WebSearch`. |
| `TestWithHeaderAuthorizationIgnored` | `WithHeader("Authorization", "evil")` keeps the real bearer token. |
| `TestWithExtraBody` | Extra field appears in the JSON body alongside standard fields. |
| `TestWithExtraBodyReserved` | `model`/`messages`/`temperature`/`tools`/`stream` in extras are ignored. |
| `TestNoExtrasFastPath` | Without the new options, body matches the previous output (golden JSON). |

### 5.3 Example

`examples/orcarouter/main.go`:

- Uses `orcarouter.NewAuto()` (or `ORCAROUTER_MODEL` if set).
- Adds a tool to show `ToolCallingLLM` works through the gateway.
- Skips/fails with a clear message when `ORCAROUTER_API_KEY` is absent
  (keeps `go run ./examples/...` CI-safe).

---

## 6. Documentation Plan

1. `docs/llms.md` — new "OrcaRouter (gateway)" section after xAI:
   - One-line setup, `orcarouter/auto`, `vendor/model` naming.
   - Fallback chain and session affinity options.
   - Anthropic protocol snippet (`anthropic.WithBaseURL`).
   - Note: streaming is supported; fallback only applies before the first byte.
2. `README.md` — provider table row (`llm/orcarouter`, `ORCAROUTER_API_KEY`),
   import list, 5-line snippet.
3. `doc.go` — add `llm/orcarouter` to the provider list.
4. `Plan/PLAN.md` — mark the provider shipped in the roadmap.
5. `CHANGELOG.md` — under `[Unreleased]`:

```
### Added
- **OrcaRouter provider (`llm/orcarouter`)**: OpenAI-compatible gateway
  (`https://api.orcarouter.ai/v1`) with `orcarouter/auto` routing,
  fallback chains (`WithFallbackModels`) and session affinity
  (`WithSessionID`). `llm/openai` gained `WithHeader`/`WithHeaders`/
  `WithExtraBody` for gateway-specific extensions.
```

---

## 7. Implementation Order

1. `llm/openai/openai.go` — `WithHeader`, `WithHeaders`, `WithExtraBody`,
   `encodeRequest`; wire into the four request builders.
2. `llm/openai/headers_test.go` — hooks, reserved keys, `Authorization`
   protection, fast-path golden.
3. `llm/orcarouter/orcarouter.go` — client, constants, options, delegation.
4. `llm/orcarouter/orcarouter_test.go` + `coverage_test.go`.
5. `examples/orcarouter/main.go`.
6. `docs/llms.md` + `docs/pt-BR/llms.md`.
7. `README.md` + `README.pt-BR.md` + `doc.go`.
8. `CHANGELOG.md` + `CHANGELOG.pt-BR.md` + `Plan/PLAN.md` + `Plan/PLAN.pt-BR.md`.
9. `go vet ./... && go test ./...` (all hermetic).

---

## 8. Open Decisions

| ID | Decision | Options | Recommendation |
|---|---|---|---|
| O-1 | Default model when the caller omits one | Require `New(model)` only vs add `NewAuto()` | **Add `NewAuto()`** and keep `New(model)` explicit; `AutoModel` const documents the slug. |
| O-2 | Env var name | `ORCAROUTER_API_KEY` vs `ORCA_API_KEY` | **`ORCAROUTER_API_KEY`** — matches the product name and the docs' examples. |
| O-3 | Fallback-chain support | v1 vs deferred | **v1** — it is the most valuable gateway feature for crews and only needs `extra_body`. Cap at 5 client-side. |
| O-4 | Anthropic-protocol constructor | Document `llm/anthropic` vs add `orcarouter.NewAnthropic` | **Document first**; add the constructor only if users need `max_tokens`/content-block parity in one import. |
| O-5 | Surface `X-Orca-*` response headers | Ignore vs expose in `Trace`/events | **Ignore in v1**; the base `LLM` interface has no metadata channel. Revisit with a provider-metadata interface. |
| O-6 | Model catalog helper (`GET /v1/models`) | Add vs skip | **Skip in v1** — adds an API surface unrelated to agent execution. |
| O-7 | Default temperature | 0.7 (OpenAI client default) vs provider default (omit) | **Keep 0.7** for consistency; document that `WithTemperature` is available. |
| O-8 | Extra headers on streaming | Supported vs omitted | **Supported** — one code path for all requests; tested explicitly. |
