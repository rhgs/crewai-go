# Plan — CrewAI port to Go (crewai-go)

> **Languages:** **English** (current) · [Português](PLAN.pt-BR.md)  
> **Decision log (living):** [`DECISIONS.md`](DECISIONS.md) ([PT](DECISIONS.pt-BR.md)) — all closed/open IDs with options; update when any decision is taken.

A living document for the planning, architecture decisions, status, and roadmap
of porting [CrewAI](https://github.com/crewAIInc/crewAI) (Python) to Go.

---

## 1. Goal

Port the **core** of the CrewAI framework to Go in an **idiomatic** way, with
**no external dependencies** (stdlib only), **complete docs and tests**, and
**examples** for installation/usage.

## 2. Design principles

| Principle | Decision |
|-----------|---------|
| Zero dependencies | Go standard library only — easy to audit, install, and test. |
| LLM-agnostic | Minimal `LLM` interface; providers in subpackages. |
| Text-based tools | **ReAct** protocol (Thought/Action/Observation/Final Answer) — no dependency on each provider's native _function calling_. |
| Testable | `mock` LLM + `httptest`; hermetic tests (no real network). |
| Idiomatic | `context.Context` on all I/O, sentinel errors, _functional options_. |

## 2.1 Documentation conventions

| Convention | Rule |
|------------|------|
| Bilingual docs | `README.md`, `PLAN.md`, and all `*.md` docs are kept in **both** English (default) and Portuguese (`*.pt-BR.md` / `docs/pt-BR/`). |
| Language switch | Each doc has a `> **Languages:** …` link at the top to toggle between EN/PT. |
| Code comments | Always in **English, no accents**. Applies to godoc, error messages, prompts, and identifier strings. |
| Default language | English is the primary/authoritative version; PT is a faithful mirror kept in sync. |

## 3. CrewAI → crewai-go mapping

| CrewAI (Python)          | crewai-go                          |
|--------------------------|------------------------------------|
| `Agent`                  | `crewai.Agent` / `NewAgent`        |
| `Task`                   | `crewai.Task` / `NewTask`          |
| `Crew`                   | `crewai.Crew` / `NewCrew`          |
| `crew.kickoff(inputs)`   | `crew.Kickoff(ctx, inputs)`        |
| `Process.sequential`     | `crewai.Sequential`                |
| `Process.hierarchical`   | `crewai.Hierarchical`              |
| `BaseTool` / `@tool`     | `crewai.Tool` / `NewTool`          |
| short-term memory        | `crewai.Memory` / `Crew.Memory`    |
| long-term memory         | `MemoryStore`, `FileStore`, `MemoryPolicy`, `EmbeddingFunc` |

| litellm                  | `LLM` interface + `llm/*` subpackages |

## 3.1 Features exclusive to crewai-go (not in CrewAI Python)

The following features are original to crewai-go and have no direct
equivalent in the Python CrewAI framework:

| Feature | What it does | Why it matters |
|---|---|---|
| **Structured output with JSON Schema validation** | `Task.Structured` (`*StructuredOutput`) requires the model to emit JSON validated against a JSON Schema, with a bounded repair loop (`RepairMax`). Validation is done in Go, not via prompt. | Guarantees typed, trustworthy data for pipelines that persist facts into databases. No external validator dependency. |
| **Post-output guardrails** | `Crew.Guardrails` and `Task.Guardrail` are code-enforced post-output validation hooks that block publication of outputs violating business invariants. Returns `ErrBlockedByGuardrail`. | The "anti-hallucination barrier as a code guarantee" layer. Decisions to block are made in Go, not via prompt. Complements structured-output schema validation (shape vs. meaning). |
| **Facts & provenance model** | First-class `Fact` type populated ONLY by deterministic connector tools (`FactSource`), never by the LLM. Facts carry source org, source URL, collection time, and SHA-256 payload hash. `AllFactsProvenanced` helper for guardrails. | A wrong value can never be presented as a "fact the model remembered". Facts are deduplicated by payload hash and carry full provenance for auditing. |
| **Zero external dependencies** | The entire framework uses only the Go standard library. No pip install, no version conflicts. | Easy to audit, install, and test. `go.mod` has zero require directives. |
| **Async waves under Sequential/Hierarchical** | `Task.Async` + DAG via `Task.Context`; wave scheduler; declaration-order fold; `AsyncMaxWorkers` default 8. | First-class barrier semantics without leaving Sequential/Hierarchical or switching to Staged. |
| **Pluggable long-term memory (stdlib)** | `MemoryStore` + JSONL `FileStore` + optional cosine embeddings; D-M7 commit barrier. | Cross-run persistence and semantic recall without Chroma/cgo or extra module deps. |

## 4. Architecture (packages)

```
crewai (root)          Agent, Task, Crew, Process, Tool, Memory/MemoryStore/MemoryPolicy,
                       FileStore, EmbeddingFunc, Task.Async / wave scheduler, LLM,
                       ReAct/native executor, StructuredOutput, Guardrails, Facts,
                       Progress, RedactHandler, DelegationTool
├── llm/openai         OpenAI and compatible (Groq, Azure…) + ToolCallingLLM + WebSearcher
├── llm/anthropic      Claude + ToolCallingLLM + WebSearcher
├── llm/ollama         Ollama local/cloud — native /api/chat + tools + web search
├── llm/xai            Grok: API key + subscription OAuth (Device Flow RFC 8628 + PKCE)
├── llm/mock           Deterministic LLM for tests
├── mcp                MCP Streamable HTTP client, LoadConfig, ToolAdapter, FilterTools
├── tools              Calculator, time, word count, WebSearchTool + search providers
├── examples           basic, sequential, hierarchical, staged, async_tasks, tools,
                       native_tools, agentic_loop, facts, guardrails, logging,
                       delegation, mcp, memory_file, memory_embed, …
└── docs               getting-started, agents, tasks, crews, tools, llms, memory, en/mcp
```

### Execution flow

1. `Crew.Kickoff` enforces single-flight (`ErrCrewRunning` if re-entered),
   optionally attaches `delegate_to_coworker` when `EnableDelegationTool`,
   interpolates `{inputs}`, and injects progress + agent role into `ctx`.
2. Process: Sequential | Hierarchical (manager assigns agent) | Staged
   (stages in order; tasks within a stage concurrent). Under Sequential/
   Hierarchical, `Task.Async` tasks schedule as DAG waves (`Task.Context`
   edges); results fold by declaration order after each barrier. Memory
   AutoSave buffers per wave/stage and commits at the barrier (D-M7).
3. Per task, the executor picks: AgenticLoop (if set) → StructuredOutput
   (optional AllowTools gather → capture / emit_result) → native
   ToolCallingLLM (`ToolModeNative`) → ReAct text loop. Facts, tool traces,
   and non-fatal warnings aggregate into `CrewOutput`.

## 5. Current status — ✅ COMPLETE (phase 1)

- [x] Core: Agent, Task, Crew, Process, Tool, Memory, ReAct executor.
- [x] Sequential and hierarchical processes (with LLM delegation).
- [x] Context between tasks (`WithContext`) and `{inputs}` interpolation.
- [x] Providers: OpenAI(+compatible), Anthropic, Ollama local, Ollama Cloud, xAI (API key + OAuth), OrcaRouter (gateway: auto + fallback), mock.
- [x] xAI subscription OAuth: Device Flow (RFC 8628) + PKCE + refresh + persistence.
- [x] Built-in tools (calculator with its own parser, time, word counter).
- [x] Hermetic tests (~90% core; providers via httptest) and `Example`s.
- [x] **Structured output** — `Task.Structured` with JSON Schema validation,
  repair loop, `WithToolCall` (emit_result), `WithAllowTools` (gather→capture),
  expanded keywords (v0.5.0). Sentinels `ErrInvalidOutput`,
  `ErrRepairBudgetExceeded`, `ErrToolCallStructuredUnsupported`.
- [x] Documentation: bilingual README + guides + MCP + SECURITY + flows/rag/declarative/training; 27 examples.
- [x] Clean `go build`, `go vet`, and `go test ./...`.

### Maturity snapshot (2026-12-23 — v1.5.0)

| Metric | Value |
|---------|-------|
| Latest release | **v1.5.0** (2026-12-23) — Flow state inspection: checkpoint diff and the `crewai-flow` CLI (PRs #77–#80) |
| Previous release | v1.4.0 (2026-12-22) — Flow persistence and pause/resume (PRs #72–#76) |
| Go LOC (approx.) | ~25k+ |
| External dependencies | 0 (stdlib) |
| Coverage — core (`crewai`) | ~95% |
| Coverage — `mcp` / `tools` / `llm/*` / `internal/pathjail` | all ≥ 90% |
| Runnable examples | 32 (+ pt-BR mirrors): +flow_resume, +flow_approval |
| Documentation | bilingual README + guides + MCP + SECURITY + flows/rag/declarative/training/hooks |
| CI | GitHub Actions (`gofmt`, `vet`, `test -race`, coverage ≥ 90%) on Go 1.26.x + 1.27.x + CodeQL |

### v1 compatibility (freeze of the v0.9.0 surface)

`v1.0.0` is **not** a new epic. It freezes the v0.9.0 exported surface under
[Go module semantic versioning](https://go.dev/doc/modules/version-numbers):
additive APIs only in 1.x; breaking changes require `github.com/rhgs/crewai-go/v2`.
Everything exported from `crewai`, `llm/*`, `tools`, and `mcp` is supported
(no experimental API). `internal/`, examples, and log wording are out of
contract. Security support: current v1.x (v0.9.x ended 2026-12-21; see `SECURITY.md`).
Shipped with the freeze: **M5** and **A5**. Still deferred (D-S10, D-J9, P-XAI-OAUTH) is **1.1+** if demanded —
it does not block the freeze.

### Known limitations (post v0.9.0)

- **Streaming is opt-in** — without `WithStream` / `StreamingLLM`, `LLM.Call`
  still returns the full response. Stream covers final text / no-tools paths
  only (see [`PLAN.streaming.md`](PLAN.streaming.md)); shipped in **v0.7.0**.
- **JSON Schema is still a subset** — v0.8.0 adds local `$ref`, `format`
  allowlist, `const`/`not`/`if`/`then`/`else`, property counts, `uniqueItems`.
  `format: time` shipped as D-JT1. Still no `unevaluated*`, remote `$ref`,
  `dependent*`, etc.
- **MCP servers are trusted** — tool descriptions/results enter the model
  context; use `FilterTools`, network allowlists, and least privilege (see
  MCP threat model docs).
- **Flows / YAML / training shipped in v0.9.0** — `Flow[S]`, JSON-subset
  `LoadCrew`, `TraceRecorder`. Full YAML (anchors/block scalars) stays out of
  core (`P-DEPS`). Trace bodies are opt-in. OpenTelemetry is not bundled.
- **Lifecycle events are metadata-only** — `WithEvents` does not carry prompt
  bodies (by design).
- **HTTPFetch always sends GET in v1** — `WithHTTPMethods` gates whether GET
  is allowed; it does not send POST/PUT or a body. RAG is a docs/example
  pattern (no vector DB in core). Web search shipped in v0.3+.

> **Closed in **v0.6.0** (PR #31):** long-term `MemoryStore` + FileStore
> JSONL + embeddings hook, and `Task.Async` DAG waves beyond Staged. See
> [`PLAN.memory-async.md`](PLAN.memory-async.md).

## 6. Roadmap — next steps (out of current scope)

Advanced features of the original CrewAI **not** yet ported, by suggested
priority (highest impact / lowest effort first):

- [x] **Agentic loop** (`AgenticLoop`) — Plan-Execute-Evaluate-Refine
  execution strategy, opt-in via `Agent.Loop`/`Task.Loop`. See
  `PLAN.agentic-loop.md` for the full design.

- [x] **Security & code-review residuals (post PR #27)** — **done in v0.5.0**
  (PR #28): MCP timeout + catalog guards + threat model, OutputFile jail,
  `RedactHandler`, Kickoff single-flight, schema keyword expansion,
  `WithAllowTools`, `delegate_to_coworker`. Design archive:
  [`PLAN.security-residuals.md`](PLAN.security-residuals.md)
  ([PT](PLAN.security-residuals.pt-BR.md)).

### Completed through v0.5.0 (do not re-open)

- [x] **Staged process** + optional stages.
- [x] **Native function calling** (`ToolModeNative` + `ToolCallingLLM`) with ReAct fallback — OpenAI, Anthropic, Ollama, xAI.
- [x] **Web search** — agent-driven (`WebSearcher`) + model-driven (`tools.WebSearchTool`) + SSRF hardening.
- [x] **MCP client** (`mcp/`) + SchemaProvider + session teardown.
- [x] **Progress** (`WithProgress`) + per-task warnings.
- [x] **Structured `emit_result`** (`WithToolCall`) + **`WithAllowTools`** gather→capture.
- [x] **Expanded JSON Schema** + `WithStrictSchema`.
- [x] **`RedactHandler`**, OutputFile jail, Kickoff single-flight.
- [x] **Real delegation tool** `delegate_to_coworker` + `EnableDelegationTool`.
- [x] Tags **v0.1.0 … v1.5.0**; bilingual docs; CI + CodeQL.

### P0 — Publishing and fundamentals

- [x] **`git init` + public repository** — version, CI, tags through **v0.5.0**.
  - [x] **`git init` + push** — done at `https://github.com/rhgs/crewai-go.git`.
  - [x] **Module path fixed** — `github.com/rodolphosa/crewai-go` →
    `github.com/rhgs/crewai-go` in `go.mod` + 27 files (imports, docs,
    examples). Publication consistent with the remote.
  - [x] **G306 (gosec) fixed** — `Task.setOutput` now writes with `0600`.
  - [x] **Full English translation** — README, PLAN, all docs/*.md, examples/README,
    godoc comments, error messages, prompts, tool names/descriptions, and test
    strings translated to English. `gofmt` clean; `go test -race` clean; offline
    example verified.
  - [x] **Bilingual docs rule** — English (default) + Portuguese versions
    restored (`README.pt-BR.md`, `PLAN.pt-BR.md`, `docs/pt-BR/`, `examples/pt-BR/`)
    with language-switch links. Code comments remain English-only. Documented in
    `PLAN.md §2.1` and the `_rules/documentation-language.md` memory page.
  - [x] Set up CI (GitHub Actions: lint, `go vet`, `go test`, examples build)
    — **done (2026-08-04):** `.github/workflows/ci.yml` (gofmt, vet, build, `go test -race`).
    Test badges added to README EN/PT.
  - [x] Tag `v0.1.0` — **published (2026-08-04)** with a bilingual CHANGELOG.
  - [x] **Toolchain pin for stdlib CVEs** — `go.mod` declares
    `toolchain go1.26.12`, language `go 1.26` (since v1.1.0). CI matrix runs
    `1.26.x` and `1.27.x` with `GOTOOLCHAIN=local`, so each job really tests
    its own version. The pre-commit hook runs `govulncheck` pinned to
    `go1.26.12`. **2026-12-04:** moved off the EOL 1.24/1.25 lines — see
    `Plan/PLAN.go-upgrade.md` (Phases 1–4). **2026-12-11:** `go1.26.11` →
    `go1.26.12` for GO-2026-7049/7051/7052 (`net/http`), in v1.3.0.
- [x] **Confirm module path** (`github.com/rodolphosa/crewai-go` → final
  destination) and update import paths in examples/docs. **Resolved (2026-08-04).**
- [x] **Document `go vet` and `-race` in CI** (tests already use concurrency).
  `go test -race ./...` is clean.

## 6.1 Code review and security validation (2026-08-04)

**Tools:** `go vet` ✅ · `gofmt -l` ✅ · `go test -race` ✅ · `gosec` ·
`govulncheck`.

### gosec — 2 remaining findings (false positives, no `//nolint`)

| ID | File | Verdict |
|----|---------|----------|
| G304 | `llm/xai/oauth.go:314` `os.ReadFile(path)` | **False positive.** `path`
  is provided by the library caller (e.g. `~/.crewai-xai-token.json`), not by an
  attacker. A library cannot restrict the path the user chooses. |
| G117 | `llm/xai/oauth.go:305` marshal of `AccessToken` | **False positive.** The
  file's purpose is precisely to persist the token; there is no exposure. |

There are no `//nolint` directives in the code (`Nosec: 0`). The false positives
are intentionally left unsuppressed so as not to mask real findings in the
future.

### govulncheck — stdlib CVEs (historical Go 1.24.4 note)

Scans on Go 1.24.4 reported multiple stdlib issues (crypto/tls, crypto/x509,
etc.) on provider/MCP TLS paths. **Mitigation (v0.5.0 hygiene):**
`toolchain go1.24.9` in `go.mod`; CI uses `1.24.x`. No vulnerability in
project application code. Re-scan after local SDK upgrades. **Superseded
(2026-12-04):** toolchain `go1.26.11` (`go1.26.12` since 2026-12-11), `govulncheck` clean — see
`Plan/PLAN.go-upgrade.md`.

### Manual code review — points of attention

- **`Crew.Kickoff` single-flight (v0.5.0)** — concurrent Kickoff on the same
  `*Crew` returns `ErrCrewRunning`. Sequential reuse is supported. Task field
  mutation during interpolate remains single-owner under that lock.
- **OAuth Device Flow** (`llm/xai/oauth.go`): correct implementation — PKCE with
  `crypto/rand` (32 bytes), S256, polling honors `authorization_pending`/`slow_down`
  (RFC 8628 §3.5), `refreshingSource` with `sync.Mutex`, `0600` persistence.
  No hardcoded `client_id`/endpoints (configurable via options).
- **Provider auth** (`llm/openai`): dynamic `TokenSource` (OAuth) takes
  precedence over the static key; token resolved per call → auto-renewal.
  Correct.
- **`delegate` (hierarchical)** gracefully falls back to the first agent on LLM
  error — does not stall execution.
- No `TODO`/`FIXME`/`HACK` in production code.

### Secret validation

Full scan (tracked files + commit history): **no key, token, or credential
published.** Mentions of secrets are only placeholders (`sk-...`, `xai-...`)
and environment variable names in docs/README. The `.gitignore` protects
`.claude/`, `.env`, `*token.json`.

### P1 — Core extensibility

- [x] **Native function calling** per provider (OpenAI/Anthropic/Ollama/xAI)
  via `ToolModeNative` + `ToolCallingLLM` — ReAct remains the default/fallback.
- [x] **Real delegation** between agents — `NewDelegationTool` /
  `delegate_to_coworker` + `Crew.EnableDelegationTool` (v0.5.0). Hierarchical
  manager assignment remains separate.
- [x] **Async/parallelism beyond Staged** — `Task.Async` + DAG via
  `Task.Context`, wave scheduler, `AsyncMaxWorkers` (default 8; 0=unlimited),
  `AsyncFailFast`. Staged golden unchanged. **Shipped in v0.6.0 (PR #31).**
  Design archive: [`PLAN.memory-async.md`](PLAN.memory-async.md)
  ([PT](PLAN.memory-async.pt-BR.md)). Optional follow-up **M5** agent memory
  tools **shipped**; **A5** `Process=DAG` alias **shipped** (D-A7).
- [x] **Streaming** — optional `StreamingLLM` (`CallStream` → `<-chan StreamChunk`)
  via type assertion (does not break existing `LLM` implementers); `Crew.WithStream`
  / context sink; v1 streams final text / no-tools paths only with Call fallback.
  **Shipped in v0.7.0** (PRs #35/#36). Design:
  [`PLAN.streaming.md`](PLAN.streaming.md) ([PT](PLAN.streaming.pt-BR.md));
  decisions D-S1–D-S14.

### P2 — Persistence and observability

- [x] **Long-term memory** — `MemoryStore`, JSONL `FileStore` (stdlib),
  `MemoryPolicy` + D-M7 commit barrier, optional `EmbeddingFunc` + cosine
  recall; `Memory bool` remains the v0.x alias. **Shipped in v0.6.0 (PR #31).**
  Design archive: [`PLAN.memory-async.md`](PLAN.memory-async.md)
  ([PT](PLAN.memory-async.pt-BR.md)). SQLite stays out of core.
- [x] **Guardrails** — structured-output repair loop (`Task.Structured` +
  `StructuredOutput.RepairMax`).
- [x] **Post-output guardrails** — `Crew.Guardrails` / `Task.Guardrail`,
  `ErrBlockedByGuardrail`.
- [x] **Facts & provenance** — `Fact` / `FactSource` only (never LLM-authored).
- [x] **Structured output extensions (partial — v0.5.0)** — validator:
  `additionalProperties`, bounds, `pattern`, `oneOf`/`anyOf`/`allOf`,
  `WithStrictSchema`; `WithAllowTools` gather→capture; `WithToolCall`
  emit_result.
- [x] **Callbacks and telemetry** — `CrewEvent` + `WithEvents`; llm_call /
  react_iteration / structured_repair / loop_phase / guardrail / wave events;
  metadata-safe; Progress dual-emit. **Shipped in v0.8.0** (PR #39). Design:
  [`PLAN.p2-callbacks-schema.md`](PLAN.p2-callbacks-schema.md) Part C.
- [x] **JSON Schema remainder** — local `$ref`, format allowlist, `const`/`not`/
  `if`/`then`/`else`, property counts, `uniqueItems`; `unevaluated*` still
  strict-fail. **Shipped in v0.8.0** (PR #39). Design plan Part J.

### P3 — Advanced orchestration, tools, and packaging

- [x] **Flows** — event-driven orchestration with explicit state and routing
  (CrewAI-style Flows), without replacing Sequential/Hierarchical/Staged/
  Async waves. **Design plan:** [`PLAN.p3-flows-tools-yaml-training.md`](PLAN.p3-flows-tools-yaml-training.md)
  Train F (D-F1–D-F12 closed 2026-09-16) **shipped**.
- [x] **More built-in tools** — HTTP client (SSRF-safe, allowlists), sandboxed
  file read/write (jail like `OutputDir`), lightweight RAG helpers **as app
  patterns or optional examples** (vector DBs stay out of core; embeddings
  already hook via `EmbeddingFunc`). Web search already shipped (v0.3+).
  **Same design plan**, Train T (D-T1–D-T10) **shipped**.
- [x] **Declarative YAML** — `agents.yaml` / `tasks.yaml` (and optional crew
  composition) compiled into the existing Go types; validation errors at load
  time. v1 = **JSON-subset YAML** (no new deps). **Same plan**, Train Y
  (D-Y1–D-Y10).
- [x] **Training** — prompt fine-tuning / few-shot distillation from successful
  executions (export traces → curated examples). Out of core model training;
  library-side capture + export only. **Same plan**, Train X (D-X1–D-X8).

### Out-of-epic backlog (single view)

Items **not** part of `PLAN.memory-async` and **not** shipped as of v0.6.0. Deferred/open items: [`PLAN.deferred-backlog.md`](PLAN.deferred-backlog.md)
Schedule each with its own design note before coding (same gates as residuals:
decisions first, ≥90% coverage, race-clean, EN+PT docs, no new core deps
unless explicitly accepted).

| Priority | Item | Notes |
|---|---|---|
| P1 | **Streaming** | **Shipped v0.7.0** (PRs #35/#36): [`PLAN.streaming.md`](PLAN.streaming.md) — `StreamingLLM` + `WithStream` |

| P2 | **Callbacks / telemetry** | **Shipped v0.8.0** (PR #39): [`PLAN.p2-callbacks-schema.md`](PLAN.p2-callbacks-schema.md) Part C |
| P2 | **JSON Schema remainder** | **Shipped v0.8.0** (PR #39): same plan Part J |
| P3 | **Flows** | Design: [`PLAN.p3-flows-tools-yaml-training.md`](PLAN.p3-flows-tools-yaml-training.md) Train F — D-F1–D-F12 **shipped** |
| P3 | **Tools: HTTP, files, RAG patterns** | Same plan Train T (SSRF/jail) — **shipped** |
| P3 | **YAML crew definitions** | Same plan Train Y (JSON-subset v1) — **shipped** |
| P3 | **Training / trace export** | Same plan Train X (JSONL recorder) — **shipped** |
| Shipped (memory-async P3) | **M5** `recall_memory` / `remember` | Opt-in `EnableMemoryTools` (D-MT1–D-MT5) |
| Shipped (memory-async P3) | **A5** `Process=DAG` alias | `const DAG = Sequential` + `WithAsyncAll` (D-A7) |
| P1 (v1.2.0) | **Token usage accounting** | **Shipped in v1.2.0** (PRs #61–#63): [`PLAN.usage.md`](PLAN.usage.md) — `ReportUsage` context channel, totals on `TaskOutput` / `CrewOutput`, D-U1–D-U10 |
| P1 (v1.3.0) | **Execution hooks** | **Shipped in v1.3.0** (PRs #66–#70): [`PLAN.hooks.md`](PLAN.hooks.md) — before/after model and tool call, fail-closed blocking, `RequireApproval`, D-H1–D-H12 |
| P1 (v1.4.0) | **Flow persistence and pause/resume** | **Shipped in v1.4.0** (PRs #72–#76), decisions confirmed 2026-12-12: [`PLAN.persistence.md`](PLAN.persistence.md) — checkpoints at barriers, `Resume`, `Pause` / `PausingApproval` for long approvals, D-P1–D-P12 |
| P1 (v1.5.0) | **Flow state inspection** | **Shipped in v1.5.0** (PRs #77–#80), decisions confirmed 2026-12-22: [`PLAN.inspect.md`](PLAN.inspect.md) — `CompareFlowState` / `CompareFlowCheckpoints`, read-only `FileFlowStore`, `Runs`, `cmd/crewai-flow` (runs / states / state / diff); parity with CrewAI Python 1.15.52; D-I1–D-I10 |
| P1 (v1.6.0) | **LLM fallback** | **In progress**, decisions confirmed 2026-12-23: [`PLAN.fallback.md`](PLAN.fallback.md) — `NewFallbackLLM(primary, fallbacks, opts...)`, `DefaultFallbackPolicy`, cooldown, abilities = intersection, `llm_fallback` event; typed `*ProviderError` in every provider; D-L1–D-L14 |

## 7. Open decisions

Full catalog of **closed and open** decisions (with options): [`DECISIONS.md`](DECISIONS.md). Below are standing product notes only.

Product/design choices still open for **future** epics (not memory-async):

- **Streaming API shape** — **resolved in v0.7.0:** optional `StreamingLLM`
  (embeds `LLM`) + `Crew.WithStream`; `CallStream` is **not** on base `LLM`.
  Full matrix D-S1–D-S14 in [`PLAN.streaming.md`](PLAN.streaming.md).
- **Function calling vs ReAct** — **lean keep both**: ReAct remains the
  universal tool layer; native `ToolCallingLLM` stays opt-in per provider
  (already shipped). Revisit only if ReAct maintenance cost dominates.
- **xAI OAuth defaults** — `client_id` and exact endpoints are not public;
  implemented per RFC 8628 with configurable endpoints. Fix defaults when xAI
  publishes official documentation.
- **Module path** — published as `github.com/rhgs/crewai-go` (resolved).

Shipped from memory-async: **M5** memory tools (D-MT1–D-MT5) and **A5**
`Process=DAG` alias (D-A7). See [`PLAN.memory-async.md`](PLAN.memory-async.md) §10.
