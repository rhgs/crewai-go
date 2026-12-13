# Plan — Flow persistence, checkpoints and pause/resume

> **Languages:** **English** (current) · [Português](PLAN.persistence.pt-BR.md)

> **Status:** **In progress** — target **v1.4.0**. PR 1 checkpoints + `Resume` #73 (merged), PR 2 `FileFlowStore` #74 with docs and `examples/flow_resume` (merged); PR 3 `Pause` / `PausingApproval` with docs and `examples/flow_approval` open; PR 4 release next.
> **Decisions:** D-P1–D-P12 **confirmed** (2026-12-12, §9).
> **Related:** `flow.go` (`Flow[S]`, waves and barriers), `filestore.go` (JSONL store, 0600/0700, locking), `internal/pathjail` (directory jail), `hooks.go` (`RequireApproval`, `ApproveFunc`, fail-closed), `invoke.go` (`toolRun.Abort`, how an error stops a Kickoff), `usage.go` (`UsageCollector`), `event.go` (`KickoffID`, events).
> **Upstream reference:** CrewAI Python 1.15.46–1.15.51 (read 2026-12-11): `Flow.install_persistence` (late-bound backend), approval pause before listed tools (needs persistent flow storage), approval stand-in with a reason on resume, paginated read-only SQLite state history, historical state lookup by row id, checkpoint prune retention.
> **Constraints:** zero external dependencies (no SQLite driver in core); **v1.x is additive** — no change to `Flow`, `FlowStep`, `FlowRouter`, `LLM`, `Tool` or any exported signature. Quality gates: coverage ≥ 90% on touched packages, race-clean, docs EN + pt-BR, CHANGELOG.

---

## 0. Why

| Need | Today (v1.3.0) | Gap |
|---|---|---|
| **Long approvals** | `RequireApproval` must answer while `Kickoff` is running. A person who answers in an hour keeps a goroutine, a ctx and the LLM conversation alive. | No way to stop, persist and resume later. |
| **Crash / deploy safety** | A `Flow` that dies at step 7 of 10 starts again from step 1 and pays again for every LLM call. | No checkpoint. |
| **Audit** | `FlowResult.Steps` exists only in memory, after the run. | No history of state between steps. |
| **Parity** | CrewAI Python persists flows (SQLite), pauses before approved tools and resumes with a reason. | Largest gap left after hooks. |

---

## 1. Baseline (code truth as of v1.3.0)

- `Flow[S].Run(ctx, initial S)` runs **waves**: every ready step runs in its own goroutine, then a **barrier** folds results in registration order (`foldWave`). State is a single `S` shared by pointer; the library never locks it (D-F5).
- Between barriers the whole run is described by: `state S`, `status []flowStatus` (pending/done/failed/skipped), `routerSel []map[string]bool`, `traces []FlowStepTrace`, `errs map[string]error` and the `UsageCollector` total. That is everything a checkpoint must hold.
- ctx cancellation is checked at the next barrier (D-F11); in-flight steps finish.
- One `Run` per `*Flow` at a time (`runMu`, D-F9).
- Each run gets a `KickoffID` (32 hex chars) used in events.
- `RequireApproval` calls an `ApproveFunc`; any error blocks the tool (fail-closed, D-H5). There is no way to say "not yet".
- `FileStore` (memory) already does JSONL append with 0600 files, 0700 dirs and a mutex; `internal/pathjail` keeps paths inside a root.

---

## 2. Goals

1. **Checkpoint** a flow at every barrier to a pluggable `FlowStore`, and **resume** an interrupted run (crash, cancel, failure) from its last barrier.
2. **Pause** from any step — or from a tool approval deep inside a crew — persist, return to the caller, and **resume later** with the decision (approve/deny + reason + text).
3. **History**: list checkpoints of a run, paginated and read-only; load one by sequence number.
4. Built-in stores with no dependencies: in-memory and file (one JSON file per checkpoint). Users can plug SQL/Redis/S3 through the interface.
5. Zero behaviour change when no store is attached.

---

## 3. Public API sketch (root package)

```go
// Storage
type FlowStore interface {
    // Save appends cp. It must fail with ErrFlowConflict unless
    // cp.Seq == last saved Seq for cp.RunID + 1 (optimistic concurrency).
    Save(ctx context.Context, cp FlowCheckpoint) error
    // Load returns the checkpoint with seq for runID; seq <= 0 means latest.
    Load(ctx context.Context, runID string, seq int) (FlowCheckpoint, error)
    // History lists checkpoints after seq `after`, at most limit, oldest first.
    History(ctx context.Context, runID string, after, limit int) ([]FlowCheckpoint, error)
}

func NewMemoryFlowStore() *MemoryFlowStore
func OpenFileFlowStore(dir string, opts ...FileFlowStoreOption) (*FileFlowStore, error)
func WithFlowKeep(n int) FileFlowStoreOption        // prune: keep the last n checkpoints per run
func WithFlowMaxCheckpointBytes(n int) FileFlowStoreOption

type FlowCheckpoint struct {
    Version     int               `json:"v"`          // format version, 1
    RunID       string            `json:"run_id"`
    Seq         int               `json:"seq"`        // 1, 2, 3… per run
    Time        time.Time         `json:"time"`
    Status      FlowRunStatus     `json:"status"`     // running | paused | interrupted | failed | completed
    Fingerprint string            `json:"fingerprint"` // hash of step names, kinds and deps
    State       json.RawMessage   `json:"state"`
    Steps       []FlowStepStatus  `json:"steps"`      // per node: name, status, router selection
    Traces      []FlowStepTrace   `json:"traces"`
    Errors      map[string]string `json:"errors,omitempty"` // redacted text
    Usage       Usage             `json:"usage"`
    Pauses      []FlowPause       `json:"pauses,omitempty"`
}

type FlowPause struct {
    Step   string `json:"step"`
    Key    string `json:"key"`    // stable id of what is being asked, e.g. "approve:http_fetch:<hash>"
    Reason string `json:"reason"` // shown to the person who decides
    Detail string `json:"detail,omitempty"` // e.g. the tool input; redacted in events
}

// Flow options (late binding: may be set any time before Run/Resume)
func (f *Flow[S]) WithStore(s FlowStore) *Flow[S]

// Running
func (f *Flow[S]) Run(ctx context.Context, initial S) (*FlowResult[S], error)          // unchanged signature
func (f *Flow[S]) Resume(ctx context.Context, runID string, fb ...FlowFeedback) (*FlowResult[S], error)
// FlowResult gains RunID string, Paused []FlowPause, Seq int.

// Pausing
func Pause(key, reason string) error            // returns *PausedError
var  ErrPaused = errors.New("crewai: paused")    // errors.Is(err, ErrPaused)
type PausedError struct{ RunID string; Pauses []FlowPause }

type FlowFeedback struct {
    Key      string // matches FlowPause.Key
    Approved bool
    Reason   string // why (the "stand-in with a reason")
    Text     string // free text for the step
}
// Inside a step (or an ApproveFunc) on resume:
func FlowFeedbackFor(ctx context.Context, key string) (FlowFeedback, bool)

// Tool approvals that can wait
func PausingApproval(reason func(t *ToolInvocation) string) ApproveFunc
```

`PausingApproval` is an `ApproveFunc` for `RequireApproval`: if feedback for the call's key is present it returns `Approved` (and a deny becomes a normal block with the given reason), otherwise it returns `Pause(key, reason)`. The key is derived from agent role, tool name and a hash of the input, so the same call gets the same decision after the crew re-runs.

---

## 4. Core integration

### 4.1 Checkpoints (PR 1)

- After every `foldWave`, if a store is set, build a `FlowCheckpoint` (`json.Marshal(state)`, statuses, traces, redacted errors, usage) and `Save` it with `Seq = previous + 1`. First save at `Seq = 1` right after `flow_started` (status `running`, initial state), so even a crash in wave 1 is resumable.
- A save error **fails the run** (fail-closed: a run the app thinks is durable must not silently stop being durable). The error wraps `ErrFlowStore`.
- `json.Marshal(state)` failure is detected on the first save, before any step runs.
- Final checkpoint: `completed`, `failed` (fail-fast error) or `interrupted` (ctx cancelled at a barrier).

### 4.2 Resume (PR 1)

- `Resume(ctx, runID, fb...)` loads the latest checkpoint, checks `Version` and `Fingerprint` (mismatch → `ErrFlowMismatch`), unmarshals `State` into a fresh `S`, restores statuses, router selections, traces, errors (as `errors.New(text)`) and usage (added to the new collector), then continues the same loop.
- Resumable statuses: `running` (crash), `interrupted`, `paused`, `failed`. Resuming `failed` re-runs the failed steps (their status goes back to pending). `completed` → `ErrFlowCompleted`.
- Same `RunID` (= the run's `KickoffID`), so events and traces correlate across processes. New event `flow_resumed` with `seq`.

### 4.3 Pause (PR 3)

- A step that returns an error matching `ErrPaused` is not a failure: at the barrier its status goes back to **pending**, its `FlowPause` entries are collected, other steps of the wave are folded normally, and the run stops with status `paused` after saving. `Run`/`Resume` return the partial `FlowResult` and a `*PausedError` (`errors.Is(err, ErrPaused)`).
- Without a store, `Pause` still stops the run and returns `*PausedError`, but there is nothing to resume from; the docs say so and `Run` adds `ErrFlowNoStore` to the error.
- On resume, feedback is put in the ctx (`FlowFeedbackFor`); the paused step **runs again from its start** (Go has no continuations). Steps must be idempotent up to the pause point — documented with the pattern "check feedback first, then act".
- Feedback for an unknown key is ignored; missing feedback for a pending pause pauses again (no error loop: the run returns `ErrPaused` with the same pauses).

### 4.4 Pause from inside a crew (PR 3)

- A hook or `ApproveFunc` returning a `*PausedError` must stop the whole Kickoff, like `ErrBlocked` from a delegated coworker does today (`toolRun.Abort`): the tool does **not** run (still fail-closed), no observation is sent to the model, `Kickoff` returns an error matching `ErrPaused`, the step returns it, the flow pauses.
- `callHook` must keep `*PausedError` as is (today any error becomes `*BlockedError`). `asBlocked` skips errors matching `ErrPaused`; `hook_blocked` is not emitted for pauses — `flow_paused` is.
- Outside a flow (plain `Kickoff`), a pause returns `ErrPaused` to the caller with the pause list; there is no resume (documented).
- On resume the crew starts from scratch; `PausingApproval` finds the decision by key and the tool runs. LLM calls before the pause are paid again (D-P7).

### 4.5 History (PR 2)

- `History(runID, after, limit)` and `Load(runID, seq)` are read-only. `FileFlowStore` pages by seq and never returns more than `limit` (default 50, max 500).

---

## 5. File changes (expected)

| File | Change |
|---|---|
| `flow.go` | store option, checkpoint at barriers, `Resume`, pause handling, `FlowResult.RunID/Seq/Paused` |
| `flow_store.go` (new) | `FlowStore`, `FlowCheckpoint`, statuses, errors, `MemoryFlowStore`, fingerprint |
| `flow_filestore.go` (new) | `FileFlowStore`: one directory per run, one JSON file per checkpoint published atomically (temporary file + hard link that fails if the name exists, so the seq check holds across processes without a lock file), run IDs restricted to `[A-Za-z0-9_-]`, 0600/0700, size limit, keep-N prune. *Changed in PR 2 from "one JSONL file per run + lock file": the hard link gives atomic writes and cross-process conflicts with no stale-lock problem.* |
| `pause.go` (new) | `Pause`, `PausedError`, `ErrPaused`, `FlowFeedback`, `FlowFeedbackFor`, `PausingApproval` |
| `hooks.go`, `invoke.go` | keep `*PausedError` through `callHook`; abort the Kickoff on pause like on a delegated block |
| `event.go` | `flow_checkpointed`, `flow_paused`, `flow_resumed` |
| `examples/flow_approval` (new) | offline: flow pauses on an approval, process "restarts", resumes with a decision |
| tests | `flow_store_test.go`, `flow_filestore_test.go`, `flow_resume_test.go`, `pause_test.go` |

---

## 6. Security & safety

- **State on disk may contain secrets** (prompts, tool output, API results). `FileFlowStore` writes files 0600 in a 0700 dir; the docs tell users not to keep credentials in `S`, and that a custom `FlowStore` can encrypt.
- **Run IDs are validated** (`^[0-9a-f]{32}$` for generated ids; store rejects anything with path separators) and file paths go through `pathjail`.
- **Untrusted checkpoint files**: size cap (`WithFlowMaxCheckpointBytes`, default 8 MiB) before decoding, `Version` and `Fingerprint` checked, decode into a fresh `S`. A checkpoint is trusted application data, but a corrupted or truncated file must fail cleanly, not panic.
- **Events stay metadata-only** (D-C4): `flow_paused` carries keys and redacted reasons, never `State` or `Detail`.
- **Pause is fail-closed**: a paused tool call never runs; a resume without approval keeps it paused or blocks it.
- **Feedback is not authorisation by itself**: it comes from the app; the docs say to authenticate whoever approves before calling `Resume`.
- **Concurrency**: two processes resuming the same run race on `Save`; the loser gets `ErrFlowConflict` and must stop (its steps may already have run — documented as at-least-once).

---

## 7. Tests & gates

- Checkpoint after every barrier (count, seq, statuses, traces) — sequential, parallel waves, routers, skipped branches, continue-on-error.
- Resume after: injected crash (store kept, flow object discarded), ctx cancel, fail-fast error, pause. Final state and traces equal an uninterrupted run.
- Fingerprint mismatch, version mismatch, completed run, unknown run id, unmarshalable state, store save error (run fails), CAS conflict.
- Pause: in one of several parallel steps; nested in crew via `RequireApproval(…, PausingApproval(…))` with ReAct and native tools; approve → tool runs once; deny → blocked observation with reason; no feedback → pauses again; pause outside a flow.
- File store: perms, jail, corrupted/truncated lines, size cap, prune, pagination, concurrent saves (`-race`), fuzz on decode.
- Usage adds up across resumes. Events: one `flow_resumed`, `flow_paused`, `flow_checkpointed` per barrier.
- Gates: coverage ≥ 90%, `-race` on Go 1.26 and 1.27, `govulncheck`, benchmark showing no-store runs unchanged.

---

## 8. Implementation order

| PR | Content |
|---|---|
| **PR 1** | `FlowStore`, `MemoryFlowStore`, checkpoints at barriers, `Resume` for crash/cancel/failure, fingerprint, events |
| **PR 2** | `FileFlowStore` (file per checkpoint, atomic publish, perms, CAS, prune, pagination, size cap, fuzz) |
| **PR 3** | `Pause`, `PausedError`, `FlowFeedback`, `PausingApproval`, hook/Kickoff integration, `examples/flow_approval` |
| **PR 4** | docs (`flows.md`, `hooks.md`, `concurrency.md`, README, SECURITY) EN/PT, CHANGELOG v1.4.0, decisions, marketing |

---

## 9. Decisions (confirmed 2026-12-12)

| ID | Decision | Proposal | Alternatives |
|---|---|---|---|
| **D-P1** | Checkpoint granularity | At every barrier (after each wave) plus the initial state | Per step (parallel steps share `S`, so a mid-wave snapshot is not consistent); only on pause (no crash recovery) |
| **D-P2** | State encoding | `encoding/json` of `S` (exported fields only; documented) | `encoding/gob`; a user codec interface (can be added later without breaking) |
| **D-P3** | Stores in core | `FlowStore` interface + memory + file store | SQLite (needs a cgo or external driver — breaks P-DEPS) |
| **D-P4** | Run identity | Run ID = the run's `KickoffID`, returned in `FlowResult.RunID` / `PausedError` | Caller-chosen id (can be added as an option later) |
| **D-P5** | Resuming a paused step | Re-run the step from its start with feedback in ctx; steps must be idempotent up to the pause | Continuations (not possible in Go without keeping the goroutine alive) |
| **D-P6** | Pause from inside a crew | A `*PausedError` from a hook/approver stops the Kickoff (tool not run), like a delegated block; distinct from `ErrBlocked` | Treat pause as a block (loses the "resume later" meaning) |
| **D-P7** | Crew progress before a pause | Re-run the crew from scratch on resume; approvals are found by key | Task-level output cache inside the checkpoint (later, own plan) |
| **D-P8** | Feedback shape | `FlowFeedback{Key, Approved, Reason, Text}` matched by pause key, several per resume | Free-form `map[string]any`; one feedback per run |
| **D-P9** | Graph changes between runs | Fingerprint (names, kinds, deps) must match, else `ErrFlowMismatch`; state migrations are the app's job | Best-effort resume of matching names (silent wrong results) |
| **D-P10** | Concurrent resumes | Optimistic: `Save` requires `seq = last + 1`, else `ErrFlowConflict`; at-least-once step execution documented | Distributed lock in the interface (too much for a library) |
| **D-P11** | Store failure | Fail the run (`ErrFlowStore`) | Log and continue (silently not durable) |
| **D-P12** | History API | `Load(runID, seq)` + `History(runID, after, limit)`, read-only; file store `WithFlowKeep(n)` prune | Full query API (filters by status/time) — later |

### 9.1 Review fixes (2026-12-12, PR #74)

A code and security review of PRs #73/#74 before PR 3 led to: each save bounded by `FlowSaveTimeout` (30 s) while still ignoring the run's cancellation; a step/ctx error joined to a final store error; stale `.tmp-*` files (full checkpoints) removed after an hour; store error paths relative to the root; `Load` refusing non-regular files like the listing does; a length-prefixed graph fingerprint; tests for concurrent resumes of one run (`ErrFlowConflict`, at-least-once) and for the hard-link conflict inside `Save`.


### 9.2 Pause implementation notes (PR 3)

- Checkpoints also keep `Feedback`: every decision given on resume so far. A step that pauses twice gets the first decision again when it runs a third time, without the caller passing it again.
- A resume missing feedback for an open pause runs and saves nothing and returns `*PausedError` with the pauses still open (§4.3 "pauses again").
- `callHook` still wraps a hook's error in `*BlockedError`; the pause is found through `Unwrap` (`pausedOf`), which keeps the fail-closed path untouched for every other error.
- A pause without a key fails the step (it could never be answered). A failure in the same wave wins over a pause (`failed`). `WithFlowContinueOnError` still returns the pause.
- `PausingApproval` derives the key from agent, task, tool and input (length-prefixed SHA-256), plus `#n` for the n-th identical call in the same step run (counter per step run), so one approval never covers a repeated call. Each flow run sets its own feedback on ctx (empty included), so a nested flow does not inherit its parent's decisions. Both came from a security review of PR 3. `RequireApproval` now keeps an approver's own `*BlockedError` reason (used for the deny reason).

---

## 10. Documentation plan

- `docs/flows.md` (EN/PT): new sections "Checkpoints and resume", "Pausing for a decision", "Stores", "Idempotent steps".
- `docs/hooks.md` (EN/PT): `PausingApproval`, pause vs block.
- `docs/concurrency.md`: at-least-once on concurrent resumes; `S` snapshot at barriers.
- `SECURITY.md` (EN/PT): state on disk, file store perms, authenticate approvers.
- README "What's new in v1.4.0", CHANGELOG, `Plan/DECISIONS` (D-P\*), `examples/README`, marketing.

---

## 11. Versioning & compatibility

Additive: new types, functions, `Flow` methods, `FlowResult` fields and events. `Run` keeps its signature and behaviour when no store is set and no step pauses. A hook that returns `Pause(...)` is new behaviour only for code that opts in. Ships as **v1.4.0**.

---

## 12. Out of scope / later

- Conversational agents with typed state and tool calls persisted across turns (Python 1.15.46/1.15.48) — next plan, builds on `FlowStore`.
- Task-level checkpoints inside a crew (D-P7 alternative).
- SQL/Redis/S3 stores (users implement `FlowStore`; maybe an `x/` module later).
- Artifacts (`save_artifact`, versioned files) and Skills (`load_skill`) — small, separate plans.
- Encryption at rest in the file store.

---

## 13. Summary

Checkpoint `Flow[S]` at every barrier to a pluggable store, resume after crashes, and let any step — or a tool approval deep inside a crew — pause and resume later with a decision. Four PRs, twelve decisions to confirm, zero dependencies, additive v1.4.0.
