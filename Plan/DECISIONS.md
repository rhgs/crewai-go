# Decision log (crewai-go)

> **Languages:** **English** (current) · [Português](DECISIONS.pt-BR.md)  
> **Status:** **Living document** — update this file whenever a product or design decision is taken or changed.  
> **Authority:** Epic plans (`PLAN.*.md`) keep the long rationale; **this file is the index of closed and open IDs**.  
> **How to add an entry:** append under the right family with ID, date, question, options, choice, status, and a pointer to the source plan or PR. Do not renumber closed IDs.

---

## 0. Conventions

| Field | Meaning |
|-------|---------|
| **ID** | Stable code (`D-M7`, `D-S1`, `G12`, `D4`, …). Never reuse an ID for a different question. |
| **Status** | `closed` · `open` · `deferred` · `superseded` |
| **Choice** | Letter or short label matching an option (e.g. **B**). |
| **Options** | Alternatives considered when the decision was made. |
| **Shipped** | First release or PR that implemented the choice (if any). |

**ID families**

| Prefix | Domain | Source plan |
|--------|--------|-------------|
| **D1–D7** | Security residuals (v0.5) | `PLAN.security-residuals.md` |
| **D-M\*** | Long-term memory | `PLAN.memory-async.md` |
| **D-A\*** | Async beyond Staged | `PLAN.memory-async.md` |
| **G\*** | Gaps closed with memory-async | `PLAN.memory-async.md` §9.2 |
| **D-S\*** | Streaming | `PLAN.streaming.md` |
| **D-C\*** | Lifecycle events / telemetry | `PLAN.p2-callbacks-schema.md` |
| **D-J\*** | JSON Schema remainder | `PLAN.p2-callbacks-schema.md` |
| **D-JT\*** | Schema format spikes (time, …) | `PLAN.deferred-backlog.md` |
| **D-MT\*** | Agent memory tools (M5) | `PLAN.deferred-backlog.md` |
| **D-ST\*** | Tool-call partial streaming (D-S10 follow-up) | `PLAN.deferred-backlog.md` |
| **D-JE\*** | unevaluated* annotation model (D-J9 follow-up) | `PLAN.deferred-backlog.md` |
| **D-XA\*** | xAI OAuth defaults | `PLAN.deferred-backlog.md` |
| **D-F/T/Y/X\*** | P3 trains | `PLAN.p3-flows-tools-yaml-training.md` |
| **D-U\*** | Token usage accounting | `PLAN.usage.md` |
| **D-H\*** | Execution hooks | `PLAN.hooks.md` |
| **D-P\*** | Flow persistence, checkpoints, pause/resume | `PLAN.persistence.md` |
| **P-\*** | Standing product choices (roadmap §7) | `PLAN.md` |

Open implementation spikes use **O-\*** in epic plans; promote to a **D-\*** when closed.

---

## 1. Security residuals (D1–D7) — closed 2026-08-20 · v0.5.0

Source: [`PLAN.security-residuals.md`](PLAN.security-residuals.md) §12.

| ID | Question | Options | Choice | Status | Shipped | Notes |
|----|----------|---------|--------|--------|---------|-------|
| **D1** | MCP default HTTP timeout | (A) 30s (B) other default (C) no default | **A** — 30s; override programmatic + JSON; `0` disables | closed | v0.5.0 | `WithHTTPTimeout`, config `timeout` |
| **D2** | OutputFile jail + symlinks | (A) EvalSymlinks when jail set (B) Clean only | **A** — EvalSymlinks on; fail closed on eval error | closed | v0.5.0 | `OutputDir`, `ErrOutputPathRejected` |
| **D3** | Where does RedactHandler live? | (A) root `crewai` (B) subpackage | **A** — `crewai.RedactHandler` | closed | v0.5.0 | |
| **D4** | Concurrent Kickoff on same `*Crew` | (A) TryLock + error (B) queue/mutex wait | **A** — `ErrCrewRunning` fail fast | closed | v0.5.0 | No queue |
| **D5** | How is delegation tool attached? | (A) always on (B) always off / manual only (C) opt-in flag | **C** — `EnableDelegationTool` default false; explicit `WithTools` still OK | closed | v0.5.0 | Targets need `AllowDelegation` |
| **D6** | Structured gather budget exhausted | (A) hard fail (B) silent capture (C) capture + warning | **C** — proceed to capture + `AddWarning` | closed | v0.5.0 | `AllowTools` path |
| **D7** | `minLength` / `maxLength` unit | (A) bytes `len(s)` (B) runes | **A** — bytes; documented | closed | v0.5.0 | Same unit kept in D-J11 |

---

## 2. Memory (D-M1–D-M7) — closed 2026-08-21 · v0.6.0

Source: [`PLAN.memory-async.md`](PLAN.memory-async.md) §2.10 / §9.1. PR #31.

| ID | Question | Options | Choice | Status | Shipped | Notes |
|----|----------|---------|--------|--------|---------|-------|
| **D-M1** | Default store when `Memory=true` and `Store==nil` | (A) InMemory (B) require explicit Store | **A** | closed | v0.6.0 | Zero surprise |
| **D-M2** | FileStore package location | (A) root `filestore.go` (B) subpackage | **A** | closed | v0.6.0 | Move only if cycle/growth |
| **D-M3** | Inject when task already has `Context` | (A) never (B) always append (C) policy flag | **C** — flag `InjectWhenEmptyContext`, default true (= A behavior) | closed | v0.6.0 | Never inject uncommitted entries (D-M7) |
| **D-M4** | Automatic injection query text | (A) empty → latest N committed (B) task keywords (C) embed description | **A** | closed | v0.6.0 | Stable order on committed snapshot |
| **D-M5** | Corrupt JSONL line on Open | (A) fail Open (B) skip + warning | **B** | closed | v0.6.0 | `CorruptSkipped` counter |
| **D-M6** | Who closes external FileStore? | (A) app owns Close (B) Crew.Close always | **A** | closed | v0.6.0 | Crew closes only store it created |
| **D-M7** | When do AutoSave/`Put`s become visible to orchestrator inject/`Query`? | (A) live event-log / completion order (B) per-task buffer + commit at wave/stage barrier in **declaration order** (C) hybrid: raw Put immediate, orchestrator reads committed only | **B** | closed | v0.6.0 | Prompt path never sees in-flight siblings. See `docs/concurrency.md` |

---

## 3. Async beyond Staged (D-A1–D-A6) — closed 2026-08-21 · v0.6.0

Source: [`PLAN.memory-async.md`](PLAN.memory-async.md) §3.11 / §9.1. PR #31.

| ID | Question | Options | Choice | Status | Shipped | Notes |
|----|----------|---------|--------|--------|---------|-------|
| **D-A1** | Mixed Async/sync scheduling | (A) wave rule: ready Async together; sync alone; fold by declaration index (B) global serial except pure-Async subgraph | **A** | closed | v0.6.0 | Same contract as Staged barrier/fold |
| **D-A2** | Hierarchical agent resolution under async | (A) serial pre-resolve then waves (B) parallel lazy resolve | **A** | closed | v0.6.0 | |
| **D-A3** | `FailFast=false` after a task fails | (A) skip dependents only (B) abort whole crew | **A** | closed | v0.6.0 | `FailFast=true` (default) aborts Kickoff |
| **D-A4** | Default `AsyncMaxWorkers` | (A) 0 unlimited (B) GOMAXPROCS (C) 8 | **C** default **8**; **0 = unlimited** escape | closed | v0.6.0 | `NewCrew` sets 8; bare `Crew{}` leaves 0 unlimited by design |
| **D-A5** | `Task.Async` under `Process=Staged` | (A) ignore flag (B) error if set | **A** | closed | v0.6.0 | Stages own batching; G5 one-shot Warn |
| **D-A6** | New process constant vs flags | (A) Sequential/Hierarchical + `Task.Async` only (B) new `Process=Async` | **A** | closed | v0.6.0 | Optional `Process=DAG` alias later as **D-A7** |

---

## 4. Memory-async gaps (G1–G12) — closed 2026-08-21 · v0.6.0

Source: [`PLAN.memory-async.md`](PLAN.memory-async.md) §9.2. Not originally in D-M/D-A tables; closed in the same pass.

| ID | Question | Options | Choice | Status | Shipped | Notes |
|----|----------|---------|--------|--------|---------|-------|
| **G1** | Fold/commit order key | (A) index in `Crew.Tasks` (B) mandatory `Task.ID` | **A** | closed | v0.6.0 | No required Task.ID in v1 |
| **G2** | AutoSave on failed tasks | (A) only success (B) also failures | **A** | closed | v0.6.0 | Failures stay on output/logs |
| **G3** | Default `MemoryPolicy.Scope` | (A) always empty (B) `Crew.Name` when set | **B** | closed | v0.6.0 | |
| **G4** | Fate of `Memory bool` | (A) permanent v0.x alias (B) deprecate | **A** | closed | v0.6.0 | `true` ⇒ ensure InMemory for Kickoff |
| **G5** | Log when Async ignored under Staged | (A) silent (B) one-shot Warn | **B** | closed | v0.6.0 | Once per Kickoff |
| **G6** | Meaning of `CreatedAt` vs commit order | (A) CreatedAt = finish time; order = declaration (B) order = wall-clock | **A** | closed | v0.6.0 | |
| **G7** | FileStore multi-process | (A) single-writer v1, no flock (B) flock | **A** | closed | v0.6.0 | Path caller-trusted |
| **G8** | When AutoEmbed runs | (A) serial at barrier (B) parallel in workers | **A** | closed | v0.6.0 | |
| **G9** | D-M7 barrier on Staged | (A) yes, same as Async waves (B) Staged only live Save | **A** | closed | v0.6.0 | Closes Memory caveat on Staged |
| **G10** | Release packaging | (A) one minor with M1–M2+A1–A4 (B) trail FileStore) | **A** (M3+M4 also in v0.6.0) | closed | v0.6.0 | |
| **G11** | Oversized memory entry | (A) reject Put; AutoSave warn+capture (B) truncate (C) abort Kickoff | **A** | closed | v0.6.0 | `MaxMemoryEntryBytes` |
| **G12** | When to validate Context DAG | (A) Kickoff start vs planned waves (B) mid-wave | **A** | closed | v0.6.0 | `ErrTaskDependencyCycle`; same-wave hard error |

---

## 5. Streaming (D-S1–D-S14) — closed 2026-08-21 · v0.7.0

Source: [`PLAN.streaming.md`](PLAN.streaming.md) §9. PRs #35–#36.

| ID | Question | Options | Choice | Status | Shipped | Notes |
|----|----------|---------|--------|--------|---------|-------|
| **D-S1** | API shape | (A) `CallStream` on `LLM` (B) optional `StreamingLLM` | **B** | closed | v0.7.0 | Type assert; no break for Call-only LLMs |
| **D-S2** | Terminal chunk | (A) last delta may ride on `{Done:true}` (B) empty Done after last delta | **A** | closed | v0.7.0 | |
| **D-S3** | App sink attachment | (A) ctx + `Crew.WithStream` (B) Agent field only (C) on LLM) | **A** | closed | v0.7.0 | Mirrors Progress |
| **D-S4** | Which paths stream in v1 | (A) all Call sites (B) final text / no-tools only (C) all but structured | **B** | closed | v0.7.0 | ReAct+tools, structured stay on Call |
| **D-S5** | Progress stream metadata events | (A) none in v1 (B) stream_started/completed | **A** | closed | v0.7.0 | Telemetry is D-C\* |
| **D-S6** | Provider PR order | (A) all providers one PR (B) mock+openai first, then others | **B** | closed | v0.7.0 | xAI via openai inner |
| **D-S7** | Non-streaming LLM + sink set | (A) no deltas (B) one Delta+Done full text | **B** | closed | v0.7.0 | |
| **D-S8** | Size limit | (A) higher stream cap (B) cap text only (C) cap text **and** raw body bytes | **C** | closed | v0.7.0 | `MaxProviderResponseBytes` |
| **D-S9** | sink == nil | (A) still CallStream (B) always Call | **B** | closed | v0.7.0 | No surprise goroutines |
| **D-S10** | Partial tool-call streaming | (A) v1 (B) deferred | **B** | closed | — | Deferred |
| **D-S11** | Channel buffer | (A) unbuffered (B) 16 (C) 64 | **B** | closed | v0.7.0 | `DefaultStreamChanBuffer` |
| **D-S12** | StreamFunc panic | (A) crash Kickoff (B) recover + slog | **B** | closed | v0.7.0 | `emitStream` |
| **D-S13** | Concurrent-task demux | (A) deltas only (B) Task/Agent on chunk via executor (C) per-task sinks API | **B** | closed | v0.7.0 | `withTaskAgent` |
| **D-S14** | CallStream error contract | (A) `(chan, error)` setup (B) chan never nil; setup as first `{Err}`; bare close → incomplete/ctx; forbid Done∧Err | **B** | closed | v0.7.0 | Sentinels in `errors.go` |

**Spikes closed:** O-S3 → `CollectStream` is **public**.

---

## 6. Lifecycle events (D-C1–D-C10) — closed 2026-08-21 · v0.8.0

Source: [`PLAN.p2-callbacks-schema.md`](PLAN.p2-callbacks-schema.md) §9.1. PR #39.

| ID | Question | Options | Choice | Status | Shipped | Notes |
|----|----------|---------|--------|--------|---------|-------|
| **D-C1** | New API vs overload Progress | (A) expand Progress only (B) `CrewEvent` + `EventFunc` | **B** | closed | v0.8.0 | |
| **D-C2** | Progress fate in v0.x | (A) dual-emit forever (B) soft-deprecate Progress | **A** | closed | v0.8.0 | |
| **D-C3** | ReAct hook shape | (A) single `react_iteration` + llm_call pair (B) start/end only | **A** | closed | v0.8.0 | |
| **D-C4** | Bodies in events | (A) never in v1 (B) tiered detail | **A** | closed | v0.8.0 | Metadata-only |
| **D-C5** | OTEL in core | (A) depend on otel (B) example bridge only | **B** | closed | v0.8.0 | Zero new deps |
| **D-C6** | Kickoff correlation ID | (A) none (B) auto on ctx | **B** | closed | v0.8.0 | `KickoffID` |
| **D-C7** | Multiple EventFuncs | (A) single slot (B) handler slice | **A** | closed | v0.8.0 | Apps compose |
| **D-C8** | wave_* events | (A) skip (B) emit | **B** | closed | v0.8.0 | |
| **D-C9** | llm_call under streaming path | (A) one pair around CallOrStream (B) per delta | **A** | closed | v0.8.0 | |
| **D-C10** | EventFunc panic | (A) crash (B) recover | **B** | closed | v0.8.0 | `emitEvent` |

**Lean on spike O-C1:** include `model` via `LLM.Model()` in llm_call Attrs (metadata) — **implemented**.

---

## 7. JSON Schema remainder (D-J1–D-J12) — closed 2026-08-21 · v0.8.0

Source: [`PLAN.p2-callbacks-schema.md`](PLAN.p2-callbacks-schema.md) §9.2. PR #39.

| ID | Question | Options | Choice | Status | Shipped | Notes |
|----|----------|---------|--------|--------|---------|-------|
| **D-J1** | `$ref` scope | (A) local only (B) file (C) http | **A** | closed | v0.8.0 | No network fetch |
| **D-J2** | `$ref` + sibling keywords | (A) ignore siblings (B) apply as intersection | **B** | closed | v0.8.0 | |
| **D-J3** | `format` vocabulary | (A) none (B) allowlist (C) large set | **B** | closed | v0.8.0 | date-time, date, email, uri, uri-reference, uuid, ipv4, ipv6; **time** added later as D-JT1 |
| **D-J4** | Unknown `format` at runtime | (A) ignore (B) always error | **A** | closed | v0.8.0 | |
| **D-J5** | `const` | (A) defer (B) ship | **B** | closed | v0.8.0 | |
| **D-J6** | `if`/`then`/`else` | (A) defer (B) ship basic | **B** | closed | v0.8.0 | |
| **D-J7** | `not` | (A) defer (B) ship | **B** | closed | v0.8.0 | |
| **D-J8** | min/maxProperties, uniqueItems | (A) defer (B) ship | **B** | closed | v0.8.0 | |
| **D-J9** | unevaluated* | (A) ship full (B) defer | **B** | closed | — | Still StrictSchema-fail |
| **D-J10** | Boolean schemas true/false | (A) loose pass-through (B) draft-accurate | **B** | closed | v0.8.0 | true always ok; false fails |
| **D-J11** | String length unit | keep bytes vs switch to runes | **bytes** (`len`) | closed | v0.8.0 | Aligns D7 |
| **D-J12** | Ref depth / expansion caps | 32 / 256 | **yes** | closed | v0.8.0 | Anti bomb |

---

## 7A. Follow-ups opened/closed 2026-08-21 (product ack)

| ID | Question | Options | Choice | Status | Shipped | Notes |
|----|----------|---------|--------|--------|---------|-------|
| **D-JT1** | `format: time` (spike O-J2) | (A) ship RFC 3339 full-time (B) document deferral | **A** — `HH:MM:SS[.fff][Z\|±offset]` via `time.Parse("15:04:05.999999999Z07:00")` then fallback without offset | closed | next patch ≥ v0.8.x | Offset optional; date components rejected |
| **D-A7** | `Process=DAG` alias mechanism (A5) | (A) `const DAG = Sequential` + `WithAsyncAll` (B) new Process value `"dag"` (C) Crew field) | **A** — same wire string `"sequential"`; `"dag"` in JSON-subset maps to Sequential; no implicit Async | closed | process.go, crew.go, load.go | Naming sugar only; scheduler unchanged |

### 7A.1 M5 memory tools — shipped

Settled by product ack (A3); implemented on product request:

| ID | Question | Options | Choice | Status | Shipped |
|----|----------|---------|--------|--------|---------|
| **D-MT1** | One tool vs two | (A) two: recall_memory + remember (B) one memory tool with action | **A** | closed | memory_tools.go |
| **D-MT2** | Attachment | (A) explicit opt-in flag (B) auto when Memory=true | **A** — `Crew.EnableMemoryTools` default false; `NewRecallMemoryTool` / `NewRememberTool` always work | closed | crew.go |
| **D-MT3** | Recall query | (A) text only (B) embedding only (C) text + embedding | **C** — text Query; embed query when `Crew.Embed` set | closed | memory_tools.go |
| **D-MT4** | remember visibility vs D-M7 | (A) immediate Put, outside wave buffer (B) buffered like AutoSave | **A** | closed | memory_tools.go |
| **D-MT5** | Recall budget | (A) MemoryPolicy limits (B) tool arg (C) inherit `MaxToolOutputBytes` | **C** — `MaxChars=MaxToolOutputBytes`; Limit from policy | closed | memory_tools.go |

### 7A.2 D-S10 follow-up — settled design (awaiting demand, product ack A4)

| ID | Question | Options | Choice | Status |
|----|----------|---------|--------|--------|
| **D-ST1** | Partial tool-call chunk shape | (A) extend StreamChunk (B) separate `ToolCallDelta`/type | **B** | closed (unscheduled) |
| **D-ST2** | Partial JSON handling | (A) provider assembles, emit on complete (B) pass partials through | **A** | closed (unscheduled) |
| **D-ST3** | Tool-final text turn streams | (A) yes (B) buffered | **A** | closed (unscheduled) |
| **D-ST4** | Provider scope | (A) all at once (B) OpenAI first | **B** | closed (unscheduled) |

### 7A.3 D-J9 follow-up `unevaluated*` — settled design (awaiting demand, product ack A5)

| ID | Question | Options | Choice | Status |
|----|----------|---------|--------|--------|
| **D-JE1** | Annotation model scope | (A) full 2020-12 annotation vocab (B) minimal "evaluated set" per object/array | **B** | closed (unscheduled) |
| **D-JE2** | Interaction with $ref/allOf | (A) per-node only (B) eval-set merges across resolved applicators | **B** | closed (unscheduled) |
| **D-JE3** | Boolean values as unevaluated* | (A) allow bool form for properties only (B) schema maps only in v1 | **B** | closed (unscheduled) |

## 7B. P3 Phase 0 (product ack 2026-08-24 + remainder 2026-09-16)

Source: [`PLAN.p3-flows-tools-yaml-training.md`](PLAN.p3-flows-tools-yaml-training.md) §9. **All Phase-0 IDs closed** (D-F1–D-F12, D-T1–D-T10, D-Y1–D-Y10, D-X1–D-X8). Trains T, F, Y, and X shipped.

| ID | Question | Options | Choice | Status | Shipped | Notes |
|----|----------|---------|--------|--------|---------|-------|
| **D-F1** | Runner style | (A) new `Process` value (B) separate `Flow[S]` type | **B** | closed | flow.go | Same value-pattern as `AgenticLoop`; `Process.valid()` unchanged (aligns D-A6 / P-A5) |
| **D-F2** | Step registration | (A) struct tags/reflection (B) func builder `Listen(name, fn, deps...)` | **B** | closed | flow.go | Explicit, typed, testable; no reflection |
| **D-F3** | Generic state | (A) `any`/map bag (B) `Flow[S any]` | **B** | closed | flow.go | go1.24 generics; typed state, not a Context bag |
| **D-F4** | Starts | (A) implicit zero-dep (B) explicit `Start` only (C) both | **C** | closed | flow.go | Zero-dep steps are starts; `Start` is optional marker; `Start` **with** deps is an error |
| **D-F5** | State locking | (A) library locks per step (B) user-owned sync | **B** | closed | flow.go | Documented ownership; library does not lock `S` (same contract as StreamFunc/EventFunc) |
| **D-F6** | Router result | (A) exact registered names (B) prefix match | **A** | closed | flow.go | Unknown name → `ErrFlowUnknownStep` |
| **D-F7** | Events | (A) new types `flow_step_*` (B) reuse `Phase` | **A** | closed | event.go | Typed constants; metadata-only (D-C4) |
| **D-F8** | ContinueOnError storage | (A) mutate user state (B) `FlowResult.Errors` | **B** | closed | flow.go | Do not pollute `S` |
| **D-F9** | Concurrent `Run` on same flow | (A) allow (B) single-flight | **B** | closed | flow.go | `ErrFlowRunning` (same as `ErrCrewRunning`) |
| **D-F10** | Join semantics (multi-dep) | (A) all deps (B) any dep | **A** | closed | flow.go | “Any” is what Router is for |

Closed in this pass (P3 Phase 0 remainder, 2026-09-16):

| ID | Question | Options | Choice | Status | Shipped | Notes |
|----|----------|---------|--------|--------|---------|-------|
| **D-F11** | Cancellation | (A) hard cancel mid-step (B) ctx aborts next barrier + fail-fast default true | **B** — ctx aborts at next barrier; fail-fast default true | closed | flow.go | Symmetric with D-M7 barrier; single-flight already in D-F9 |
| **D-F12** | Parallel step trace order | (A) completion order (B) fold by registration order | **B** — fold by registration order | closed | flow.go | Same doctrine as D-M7/G1/G6/D-X8 |

### Tools (D-T1–D-T10) — closed 2026-09-16

| ID | Question | Options | Choice | Status | Shipped | Notes |
|----|----------|---------|--------|--------|---------|-------|
| **D-T1** | HTTP tool in `tools` pkg | yes | **yes** | closed | tools/http.go | `tools.HTTPFetch` |
| **D-T2** | Allowlist default | (A) deny-by-default (B) public-net allow | **A** | closed | tools/http.go | Empty allowlist rejects all |
| **D-T3** | Jail helper sharing | extract shared internal helper | **yes** | closed | tools/urlguard.go, internal/pathjail | Extracted from websearch.go / task.go |
| **D-T4** | Redirect policy | max 3, re-validate each hop | **yes** | closed | tools/http.go | Reuse SSRF checks per hop |
| **D-T5** | File write | off by default, explicit `AllowWrite` | **yes** | closed | tools/files.go | `tools.FileWrite` opt-in |
| **D-T6** | Byte caps | reuse `MaxToolOutputBytes`; separate input cap | **single cap reuse** v1 | closed | tools/http.go, tools/files.go | Parity with current tools |
| **D-T7** | Binary content | reject by default (NUL/check), opt `AllowBinary` | **reject default** | closed | tools/files.go | NUL byte check on read |
| **D-T8** | HTTP methods default | GET only | **yes** | closed | tools/http.go | Caller can extend via option |
| **D-T9** | RAG helper | (A) none, docs pattern (B) `tools.MemoryQueryTool` | **A** v1 | closed | docs/rag.md, examples/rag_file | Example carries the pattern; no vector DB in core |
| **D-T10** | Tool naming | `tools.HTTPFetch`, `tools.FileRead`, `tools.FileWrite` | **as written** | closed | tools/http.go, tools/files.go | |

### YAML (D-Y1–D-Y10) — closed 2026-09-16

| ID | Question | Options | Choice | Status | Shipped | Notes |
|----|----------|---------|--------|--------|---------|-------|
| **D-Y1** | Parser | (A) JSON-subset in core (B) yaml dep (C) submodule | **A**, C deferred | closed | load.go | Preserves `P-DEPS` (stdlib only); full YAML stays in optional submodule |
| **D-Y2** | API entry | `LoadCrew(io.Reader)` / `LoadCrewFile` | **both** | closed | load.go | |
| **D-Y3** | Build wiring | reference maps for llm/tools/guardrails | **yes** | closed | load.go | No code from file; fail closed on unknown refs |
| **D-Y4** | Validation | internal JSON Schema via P2 validator | **yes** | closed | load_schema.go | Reuses `schema.go` + pointer paths |
| **D-Y5** | Unknown refs | fail closed at Build | **yes** | closed | load.go | |
| **D-Y6** | Context refs | name-first, index fallback | **name-first** | closed | load.go | Same DAG check as runtime |
| **D-Y7** | Field parity with Go structs | full vs subset | **subset + docs table** | closed | docs/declarative.md | Stable surface; documented |
| **D-Y8** | Interpolation | none in v1 (no env expansion) | **none** | closed | load.go | Wires env in Go |
| **D-Y9** | Size cap | 1 MiB reader cap | **yes** | closed | load.go | Anti-bomb |
| **D-Y10** | Error format | `ValidationError` pointer paths | **reuse** | closed | load.go | |

### Training/export (D-X1–D-X8) — closed 2026-09-16

| ID | Question | Options | Choice | Status | Shipped | Notes |
|----|----------|---------|--------|--------|---------|-------|
| **D-X1** | Recorder attachment | `Crew.Tracer` field / `WithTracer` | **field + option** | closed | trace.go | Idiomatic options pattern |
| **D-X2** | Record emission point | post-execute (post-guardrail? filter?) | **post-execute, pre-guardrail + filter** | closed | crew.go | Filter decides publication |
| **D-X3** | Format | JSONL | **yes** | closed | trace.go | Append-friendly |
| **D-X4** | Bodies | metadata-only default; `WithTraceBodies(true)` opt-in | **opt-in** | closed | trace.go | Aligns D-C4; redaction stays on |
| **D-X5** | Save path safety | caller-trusted path or jail option | **caller-trusted + 0600** | closed | trace.go | |
| **D-X6** | Filter hook | `WithTraceFilter(func(TaskTraceRecord) bool)` | **yes** | closed | trace.go | |
| **D-X7** | Concurrency | recorder serializes records under mutex | **mutex** | closed | trace.go | Fold order preserved |
| **D-X8** | Async wave records | fold order vs completion | **fold order + KickoffID + wave label** | closed | crew.go | Deterministic with D-M7 |

## 7C. Token usage (D-U1–D-U10) — closed 2026-12-04 · v1.2.0

Source: [`PLAN.usage.md`](PLAN.usage.md) §9. PRs #61–#64.

| ID | Question | Options | Choice | Status | Shipped | Notes |
|----|----------|---------|--------|--------|---------|-------|
| **D-U1** | How providers report | (A) context sink `ReportUsage(ctx, u)` (B) optional interface `UsageLLM` returning usage per call (C) `LastUsage()` method on the client | **A** | closed | v1.2.0 | no interface change, survives wrappers, concurrency-safe. (C) is racy under Async waves; (B) needs a parallel method for every call style. |
| **D-U2** | Collector shape | (A) concrete `*UsageCollector` (B) interface `UsageSink` | **A** | closed | v1.2.0 | simplest; an app needing custom handling reads `Total()` or listens to events. |
| **D-U3** | `TotalTokens` and cache | (A) input + output (B) input + output + cache write | **A** | closed | v1.2.0 | with `CacheReadTokens` documented as a subset of input and `CacheWriteTokens` reported separately (Anthropic bills it on top). Matches each provider's own "total". |
| **D-U4** | Agent key | (A) `Agent.Role` (B) pointer identity (C) new `Agent.ID` | **A** | closed | v1.2.0 | roles are already the human key in events and outputs; duplicates aggregate (documented). |
| **D-U5** | Event shape | (A) `Attrs` keys (B) new `CrewEvent.Usage` field | **A** | closed | v1.2.0 | keeps `CrewEvent` stable; JSON stays flat. |
| **D-U6** | Failed calls | (A) count what the provider reported (B) count only successful outputs | **A** | closed | v1.2.0 | reflects billing. |
| **D-U7** | OpenAI stream usage | (A) on by default + opt-out (B) off by default | **A** | closed | v1.2.0 | otherwise streaming crews show zero usage; opt-out for gateways that reject `stream_options`. |
| **D-U8** | Cost / pricing | (A) out of core (B) price table in core | **A** | closed | v1.2.0 | prices change; apps multiply `Usage` by their own table. |
| **D-U9** | Flow totals | (A) `FlowResult.Usage` (B) none | **A** | closed | v1.2.0 | cheap, same collector. |
| **D-U10** | Trace export | (A) `TaskTraceRecord.Usage` always (B) only with bodies | **A** | closed | v1.2.0 | metadata, not bodies. |

**Open follow-up:** whether Groq and Ollama `/v1` accept `stream_options` (D-U7 default). OrcaRouter confirmed 2026-12-04; opt-out `WithStreamUsage(false)`.

---

## 7D. Execution hooks (D-H1–D-H12) — closed 2026-12-04 · v1.3.0

Source: [`PLAN.hooks.md`](PLAN.hooks.md) §9 (§9.2 implementation details, §9.3 pre-release review fixes). PRs #66–#70.

| ID | Question | Choice | Alternative rejected | Status | Shipped | Notes |
|----|----------|--------|----------------------|--------|---------|-------|
| **D-H1** | Interception points | Four: before/after model, before/after tool | Python's full `@on` catalogue (boundaries, steps) — §12 | closed | v1.3.0 |  |
| **D-H2** | Scope | Per crew (`WithHooks`) and per ctx (`ContextWithHooks`); no global registry | Global registry (Python default) — process-wide state, test leakage | closed | v1.3.0 |  |
| **D-H3** | Order | Registration order; ctx (outer) before crew (inner) on before-points, reversed on after-points | Flat registration order for both | closed | v1.3.0 |  |
| **D-H4** | Block mechanism | Return an error; `Block(reason, source)` / `*BlockedError`, `errors.Is(err, ErrBlocked)` | `return false` (Python legacy) — no reason | closed | v1.3.0 |  |
| **D-H5** | Hook errors / panics | **Fail-closed**: block | Fail-open (Python) | closed | v1.3.0 | Extended in review (PR #70): typed-nil errors and blocks inside delegated coworkers also fail closed |
| **D-H6** | Message edits | Apply to this call only (hooks get a copy) | Persist into the conversation (Python mutates in place) | closed | v1.3.0 |  |
| **D-H7** | `Purpose` field | String constants exported (`PurposeReact`, …) so hooks can skip evaluator/manager calls | No purpose; hooks infer from messages | closed | v1.3.0 |  |
| **D-H8** | Scoping | Helper wrappers `ForTools` / `ForAgents` | Filter fields on `Hooks` | closed | v1.3.0 | `ForAgents` also matches delegated calls (`DelegatedBy`, PR #70) |
| **D-H9** | Human-in-the-loop | `RequireApproval` with an app-provided func; no built-in prompt | `request_human_input` on the context (Python) | closed | v1.3.0 |  |
| **D-H10** | Telemetry | `hook_blocked` event only | Event per dispatch (Python `HookDispatchedEvent`) — noisy | closed | v1.3.0 |  |
| **D-H11** | Refactor first | PR 1 funnels every call through choke points before hooks exist | Add hooks at each of ~14 sites | closed | v1.3.0 |  |
| **D-H12** | Streaming | After hooks see the assembled text; streamed deltas are not recalled | Buffer the stream when after hooks exist (defeats streaming) | closed | v1.3.0 |  |

---

## 7E. Flow persistence (D-P1–D-P12) — closed 2026-12-12 · v1.4.0

Source: [`PLAN.persistence.md`](PLAN.persistence.md) §9. PRs #72 (plan), #73 (checkpoints + `Resume`), #74 (`FileFlowStore`), #75 (pause: D-P5–D-P8); released in v1.4.0.

| ID | Question | Choice | Alternative rejected | Status | Shipped | Notes |
|----|----------|--------|----------------------|--------|---------|-------|
| **D-P1** | Checkpoint granularity | At every barrier (after each wave) plus the initial state | Per step (parallel steps share `S`, so a mid-wave snapshot is not consistent); only on pause (no crash recovery) | closed | PR #73 | |
| **D-P2** | State encoding | `encoding/json` of `S` (exported fields only; documented) | `encoding/gob`; a user codec interface (can be added later without breaking) | closed | PR #73 | |
| **D-P3** | Stores in core | `FlowStore` interface + memory + file store | SQLite (needs a cgo or external driver — breaks P-DEPS) | closed | PRs #73, #74 | |
| **D-P4** | Run identity | Run ID = the run's `KickoffID`, returned in `FlowResult.RunID` / `PausedError` | Caller-chosen id (can be added as an option later) | closed | PR #73 | |
| **D-P5** | Resuming a paused step | Re-run the step from its start with feedback in ctx; steps must be idempotent up to the pause | Continuations (not possible in Go without keeping the goroutine alive) | closed | PR #75 | |
| **D-P6** | Pause from inside a crew | A `*PausedError` from a hook/approver stops the Kickoff (tool not run), like a delegated block; distinct from `ErrBlocked` | Treat pause as a block (loses the "resume later" meaning) | closed | PR #75 | |
| **D-P7** | Crew progress before a pause | Re-run the crew from scratch on resume; approvals are found by key | Task-level output cache inside the checkpoint (later, own plan) | closed | PR #75 | |
| **D-P8** | Feedback shape | `FlowFeedback{Key, Approved, Reason, Text}` matched by pause key, several per resume | Free-form `map[string]any`; one feedback per run | closed | PR #75 | |
| **D-P9** | Graph changes between runs | Fingerprint (names, kinds, deps) must match, else `ErrFlowMismatch`; state migrations are the app's job | Best-effort resume of matching names (silent wrong results) | closed | PR #73 | |
| **D-P10** | Concurrent resumes | Optimistic: `Save` requires `seq = last + 1`, else `ErrFlowConflict`; at-least-once step execution documented | Distributed lock in the interface (too much for a library) | closed | PRs #73, #74 | |
| **D-P11** | Store failure | Fail the run (`ErrFlowStore`) | Log and continue (silently not durable) | closed | PR #73 | |
| **D-P12** | History API | `Load(runID, seq)` + `History(runID, after, limit)`, read-only; file store `WithFlowKeep(n)` prune | Full query API (filters by status/time) — later | closed | PRs #73, #74 | |

**Implementation note (PR #74):** the file store writes one JSON file per checkpoint published with a hard link instead of one JSONL file per run plus a lock file; the seq check (D-P10) then holds across processes with no lock to go stale.

---

## 7F. Flow state inspection (D-I1–D-I10) — closed 2026-12-22 · v1.5.0

Source: [`PLAN.inspect.md`](PLAN.inspect.md) §9. PRs #77 (plan), #78 (comparison), #79 (read-only store and CLI), #80 (docs); released in v1.5.0.

| ID | Question | Choice | Alternative rejected | Status | Shipped | Notes |
|----|----------|--------|----------------------|--------|---------|-------|
| **D-I1** | Comparison API | `CompareFlowState` (raw JSON) and `CompareFlowCheckpoints` (status, state, steps, usage) | Only one of the two | closed | PR #78 | |
| **D-I2** | Granularity | Objects key by key; arrays and scalars as one value (Python parity) | Element-wise arrays (needs an LCS; noisy) | closed | PR #78 | |
| **D-I3** | Path format | JSON Pointer (RFC 6901) | Dotted paths (ambiguous) | closed | PR #78 | |
| **D-I4** | Number equality | Exact decimal value (`1` = `1.0`) | Raw text; float64 | closed | PR #78 | Canonical form, no `math/big` |
| **D-I5** | CLI | `cmd/crewai-flow` in the same module | API only; separate module | closed | PR #79 | |
| **D-I6** | Read-only access | `WithFlowReadOnly()` option | Separate read-only type | closed | PR #79 | |
| **D-I7** | Listing runs | `(*FileFlowStore).Runs` only | Add to `FlowStore` (breaks custom stores) | closed | PR #79 | |
| **D-I8** | Secrets in output | Print as stored; optional `-redact` | Always redact | closed | PR #79 | `RedactFlowCheckpoint` exported |
| **D-I9** | Terminal safety | Escape C0/C1/bidi in output | Trust the data | closed | PR #79 | |
| **D-I10** | Version | v1.5.0, additive | Patch release | closed | v1.5.0 | |

---

## 8. Standing product choices (P-*)

Roadmap-level choices not owned by a single epic table. Update when product direction changes.

| ID | Question | Options | Choice | Status | Notes |
|----|----------|---------|--------|--------|-------|
| **P-DEPS** | External modules in core | (A) allow (B) stdlib only | **B** | closed | Core design principle |
| **P-FC-REACT** | Native function calling vs ReAct | (A) ReAct only (B) native only (C) keep both | **C** — ReAct default/fallback; native opt-in | closed | Revisit if ReAct cost dominates |
| **P-MODULE** | Go module path | historical forks vs `github.com/rhgs/crewai-go` | **`github.com/rhgs/crewai-go`** | closed | Published |
| **P-XAI-OAUTH** | Hard-coded xAI OAuth client defaults | (A) invent defaults (B) configurable until official docs | **B** | open | RFC 8628; fix when xAI publishes |
| **P-STREAM-SHAPE** | Streaming API (historical open item) | (A) CallStream on LLM (B) StreamingLLM | **B** | closed | Superseded by D-S1; v0.7.0 |
| **P-M5** | Agent memory tools `recall_memory` / `remember` | (A) ship (B) defer | **A** | closed | Shipped (D-MT1–D-MT5) |
| **P-A5** | `Process=DAG` alias | (A) ship (B) defer | **A** | closed | Shipped as D-A7 (`DAG` = Sequential + `WithAsyncAll`) |

---

## 9. Open decisions

Deferred / open items with unblock conditions and pre-allocated IDs: [`PLAN.deferred-backlog.md`](PLAN.deferred-backlog.md) ([PT](PLAN.deferred-backlog.pt-BR.md)).

Nothing in D1–D7, D-M\*, D-A\*, G\*, D-S\*, D-C\*, D-J\*, **D-F1–D-F12**, **D-T1–D-T10**, **D-Y1–D-Y10**, **D-X1–D-X8**, **D-U1–D-U10**, **D-H1–D-H12**, **D-P1–D-P12** is open for re-litigation without a new ID.

| ID | Topic | Status | Next step |
|----|-------|--------|-----------|
| **P-XAI-OAUTH** | Official xAI OAuth client_id / endpoints | open | Update defaults when xAI documents them (D-XA*) |
| ~~**P-M5**~~ | Memory tools | **closed** | Shipped: `EnableMemoryTools` + `recall_memory` / `remember` |
| ~~**P-A5**~~ | `Process=DAG` alias | **closed** | Shipped: `const DAG = Sequential` + `WithAsyncAll` (D-A7) |
| **D-S10** follow-up | Native tool-call partial streaming | deferred — design settled (D-ST1–D-ST4) | Implement only on demand |
| **D-J9** follow-up | unevaluatedProperties/Items | deferred — design settled (D-JE1–D-JE3) | Implement only on demand |
| ~~**D-F11**~~ | Flow cancel / fail-fast default | **closed 2026-09-16** | ctx aborts next barrier + fail-fast default true |
| ~~**D-F12**~~ | Parallel Flow step trace order | **closed 2026-09-16** | Fold by registration order |
| ~~**D-T1–D-T10**~~ | P3 HTTP/files/RAG tools | **closed 2026-09-16** | See §7B-tools |
| ~~**D-Y1–D-Y10**~~ | P3 JSON-subset YAML | **closed 2026-09-16** | See §7B-yaml |
| ~~**D-X1–D-X8**~~ | P3 TraceRecorder | **closed 2026-09-16** | See §7B-train |
| ~~**O-J2**~~ | `format: time` | **closed → D-JT1 (ship)** | Implemented in `schema.go` |

When closing an open item: move it into the right section table, set **Status=closed**, fill **Choice** and **Shipped**, and leave a one-line note here.

---

## 10. Changelog of this document

| Date | Change |
|------|--------|
| 2026-08-21 | Initial living log: D1–D7, D-M\*, D-A\*, G\*, D-S\*, D-C\*, D-J\*, P-\* |
| 2026-08-21 | Mark D-C\* / D-J\* shipped in **v0.8.0** |
| 2026-08-21 | Product ack (A1–A5): O-J2 → **D-JT1** (ship time); M5 → D-MT1–D-MT5 settled-unscheduled; D-S10 → D-ST1–D-ST4; D-J9 → D-JE1–D-JE3; A5 stays deferred |
| 2026-08-24 | P3 Phase 0 partial: **D-F1–D-F10** closed (B/B/B/C/B/A/A/B/B/A). D-F11/D-F12 and D-T\*/D-Y\*/D-X\* still open. |
| 2026-09-16 | P3 Phase 0 complete: **D-F11/D-F12** + **D-T1–T10** + **D-Y1–Y10** + **D-X1–X8** closed (30 IDs). No code change yet — Phase 1 trains still unstarted. |
| 2026-09-16 | P3 Train T shipped: HTTPFetch + FileRead/FileWrite + urlguard/pathjail extract; D-T1–T10 **Shipped** filled. |
| 2026-09-16 | P3 Train F shipped: `Flow[S]` + Start/Listen/Router; D-F1–D-F12 **Shipped** filled. |
| 2026-09-16 | P3 Train Y shipped: LoadCrew/LoadCrewFile + Build maps; D-Y1–D-Y10 **Shipped** filled. |
| 2026-09-16 | P3 Train X shipped: TraceRecorder JSONL; D-X1–D-X8 **Shipped** filled. |
| 2026-09-17 | **v0.9.0** tagged — P3 trains T+F+Y+X bundled (PRs #48–#53). |
| 2026-09-20 | **P-M5** shipped: `recall_memory` / `remember` + `EnableMemoryTools`; D-MT1–D-MT5 **Shipped** filled. |
| 2026-09-20 | **P-A5** shipped as **D-A7**: `DAG` aliases Sequential; `WithAsyncAll`; JSON `"dag"` maps to Sequential. |
| 2026-12-11 | Backfill: **D-U1–D-U10** (token usage, closed 2026-12-04, shipped v1.2.0) and **D-H1–D-H12** (execution hooks, closed 2026-12-04, shipped v1.3.0, review fixes PR #70). |
| 2026-12-12 | **D-P1–D-P12** (Flow persistence) confirmed; D-P1–D-P4 and D-P9–D-P12 shipped in PRs #73/#74, D-P5–D-P8 with the pause PR. |
| 2026-12-23 | **D-I1–D-I10** (Flow state inspection, confirmed 2026-12-22) shipped in PRs #78/#79, released in v1.5.0. D-P5–D-P8 marked shipped in PR #75. |

---

## 11. Related docs

| Doc | Role |
|-----|------|
| [`PLAN.md`](PLAN.md) | Roadmap and maturity |
| [`docs/concurrency.md`](../docs/concurrency.md) | Runtime contract for parallel groups (implements D-M7, D-A1, G1, G9, G12, …) |
| Epic `PLAN.*.md` | Full rationale and rejected alternatives in prose |
