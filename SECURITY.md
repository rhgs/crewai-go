# Security Policy

> **Languages:** **English** (current) · [Português](SECURITY.pt-BR.md)

## Supported Versions

Security fixes land on the current **v1.x** line. The **v0.9.x** patch line
was supported for 90 days after `v1.0.0` and reached end of support on
2026-12-21; all 0.x lines are out of support. Upgrade to v1.x.

| Version | Supported          |
|---------|--------------------|
| v1.x    | ✅                 |
| v0.9.x  | ❌ (ended 2026-12-21) |
| < v0.9  | ❌                 |

## Reporting a Vulnerability

If you discover a security vulnerability, **please do not open a public issue**.

Instead, report it privately:

1. Go to the [Security tab](https://github.com/rhgs/crewai-go/security) and click **"Report a vulnerability"**, or
2. Email the maintainer directly.

Please include:

- A description of the vulnerability and its impact
- Steps to reproduce
- Affected versions / commits
- Suggested fix (if any)

We will acknowledge receipt within **72 hours** and aim to provide a fix or mitigation within **7 days**, depending on severity.

## Scope

This policy applies to the `crewai-go` core package and its bundled LLM providers (`llm/openai`, `llm/anthropic`, `llm/ollama`, `llm/xai`, `llm/orcarouter`, `llm/mock`), tools (`tools/`), and the MCP client (`mcp/`).

Issues related to third-party LLM APIs (OpenAI, Anthropic, xAI, Ollama, OrcaRouter) or third-party MCP servers should be reported to their respective providers.

## Hardening notes (operators)

- **Secrets in logs.** Debug logs include full LLM outputs and tool inputs. Keep production log level at `LevelInfo`/`LevelError` (or wrap with `crewai.RedactHandler`). Provider error messages are passed through `redactError` before being logged or surfaced via `Progress.Err`.
- **SSRF.** `WebSearchTool` filters result URLs (non-http(s), userinfo, loopback/private/link-local/unspecified/multicast/CGNAT, DNS rebinding, fail-closed). It does **not** fetch those URLs — only presents them. `tools.HTTPFetch` **does** fetch: deny-by-default allowlist, GET-only default, max 3 redirects re-validated per hop, body cap `MaxToolOutputBytes`. Link-local / metadata hosts cannot be allowlisted. Never pass a model-controlled URL with an empty allowlist.
- **MCP.** Treat remote MCP servers as trusted code (see `docs/en/mcp.md` threat model). The client defaults to a 30s HTTP timeout (`DefaultHTTPTimeout`); override via `WithHTTPTimeout`, `WithHTTPClient`, or JSON `servers[].timeout` (`"0s"` disables). Protect JSON config files that hold bearer tokens (`0600`). Prefer `FilterTools` / minimal tool attach; optional `WithDescriptionLimit` for description hygiene.
- **Output files.** `Task.OutputFile` is written with mode `0600`. Paths are cleaned; empty paths are rejected. Optional `Task.OutputDir` / `Crew.OutputDir` jails writes (symlink-aware `EvalSymlinks`, fail closed with `ErrOutputPathRejected`). Still treat paths as application-trusted — never pass unvalidated model output as `OutputFile`.
- **File tools.** `tools.FileRead` / `tools.FileWrite` reuse the same jail helper (`internal/pathjail`). Write is off until `WithAllowWrite`. Binary (NUL) reads are rejected unless `WithAllowBinary`. Jail root is caller-trusted; still never pass a model-controlled root.
- **Memory FileStore.** `OpenFileStore(dir)` roots are **caller-trusted** — never pass model-controlled paths. v1 is single-writer per root; the app owns `Close`. Files `0600`, dirs `0700`. Corrupt JSONL lines are skipped on open (`CorruptSkipped()`).
- **Memory tools.** `recall_memory` / `remember` are opt-in (`EnableMemoryTools` or explicit attach). `Memory=true` does not attach them. `remember` Puts immediately (visible to parallel siblings) — do not treat it as a sibling-merge channel. Input is capped at `MaxToolArgsBytes`; recall output at `MaxToolOutputBytes`; store Put still enforces `MaxMemoryEntryBytes`. Store/embed errors in the observation are passed through `redactError`. `Crew.Embed` is serialized (`embedMu`) so AutoEmbed (G8) and tools never run the embedder concurrently. Recalled `Content` is model-visible — treat the store as prompt-adjacent. Neither tool is a FactSource.
- **Lifecycle events.** `Crew.WithEvents` / `CrewEvent` are **metadata-only** by default (no prompt bodies, tool args, or stream text). Error strings are redacted. Same concurrency rules as Progress.
- **JSON Schema `$ref`.** Only local fragment refs (`#/...`) are resolved — never HTTP/file fetches (SSRF).
- **Declarative crews.** `LoadCrew` / `LoadCrewFile` accept JSON-subset only (no YAML parser, no env interpolation). Input capped at 1 MiB. `llm`/`tools`/`guardrail` are string refs into caller maps — unknown names fail closed. The file never executes code.
- **Trace export.** `TraceRecorder` is metadata-only by default (no prompt/output/tool args). `WithTraceBodies(true)` is opt-in and redacts prompt/output/fact-claim/tool-arg/tool-output strings via `redactString` (`payload_hash` is a hash, kept as-is). `Save` writes JSONL with mode `0600` to a caller-trusted path.
- **Stream sinks.** `Crew.WithStream` / `StreamFunc` receive **raw model text** deltas (and redacted terminal errors). Unlike `Progress`, stream content is intentionally the completion itself — filter/redact in the app before exposing to untrusted multi-tenant clients. `RedactHandler` does not wrap StreamFunc. Provider stream readers cap **raw HTTP body bytes** at `MaxProviderResponseBytes` (same as non-stream).
- **Kickoff single-flight.** Concurrent `Kickoff` on the same `*Crew` returns `ErrCrewRunning` (fail fast; does not queue). Concurrent `Flow.Run` returns `ErrFlowRunning`.
- **Flows.** `Flow[S]` events are metadata-only. The library does not lock user state `S` — parallel steps share `*S` and the app owns synchronization. Cancellation is checked at the next barrier (in-flight steps are not hard-killed).
- **Execution hooks.** Hooks are trusted app code and see full prompts and tool input; do not log them unredacted. They are fail-closed: any hook error (including a typed-nil `*BlockedError`) or panic blocks the call, a block inside a delegated coworker fails the whole Kickoff, and `RequireApproval` blocks on approver errors and on a cancelled ctx. Plain hook errors reach the model only as `blocked by policy`. `ForAgents` also matches calls made on a listed agent's behalf through delegation (`DelegatedBy`). Hook edits do not bypass existing checks: edited native tool input is re-validated, edited output is re-truncated, a tool filtered out of `ModelCall.Tools` cannot run (native and ReAct), `ToolTrace.Args` records the edited input, and tool-internal checks (SSRF, file jail) still apply. `hook_blocked` event reasons are redacted.
- **Pauses and approvals.** A `Pause` (or `PausingApproval`) is fail-closed: the paused tool call does not run, nothing reaches the model, and the Kickoff stops, also from a delegated coworker or the manager. On resume, a tool runs only with `Approved: true` feedback for its exact call (agent, task, tool and input); a decision covers one call, so the same call made again later in the run pauses again, and a nested flow does not inherit its parent's decisions. Whoever can call `Flow.Resume` with feedback can approve: authenticate approvers in your app and check that the run ID belongs to them. The pause `Detail` (tool input) is stored in checkpoints but never in events; `flow_paused` reasons are redacted.
- **Flow checkpoints.** With `Flow.WithStore`, the flow state is written to the store as JSON at every barrier and may hold prompts, tool output and other sensitive data; keep credentials out of the state. `FileFlowStore` creates directories 0700 and files 0600 (an existing directory keeps its mode), limits run IDs to `[A-Za-z0-9_-]`, writes atomically and caps each checkpoint (`WithFlowMaxCheckpointBytes`, 8 MiB by default) before decoding it. Treat the store directory as trusted: a checkpoint is decoded into your state type on `Resume`. Checkpoint errors are redacted; events carry metadata only. A checkpoint that cannot be saved fails the run.
- **Inspecting checkpoints.** `crewai-flow` and `WithFlowReadOnly()` open a store read-only: nothing is created, written or deleted (temporary files included). The CLI prints the state as stored, secrets included; `-redact` (`RedactFlowCheckpoint`) masks token-like values on a best-effort basis. Text output escapes C0/C1 control and bidirectional characters, and `-json` escapes C1, bidi and invalid UTF-8, so a state value cannot drive the terminal. State comparison caps nesting at `MaxFlowStateDepth` (64).
- **Native tool calling.** Argument size/depth and tool output size are capped (`MaxToolArgsBytes`, `MaxToolArgsDepth`, `MaxToolOutputBytes`). Provider response bodies are capped at `MaxProviderResponseBytes` (10 MiB).