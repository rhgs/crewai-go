# Changelog

> **Languages:** **English** (current) · [Português](CHANGELOG.pt-BR.md)

All notable changes to **crewai-go** are documented here. This project adheres
to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added

- **Typed provider errors** (`Plan/PLAN.fallback.md`, D-L12):
  `*crewai.ProviderError` with `Provider`, `Model`, `StatusCode`, `Code`,
  `Message`, `RetryAfter` (parsed `Retry-After`, capped at 24 h) and `Err`.
  The OpenAI, Anthropic, Ollama, xAI and OrcaRouter clients return it for
  failures to send a request or read/decode a response, HTTP error statuses
  and API error bodies (also inside streams, with `StatusCode` 0). Find it
  with `errors.As`. The error text is unchanged, and `errors.Is` still sees
  `context.Canceled` / `DeadlineExceeded`. `openai.WithProviderName` sets
  `Provider` for OpenAI-compatible endpoints (xAI and OrcaRouter use it).
- **LLM fallback** (`Plan/PLAN.fallback.md`, D-L1–D-L11):
  `NewFallbackLLM(primary, fallbacks, opts...)` is an `LLM` that tries each
  model in order. `DefaultFallbackPolicy` moves on for network errors,
  timeouts, empty responses, incomplete streams and provider errors other
  than 400/413/422; never after the caller's ctx is done.
  `WithFallbackPolicy`, `WithFallbackCooldown` (a failed model goes to the
  end of the order for a while). The result implements `ToolCallingLLM`,
  `StreamingLLM` and `WebSearcher` only when every model does; a stream
  falls back only before its first chunk. Tool call IDs missing from the
  history (Ollama) are filled in for the next provider. `*FallbackError`
  lists every attempt; `ErrEmptyResponse`. New `llm_fallback` event
  (`from`, `to`, `attempt`, `reason`, `purpose`) and `served_by` attr on
  `llm_call_completed`.

## [v1.5.0] — 2026-12-23

Additive release on the v1 contract. Requires Go 1.26+ (unchanged).
Flow state inspection (`Plan/PLAN.inspect.md`, PRs #77–#80), parity with
CrewAI Python 1.15.52 `compare_flow_states` and its checkpoint CLI.

### Added

- **Comparing flow checkpoints** (`Plan/PLAN.inspect.md`,
  [`docs/flows.md`](docs/flows.md#comparing-checkpoints)):
  `CompareFlowState(before, after)` returns `[]FlowStateChange` (JSON
  Pointer path, `added` / `removed` / `changed`, compact JSON on each side;
  numbers by value; sorted; nil when equal). `CompareFlowCheckpoints(from,
  to)` adds run status, step status changes, `GraphChanged` and the usage
  delta. `MaxFlowStateDepth` (64).
- **Read-only stores and run listing**: `WithFlowReadOnly()` opens a
  `FileFlowStore` without creating the root; `Save` fails with
  `ErrFlowStore` and leftover temporary files are not cleaned up.
  `(*FileFlowStore).Runs(ctx, after, limit)` lists run IDs, sorted and paged
  (not part of `FlowStore`). `RedactFlowCheckpoint` masks token-like text
  in a checkpoint (state string values, errors, pause and feedback text).
- **`cmd/crewai-flow`** ([`docs/flows.md`](docs/flows.md#inspecting-runs)):
  a read-only CLI for a `FileFlowStore` — `runs`, `states`, `state` and
  `diff`, with `-json` and `-redact`. Text output escapes control and
  bidirectional characters. Install with `go install
  github.com/rhgs/crewai-go/cmd/crewai-flow@latest`.

### Changed

- `examples/flow_approval` prints the checkpoint diff between the pause and
  the end of the run.

### Security

- The inspection CLI never writes to the store and escapes terminal control
  and bidi characters; `-redact` masks token-like values (best-effort).
  See SECURITY "Inspecting checkpoints".

## [v1.4.0] — 2026-12-22

Additive release on the v1 contract. Requires Go 1.26+ (unchanged).
`Flow.Resume` is new; `Flow.Run` and every existing signature are unchanged.
A flow without a store behaves exactly as before.

### Added

- **Flow checkpoints and resume** (`Plan/PLAN.persistence.md`,
  [`docs/flows.md`](docs/flows.md#checkpoints-and-resume)):
  `Flow.WithStore(store)` saves a `FlowCheckpoint` (state as JSON, step
  statuses, router selections, traces, redacted errors, usage) for the
  initial state, at every barrier and at the end (`completed`, `failed`,
  `interrupted`). `Flow.Resume(ctx, runID)` continues a run from its last
  checkpoint: finished steps are not run again, failed/skipped/interrupted
  ones are. Refuses a changed step graph (`ErrFlowMismatch`), a finished
  run (`ErrFlowCompleted`) and a missing store (`ErrFlowNoStore`). A
  checkpoint that cannot be saved fails the run (`ErrFlowStore`); each
  save is bounded by `FlowSaveTimeout` (30 s).
  `FlowResult.RunID` / `Seq`; events `flow_checkpointed`, `flow_resumed`.
- **Flow stores**: `FlowStore` interface (`Save` with an optimistic seq
  check → `ErrFlowConflict`, `Load`, paged `History`),
  `NewMemoryFlowStore()` and `OpenFileFlowStore(dir, opts...)` (one file
  per checkpoint published with a hard link, safe across processes; 0700 /
  0600; `WithFlowKeep`, `WithFlowMaxCheckpointBytes`).
- **Pause and resume with a decision** (D-P5–D-P8,
  [`docs/flows.md`](docs/flows.md#pause-and-approval)): a step, hook or
  approver returns `crewai.Pause(key, reason)`; the flow saves a `paused`
  checkpoint and returns a `*PausedError` (`ErrPaused`, also
  `FlowResult.Paused`). `Flow.Resume(ctx, runID, feedback...)` takes a
  `FlowFeedback` per open pause and the paused step runs again with it
  (`FlowFeedbackFor`). `PausingApproval` is an `ApproveFunc` for
  `RequireApproval` that pauses instead of waiting: the tool does not run,
  the Kickoff stops (also from a delegated coworker or the manager) and the
  decision is matched by a key derived from the call; each decision covers
  one call (a repeated identical call pauses again). A pause is not a
  block: no `hook_blocked`, nothing reaches the model. Event `flow_paused`.
- **Changed:** an `ApproveFunc` that returns a `*BlockedError` now blocks
  with its own reason instead of "approval failed".
- **Examples:** `examples/flow_resume`, `examples/flow_approval` (offline).

### Security

- v0.9.x reached end of support on 2026-12-21 (see `SECURITY.md`).

## [v1.3.0] — 2026-12-11

Additive release on the v1 contract. Requires Go 1.26+ (unchanged).

### Added

- **Execution hooks** (`Plan/PLAN.hooks.md`, [`docs/hooks.md`](docs/hooks.md)): `Hooks` with
  `BeforeModelCall` / `AfterModelCall` / `BeforeToolCall` /
  `AfterToolCall` intercept every model and tool call the core makes. Hooks
  can observe, edit (`ModelCall.Messages` / `Tools` / `Response` /
  `ToolResponse`, `ToolInvocation.Input` / `Output`) or block. Attach them
  per crew with `Crew.WithHooks` or per ctx with `ContextWithHooks` (ctx
  hooks are outer). Fail-closed: any hook error or panic blocks.
  `Block(reason, source)` returns a `*BlockedError`; every block matches
  `errors.Is(err, ErrBlocked)`. A blocked tool call is reported to the model
  as `Tool "<name>" blocked: <reason>` and the run continues; a blocked
  model call fails. New `ToolTrace.Blocked`, event `hook_blocked`, and the
  exported `Purpose*` and `Hook*` constants. Message edits apply to the
  current call only; edited tool input is re-validated and edited output is
  re-truncated. A tool a before hook filters out of `ModelCall.Tools`
  cannot run even if the model calls it, in native and ReAct mode (reported
  as an unknown tool). `ModelCall.DelegatedBy` / `ToolInvocation.DelegatedBy`
  list the delegating roles; `ToolInvocation.Facts` lets after hooks filter
  facts. Plain hook errors reach the model as `blocked by policy` (the
  original stays in `BlockedError.Err` and the Kickoff error); a block inside
  a delegated coworker fails the Kickoff; `ToolTrace.Args` records the
  hook-edited input; blocked tool calls emit no `tool_invoked` progress.
- **Hook helpers**: `ForTools(names, h)` scopes tool hooks to
  some tools, `ForAgents(roles, h)` scopes all points to some agents (and to
  calls made on their behalf through delegation), and
  `RequireApproval(tools, approve)` blocks tool calls unless an
  `ApproveFunc` returns true (errors, a nil approver and a cancelled ctx
  block too). New offline example `examples/hooks`.

### Changed

- **Every model call emits `llm_call_*` events** (`Plan/PLAN.hooks.md`): model and tool calls now go through single internal choke points,
  so native tool calling, structured output (gather and capture), the
  agentic loop (plan, evaluate, rewrite) and the hierarchical manager emit
  `llm_call_started` / `llm_call_completed` with usage attributes, as the
  ReAct path already did. New `Attrs["purpose"]` on these events names the
  call (`react`, `answer`, `tools`, `gather`, `structured`, `plan`,
  `evaluate`, `rewrite`, `manager`). Consumers that count events will see
  more of them.
- **Toolchain** `go1.26.11` → `go1.26.12` (`go.mod` toolchain line and the
  pre-commit `govulncheck` pin) for the `net/http` fixes GO-2026-7049,
  GO-2026-7051 and GO-2026-7052. The minimum stays `go 1.26`; consumers
  build with their own Go: the toolchain line does not apply to them, so
  update to 1.26.12+ or 1.27.x to get these fixes.

### Fixed

- Structured output's native gather phase now checks tool-call arguments
  against `MaxToolArgsBytes` / `MaxToolArgsDepth` before running a tool, as
  the native tool-calling loop already did.
- A `ToolCallingLLM` returning a nil response with no error now fails the
  task with an error instead of panicking.
- A hierarchical `ManagerAgent` without an `LLM` now falls back to the first
  agent (with a warning) instead of panicking.

## [v1.2.0] — 2026-12-04

### Added

- **Token usage accounting** (`Plan/PLAN.usage.md`):
  `Usage`, `UsageCollector`, `ContextWithUsage` and `ReportUsage`. LLMs report
  what the provider billed on the `ctx` they receive; the core attaches
  collectors per call, task, agent and crew. New fields: `CrewOutput.Usage`,
  `CrewOutput.UsageByAgent`, `TaskOutput.Usage`, `FlowResult.Usage`,
  `TaskTraceRecord.Usage`; `llm_call_completed` events carry usage in `Attrs`.
  Every call path is counted (ReAct, native tools, structured repairs,
  agentic-loop evaluator, hierarchical manager, delegated coworkers, crew
  guardrails), including calls that later failed. `llm/mock` gains a `Usage`
  field. Guides: `docs/crews.md`, `docs/llms.md`.
- **Providers report token usage** (non-streaming): `llm/openai`
  (`Call`, `CallWithTools`, `WebSearch`; cached and reasoning tokens),
  `llm/anthropic` (same; cache reads folded into `InputTokens`, cache writes
  in `CacheWriteTokens`) and `llm/ollama` (`prompt_eval_count` /
  `eval_count`). `llm/xai` and `llm/orcarouter` report through `llm/openai`.
- **Streaming token usage**: `CallStream` reports usage before
  the `Done` chunk on `llm/openai` (final usage chunk), `llm/anthropic`
  (`message_start` + `message_delta`, cache-aware) and `llm/ollama` (final
  `done` object); early-ended streams report what was received. **Wire
  addition:** OpenAI-compatible streaming requests now send
  `stream_options: {"include_usage": true}`; turn it off with
  `openai.WithStreamUsage(false)` / `orcarouter.WithStreamUsage(false)` for
  gateways that reject it.
- **`examples/usage`**: offline demo of per-task, per-agent and crew totals.

## [v1.1.0] — 2026-12-04

### ⚠️ Minimum Go version

- **Go 1.26+ is now required** (`go 1.26` in `go.mod`, was `go 1.24`). Go 1.24
  and 1.25 no longer receive security fixes from the Go team. If you are still
  on one of them, stay on `v1.0.0` until you upgrade Go. The exported API is
  unchanged: this is a support-window cut, not an API break (see README
  [Compatibility](README.md#compatibility)).

### Added

- **OrcaRouter provider (`llm/orcarouter`)**: OpenAI-compatible gateway
  (`https://api.orcarouter.ai/v1`) with `orcarouter/auto` routing, fallback
  chains (`WithFallbackModels`), session affinity (`WithSessionID`) and
  `ORCAROUTER_API_KEY`. Reuses `llm/openai`, so tool calling, streaming and
  web search keep the same wire behavior.
- **`llm/openai` gateway hooks**: `WithHeader`/`WithHeaders` (static headers)
  and `WithExtraBody` (gateway-specific request fields). `Authorization` and
  `Content-Type` cannot be overridden; core protocol keys in extras are
  ignored. Header keys are canonicalized (`x-foo` and `X-Foo` are one header;
  the later option wins), `CallStream` always sends
  `Accept: text/event-stream`, and the extras merge keeps numbers exact.
  `WithSessionID` always wins over any casing of `X-OrcaRouter-Session-Id`
  passed to `WithHeaders`; `WithFallbackModels` keeps at most 5 models.
  Example: `examples/orcarouter`. Guide: `docs/llms.md`.

### Changed

- **Toolchain**: `go.mod` pins `toolchain go1.26.11` (was `go1.24.9`). The
  pre-commit hook runs `govulncheck` on `go1.26.11` (was the EOL `go1.25.13`)
  and fails clearly when that toolchain is unavailable.
- **CI** tests the two supported Go lines, `1.26.x` and `1.27.x`, with
  `GOTOOLCHAIN=local` so each job runs the Go it installed.

### Documentation

- OrcaRouter added to the WebSearcher, StreamingLLM and native tool calling
  lists; new "Gateway hooks" section in `docs/llms.md`; the "WebSearcher vs
  WebSearchTool" table ported to `docs/tools.md`; EN ↔ pt-BR link and anchor
  fixes.

## [v1.0.0] — 2026-09-22

### Added

- **M5 memory tools (D-MT1–D-MT5)**: opt-in `recall_memory` / `remember`.
  `Crew.EnableMemoryTools` (default false) auto-attaches at Kickoff;
  `NewRecallMemoryTool` / `NewRememberTool` attach explicitly. `remember`
  Puts immediately (D-MT4, bypasses the D-M7 AutoSave buffer).
  `recall_memory` uses text plus cosine when `Crew.Embed` is set (D-MT3);
  output capped at `MaxToolOutputBytes` (D-MT5). `Memory=true` alone does
  not attach the tools (D-MT2). Declarative field `enable_memory_tools`.
  Example: `examples/memory_tools`. Guide: `docs/memory.md`.
- **A5 `Process=DAG` alias (D-A7)**: `crewai.DAG` is Sequential (same wire
  value `"sequential"`). `Crew.WithAsyncAll()` marks every task Async.
  Declarative `"process": "dag"` maps to Sequential; tasks still need
  `"async": true` (or a later `WithAsyncAll`) to run in waves. No scheduler
  change.

### Security

- Memory tools (`recall_memory` / `remember`) redact store/embed errors in
  the observation (`redactError`), cap input at `MaxToolArgsBytes`, and
  serialize `Crew.Embed` with AutoEmbed (`embedMu`, G8).

### Documentation

- **v1 compatibility contract** — README Compatibility section and CONTRIBUTING
  workflow now state that **v1.x is additive**: exported identifiers, documented
  defaults, and sentinel error identity (`errors.Is`) do not break without a
  `v2` module path. `v1.0.0` freezes the v0.9.0 surface (not a new epic).
- **Security support window** — `SECURITY.md` covers current **v1.x** plus
  last **v0.9.x** (until the first v1.1.0, or 90 days after v1.0.0 — whichever
  is later). Older 0.x lines are out of support.
- **README comparison** — Training / trace export and declarative JSON-subset
  crews are documented as shipped in v0.9.0 (no longer listed as P3 roadmap).
- **v1 scope (by design)** — README lists streaming, JSON Schema subset,
  HTTPFetch (always GET), declarative JSON-subset, FileStore single-writer,
  metadata-only events/traces, trusted MCP, and no RAG/OTel in core as
  documented contracts, not missing features. M5 and A5 ship with this freeze;
  partial tool-call streaming, `unevaluated*`, and xAI OAuth defaults stay deferred.


## [v0.9.0] — 2026-09-17

### Added

- **P3 Train F — Flows (D-F1–D-F12)**: `Flow[S]` + `Start`/`Listen`/`Router`.
  Single-flight `ErrFlowRunning`; fail-fast default (ctx checked at next
  barrier); continue-on-error records `FlowResult.Errors`; parallel traces
  fold by registration order; events `flow_started` / `flow_step_*` /
  `flow_completed`. Example: `examples/flows_research`. Guide: `docs/flows.md`.
- **P3 Train T — built-in tools (D-T1–D-T10)**: `tools.HTTPFetch` (SSRF-safe
  GET, deny-by-default allowlist, max 3 re-validated redirects),
  `tools.FileRead` / `tools.FileWrite` (symlink-aware directory jail, write
  opt-in, NUL reject). Shared helpers: `tools/urlguard.go`,
  `internal/pathjail`. RAG stays a docs/example pattern (`docs/rag.md`,
  `examples/rag_file`). Examples: `tools_http`, `tools_files`, `rag_file`.
- **P3 Train X — TraceRecorder (D-X1–D-X8)**: JSONL capture on Kickoff.
  Metadata-only default; `WithTraceBodies(true)` opt-in (redacted);
  `WithTraceFilter`; fold-order publish + KickoffID/wave; `Save` mode 0600.
  Example: `examples/trace_export`. Guide: `docs/training.md`.
- **P3 Train Y — declarative JSON-subset (D-Y1–D-Y10)**: `LoadCrew` /
  `LoadCrewFile` + `CrewConfig.Build` with LLM/tool/guardrail reference maps.
  No YAML parser (stdlib JSON); 1 MiB cap; fail closed on unknown refs;
  name-first Context. Example: `examples/declarative`. Guide:
  `docs/declarative.md`.
- **`format: time` (O-J2 → D-JT1)**: JSON Schema `time` format validated as
  RFC 3339 full-time (`HH:MM:SS[.fff][Z|±hh:mm]`); allowlist docs updated.

### Security

- **TraceRecorder `WithTraceBodies`**: fact claims, tool args, and tool
  outputs are now redacted via `redactString` (previously only prompt and
  output text were redacted).

### Documentation

- **P3 Phase 0 (complete)** — D-F1–D-F10 closed 2026-08-24
  (B/B/B/C/B/A/A/B/B/A); D-F11/D-F12, D-T1–D-T10, D-Y1–D-Y10, D-X1–D-X8
  closed 2026-09-16 (30 IDs total). Trains T, F, Y, and X shipped in this
  release. See `Plan/DECISIONS.md` §7B.
- **Deferred backlog** — product ack 2026-08-21 (A1–A5): M5 → D-MT1–D-MT5,
  D-S10 → D-ST1–D-ST4, D-J9 → D-JE1–D-JE3 settled (unscheduled); A5 stays
  deferred; P-XAI-OAUTH still external. See `Plan/DECISIONS.md` §7A.
- **P3 design plan**: `Plan/PLAN.p3-flows-tools-yaml-training.md` (+ PT) —
  Flows (D-F1–D-F12), built-in tools (D-T1–D-T10), declarative YAML
  JSON-subset (D-Y1–D-Y10), training/trace export (D-X1–D-X8); per-train
  code/security review, ≥90% coverage and docs-review gates; linked from
  roadmap P3. Trains T, F, Y, and X shipped in this release.
- **Deferred backlog plan**: `Plan/PLAN.deferred-backlog.md` (+ PT) — six
  open/deferred items (xAI OAuth, M5, A5, D-S10, D-J9, O-J2) with unblock
  conditions, design space, and pre-allocated decision IDs.

## [v0.8.0] — 2026-08-21

### Added

- **Lifecycle events (P2)**: `CrewEvent` + `Crew.WithEvents` / `ContextWithEvents`,
  `KickoffID`, dual-emit with Progress, `llm_call_*`, `react_iteration`,
  `structured_repair`, `loop_phase`, `guardrail_blocked`, `wave_*`. Helpers
  `ProgressAsEvents`, `EventLogger`. Example `examples/events`. Design:
  `Plan/PLAN.p2-callbacks-schema.md` Part C (D-C1–D-C10). PR #39.
- **JSON Schema remainder (P2)**: local `$ref` (`#/$defs`, `#/definitions`) with
  depth/expansion caps; `format` allowlist; `const`, `not`, `if`/`then`/`else`,
  `minProperties`/`maxProperties`, `uniqueItems`; boolean schemas. StrictSchema
  still rejects `unevaluated*`. Design plan Part J (D-J1–D-J12). PR #39.

### Documentation

- **Decision log**: living `Plan/DECISIONS.md` (+ PT) catalogs closed/open
  IDs (D1–D7, D-M/A/S/C/J, G*, P-*) with options and outcomes; update on
  every new decision. Linked from roadmap and README docs index. PR #42.
- **Concurrency guide**: new `docs/concurrency.md` (+ PT) — data races vs
  semantic races, barrier/fold, D-M7 Memory, Streaming/Events under
  parallelism. README Why + crews/memory cross-links; `emitEvent`
  shallow-clones Attrs. PRs #40, #41.
- **P2 docs**: crews `WithEvents`, tasks schema keyword table, SECURITY
  events + local `$ref`, examples READMEs; README What's new → v0.8.0.

## [v0.7.0] — 2026-08-21

### Added

- **Streaming LLM tokens (P1)**: optional `StreamingLLM` (`CallStream` →
  `<-chan StreamChunk`), `Crew.WithStream` / `ContextWithStream`, public
  `CollectStream` / `CallOrStream`. Executor streams ReAct/native **no-tools**
  paths; Task/Agent demux on chunks (D-S13); body-byte cap via
  `MaxProviderResponseBytes`; mock + openai/ollama/anthropic/xai providers.
  Example `examples/streaming`. Design: `Plan/PLAN.streaming.md`
  (D-S1–D-S14). PRs #35, #36.

### Documentation

- **README What's new**: bumped to **v0.7.0** (EN + PT); Why/concepts/
  comparison include Streaming; example `streaming` listed.
- **Streaming guides**: `docs/llms.md` / crews (+ PT), SECURITY stream-sink
  note, PLAN maturity at v0.7.0; post-merge review hygiene (`drainToSink`
  cancel emit, HTTP timeout notes).
- **Docs polish carried from post-v0.6**: memory/async surface in README,
  getting-started Memory link, examples lists, SECURITY `v0.6.x` support
  (superseded by v0.7.x support row where applicable).

## [v0.6.0] — 2026-08-21

### Changed

- **Go toolchain pin**: `go.mod` now declares `toolchain go1.24.9` (language
  version remains `go 1.24`) so builds prefer a stdlib with known CVE fixes
  while CI stays on the `1.24.x` line.

### Added

- **`MemoryStore` long-term memory contract (M1)**: new `MemoryEntry`,
  `MemoryStore`, and `MemoryQuery` types plus entry/query caps
  (`MaxMemoryEntryBytes`, `MaxMemoryQueryLimit`, `DefaultMemoryQueryLimit`,
  `DefaultMemoryMaxChars`). The built-in `*Memory` now implements
  `MemoryStore`: `Put` maps to `Save` with an assigned ID and `CreatedAt`,
  `Query` searches `Content`/`Task` (case-insensitive; empty `Text` returns
  the latest entries first, bounded by `Limit`/`MaxChars`), `Delete` is
  idempotent, and `Close` is a no-op. Entries are partitioned by
  `MemoryScope`. Crew wiring arrived in M2; FileStore in M3. No change to
  the pre-existing `Memory bool` short-term path beyond the store bridge.

- **`examples/mcp`**: offline wiring demo for MCP `FilterTools` /
  `WithDescriptionLimit` / `NewToolAdapter` (optional live `MCP_ENDPOINT`).

### Added (async beyond Staged: A2/A3)

- **`Task.Async` + wave scheduler**: marking a task `WithAsync()` (or setting
  `Async = true`) lets independent tasks run concurrently under the
  `Sequential` and `Hierarchical` processes. Scheduling is wave-based:
  `Task.Context` defines the DAG, `planWaves` assigns each task to the
  earliest wave strictly after its dependencies, and aggregation folds each
  wave by declaration index after the barrier (same contract as Staged). A
  cycle, self-dependency, or duplicate task pointer fails fast at Kickoff
  with the new sentinel `ErrTaskDependencyCycle` (G12). Under Hierarchical,
  agents are pre-resolved serially before the waves run (D-A2). Under
  `Staged` the flag is ignored with a one-shot Warn log (D-A5/G5).

- **`Crew.AsyncMaxWorkers` / `Crew.AsyncFailFast`**: wave concurrency is
  capped by `AsyncMaxWorkers`; `NewCrew` sets `DefaultAsyncMaxWorkers` (**8**)
  and `AsyncFailFast = true`. Use `WithAsyncMaxWorkers(n)` to override, or
  **0 for unlimited** (explicit opt-out — bounding LLM fan-out is then your
  responsibility). With `AsyncFailFast = false`, independent branches
  continue after a failure and only the failed task's dependents are skipped
  with an error (D-A3); the default `true` cancels siblings and aborts
  Kickoff. Both are ignored under `Staged`.


- **`MemoryPolicy` + D-M7 commit barrier (M2)**: `Crew.MemoryStore` and
  `Crew.MemoryPolicy` wire long-term memory into Kickoff. `Memory=true`
  remains the permanent v0.x alias that ensures an InMemory store when no
  external store is set (D-M1/G4). AutoSave is success-only (G2); inject uses
  `queryCommitted` over the committed snapshot only (latest N, budgeted by
  `DefaultLimit`/`DefaultMaxChars`). During parallel waves/stages, AutoSave
  is buffered per task and committed at the barrier in **declaration order**
  (D-M7/G9) — next-wave inject cannot see in-flight sibling writes. Failed/
  cancelled buffers are discarded. AutoSave errors warn+capture and do not
  abort Kickoff (G11). Default `Scope` = `Crew.Name` when set (G3). Use
  `NewMemoryPolicy()` for library defaults (a zero `MemoryPolicy{}` is not
  those defaults).

- **A3 fixes**: `AsyncMaxWorkers` now actually caps in-flight workers in async
  waves (semaphore). Mixed ready waves run non-Async tasks after the Async
  subset (previously dropped). `AsyncFailFast=false` skips only dependents of
  failed tasks (D-A3). `0` remains unlimited by design; `NewCrew` still sets 8.

### Added (embeddings: M4)

- **`EmbeddingFunc` + cosine Query (M4)**: `Crew.Embed` accepts an
  app-provided embedder. With `MemoryPolicy.AutoEmbed = true`, each AutoSave
  entry is embedded **serially at the commit barrier** (G8) before Put —
  never inside parallel workers. Built-in stores (*Memory, FileStore) rank
  `MemoryQuery.Embedding` by stdlib cosine similarity; substring `Text` is
  ignored on the semantic path. Dim mismatch / zero-norm score 0; positive
  matches trim zero-score rows; if nothing is embedded, Query falls back to
  latest-N. AutoEmbed errors are soft (warn+capture, entry still saved).
  Example: `examples/memory_embed` (offline bag-of-words mock).

### Added (FileStore: M3)

- **`FileStore` JSONL backend**: `OpenFileStore(dir)` opens a durable
  stdlib-only `MemoryStore` under a caller-trusted root (`filestore.go`,
  D-M2=A). Layout `{root}/scopes/{urlsafeScope}/{entries.jsonl,meta.json}`;
  files `0600`, dirs `0700`. Put appends + RAM index; Delete writes a
  tombstone; Query matches the in-memory semantics (latest-N, Limit/MaxChars,
  Scope). Corrupt JSONL lines are skipped on Open and counted in meta /
  `CorruptSkipped()` (D-M5). v1 is single-writer per root (G7); the app owns
  `Close` (D-M6). Empty/blank root returns `ErrFileStoreRoot`; use after
  Close returns `ErrFileStoreClosed`. Example: `examples/memory_file`.

### Changed

- **Internal**: the staged parallel runtime was extracted into a shared
  `runTaskGroup` primitive (A1) that `runStaged` now calls per stage. The
  barrier (join) is the only point where results are folded, and results are
  always indexed by task position (declaration order), never completion
  order. No public or observable behavior change in the staged process —
  this is the foundation the async wave scheduler (A2/A3) and the
  memory commit barrier (M2, D-M7) build on.

### Documentation

- **User-facing docs for memory + async**: `docs/memory.md`, `docs/crews.md`,
  `docs/tasks.md` (+ PT mirrors) cover `MemoryStore` / `MemoryPolicy` / D-M7,
  `FileStore`, embeddings, and `Task.Async` waves. Package `doc.go` godoc
  updated. Offline examples `async_tasks`, `memory_file`, `memory_embed`.
- **Plan sync**: maturity snapshot and roadmap items marked shipped for
  v0.6.0 (PR #31).

## [v0.5.0] — 2026-08-20

### Security

- **Kickoff single-flight**: concurrent `Kickoff` on the same `*Crew`
  returns `ErrCrewRunning` (fail fast; does not queue). Sequential reuse
  remains supported.

- **OutputFile path jail**: `Task.OutputFile` paths are cleaned; empty
  paths are rejected. Optional `Task.OutputDir` / `Crew.OutputDir` jails
  writes with symlink evaluation (`EvalSymlinks`, fail closed) and
  sentinel `ErrOutputPathRejected`. Mode remains `0600`.

- **MCP default HTTP timeout**: `mcp.New` no longer uses
  `http.DefaultClient`. It builds a client with
  `DefaultHTTPTimeout` (30s). Configure via `WithHTTPTimeout`,
  `WithHTTPClient` (as-is, including `Timeout: 0`), or JSON
  `servers[].timeout` (Go duration string; omitted → 30s; `"0s"` →
  disabled). Invalid JSON durations fail `LoadConfig` before any
  network call.

- **Provider response bodies**: `Call` on OpenAI, Anthropic, and Ollama
  now caps bodies at `MaxProviderResponseBytes` (previously only
  `CallWithTools` / `WebSearch` did). Non-2xx errors no longer echo the
  response body (providers may restate credentials).
- **Native tool round-trip**: `Message.ToolCallID` is populated by the
  executor and mapped to OpenAI `tool_call_id` and Anthropic
  `tool_use_id`. Anthropic tool definitions are sent in the flat
  `{name, description, input_schema}` wire format (not the nested
  OpenAI shape), and assistant/tool turns are replayed as typed content
  blocks so multi-turn native tool loops work end-to-end.
- **ReAct observation cap**: tool outputs in the text ReAct loop are
  truncated with the same `MaxToolOutputBytes` limit as native tool
  calling.
- **SSRF hardening** (`tools.WebSearchTool`): also blocks userinfo,
  multicast, CGNAT (`100.64.0.0/10`), empty hosts, and metadata
  aliases (`metadata`, `metadata.google.internal`).
- **Search provider errors**: Google, Brave, LangSearch, and Serpstack
  no longer echo upstream error bodies / request URLs that could leak
  API keys into logs.
- **xAI OAuth paths**: `SaveToken` / `LoadToken` expand a leading
  `~/...` to the user home directory (previously the tilde was treated
  literally).

### Added

- **Inter-agent delegation tool**: `NewDelegationTool(roster)` exposes
  `delegate_to_coworker` (JSON `coworker`/`request`/`context`). Targets must
  set `AllowDelegation`. Nested calls honor `DefaultMaxDelegationDepth` (2)
  with cycle/self guards. `Crew.EnableDelegationTool` (default false)
  auto-attaches the tool at Kickoff; `Crew` implements `DelegationRoster`
  via `PeerAgents()`.

- **JSON Schema keywords (expanded)**: validator now supports
  `additionalProperties`, `minLength`/`maxLength` (bytes),
  `minimum`/`maximum`/`exclusiveMinimum`/`exclusiveMaximum`,
  `minItems`/`maxItems`, `pattern`, and `oneOf`/`anyOf`/`allOf`.
  `WithStrictSchema()` fails fast on unsupported keywords (`$ref`, etc.).
- **`WithAllowTools`**: optional gather phase before structured capture;
  preserves `FactSource` facts; gather budget exhaustion records a
  warning and still captures JSON (D6).

- **MCP catalog guards**: `mcp.FilterTools` (name allowlist, deny-by-default
  when filtering) and `mcp.WithDescriptionLimit` on `NewToolAdapter`
  (strip ASCII controls + truncate to N runes). Defaults unchanged without
  options.

- **`RedactHandler`**: opt-in `slog.Handler` wrapper in the root package
  that applies the existing secret redaction rules to log messages and
  string attributes. Default logger behavior is unchanged.
  `examples/logging` now uses `crewai.RedactHandler`.

- **MCP support** (`mcp/`): a stdlib-only client for the Model Context
  Protocol over Streamable HTTP (JSON-RPC 2.0, protocol version 2025-06-18).
  Two configuration modes, both supplied programmatically by the caller:
  - **Programmatic**: `mcp.New(endpoint, opts...)` + `client.Initialize(ctx, name, version)`.
  - **JSON file**: `mcp.LoadConfig(ctx, path, name, version)` reads a config
    with one or more server entries (Name, Endpoint, Headers, optional Timeout), creates a
    client for each, calls `Initialize`, and returns the slice.
  Each MCP tool is exposed as a `crewai.Tool` via `mcp.NewToolAdapter`.
  The adapter implements `crewai.SchemaProvider`, so the original
  `inputSchema` is forwarded to native function calling instead of being
  replaced with a placeholder. A tool-level `isError: true` is returned
  to the model as observation text (prefixed `[tool error]`), not as a
  Go error — only HTTP / JSON-RPC failures surface as `error`.
  New helpers: `WithHTTPClient`, `WithHTTPTimeout`, `WithHeader`, `Client.Close`
  (HTTP DELETE session teardown; idempotent). `LoadConfig` closes
  already-initialized clients if a later server fails `Initialize`.
  New constant `MaxMCPResponseBytes = 16 MiB`. No new dependencies;
  fully backward compatible.

- **`SchemaProvider` interface**: an optional, type-asserted capability a
  `Tool` may implement to expose its JSON Schema. The executor's
  `toToolSpecs` consults `SchemaProvider` before falling back to the
  default empty object schema — used by the MCP adapter and available to
  any tool that wants to carry its real schema forward to the model.
  Purely additive.

- **Per-task warnings (graceful degradation)**: new `Task.AddWarning(msg)`
  and `Task.Warnings()` thread-safe methods, the optional `WarningSink`
  interface retrievable from `context.Context` via `warningSinkFromCtx`,
  and the convenience helper `AddWarningFromCtx(ctx, msg)`. The executor
  (`Crew.execute`) injects the task as a `WarningSink` into `ctx` before
  invoking tools, so a tool can record a non-fatal diagnostic and the
  task still succeeds. Warnings aggregate into `TaskOutput.Warnings` and
  `CrewOutput.Warnings` in execution order. `Agent.Execute` standalone
  does not inject a sink — `AddWarningFromCtx` is a silent no-op there.
  Distinct from `Stage.Optional`: warnings mean *partial success within
  a task*; optional stages mean *task failure does not abort the crew*.
  No new dependencies; backward compatible.

- **Progress observability**: new `crewai.ProgressFunc` and
  `crewai.Progress` types plus the fluent setter `Crew.WithProgress(fn)`.
  During `Kickoff` the executor emits events for `stage_started`,
  `stage_completed`, `task_started`, `task_completed`, and `tool_invoked`
  (both ReAct and native paths). The callback is invoked from multiple
  goroutines when stages run in parallel — it MUST be safe for
  concurrent use, like an `slog.Handler`. Panics inside the callback
  are recovered and logged via `slog.Default()`; `Kickoff` is never
  aborted by a callback failure. `Progress` payloads never contain
  prompt bodies, LLM outputs, or tool inputs — only metadata. No new
  dependencies; backward compatible.

- **Structured output via tool-call (`WithToolCall`)**: a new mode on
  `StructuredOutput` that extracts JSON via a synthetic tool call
  instead of plain-text JSON prompts. Useful for providers that do not
  support structured outputs through the `format` parameter (notably
  Ollama Cloud): the executor declares a `ToolSpec` named
  `emit_result` with `Parameters = schema`, asks the model to call it
  exactly once, and parses the call's `arguments` (already
  `json.RawMessage` in every provider's `ToolCallingLLM`) as the
  validated output. If the model returns free text or the arguments
  fail validation, the existing `RepairMax` repair loop kicks in. If
  the LLM does not implement `ToolCallingLLM`, returns
  `ErrToolCallStructuredUnsupported`. The legacy JSON-only mode
  remains the default and is backward compatible. Opt in with
  `crewai.WithToolCall()`.

### Changed

- Local pre-commit hook (`scripts/pre-commit`) now runs `govulncheck
  ./...` against Go 1.25.x in addition to `gofmt`. The module itself
  has no known vulnerabilities. Install with
  `ln -sf ../../scripts/pre-commit .git/hooks/pre-commit`.

## [v0.4.0] — 2026-08-17

### Added

- **Staged process** (`process.go`, `crew.go`): a third orchestration mode
  (`Staged`) that groups tasks into stages. Stages run in sequence, while the
  tasks within a single stage run concurrently. The output of each stage feeds
  the following ones via `Task.Context`. A stage marked `Optional` does not
  abort the crew when one of its tasks fails. New `Stage` type and
  `ErrNoStages` sentinel.

- **Agentic loop** (`loop.go`): an optional Plan-Execute-Evaluate-Refine
  execution strategy (`AgenticLoop`) that replaces the single-pass ReAct
  executor. Set `Agent.Loop` or `Task.Loop` to enable it. Features:
  - Planning phase (skipped when the agent has no tools, or via `WithSkipPlan`).
  - Evaluation phase with a configurable pass threshold (`WithPassThreshold`)
    and an optional independent evaluator agent (`WithEvaluator`).
  - Refinement up to `MaxRefinements` rounds, with `WithRefineRewriteOnly` to
    rewrite without re-running tools.
  - New sentinel errors `ErrEvaluationFailed` and `ErrInvalidEvaluation`.

## [v0.3.0] — 2026-08-17

### Security

- **Secret redaction in logs** (`redact.go`): provider errors logged via
  `logger.WarnContext` (notably the hierarchical delegation path) are now
  passed through `redactError`, which masks likely-secrets in the message:
  - Long alphanumeric tokens (≥20 chars), preserving 4 leading and 4 trailing
    characters for identifiability when the token is ≥24 chars.
  - `Bearer <token>` in HTTP-style messages.
  - `api_key=`, `token=`, `key=`, `secret=` query-string values.

  See `redact.go` and `redact_test.go` for the exact rules. Example program
  showing the same redaction pattern at the handler level: `examples/logging/`.

- **Logging safety docs**: README + doc.go now warn about Debug-level logs
  containing full LLM output and tool inputs, and provider errors potentially
  including API keys. Recommends wrapping handlers with a redactor.

- **`WithLogger` is not concurrent-safe**: documented on `Crew.logger`,
  `Agent.logger`, `Crew.WithLogger`, and `Agent.WithLogger`. Multiple
  sequential calls are idempotent (last wins), tested by
  `TestWithLogger_Idempotent_Crew` and `TestWithLogger_Idempotent_Agent`.

### Changed

- **Logger replaced with `log/slog`**: The custom `Logger` interface
  (`Infof`/`Debugf` format-string style) backed by `log.Logger` has
  been removed in favor of `*slog.Logger` from the standard library.
  All executor functions (`executeTask`, `executeStructured`,
  `executeTaskWithTools`) now take `*slog.Logger` and emit structured
  key-value logs via `InfoContext`/`DebugContext`/`WarnContext`. New
  `Crew.WithLogger(*slog.Logger) *Crew` and `Agent.WithLogger(*slog.Logger) *Agent`
  fluent setters allow injecting any `*slog.Logger`. Backward compatible:
  `Crew.Verbose` continues to work — it now controls the level of the
  fallback logger (`Verbose=true` → `LevelDebug`, `Verbose=false` →
  `LevelError`, matching the legacy "silent when off" behavior).
  `Agent.Execute` standalone falls back to `slog.Default()`. Subpackages
  (`llm/*`, `tools/*`) remain logging-free. `logger.go` deleted. No new
  dependencies; only `log/slog` from stdlib.

### Added

- **Web search (agent-driven)**: `WebSearcher` interface and `SearchWeb`
  helper function for direct web search from Go code. `SearchHit` struct
  (Title, URL, Content). Implemented by Ollama (`/api/web_search`, pure
  search), OpenAI (`web_search_options`, requires search-capable model),
  Anthropic (`web_search_20250305` server tool), and xAI (delegates to
  OpenAI-compatible client). `ErrWebSearchUnsupported` sentinel. The `mock`
  LLM also implements `WebSearcher` for testing. No new dependencies;
  backward compatible.
- **Web search (model-driven)**: `WebSearchTool` in the `tools` package — a
  `Tool` + `FactSource` for the ReAct loop with pluggable `SearchProvider`.
  7 providers: Wikipedia (default, free), LangSearch (100% free), Serpstack
  (1000/month free), DuckDuckGo (optional, no key), Google Custom Search
  (API key + CX ID), Brave Search (API key). Results collected as `Fact`s
  with provenance. Options: `WithMaxResults`, `WithSearchTimeout`.
- **Web search support**: Ollama, OpenAI, Anthropic, xAI.
- **Native tool calling**: `Agent.ToolMode` (`"react"` | `"native"`) selects
  between the existing text-based ReAct loop and the provider's native
  function calling API. New `ToolCallingLLM` interface (implements `LLM`),
  `ToolSpec`, `ToolCall`, `ToolCallResponse`, `ToolTrace` types.
  `CallWithTools` implemented for Ollama, OpenAI, Anthropic, and Mock.
  `ToolTraces` in `TaskOutput` for observability. `ErrNativeToolsUnsupported`
  sentinel. Security: argument validation (size/depth limits), tool output
  truncation, provider response size limits (`io.LimitReader`). Backward
  compatible: default is ReAct, no changes to existing code paths.

### Security

- **SSRF protection** for web search: non-http(s) schemes, loopback, private,
  link-local, and unspecified IP addresses are blocked. Domain names are
  resolved via DNS and checked to prevent DNS rebinding attacks. Unresolvable
  hosts are blocked (fail-closed).

## [v0.2.0] — 2026-08-07

### Added

- **Facts & provenance**: first-class `Fact` type populated only by
  `FactSource` tools, never by the LLM. Facts carry source org, source URL,
  collection time, and payload hash (SHA-256). `NewFactSourceTool` constructor,
  `AllFactsProvenanced` helper for guardrails, `dedupFacts` by PayloadHash.
  `CrewOutput.Facts` and `TaskOutput.Facts`. `executeTask` returns
  `(string, []Fact, error)` internally. No new dependencies; backward
  compatible.
- **Guardrails**: crew-level (`Crew.Guardrails`) and task-level
  (`Task.Guardrail`) post-output validation hooks that block publication of
  outputs violating business invariants. New sentinel
  `ErrBlockedByGuardrail`. Functional options `WithGuardrails` (crew) and
  `WithGuardrail` (task). Complements structured-output schema validation
  (shape vs. meaning). No new dependencies; backward compatible.
- **Structured output**: `Task.Structured` (`*StructuredOutput`) requires the
  model to produce JSON validated against a JSON Schema, with a bounded repair
  loop (`RepairMax`, default 2). New sentinels `ErrInvalidOutput` and
  `ErrRepairBudgetExceeded`. Minimal in-house schema validator (type,
  properties, required, enum, items) — stdlib only, no new dependencies.
  The `LLM.Call` interface is unchanged; structured output works via prompt
  engineering and Go-side validation. Constructor `NewStructuredOutput` and
  functional option `WithRepairMax`.

## [v0.1.0] — 2026-08-04

First public release: an idiomatic Go port of the CrewAI framework core.

### Added

- **Core orchestration**: `Agent`, `Task`, `Crew`, `Process`, `Tool`, `Memory`,
  and a text-based **ReAct** executor.
- **Processes**: `Sequential` (default) and `Hierarchical` (manager-driven
  delegation via `ManagerLLM` / `ManagerAgent`).
- **Context & interpolation**: chain task outputs with `WithContext`; inject
  `{key}` variables through `Crew.Kickoff`.
- **LLM providers** (stdlib only, no external deps):
  - OpenAI and compatible endpoints (Groq, Azure, Ollama `/v1`, …) — `llm/openai`.
  - Anthropic (Claude) — `llm/anthropic`.
  - Ollama local + Ollama Cloud — `llm/ollama`.
  - xAI (Grok) via API key **or** subscription OAuth (Device Flow RFC 8628 +
    PKCE + refresh + persistence) — `llm/xai`.
  - Deterministic mock for tests — `llm/mock`.
- **Built-in tools**: `Calculator` (safe recursive-descent parser), `CurrentTime`,
  `WordCount` — `tools` package.
- **Memory**: concurrency-safe in-process memory with substring search.
- **Docs & examples**: English README + 7 guides; Portuguese mirrors
  (`docs/pt-BR/`); 7 runnable examples; hermetic tests (~90% core coverage).

### Security

- Secrets never committed; `.gitignore` protects `.claude/`, `.env`, `*token.json`.
- xAI OAuth token persisted with `0600` permissions.

### Notes

- License: MIT.
- Known limitations of this version: simplified hierarchical delegation (no
  runtime inter-agent calls), no streaming, in-process memory only, no native
  function calling. See `Plan/PLAN.md` for the full roadmap.

[Unreleased]: https://github.com/rhgs/crewai-go/compare/v1.5.0...HEAD
[v1.5.0]: https://github.com/rhgs/crewai-go/compare/v1.4.0...v1.5.0
[v1.4.0]: https://github.com/rhgs/crewai-go/compare/v1.3.0...v1.4.0
[v1.3.0]: https://github.com/rhgs/crewai-go/compare/v1.2.0...v1.3.0
[v1.2.0]: https://github.com/rhgs/crewai-go/compare/v1.1.0...v1.2.0
[v1.1.0]: https://github.com/rhgs/crewai-go/compare/v1.0.0...v1.1.0
[v1.0.0]: https://github.com/rhgs/crewai-go/compare/v0.9.0...v1.0.0
[v0.9.0]: https://github.com/rhgs/crewai-go/compare/v0.8.0...v0.9.0
[v0.8.0]: https://github.com/rhgs/crewai-go/compare/v0.7.0...v0.8.0
[v0.7.0]: https://github.com/rhgs/crewai-go/compare/v0.6.0...v0.7.0
[v0.6.0]: https://github.com/rhgs/crewai-go/compare/v0.5.0...v0.6.0
[v0.5.0]: https://github.com/rhgs/crewai-go/compare/v0.4.0...v0.5.0
[v0.4.0]: https://github.com/rhgs/crewai-go/compare/v0.3.0...v0.4.0
[v0.3.0]: https://github.com/rhgs/crewai-go/compare/v0.2.0...v0.3.0
[v0.2.0]: https://github.com/rhgs/crewai-go/compare/v0.1.0...v0.2.0
[v0.1.0]: https://github.com/rhgs/crewai-go/releases/tag/v0.1.0
