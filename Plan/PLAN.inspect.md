# Plan — Flow state inspection and comparison

> **Languages:** **English** (current) · [Português](PLAN.inspect.pt-BR.md)

> **Status:** **Shipped in v1.5.0** (2026-12-23): plan #77, PR 1 comparison #78, PR 2 read-only store and CLI #79, PR 3 docs and release #80.
> **Decisions:** D-I1–D-I10 **confirmed** (2026-12-22, §9).
> **Related:** `flow_store.go` (`FlowCheckpoint`, `FlowStore`, `MemoryFlowStore`), `flow_filestore.go` (`FileFlowStore`, `OpenFileFlowStore`), `Plan/PLAN.persistence.md` (D-P1–D-P12, v1.4.0), `redact.go`.
> **Upstream reference:** CrewAI Python 1.15.52 (2026-12-11): `compare_flow_states(before, after)` with `FlowStateDiff` / `FlowStateChange` (PR #9453), `crewai flow state FLOW_UUID RECORD_ID` (read-only inspection, #9482), `crewai flow states FLOW_UUID --limit --offset` (#10318), `crewai flow diff FLOW_UUID BEFORE AFTER [--json]`.
> **Constraints:** zero external dependencies; **v1.x is additive** — no change to the `FlowStore` interface (adding a method would break third-party stores) or any exported signature. Quality gates: coverage ≥ 90% on touched packages, race-clean, docs EN + pt-BR, CHANGELOG.

---

## 0. Why

v1.4.0 saves a checkpoint at every barrier and keeps them (`History`), but
there is no way to answer the questions an operator asks about a run:
*what changed between the paused checkpoint and now? what did step X write?
which runs are in this directory?* Today that means opening JSON files by
hand. Python added the same three tools (show one state, list states,
compare two) in 1.15.52.

## 1. Baseline (code truth as of v1.4.0)

- `FlowStore`: `Save`, `Load(runID, seq)` (seq ≤ 0 = latest), `History(runID, after, limit)` (oldest first, limit 50 default / 500 max).
- `FileFlowStore`: `{root}/{runID}/{seq:010d}.json`, 0700/0600, size cap on read, refuses symlinks. `OpenFileFlowStore` **creates** the root (`MkdirAll`), and `Save` cleans stale temp files: there is no read-only mode.
- `FlowCheckpoint` holds `State` (`json.RawMessage`), step statuses, traces, redacted errors, usage, pauses and feedback.
- No way to list the runs of a store. No command-line tool in the module (only `examples/`).

## 2. Goals

1. **Compare** two states or two checkpoints, deterministically, from Go code.
2. **Inspect** a store read-only: list runs, list a run's checkpoints, show one.
3. A small **CLI** for operators, stdlib only, that never writes to the store.
4. Safe output: no terminal escape injection from state values.

## 3. Public API sketch (root package)

```go
// Comparing states (PR 1)
type FlowStateChangeKind string
const (
    FlowStateAdded   FlowStateChangeKind = "added"
    FlowStateRemoved FlowStateChangeKind = "removed"
    FlowStateChanged FlowStateChangeKind = "changed"
)
type FlowStateChange struct {
    Path   string              `json:"path"`             // JSON Pointer (RFC 6901), "" = whole state
    Kind   FlowStateChangeKind `json:"kind"`
    Before json.RawMessage     `json:"before,omitempty"`
    After  json.RawMessage     `json:"after,omitempty"`
}
// CompareFlowState compares two JSON states. Objects are compared key by
// key, recursively; arrays and scalars are compared as one value. Changes
// are sorted by path. Equal states return nil.
func CompareFlowState(before, after json.RawMessage) ([]FlowStateChange, error)

type FlowCheckpointDiff struct {
    From, To int                // seqs
    Status   [2]FlowRunStatus   // when different
    State    []FlowStateChange
    Steps    []FlowStepChange   // name, status before/after
    Usage    Usage              // To.Usage minus From.Usage
}
type FlowStepChange struct{ Name, Before, After string }
func CompareFlowCheckpoints(from, to FlowCheckpoint) (FlowCheckpointDiff, error)

// Read-only store and run listing (PR 2)
func WithFlowReadOnly() FileFlowStoreOption       // no MkdirAll, Save → ErrFlowStore, no temp cleanup
func (s *FileFlowStore) Runs(ctx context.Context, after string, limit int) ([]string, error) // sorted, paged
```

CLI (PR 2): `go install github.com/rhgs/crewai-go/cmd/crewai-flow@latest`

```
crewai-flow runs   DIR [-after RUNID] [-limit N] [-json]
crewai-flow states DIR RUNID [-after SEQ] [-limit N] [-json]   # seq, time, status, steps done
crewai-flow state  DIR RUNID [SEQ] [-json]                     # one checkpoint; SEQ omitted = latest
crewai-flow diff   DIR RUNID FROM TO [-json]                   # CompareFlowCheckpoints
```

Text output of `diff` (like Python):

```
Run: 9c66…  from seq 3 (paused) to seq 6 (completed)
+ /reviewer: "qa"
~ /status: "draft" -> "approved"
- /tmp
steps: approve pending -> done, publish pending -> done
usage: +1240 tokens in 3 requests
```

## 4. Core integration

### 4.1 Comparison (PR 1)

- Decode both sides with `json.Decoder.UseNumber`; numbers compare by exact
  decimal value (`1` = `1.0`, D-I4). Strings, bools, null, arrays compare
  as values; objects recurse.
- Depth capped at 64 (same family as `MaxToolArgsDepth`); deeper → a plain
  error. Input size is bounded by the store's checkpoint cap.
- `Before` / `After` hold compact JSON of the value on each side.
- `CompareFlowCheckpoints` refuses checkpoints of different runs and
  reports status, state, step statuses and the usage delta.

### 4.2 Read-only store and listing (PR 2)

- `WithFlowReadOnly()`: the root must exist (no `MkdirAll`); `Save` returns
  an error matching `ErrFlowStore`; no stale-temp cleanup. `Load`/`History`
  unchanged.
- `Runs(ctx, after, limit)`: directory names that are valid run IDs and
  directories (not symlinks), sorted, paged like `History`.

### 4.3 CLI (PR 2)

- `cmd/crewai-flow/main.go`, stdlib `flag`, opens the store with
  `WithFlowReadOnly()`; exits 1 on error, 2 on usage.
- `-json` prints the Go types as JSON (stable field names).
- Text output escapes control characters (C0, C1, bidi overrides) in
  values and names before printing.

## 5. File changes (expected)

| File | Change |
|---|---|
| `flow_compare.go` (new) | `CompareFlowState`, `CompareFlowCheckpoints`, types |
| `flow_filestore.go` | `WithFlowReadOnly`, `Runs` |
| `cmd/crewai-flow/` (new) | CLI |
| tests | `flow_compare_test.go` (+ fuzz), `flow_filestore_test.go`, CLI tests with `testscript`-style table (stdlib only) |
| docs | `docs/flows.md` "Inspecting runs" (EN/PT), README, CHANGELOG, SECURITY note |

## 6. Security & safety

- The CLI never writes: read-only open, no temp cleanup, no directory creation. Tested by hashing the store before and after.
- Terminal output is escaped (a state value cannot move the cursor or hide text). `-json` relies on JSON escaping plus escaping of U+2028/2029 and C1.
- State may hold secrets: the CLI prints what the store holds; docs say so. Optional `-redact` uses `redactString` on values (D-I8).
- Paths come from the operator; run IDs and seqs are validated as in the store.

## 7. Tests & gates

Compare: added/removed/changed at depth, arrays as values, numbers `1` vs `1.0`, unicode keys and `~`/`/` escaping in pointers, equal states → nil, invalid JSON, depth cap, deterministic order (fuzz: compare(a,b) round trip, compare(a,a) = nil). Store: read-only open of a missing root fails and creates nothing; `Save` refused; `Runs` paging, skips files and symlinks. CLI: every command, text and `-json`, store unchanged, escaped output, bad args. Race, coverage ≥ 90%.

## 8. Implementation order

| PR | Content |
|---|---|
| **PR 1** | `CompareFlowState`, `CompareFlowCheckpoints`, tests + fuzz |
| **PR 2** | `WithFlowReadOnly`, `Runs`, `cmd/crewai-flow`, tests |
| **PR 3** | Docs (EN/PT), example in `examples/flow_resume` output, CHANGELOG v1.5.0, release |

## 9. Decisions (confirmed 2026-12-22)

| ID | Decision | Proposal | Alternatives |
|---|---|---|---|
| **D-I1** | Comparison API | Both: `CompareFlowState` (raw JSON) and `CompareFlowCheckpoints` (state + status + steps + usage) | Only state (Python); only checkpoints |
| **D-I2** | Granularity | Objects key by key; arrays and scalars as one value (Python parity) | Element-wise arrays (noisy on inserts; needs an LCS) |
| **D-I3** | Path format | JSON Pointer (RFC 6901: `/a/b~1c`) | Dotted (`a.b`), ambiguous with dots in keys |
| **D-I4** | Number equality | Exact decimal value (`1` = `1.0`, `1e2` = `100`) via `math/big` | Raw text (re-encoding noise); float64 (loses large ints) |
| **D-I5** | CLI | `cmd/crewai-flow` in the same module | No CLI (API only); a separate module |
| **D-I6** | Read-only access | `WithFlowReadOnly()` option | A separate read-only type; CLI-side stat checks only |
| **D-I7** | Listing runs | `(*FileFlowStore).Runs` only (not in `FlowStore`) | Add to the interface (breaks custom stores in v1.x) |
| **D-I8** | Secrets in output | Print as stored; optional `-redact` | Always redact (hides the data the operator asked for) |
| **D-I9** | Terminal safety | Escape C0/C1/bidi in text output | Trust the data |
| **D-I10** | Version | v1.5.0, additive | Patch release (new API ⇒ minor) |

### 9.1 Implementation notes (PR 1)

- `FlowCheckpointDiff` uses `FromStatus` / `ToStatus` instead of the sketch's `Status [2]FlowRunStatus`, and adds `RunID` and `GraphChanged`.
- Numbers are canonicalised as sign + significant digits + exponent (no `math/big`): exact, and a huge exponent cannot make it slow. Exponents beyond ±2^40 compare as written.
- Pause and feedback lists are not compared; `CompareFlowState` covers the state, `Steps` the step statuses.

### 9.2 Implementation notes (PR 2)

- `-redact` needs the library's masking from another package, so it is exported as `RedactFlowCheckpoint(cp) (FlowCheckpoint, error)`: it masks state string values (keys kept), step and trace errors, and pause and feedback text, without the 160-character cap of log redaction.
- `runs` prints run IDs only; `states` prints one line per checkpoint (seq, time, status, steps done, pauses, failures), and its `-json` is that summary, not whole checkpoints. `states` of an unknown run is an error.
- Flags may come before or after the positional arguments. `-h` / `help` print usage and exit 0.
- `-json` escapes C1 controls, bidi characters and invalid UTF-8 on top of `encoding/json`; text output also escapes newlines and tabs inside values.

### 9.3 Implementation notes (PR 3)

- The example output lives in `examples/flow_approval` (it has a pause worth diffing) instead of `examples/flow_resume`.

## 10. Documentation plan

- `docs/flows.md` (EN/PT): "Inspecting runs" — compare API, CLI, read-only option.
- README (EN/PT): CLI line in the Flows section; "What's new in v1.5.0".
- SECURITY (EN/PT): CLI is read-only; output may contain state secrets.
- CHANGELOG (EN/PT).

## 11. Versioning & compatibility

Additive: new functions, types, option, method and a command. No change to
`FlowStore` or existing behaviour. Go 1.26+ unchanged.

## 12. Out of scope / later

- Conversational agents on top of checkpoints (Python 1.15.52/1.15.53) — own plan.
- OpenAI Responses API mode with hosted tool search — own plan.
- "Jev" decision tools (needs reading Python's docs first).
- Editing or deleting checkpoints from the CLI.

## 13. Summary

Three read-only tools for operating v1.4.0 runs — compare, list, show — as
a Go API and a stdlib CLI, without changing the `FlowStore` contract.
