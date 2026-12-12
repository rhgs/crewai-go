# Flows

> **Languages:** **English** (current) · [Português](pt-BR/flows.md)

A **Flow** is an event-driven workflow over typed state `S`. It does **not**
replace Sequential / Hierarchical / Staged / Async waves — those stay on
`Crew`. A step may call `crew.Kickoff` (composition, not nesting).

## Builder

```go
type MyState struct {
    mu    sync.Mutex
    Notes []string
    Route string
}

f := crewai.NewFlow[MyState]().
    Start("bootstrap", stepBootstrap).
    Listen("research", stepResearch, "bootstrap").
    Listen("news", stepNews, "bootstrap").
    Router("choose", stepChoose, "research", "news").
    Listen("write", stepWrite, "choose")

res, err := f.Run(ctx, MyState{})
```

- `Start(name, fn)` — zero-dep listen step (D-F4). `Start` **with** deps is an error.
- `Listen(name, fn, deps...)` — runs after **all** deps succeed (D-F10). No deps ⇒ also a start.
- `Router(name, fn, deps...)` — returns exact next step names (D-F6). Unknown names fail.

Step signature: `func(ctx context.Context, state *S) error`.
Router signature: `func(ctx context.Context, state *S) ([]string, error)`.

## Contracts

| Topic | Rule |
|---|---|
| State locking | Library does **not** lock `S`. Parallel steps share `*S`; the app owns sync (D-F5). |
| Parallel join | Ready steps of the same barrier run concurrently; traces fold by **registration order** (D-F12). |
| Fail-fast | Default: first step error aborts at the **next barrier** (D-F11). `WithFlowContinueOnError` records `FlowResult.Errors` and skips dependents (D-F8). |
| Cancel | `ctx` is checked at the next barrier — in-flight steps are not hard-killed (D-F11). |
| Single-flight | Concurrent `Run` on the same `*Flow` returns `ErrFlowRunning` (D-F9). |
| Cycles | Detected before any step (`ErrFlowCycle`). |
| Events | `flow_started`, `flow_step_started`, `flow_step_completed`, `flow_completed`, and with a store `flow_checkpointed` / `flow_resumed` — metadata-only (D-F7 / D-C4). |
| Persistence | Optional: `WithStore` checkpoints at every barrier; `Resume` continues a run (D-P1–D-P12). See below. |

`FlowResult.Steps` is the barrier-fold trace (registration order, including
skipped router branches). `FlowResult.Errors` is filled only with
`WithFlowContinueOnError`.

## Checkpoints and resume

Attach a `FlowStore` and the flow saves a **checkpoint** at every barrier:
the state, each step's status, router selections, traces, redacted errors
and token usage. If the process crashes, is redeployed, or the run is
cancelled or fails, `Resume` continues from the last checkpoint instead of
starting over.

```go
store, err := crewai.OpenFileFlowStore("/var/lib/myapp/flows", crewai.WithFlowKeep(50))
if err != nil { ... }
f := crewai.NewFlow[MyState]().WithStore(store).
    Start("research", stepResearch).
    Listen("write", stepWrite, "research")

res, err := f.Run(ctx, MyState{})
// Later, maybe in another process, with the same steps registered:
res, err = f.Resume(ctx, res.RunID)
```

- **When:** one checkpoint for the initial state, one after every barrier,
  and a final one with the run status: `completed`, `failed` (fail-fast
  error) or `interrupted` (ctx cancelled). A run whose latest checkpoint
  is still `running` crashed. `FlowResult.RunID` names the run and
  `FlowResult.Seq` is its last checkpoint.
- **What resumes:** steps that finished are not run again. Steps that were
  pending, running at the crash, failed or skipped run again. Router
  selections are kept, and `FlowResult.Usage` includes the usage recorded
  before the resume. `FlowResult.Duration` covers only the resumed part.
- **What is refused:** `Resume` returns `ErrFlowNoStore` without a store,
  an error matching `ErrFlowNotFound` for an unknown run, `ErrFlowMismatch`
  when the step graph changed (names, kinds, start marks, deps, or their
  order) and `ErrFlowCompleted` for a finished run. Changing what a step
  *does* is allowed; migrating old state is up to the app.
- **Fail-closed:** if a checkpoint cannot be saved, the run fails with an
  error matching `ErrFlowStore`, even with `WithFlowContinueOnError`; a
  step or ctx error from the same run is joined to it, so `errors.Is`
  still finds both. A state that cannot be encoded fails the run before
  any step runs. Saves ignore the run's ctx cancellation, so an
  interrupted run still records where it stopped, but each save is bounded
  by `FlowSaveTimeout` (30 s): a store that hangs cannot keep `Run` or
  `Resume` from returning.

### State encoding

The state is saved with `encoding/json` and decoded into a fresh `S` on
resume. Only exported fields survive; unexported fields (a `sync.Mutex`
included) start at their zero value, which is fine for a mutex. Channels,
functions and cycles cannot be encoded. Keep credentials out of `S`:
checkpoints are stored as they are.

### Idempotent steps

A step interrupted by a crash, or whose barrier was never saved, **runs
again** on resume: execution is at least once. Two processes resuming the
same run at the same time also both run steps until one of them fails to
save (`ErrFlowConflict`). Write steps so that running them twice is safe:
check the state before acting, use idempotency keys for external calls,
or record the side effect in `S` and skip it when it is already there.

### Stores

| Store | Use |
|---|---|
| `NewMemoryFlowStore()` | Tests, and runs that only need to survive a cancellation inside one process. Grows without limit. |
| `OpenFileFlowStore(dir, opts...)` | Durable, stdlib only. `{dir}/{runID}/0000000001.json`, one file per checkpoint. |
| Your own `FlowStore` | SQL, Redis, object storage, encryption. Implement `Save` / `Load` / `History`. |

`FileFlowStore` details:

- Each checkpoint is written to a temporary file, synced, then published
  with a hard link that fails if the name exists. Readers never see a
  partial file, and two processes sharing the directory cannot both save
  the same checkpoint. The file system must support hard links.
- New directories are created 0700 and files 0600; an existing directory
  keeps its mode. Run IDs are limited to `[A-Za-z0-9_-]`.
- Temporary files left by a writer that died before publishing are
  removed by the next save once they are an hour old.
- Error messages show paths relative to the store directory.
- `WithFlowKeep(n)` keeps the last `n` checkpoints of each run.
  `WithFlowMaxCheckpointBytes(n)` (default 8 MiB) caps one checkpoint, on
  save and before decoding on load.

A custom store must make `Save` fail with an error matching
`ErrFlowConflict` unless the checkpoint's `Seq` is exactly the last saved
one plus one: that check is what stops two writers from interleaving.

### History

```go
page, err := store.History(ctx, runID, 0, 50) // checkpoints after seq 0, oldest first
cp, err := store.Load(ctx, runID, 3)          // one checkpoint; seq <= 0 means the latest
```

History is read-only and paged by `Seq` (limit 50 by default, 500 at most).

### Events

`flow_checkpointed` follows each saved checkpoint (attrs `seq`, `status`).
A resumed run emits `flow_started` and then `flow_resumed` (attrs `seq`,
`status` of the checkpoint it resumed from), with the same `KickoffID` as
the original run.

Offline demos: `examples/flows_research`, `examples/flow_resume`.
