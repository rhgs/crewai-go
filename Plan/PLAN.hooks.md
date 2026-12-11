# Plan — Execution hooks (intercept model and tool calls)

> **Languages:** **English** (current) · [Português](PLAN.hooks.pt-BR.md)

> **Status:** **Shipped in v1.3.0** (2026-12-11): PR 1 choke points #66, PR 2 core hooks #67, PR 3 helpers + example #68, PR 4 docs + release #69.
> **Decisions:** D-H1–D-H12 **confirmed** (§9).
> **Related:** `executor.go` (ReAct loop; its `callLLMTextEvent` / `callLLMPlainEvent` were replaced by `invoke.go` in PR 1), `toolcall.go` (native tools, `ToolTrace`), `structured.go` (gather + structured capture), `loop.go` (plan / evaluate / rewrite), `crew.go` (manager call, `execute`), `stream.go` (`callLLMText`), `delegation.go` / `memory_tools.go` (tools that reach other agents and stores), `event.go`, `usage.go` (the ctx-chain pattern this plan reuses).
> **Upstream reference:** CrewAI Python "Execution Hooks" (`crewai.hooks`, `@on(InterceptionPoint.…)`, legacy `@before_llm_call` / `@after_llm_call` / `@before_tool_call` / `@after_tool_call`), docs.crewai.com/en/learn/execution-hooks, llm-hooks, tool-hooks (read 2026-12-04).
> **Constraints:** zero external dependencies; **v1.x is additive** — no change to `LLM`, `ToolCallingLLM`, `StreamingLLM`, `Tool` or any exported signature. Quality gates: coverage ≥ 90% on touched packages, race-clean, docs EN + pt-BR, CHANGELOG.

---

## 0. Why

| Capability | Today (v1.2.0) | Gap |
|---|---|---|
| **Observe** | `WithEvents` / `WithProgress` see LLM and tool calls after the fact. | Read-only; cannot change or stop anything. |
| **Validate output** | Task and crew guardrails check the *final* output. | Too late for side effects: a tool that sends e-mail, writes a file or calls an API has already run. |
| **Approve a tool** | Not possible. | No human-in-the-loop gate before `http_fetch`, `write_file`, MCP tools, delegation. |
| **Rewrite a prompt / response** | Only by writing a wrapper `LLM` per agent, which loses the optional `ToolCallingLLM` / `StreamingLLM` interfaces unless re-implemented. | Redaction, policy injection, response sanitising need boilerplate. |
| **Parity** | CrewAI Python has had model/tool hooks since 2025 and unified them under `@on` in 1.15.x. | Second most visible gap after token usage (shipped in v1.2.0). |

**Non-goals (this plan):**
- Execution-boundary and step hooks (`EXECUTION_START`, `INPUT`, `OUTPUT`, `PRE_STEP` / `POST_STEP`). In Go the caller owns the code around `Kickoff` and Flow steps are plain functions, so these add little; events already cover observation (§12).
- A global, process-wide hook registry (Python's `@on` default). Hooks are scoped to a crew or a ctx (D-H2).
- A built-in interactive prompt. Approval is a Go func; apps read stdin, a chat or a queue themselves (D-H9).
- Declarative hooks in the JSON/YAML crew loader.
- Fail-open: a hook error never lets a call through silently (D-H5).

---

## 1. Baseline (code truth as of v1.2.0)

### 1.1 Where the core calls an LLM

| Site | Path | Call |
|---|---|---|
| `executor.go` `callLLMPlainEvent` | ReAct loop (tools) | `LLM.Call` |
| `executor.go` `callLLMTextEvent` → `stream.go` `callLLMText` | no-tools answer, streaming-aware | `CallStream` or `Call` |
| `toolcall.go:224` | native tool calling | `CallWithTools` |
| `structured.go:214` / `:278` / `:424` | structured output: ReAct gather, native gather, capture tool | `Call` / `CallWithTools` |
| `loop.go:183` / `:215` / `:227` / `:249` | agentic loop: plan, evaluate, evaluate-repair, rewrite | `Call` |
| `crew.go:1281` | hierarchical manager delegation | `Call` |

Only the two `executor.go` sites emit `llm_call_*` events today; the others call the LLM directly.

### 1.2 Where the core calls a tool

| Site | Path | Input |
|---|---|---|
| `executor.go:126` | ReAct loop | `Action Input:` text |
| `structured.go:236` | structured ReAct gather | text |
| `toolcall.go:282` | native tool calling | JSON arguments (size/depth-checked before) |
| `structured.go:299` | structured native gather | JSON arguments |

Delegation (`delegate_to_coworker`), memory tools (`recall_memory` / `remember`), MCP tools and `tools/*` all go through these four sites, so tool hooks cover them for free.

After a successful call each site truncates the output (`truncateToolOutput`, `MaxToolOutputBytes`) and collects `FactSource` facts.

---

## 2. Goals

1. One hook type per boundary — before/after model call, before/after tool call — that sees every call site in §1.
2. Hooks can **observe**, **modify** (messages, tool input, response, tool output) or **block**.
3. A blocked tool call is reported to the model as an observation and the run continues (Python parity); a blocked model call fails the call.
4. Ready-made helpers for the two common cases: scope a hook to tools/agents, and require approval.
5. Near-zero cost when no hook is attached (one ctx lookup and at most one small allocation per call; see `BenchmarkKickoffNoHooks`).
6. Works inside and outside `Kickoff` (ctx-based, like `ContextWithUsage`).

---

## 3. Public API sketch (root package)

> Sketch as proposed. The shipped API adds `ModelCall.Blocked`, `DelegatedBy` (both types), `ToolInvocation.Facts`, `BlockedError.Err`, the `ApproveFunc` type and `ApprovalSource`; see `hooks.go`, `docs/hooks.md` and §9.2–§9.3.

### 3.1 Types

```go
// ModelCall describes one LLM request. Before hooks may edit Messages and
// Tools; after hooks may edit Response / ToolResponse.
type ModelCall struct {
    Agent     string        // role on ctx
    Task      string        // task label, "" outside a task
    Model     string
    Purpose   string        // "react", "answer", "tools", "gather", "structured", "plan", "evaluate", "rewrite", "manager" (D-H7)
    Iteration int
    Messages  []Message     // copy; edits apply to this call only (D-H6)
    Tools     []ToolSpec    // native tool-calling calls only; may be filtered
    Response     string            // after: text response
    ToolResponse *ToolCallResponse // after: native response
    Err       error         // after: the call's error, read-only
}

// ToolInvocation describes one tool call. Before hooks may edit Input;
// after hooks may edit Output.
type ToolInvocation struct {
    Agent, Task, Tool string
    CallID    string // native tool-call id, "" on ReAct
    Native    bool
    Iteration int
    Input     string // ReAct text or JSON arguments
    Output    string // after: truncated output the model will see
    Err       error  // after: the tool's error, read-only
    Blocked   bool   // after: a before hook blocked the call
}

type ModelHook func(ctx context.Context, c *ModelCall) error
type ToolHook  func(ctx context.Context, t *ToolInvocation) error

// Hooks groups the four interception points. Nil fields are skipped.
type Hooks struct {
    BeforeModelCall ModelHook
    AfterModelCall  ModelHook
    BeforeToolCall  ToolHook
    AfterToolCall   ToolHook
}
```

### 3.2 Blocking — D-H4, D-H5

```go
// ErrBlocked is matched with errors.Is by every *BlockedError.
var ErrBlocked = errors.New("crewai: blocked by hook")

type BlockedError struct {
    Reason string // shown to the model on tool blocks
    Source string // e.g. "approval-gate"; for logs/events
}
func Block(reason, source string) error // returns *BlockedError
```

- A before hook returns `nil` → proceed (with any edits); returns an error → **block**.
- Any non-nil error blocks, not only `*BlockedError` (fail-closed, D-H5). A hook that panics is recovered and treated as a block with `Source: "panic"`.
- Tool block: the tool does not run; the model receives `Observation: Tool "<name>" blocked: <reason>`; the run continues. `ToolTrace` records it (new field `Blocked bool`).
- Model block: the call returns the error, wrapped as usual (`agent "X": …`); `errors.Is(err, ErrBlocked)` holds through Kickoff.
- After hooks returning an error: model → the call fails with it; tool → the output is replaced by the block message (the result is withheld from the model). Same fail-closed rule.

### 3.3 Attaching — D-H2, D-H3

```go
func (c *Crew) WithHooks(h ...Hooks) *Crew          // appended, run in order
func ContextWithHooks(ctx context.Context, h Hooks) context.Context
```

- Hooks chain like usage collectors: ctx-attached hooks (outer, app) run **before** crew hooks (inner) for before-points and **after** them for after-points (onion order, D-H3).
- `Flow.Run` passes ctx through, so `ContextWithHooks` covers crews kicked off inside flow steps.

### 3.4 Helpers — D-H8, D-H9

```go
func ForTools(names []string, h Hooks) Hooks   // tool points fire only for these tools
func ForAgents(roles []string, h Hooks) Hooks  // all points fire only for these roles

// RequireApproval blocks the named tools unless approve returns true.
// approve may block (stdin, chat, queue); it must honour ctx.
func RequireApproval(tools []string, approve func(ctx context.Context, t *ToolInvocation) (bool, error)) Hooks
```

### 3.5 Events — D-H10

New `EventHookBlocked = "hook_blocked"` with `Agent`, `Task`, and `Attrs{"point", "tool", "reason", "source"}`. Emitted only on blocks (no event per dispatch).

---

## 4. Core integration

### 4.1 One choke point per call kind (PR 1, no behaviour change)

> As shipped: `modelCall`, `modelCallReAct` (ReAct turns, returns the offered specs), `modelCallText` (streaming-aware), `modelCallWithTools` (returns the offered specs) and `invokeTool(ctx, a, t, tool, ToolInvocation) toolRun`; callers log and emit progress, and stop on `toolRun.Abort`.

Refactor every site in §1.1 to go through three internal funcs, and every site in §1.2 through one:

```go
func modelCall(ctx, a *Agent, t *Task, purpose string, iter int, msgs []Message) (string, error)
func modelCallWithTools(ctx, a, t, purpose, iter, msgs, specs) (*ToolCallResponse, error)
func modelCallStream(...)          // wraps callLLMText
func invokeTool(ctx, a, t, tool Tool, inv *ToolInvocation) (output string, failed bool)
```

`invokeTool` owns: before hooks → `tool.Call` → truncation → `FactSource` → after hooks → progress event. This removes four copies of the same logic and fixes the gap where the structured and loop paths emit no `llm_call_*` events (D-H11).

### 4.2 Hook dispatch (PR 2)

- `hooksFromCtx(ctx)` walks the chain; empty chain → direct call (fast path).
- Before: copy `Messages` (`slices.Clone`) and `Tools`; run hooks in order; stop at the first error.
- After: run in reverse order; the model sees the final `Response` / `Output`.
- Re-truncate `Output` after after-hooks (a hook cannot exceed `MaxToolOutputBytes`).
- Native tool input edits are re-validated (`MaxToolArgsBytes` / depth / JSON) before `tool.Call`.

### 4.3 Streaming — D-H12

Before hooks run before `CallStream`. After hooks run on the assembled text; a replaced `Response` changes the task output, but deltas already sent to `WithStream` cannot be recalled. Documented; apps that must sanitise streamed text do it in the `StreamFunc`.

### 4.4 Concurrency

Hooks run on the goroutine of the call; Async waves and parallel stages call them concurrently. Documented in `docs/concurrency.md`: hooks must be safe for concurrent use. `RequireApproval` serialises nothing — the approve func decides.

---

## 5. File changes (expected)

| File | Change |
|---|---|
| `hooks.go` (new) | types, `Block`, `ErrBlocked`, `ContextWithHooks`, dispatch, helpers |
| `invoke.go` (new) | `modelCall*`, `invokeTool` choke points |
| `executor.go`, `toolcall.go`, `structured.go`, `loop.go`, `crew.go`, `delegation.go` | call sites → choke points; delegation propagates blocks (`stream.go` unchanged) |
| `invoke_guard_test.go`, `invoke_test.go`, `hooks_test.go`, `hooks_helpers_test.go`, `hooks_review_test.go` | guard against direct calls; hook tests |
| `toolcall.go` | `ToolTrace.Blocked` (json `blocked,omitempty`) |
| `crew.go` | `Crew.WithHooks`, attach in `Kickoff` |
| `event.go` | `EventHookBlocked` |
| `examples/hooks` (new) | offline: redact a secret in prompts, block `write_file`, approve `http_fetch` by policy |
| docs | `docs/hooks.md` + `docs/pt-BR/hooks.md` (new), `docs/tools.md`, `docs/concurrency.md`, README, doc.go, CHANGELOG |

---

## 6. Security & safety

- **Fail-closed** (D-H5): errors and panics in hooks block. The opposite of Python's fail-open, on purpose: an approval hook whose backend is down must not approve.
- Hook edits never bypass existing guards: tool input edits go through the same argument checks; `HTTPFetch` SSRF checks and the file jail live inside the tools and still run.
- Output edits are re-truncated; block reasons are passed through `redact` before reaching events/logs (they may quote tool input).
- Hooks are trusted app code; they see full prompts and tool input. Docs say not to log them unredacted.
- Approval waits honour ctx: a cancelled kickoff unblocks `RequireApproval`.

---

## 7. Tests & gates

### 7.1 Unit / hermetic (mock LLM, fake tools)

- Every call site in §1.1/§1.2 reaches the hooks (table test per purpose and per tool path).
- Edit semantics: message edits do not leak into the next iteration; tool input/output edits are what the tool/model see.
- Block semantics: tool block → observation + run continues + `ToolTrace.Blocked` + `hook_blocked` event; model block → `errors.Is(err, ErrBlocked)` from Kickoff.
- Fail-closed: plain error and panic both block.
- Order: ctx hooks vs crew hooks (onion), multiple `WithHooks` in order.
- `ForTools` / `ForAgents` / `RequireApproval` (approve, deny, error, ctx cancel).
- Delegation and memory tools are intercepted.
- Fast path: no hooks → no allocation beyond today (benchmark).
- Race: Async wave with hooks under `-race`.
- PR 1 refactor: existing suite unchanged + new `llm_call_*` events on structured/loop/manager paths.

### 7.2 Quality gates (every PR)

gofmt, vet, `test -race` on Go 1.26.x and 1.27.x, coverage ≥ 90% touched packages, govulncheck (pre-commit), docs EN + PT.

---

## 8. Implementation order

| PR | Scope | Risk |
|---|---|---|
| **1** | Choke points (§4.1), `llm_call_*` on every model path, no hooks yet | Medium (touches every call site; behaviour must not change) |
| **2** | `hooks.go`: types, dispatch, blocking, `WithHooks`, `ContextWithHooks`, `ToolTrace.Blocked`, `hook_blocked` | Medium |
| **3** | Helpers (`ForTools`, `ForAgents`, `RequireApproval`), streaming notes, `examples/hooks` | Low |
| **4** | Docs (`docs/hooks.md` EN/PT, README, doc.go, concurrency), CHANGELOG, release v1.3.0 | Low |

---

## 9. Decisions

### 9.1 Confirmed (2026-12-04)

| ID | Decision | Proposal | Alternatives |
|---|---|---|---|
| **D-H1** | Interception points | Four: before/after model, before/after tool | Python's full `@on` catalogue (boundaries, steps) — §12 |
| **D-H2** | Scope | Per crew (`WithHooks`) and per ctx (`ContextWithHooks`); no global registry | Global registry (Python default) — process-wide state, test leakage |
| **D-H3** | Order | Registration order; ctx (outer) before crew (inner) on before-points, reversed on after-points | Flat registration order for both |
| **D-H4** | Block mechanism | Return an error; `Block(reason, source)` / `*BlockedError`, `errors.Is(err, ErrBlocked)` | `return false` (Python legacy) — no reason |
| **D-H5** | Hook errors / panics | **Fail-closed**: block | Fail-open (Python) |
| **D-H6** | Message edits | Apply to this call only (hooks get a copy) | Persist into the conversation (Python mutates in place) |
| **D-H7** | `Purpose` field | String constants exported (`PurposeReact`, …) so hooks can skip evaluator/manager calls | No purpose; hooks infer from messages |
| **D-H8** | Scoping | Helper wrappers `ForTools` / `ForAgents` | Filter fields on `Hooks` |
| **D-H9** | Human-in-the-loop | `RequireApproval` with an app-provided func; no built-in prompt | `request_human_input` on the context (Python) |
| **D-H10** | Telemetry | `hook_blocked` event only | Event per dispatch (Python `HookDispatchedEvent`) — noisy |
| **D-H11** | Refactor first | PR 1 funnels every call through choke points before hooks exist | Add hooks at each of ~14 sites |
| **D-H12** | Streaming | After hooks see the assembled text; streamed deltas are not recalled | Buffer the stream when after hooks exist (defeats streaming) |

### 9.2 Resolved during implementation (PRs 2–3)

- `Iteration` is the loop iteration (react, tools, gather), the repair attempt (structured) or the refinement round (evaluate, rewrite); 0 for plan, answer and manager.
- `AfterModelCall` on native tool calling may edit or drop `ToolCalls`; each call still goes through the argument checks before a tool runs. Setting `ToolResponse` to nil fails the call.
- After hooks run for every call that reached the before point, including failed and blocked ones (`Err`, `Blocked`); on an already-blocked call their errors are ignored.
- Helpers (PR 3): `ForTools` scopes only the tool points (model points pass through); an empty names/roles list matches nothing. `RequireApproval` with a nil/empty tools list requires approval for every tool (fail-closed); a nil approver, an approver error or a cancelled ctx block (`Source: "approval"`, exported as `ApprovalSource`); the approver signature is the named type `ApproveFunc`.
- A blocked hierarchical manager call fails the Kickoff (fail-closed) instead of falling back to the first agent, which is what any other manager error still does.
- Edited native tool input that fails the argument checks is reported to the model as `Error: …` (`ToolTrace.Failed`), not as a block. The checks run on every native path after the before hooks (structured native gather had none before).
- Filtering `ModelCall.Tools` is enforced: a tool call naming a tool that was not offered on that turn is answered as an unknown tool.

### 9.3 Pre-release review fixes (2026-12-11)

A plan, code and security review before tagging v1.3.0 found gaps; all fixed in the review PR:

- **Fail-closed:** a typed-nil `*BlockedError` now blocks (`Source: "nil-error"`); a hook error whose `Error` method panics is recovered into a block.
- **Delegation (D-H5):** a block inside a delegated coworker fails the Kickoff. The delegate tool returns the `ErrBlocked` error, and `invokeTool` aborts the delegating agent (`toolRun.Abort`), so the reason never reaches its model. Any tool returning an error matching `ErrBlocked` behaves the same.
- **`ForAgents` follows delegation:** `ModelCall.DelegatedBy` / `ToolInvocation.DelegatedBy` (from the delegation stack) and `ForAgents` matches the agent or any delegator.
- **ReAct tool filtering enforced:** `ModelCall.Tools` is filled on ReAct turns too (`modelCallReAct`), and the Action is resolved against the offered specs. Removing `emit_result` from a structured tool-call capture blocks.
- **Error precedence:** after-hook errors are ignored on failed model calls (the real error is returned; manager fallback still works) and on tool calls a before hook blocked (one event, original observation).
- **Information leaks:** plain hook errors reach the model as `blocked by policy` (original in `BlockedError.Err`, the Kickoff error and the event's redacted `Err`); `ToolTrace.Args` and the tool logs record the hook-edited input.
- **Facts:** `ToolInvocation.Facts` lets after hooks filter facts; blocked or failed calls keep none.
- **Native gather:** model arguments are size/depth-checked before the hooks, as in the native tool loop.
- **Descriptive fields** of `ModelCall` / `ToolInvocation` are restored after each hook (a hook cannot flip `Native` to skip argument checks).
- **Progress:** blocked tool calls emit no `tool_invoked` progress event.
- **Tests added:** failed-call after hooks, delegation and memory-tool interception, both gather paths, `Iteration` values, `ContextWithHooks` with `Agent.Execute`, plain-error and typed-nil blocks, benchmarks.

---

## 10. Documentation plan

- `docs/hooks.md` / `docs/pt-BR/hooks.md`: the four points, edit/block semantics, fail-closed, order, helpers, approval example, streaming caveat, concurrency.
- `docs/tools.md` (EN/PT): "Approving tools" pointer.
- README (EN/PT): feature bullet + "What's new in v1.3.0".
- `doc.go`: "# Execution hooks" section.
- `examples/hooks` + examples READMEs.

---

## 11. Versioning & compatibility

Additive minor (v1.3.0): new types/functions, one new event type, one new `ToolTrace` field (`omitempty`). No interface changes. PR 1 adds `llm_call_*` events on paths that had none — consumers that count events see more of them; called out in the CHANGELOG. Minimum Go unchanged (1.26).

---

## 12. Out of scope / later

- Boundary and step hooks (`EXECUTION_START`, `OUTPUT`, `PRE_STEP` / `POST_STEP`).
- Flow persistence / checkpoint and pause-resume for long approvals (next candidate; builds on `RequireApproval`).
- Budget enforcement built on hooks + `ReportUsage` (block a model call once a token budget is spent).
- Declarative hooks in the loader.

---

## 13. Summary

Four ctx-chained hooks (before/after model and tool call), attached per crew or per ctx, that can observe, edit or block — fail-closed, zero-cost when unused, covering every call path after a first refactor PR that funnels calls through single choke points. Ships as v1.3.0 in four PRs.
