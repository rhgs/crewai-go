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

Available since **v1.4.0**.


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
- `WithFlowReadOnly()` opens an existing store for reading only; see
  [Inspecting runs](#inspecting-runs).

A custom store must make `Save` fail with an error matching
`ErrFlowConflict` unless the checkpoint's `Seq` is exactly the last saved
one plus one: that check is what stops two writers from interleaving.

### History

```go
page, err := store.History(ctx, runID, 0, 50) // checkpoints after seq 0, oldest first
cp, err := store.Load(ctx, runID, 3)          // one checkpoint; seq <= 0 means the latest
```

History is read-only and paged by `Seq` (limit 50 by default, 500 at most).

### Comparing checkpoints

`CompareFlowCheckpoints` reports what changed between two checkpoints of one
run: the run status, the state, step statuses and the usage spent in
between. `CompareFlowState` compares two JSON states directly.

```go
paused, _ := store.Load(ctx, runID, 3)
latest, _ := store.Load(ctx, runID, 0)
d, err := crewai.CompareFlowCheckpoints(paused, latest)
for _, c := range d.State {
    fmt.Println(c.Kind, c.Path, string(c.Before), "->", string(c.After))
}
// changed /status "draft" -> "approved"
// added /reviewer  -> "qa"
```

- Objects are compared key by key; arrays and scalars as one value, so a
  change inside a list reports the whole list (like CrewAI Python's
  `compare_flow_states`).
- `Path` is a JSON Pointer (RFC 6901): `/draft/title`, with `~0` for `~` and
  `~1` for `/` inside keys. Changes are sorted by path.
- Numbers compare by value: `1`, `1.0` and `1e0` are equal.
- Equal states return no changes. Invalid JSON and nesting deeper than
  `MaxFlowStateDepth` (64) are errors; checkpoints of different runs return
  an error matching `ErrFlowMismatch`. `GraphChanged` is set when the step
  graph fingerprints differ.

Available since **v1.5.0**.

### Inspecting runs

`cmd/crewai-flow` reads a `FileFlowStore` from the shell. It opens the store
read-only: it never creates, writes or deletes anything, so it is safe to
point at a directory a running flow is writing to.

```sh
go install github.com/rhgs/crewai-go/cmd/crewai-flow@latest

crewai-flow runs   DIR [-after RUNID] [-limit N] [-json]
crewai-flow states DIR RUNID [-after SEQ] [-limit N] [-json]
crewai-flow state  DIR RUNID [SEQ] [-json] [-redact]   # SEQ omitted = latest
crewai-flow diff   DIR RUNID FROM TO [-json] [-redact]
```

Output for `examples/flow_approval` run with `FLOW_DIR=/tmp/flows`:

```text
$ crewai-flow states /tmp/flows 18ef7edcc0910949a0fc2b6af1de3b12
1	2026-12-23T14:58:48Z	running	0/2 steps done
2	2026-12-23T14:58:48Z	running	1/2 steps done
3	2026-12-23T14:58:48Z	paused	1/2 steps done, 1 paused
4	2026-12-23T14:58:48Z	running	2/2 steps done
5	2026-12-23T14:58:48Z	completed	2/2 steps done

$ crewai-flow diff /tmp/flows 18ef7edcc0910949a0fc2b6af1de3b12 3 5
Run: 18ef7edcc0910949a0fc2b6af1de3b12  from seq 3 (paused) to seq 5 (completed)
~ /result: "" -> "published: v1.4.0: flow checkpoints, resume and pause"
steps: release pending -> done
usage: +0 tokens in +0 requests
```

`+` marks an added key, `-` a removed one and `~` a changed value. `-json`
prints `[]string`, a per-checkpoint summary, a `FlowCheckpoint` or a
`FlowCheckpointDiff`. Exit status is 1 on an error and 2 on a usage error.

- **Secrets.** Checkpoints hold the state as saved, and the CLI prints it.
  `-redact` masks token-like values (API keys, bearer tokens, secret query
  parameters) with `RedactFlowCheckpoint`; it is best-effort, not a
  confidentiality boundary.
- **Terminal safety.** Text output escapes control characters and
  bidirectional overrides (`\x1b`, `\u202e`, ...), so a state value cannot
  move the cursor or reorder what the terminal shows. `-json` escapes them
  too.

The same building blocks in Go:

```go
store, err := crewai.OpenFileFlowStore(dir, crewai.WithFlowReadOnly())
ids, err := store.Runs(ctx, "", 50)            // run IDs, sorted; pass the last as after for the next page
cp, err := store.Load(ctx, ids[0], 0)
safe, err := crewai.RedactFlowCheckpoint(cp)   // copy with token-like text masked
```

- `WithFlowReadOnly()`: the directory must exist; `Save` fails with an
  error matching `ErrFlowStore`; old temporary files are left alone.
- `Runs` lists directories whose names are valid run IDs (files and
  symbolic links are skipped), 50 by default and 500 at most. It is a
  `FileFlowStore` method, not part of `FlowStore`.

### Events

`flow_checkpointed` follows each saved checkpoint (attrs `seq`, `status`).
A resumed run emits `flow_started` and then `flow_resumed` (attrs `seq`,
`status` of the checkpoint it resumed from), with the same `KickoffID` as
the original run.

### Pause and approval

A step, a hook or an approver can stop the run to wait for a decision
without keeping a goroutine blocked: return `crewai.Pause(key, reason)`.
The flow finishes the wave, saves a checkpoint with status `paused` and
returns a `*PausedError` (`errors.Is(err, crewai.ErrPaused)`) listing what
it waits for; `FlowResult.Paused` holds the same list. Give the decisions
to `Resume`, maybe hours later in another process:

```go
f := crewai.NewFlow[Doc]().WithStore(store).
    Start("draft", draft).
    Listen("approve", func(ctx context.Context, s *Doc) error {
        fb, ok := crewai.FlowFeedbackFor(ctx, "publish")
        if !ok {
            return crewai.Pause("publish", "publish this draft?")
        }
        if !fb.Approved {
            return fmt.Errorf("rejected: %s", fb.Reason)
        }
        s.Approved = true
        return nil
    }, "draft")

res, err := f.Run(ctx, Doc{})
if errors.Is(err, crewai.ErrPaused) {
    save(res.RunID, res.Paused) // show the pauses to a person
}
// later:
res, err = f.Resume(ctx, runID, crewai.FlowFeedback{Key: "publish", Approved: true})
```

- **The paused step runs again from its start** on resume, with the
  feedback on its ctx (`FlowFeedbackFor`). What it wrote to the state
  before pausing is kept, so pause before changing the state. Other steps
  of the same wave keep their results.
- **Every open pause needs feedback.** Missing feedback makes `Resume`
  return a `*PausedError` with the pauses still open, without running or
  saving anything; feedback for other keys is ignored. Feedback is kept in
  the checkpoints for the rest of the run, so a step that asks twice gets
  the first answer again.
- **Keys** must be stable: the same question must get the same key when
  the step runs again. A pause without a key fails the step. A failure in
  the same wave wins over a pause: the run is `failed`.
- `WithFlowContinueOnError` does not hide a pause. Without a store the run
  still pauses, but there is nothing to resume from: the error also
  matches `ErrFlowNoStore`.

**Tool approval inside a crew.** `crewai.PausingApproval` is an
`ApproveFunc` for `RequireApproval` that pauses instead of waiting:

```go
crew.WithHooks(crewai.RequireApproval([]string{"publish"},
    crewai.PausingApproval(func(t *crewai.ToolInvocation) string {
        return "publish " + t.Input + "?"
    })))
```

Without feedback the tool does not run, the model is not called again and
the Kickoff stops with the `*PausedError`; in a flow step, return that
error and the flow pauses. `FlowPause.Detail` holds the tool input, for
the approver. Build the crew inside the step: on resume it runs again from
the start (tasks before the tool call run again too), and when the model
asks for the same call (same agent, task, tool and input) the decision is
found by its key. Approved, the tool runs; denied, the model sees
`Tool "publish" blocked: not approved: <reason>` and continues. A decision
covers **one call**: if the agent makes the same call again in the same
step run, it pauses again with a new key (`<key>#2`). A flow run inside a
step does not see its parent's feedback.

`flow_paused` reports each pause (Task is the step; attrs `key` and the
redacted `reason`, never the detail), and `flow_completed` carries
`status: paused`.

Offline demos: `examples/flows_research`, `examples/flow_resume`,
`examples/flow_approval`.
