# LLMs

> **Languages:** **English** (current) · [Português](pt-BR/llms.md)

Every agent needs an **LLM**. The framework doesn't tie you to a provider: just
implement a small interface.

## The interface

```go
type LLM interface {
	Call(ctx context.Context, messages []Message) (string, error)
	Model() string
}
```

`Message` carries role, content, and optional native-tool fields:

```go
type Message struct {
	Role       Role   // RoleSystem, RoleUser, RoleAssistant, RoleTool
	Content    string
	ToolCalls  []ToolCall // assistant turns that requested tools
	ToolName   string     // tool result: tool name
	ToolCallID string     // tool result: provider call id (OpenAI/Anthropic)
}
```

## OpenAI (and compatible endpoints)

```go
import "github.com/rhgs/crewai-go/llm/openai"

llm := openai.New("gpt-4o-mini") // uses OPENAI_API_KEY from the environment
```

Options:

```go
llm := openai.New("gpt-4o",
	openai.WithAPIKey("sk-..."),
	openai.WithTemperature(0.2),
	openai.WithBaseURL("https://api.openai.com/v1"),
	openai.WithHTTPClient(&http.Client{Timeout: 60 * time.Second}),
)
```

Since it uses the standard _chat completions_ API, it works with many providers:

```go
// Ollama (local)
openai.New("llama3",
	openai.WithBaseURL("http://localhost:11434/v1"),
	openai.WithAPIKey("ollama"))

// Groq
openai.New("llama-3.1-70b-versatile",
	openai.WithBaseURL("https://api.groq.com/openai/v1"),
	openai.WithAPIKey(os.Getenv("GROQ_API_KEY")))
```

### Gateway hooks

Gateways in front of the OpenAI API often need extra headers or body fields:

```go
llm := openai.New("gpt-4o",
	openai.WithHeader("X-Title", "my-crew"),
	openai.WithHeaders(map[string]string{"X-Team": "research"}),
	openai.WithExtraBody(map[string]any{"user": "crew-42"}),
)
```

- Header keys are canonicalized (`http.CanonicalHeaderKey`): `x-team` and
  `X-Team` are the same header, and the later option wins.
- `Authorization` and `Content-Type` cannot be overridden. `CallStream` always
  sends `Accept: text/event-stream`.
- `WithExtraBody` merges top-level JSON fields. Protocol keys (`model`,
  `messages`, `temperature`, `tools`, `tool_choice`, `stream`,
  `stream_options`, `max_tokens`, `max_completion_tokens`, `response_format`,
  `web_search_options`, `system`, `input`) are reserved and ignored. Numbers
  in the request are preserved exactly.

## Anthropic (Claude)

```go
import "github.com/rhgs/crewai-go/llm/anthropic"

llm := anthropic.New("claude-sonnet-5") // uses ANTHROPIC_API_KEY
```

Options: `WithAPIKey`, `WithMaxTokens`, `WithTemperature`, `WithBaseURL`,
`WithHTTPClient`. The client handles the _system prompt_ in the separate field
required by the Anthropic API.

## Ollama (local and cloud)

The `llm/ollama` package uses the native `/api/chat` API and covers both modes.

**Local** — no authentication, at `http://localhost:11434`:

```go
import "github.com/rhgs/crewai-go/llm/ollama"

llm := ollama.New("llama3.2")
// another machine on the network:
llm := ollama.New("llama3.2", ollama.WithBaseURL("http://192.168.0.10:11434"))
```

**Cloud** — models hosted at `https://ollama.com`, authenticated by token:

```go
llm := ollama.NewCloud("gpt-oss:120b") // uses OLLAMA_API_KEY
// or explicitly:
llm := ollama.NewCloud("gpt-oss:120b", ollama.WithAPIKey("..."))
```

Common options: `WithBaseURL`, `WithAPIKey`, `WithTemperature`, `WithHTTPClient`.

> You can also use Ollama through the `openai` client (compatible endpoint at
> `/v1`), but the `ollama` package is more direct and requires no key in local
> mode.

## xAI (Grok) — API key or subscription OAuth

The xAI API is OpenAI-compatible (`https://api.x.ai/v1`). The `llm/xai` package
offers two authentication modes.

**API key** (billed per token):

```go
import "github.com/rhgs/crewai-go/llm/xai"

llm := xai.New("grok-4") // uses XAI_API_KEY
```

**Subscription OAuth** (SuperGrok / X Premium) — no per-token key. Since May
2026 xAI offers OAuth login for agents: you authenticate your subscription via
the _Device Flow_ (RFC 8628 + PKCE) and use the subscription token.

```go
// 1) Set up the Device Flow (client_id provided by xAI).
df := xai.NewDeviceFlow(os.Getenv("XAI_CLIENT_ID"))

// 2) Reuse a saved token (auto-renews) or do the first login.
ts, err := xai.LoadTokenSource("~/.crewai-xai-token.json", df)
if err != nil {
	tok, err := df.Authorize(context.Background()) // prints URL + code
	if err != nil { log.Fatal(err) }
	xai.SaveToken("~/.crewai-xai-token.json", tok)
	ts = df.TokenSource(tok, func(t xai.Token) error {
		return xai.SaveToken("~/.crewai-xai-token.json", t)
	})
}

// 3) Use the OAuth-authenticated LLM.
llm := xai.NewWithOAuth("grok-4", ts)
```

The `TokenSource` auto-renews the access token using the refresh token and
rewrites the file. See the complete example in `examples/xai_oauth`.

> ⚠️ xAI does **not yet officially publish** the `client_id` and the exact OAuth
> endpoint paths for third-party clients. This package implements the RFC 8628
> standard; provide the `client_id` and, if needed, override the endpoints with
> `WithDeviceCodeURL`/`WithTokenURL` (or `WithAuthServer`) per the official
> documentation. The base identity server is `https://accounts.x.ai`.

## OrcaRouter (gateway)

[OrcaRouter](https://www.orcarouter.ai) is an OpenAI-compatible gateway: one
key and one base URL in front of 200+ models (OpenAI, Anthropic, Google,
DeepSeek, Qwen, …), with zero token markup, automatic routing and fallback
chains.

```go
import "github.com/rhgs/crewai-go/llm/orcarouter"

llm := orcarouter.NewAuto() // uses ORCAROUTER_API_KEY; model chosen per request
llm := orcarouter.New("anthropic/claude-opus-4.8")
```

Model ids use the `vendor/model` form. Options:

```go
llm := orcarouter.NewAuto(
	orcarouter.WithFallbackModels(
		"openai/gpt-6.2-sol",
		"anthropic/claude-opus-4.8",
		"google/gemini-4-carbon",
	),
	orcarouter.WithSessionID("crew-42"), // same model + prompt cache across turns
	orcarouter.WithTemperature(0.2),
)
```

- Fallback chains accept at most 5 models (extras are truncated) and apply only
  before the first streamed byte.
- `WithSessionID` sends `X-OrcaRouter-Session-Id` and always wins over any
  casing of that header passed to `WithHeaders`.
- Other options: `WithAPIKey`, `WithBaseURL`, `WithHTTPClient`, `WithHeaders`.
- Tool calling, streaming and `WebSearch` (with a search-capable model) use the
  same OpenAI wire format.

Claude models are also reachable through the Anthropic protocol by pointing
`llm/anthropic` at `https://api.orcarouter.ai/v1`:

```go
llm := anthropic.New("anthropic/claude-opus-4.8",
	anthropic.WithBaseURL("https://api.orcarouter.ai/v1"),
	anthropic.WithAPIKey(os.Getenv("ORCAROUTER_API_KEY")))
```

> **Partner link:** [create your key here](https://www.orcarouter.ai/ref/ref_254822a9fa2fcbb44486)
> to support the project at no extra cost. This is an affiliate/partner link.

## Custom LLM

Any type satisfying the interface works. Minimal offline example:

```go
type MyLLM struct{}

func (MyLLM) Model() string { return "my-model" }

func (MyLLM) Call(ctx context.Context, messages []crewai.Message) (string, error) {
	// integrate with your backend, a local model, a queue, etc.
	return "answer", nil
}
```

This is ideal for:

- Integrating providers not yet included.
- Adding _caching_, _retries_, or _rate limiting_ around another LLM.
- Testing (see the `llm/mock` package).

## Mock LLM (for tests)

```go
import "github.com/rhgs/crewai-go/llm/mock"

// Sequential responses:
llm := mock.New("first answer", "second answer")

// Or full control with a handler:
llm := &mock.LLM{Handler: func(ctx context.Context, msgs []crewai.Message) (string, error) {
	return "deterministic answer", nil
}}
```

## Web search (WebSearcher interface)

Some LLM providers expose a native web search API. The framework defines an
optional interface that lets agents search the web directly from Go code
(**agent-driven** pattern), without going through the ReAct loop or tool
calling:

```go
type WebSearcher interface {
	WebSearch(ctx context.Context, query string, max int) ([]SearchHit, error)
}
```

`SearchHit` is a single result:

```go
type SearchHit struct {
	Title   string `json:"title"`
	URL     string `json:"url"`
	Content string `json:"content"` // short snippet, not full page content
}
```

Use the `SearchWeb` helper to call it without a manual type assertion:

```go
hits, err := crewai.SearchWeb(ctx, llm, "Go programming", 5)
if err != nil {
	// err == crewai.ErrWebSearchUnsupported if the LLM doesn't implement WebSearcher
	log.Fatal(err)
}
for _, h := range hits {
	fmt.Printf("%s — %s\n%s\n\n", h.Title, h.URL, h.Content)
}
```

If the LLM does not implement `WebSearcher`, `SearchWeb` returns
`ErrWebSearchUnsupported`.

### Providers that implement WebSearcher

| Provider | How it works |
|----------|-------------|
| **Ollama** (`llm/ollama`) | `POST /api/web_search` — a **pure search** endpoint that does NOT invoke the LLM. Works with Ollama Cloud (requires `OLLAMA_API_KEY`) and local Ollama if the endpoint is available. No tokens consumed. |
| **OpenAI** (`llm/openai`) | Uses the `web_search_options` field (NOT the `tools` field) in the Chat Completions API. Requires a **search-capable model** such as `gpt-4o-search-preview` or `gpt-5-search-api`. The model is invoked, so this **consumes tokens**. Results are extracted from `url_citation` annotations. |
| **Anthropic** (`llm/anthropic`) | Uses the `web_search_20250305` **server tool** in a messages request. The model searches and returns `web_search_tool_result` content blocks containing `web_search_result` objects. Consumes tokens. |
| **xAI** (`llm/xai`) | Delegates to the underlying OpenAI-compatible client (same `web_search_options` wire format). Requires a search-capable model. |
| **OrcaRouter** (`llm/orcarouter`) | Delegates to the underlying OpenAI-compatible client (same `web_search_options` wire format). Requires a search-capable model. |

> ⚠️ OpenAI and Anthropic web search **consume tokens** because the model is
> involved in the search. For high-volume search, consider using the
> `WebSearchTool` (in the `tools` package) with a dedicated provider like
> Brave or Google instead. See [`tools.md`](tools.md).

### Example: Ollama Cloud (pure search, no tokens)

```go
import (
	"github.com/rhgs/crewai-go/llm/ollama"
)

llm := ollama.NewCloud("gpt-oss:120b") // uses OLLAMA_API_KEY

hits, err := crewai.SearchWeb(ctx, llm, "latest Go release", 5)
```

### Example: OpenAI (requires a search-capable model)

```go
import (
	"github.com/rhgs/crewai-go/llm/openai"
)

// IMPORTANT: configure with a search-capable model.
llm := openai.New("gpt-4o-search-preview")

hits, err := crewai.SearchWeb(ctx, llm, "Go programming", 5)
```

### Example: Anthropic

```go
import (
	"github.com/rhgs/crewai-go/llm/anthropic"
)

llm := anthropic.New("claude-sonnet-5") // uses ANTHROPIC_API_KEY

hits, err := crewai.SearchWeb(ctx, llm, "Go programming", 5)
```

### Example: xAI (Grok)

```go
import (
	"github.com/rhgs/crewai-go/llm/xai"
)

llm := xai.New("grok-4") // uses XAI_API_KEY; must be a search-capable model

hits, err := crewai.SearchWeb(ctx, llm, "Go programming", 5)
```

### Mock LLM (for tests)

The `llm/mock` package also implements `WebSearcher` for testing:

```go
llm := &mock.LLM{
	WebSearchResults: []crewai.SearchHit{
		{Title: "Go", URL: "https://go.dev", Content: "Go is a compiled language."},
	},
}

hits, err := crewai.SearchWeb(ctx, llm, "Go", 5)
```

## Token usage

LLMs report what the provider billed with `crewai.ReportUsage`, once per
completed request, on the `ctx` they received. The core attaches collectors per
call, task, agent and crew, so the totals appear on `CrewOutput.Usage`,
`TaskOutput.Usage` and `CrewOutput.UsageByAgent` (see [Crews](crews.md#token-usage)).

```go
func (m *MyLLM) Call(ctx context.Context, msgs []crewai.Message) (string, error) {
	resp, err := m.client.Complete(ctx, msgs)
	if err != nil {
		return "", err
	}
	crewai.ReportUsage(ctx, crewai.Usage{
		InputTokens:  resp.PromptTokens,
		OutputTokens: resp.CompletionTokens,
	})
	return resp.Text, nil
}
```

- `CacheReadTokens` is part of `InputTokens`, `ReasoningTokens` is part of
  `OutputTokens`; `CacheWriteTokens` is billed on top. `TotalTokens()` is input
  plus output.
- Wrappers that forward `ctx` need no change. `ReportUsage` is a no-op when no
  collector is attached.
- Outside `Kickoff`, attach a collector yourself:
  `c := &crewai.UsageCollector{}; ctx = crewai.ContextWithUsage(ctx, c)` and
  read `c.Total()`.
- `llm/mock` reports its `Usage` field on every call (for tests).

Built-in providers report automatically:

| Provider | `Call` / `CallWithTools` / `WebSearch` | `CallStream` |
|---|---|---|
| `llm/openai` (and `xai`, `orcarouter`) | `prompt_tokens`, `completion_tokens`, `cached_tokens`, `reasoning_tokens` | final usage chunk via `stream_options.include_usage` |
| `llm/anthropic` | `input_tokens` (+ cache reads), `output_tokens`, cache reads/writes | `message_start` + `message_delta` |
| `llm/ollama` | `prompt_eval_count`, `eval_count` (`WebSearch` does not use the model) | final `done: true` object |

Anthropic's `input_tokens` excludes cached tokens; crewai-go adds cache reads
back so that `InputTokens` means the same across providers.

Streamed usage is reported **before** the `Done` chunk, so a reader that stops
at `Done` already sees it. Streams that end early report whatever was received.
For OpenAI-compatible gateways that reject `stream_options`, turn it off with
`openai.WithStreamUsage(false)` (or `orcarouter.WithStreamUsage(false)`);
streamed calls then report no usage.

## Streaming

Opt-in token/delta delivery for final text paths (ReAct/native **without** tools).

```go
crew := crewai.NewCrew(agents, tasks).WithStream(func(c crewai.StreamChunk) {
    if c.Delta != "" {
        fmt.Print(c.Delta) // raw model text — filter before untrusted clients
    }
    if c.Err != nil {
        fmt.Println("stream err:", c.Err)
    }
})
```

- **`StreamingLLM`** is optional (type assert), like `ToolCallingLLM`. First-party
  providers (`llm/openai`, `ollama`, `anthropic`, `xai`, `orcarouter`) and `llm/mock`
  implement it.
- **`Crew.WithStream` / `ContextWithStream`** attach the sink; when the sink is
  nil the executor always uses plain `Call` (no extra goroutines).
- Non-streaming LLMs still work: the full completion is emitted as one
  `{Delta, Done: true}` chunk.
- Chunks include **`Task` / `Agent`** labels so Async waves can be demuxed.
- Protocol paths (ReAct+tools, structured output, native tool rounds, manager
  delegate) stay on buffered `Call` / `CallWithTools`.
- Body size is capped at `MaxProviderResponseBytes` (same constant as
  non-stream `ReadAll`). See `ErrStreamResponseTooLarge`, `ErrStreamIncomplete`.
  Long generations may hit the provider HTTP client `Timeout` (often 120s) —
  raise it via `WithHTTPClient` when needed.
- Example: `examples/streaming`.


## Concurrency

A single `LLM` can be shared by multiple agents. The included implementations
are safe for concurrent use.

## Logging

The executor emits structured logs through `*log/slog`. Inject a logger on
`Crew` (and optionally `Agent`) before calling `Kickoff`:

```go
import (
    "log/slog"
    "os"

    "github.com/rhgs/crewai-go"
)

log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
    Level: slog.LevelDebug,
}))

crew := crewai.NewCrew(agents, tasks).WithLogger(log)
out, err := crew.Kickoff(ctx, nil)
```

**Default fallback.** If `WithLogger` is not called, `Kickoff` creates a
text logger on stderr at `LevelDebug` when `Crew.Verbose` is true and
`LevelError` when `Crew.Verbose` is false (matching the legacy
"silent unless verbose" behavior).

**Agent.Execute.** When used standalone, `Agent.Execute` falls back to
`slog.Default()` unless `Agent.WithLogger` is set.

**Thread-safety.** `WithLogger` is **not concurrent-safe** — set it before
calling `Kickoff`/`Execute` and do not mutate it concurrently. Multiple
sequential calls are idempotent (last call wins).

**Redaction.** To mask likely secrets in log messages and string attributes (best-effort, opt-in):

```go
log := slog.New(crewai.RedactHandler(
    slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}),
))
crew.WithLogger(log)
```

### Logged events

| Component        | Level   | Message                        | Keys                            |
|------------------|---------|--------------------------------|---------------------------------|
| `executor.go`    | Debug   | `agent thought`                | `agent`, `output`               |
| `executor.go`    | Info    | `tool invoked`                 | `agent`, `tool`, `input`        |
| `toolcall.go`    | Info    | `native tool call`             | `agent`, `tool`, `args`         |
| `toolcall.go`    | Debug   | `native tool loop done`        | `agent`, `iterations`           |
| `structured.go`  | Debug   | `structured output validated`  | `agent`, `attempt`              |
| `structured.go`  | Debug   | `structured output validation failed` | `agent`, `attempt`, `error` |
| `crew.go`        | Info    | `manager resolved`             | `manager`                       |
| `crew.go`        | Info    | `task delegated`               | `task_index`, `agent`           |
| `crew.go`        | Warn    | `delegation failed, using first agent` | `error` (redacted)     |

### Safety

- **Debug logs include full LLM output** (`agent thought` → entire model
  response) and tool inputs. Sink to a local destination when handling
  user data.
- **Provider errors are passed through `redactError`** before being
  logged (notably `delegation failed`), which masks likely-secrets:
  long alphanumeric tokens (≥20 chars, preserving first/last 4 when
  ≥24 chars), `Bearer <token>`, and `api_key=`/`token=`/`key=`/`secret=`
  query-string values.

  See `redact.go` and `examples/logging/` for the full rules and a
  drop-in redaction handler.
