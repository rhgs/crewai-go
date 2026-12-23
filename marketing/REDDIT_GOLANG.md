# r/golang draft — "Show & Tell"

**Title:**
crewai-go v1.5.0: idiomatic Go port of CrewAI — zero deps, stdlib only, durable flows you can inspect

**Body:**

Hi r/golang,

I just released **v1.5.0** of `crewai-go`, an idiomatic Go port of
[CrewAI](https://github.com/crewAIInc/crewAI). It's a multi-agent
orchestration framework where you assemble teams of agents that
collaborate via LLMs to complete complex tasks.

What makes it interesting for the Go community:

- **Zero external dependencies** — pure stdlib; `go.mod` has no `require`
  lines, so you can audit the whole thing with grep.
- **Stable v1 API** (semver since v1.0.0); Go 1.26+.
- **Concurrent by design** — Staged process and Async waves run tasks in
  goroutines with a barrier and a declaration-order merge, so results never
  depend on completion order.
- **`context.Context`** end to end: cancellation, agent role, events,
  streaming, token usage and hooks all ride on the ctx.
- **`-race`** tested on Go 1.26 and 1.27, **~95% coverage**, hard **90%
  gate** in CI.

Since v1.4.0 — checkpoints and resume for `Flow[S]`:

```go
store, _ := crewai.OpenFileFlowStore("/var/lib/myapp/flows")
res, err := flow.WithStore(store).Run(ctx, State{})
// after a crash or deploy, in a new process:
res, err = flow.Resume(ctx, res.RunID)
```

The state is checkpointed as JSON at every barrier, finished steps are not
run again, and the file store publishes each checkpoint with a hard link,
so two processes resuming the same run get `ErrFlowConflict` instead of
interleaving. Stdlib only; plug in SQL/Redis through the `FlowStore`
interface.

Human approvals no longer hold a goroutine: with
`RequireApproval(tools, crewai.PausingApproval(nil))` a tool call pauses
the flow, and `flow.Resume(ctx, runID, crewai.FlowFeedback{Key: k,
Approved: true})` continues it, hours later or in another process. The
tool never runs without the decision.

New in v1.5.0 — see what a run did, from the shell or from Go:

```
$ crewai-flow diff /var/lib/myapp/flows RUNID 3 5
Run: RUNID  from seq 3 (paused) to seq 5 (completed)
~ /result: "" -> "published: ..."
steps: release pending -> done
usage: +1240 tokens in +3 requests
```

The CLI opens the store read-only (nothing is created, written or deleted)
and escapes control and bidi characters, so state values can't drive your
terminal. `crewai.CompareFlowCheckpoints` gives the same diff in Go.

Since v1.3.0 — execution hooks on every model and tool call:

```go
approval := crewai.RequireApproval([]string{"http_fetch"},
    func(ctx context.Context, t *crewai.ToolInvocation) (bool, error) {
        return askOperator(ctx, t.Tool, t.Input) // stdin, chat, queue…
    })
crew.WithHooks(approval)
```

Hooks can redact prompts, filter the tools a model sees, rewrite tool
input/output or block. They are **fail-closed**: any hook error or panic
blocks, a blocked tool is reported to the model and the run continues, and
`errors.Is(err, crewai.ErrBlocked)` tells you why a Kickoff stopped.

Also there since v1.2.0 — token usage per task, agent and crew
(`out.Usage`, `out.UsageByAgent`); a custom `LLM` only needs
`crewai.ReportUsage(ctx, u)`.

What else ships:

- Processes: Sequential (`DAG` alias), Hierarchical, Staged; Async waves.
- ReAct loop by default, opt-in native tool calling (OpenAI, Anthropic,
  Ollama, xAI, OrcaRouter); MCP servers as tools.
- Typed `Flow[S]`, streaming, lifecycle events, JSONL trace export.
- Agentic loop (opt-in Plan–Execute–Evaluate–Refine).
- Structured output with JSON Schema + repair loop, guardrails, facts &
  provenance, memory (durable JSONL store, optional embeddings).
- Built-in HTTP/file/web-search tools with SSRF protection and a file jail.
- 32 examples, many running **fully offline** with a mock LLM.
- Bilingual docs (EN + pt-BR).

Repo: https://github.com/rhgs/crewai-go
Release notes: https://github.com/rhgs/crewai-go/releases/tag/v1.5.0

Quick start:

```go
crew := crewai.NewCrew(
    []*crewai.Agent{researcher, writer},
    []*crewai.Task{research, write},
)
out, _ := crew.Kickoff(ctx, nil)
fmt.Println(out.Final)
```

Feedback, questions or comparisons with the Python original are welcome.
PRs welcome — CONTRIBUTING is bilingual too.

---

## Posting tips

1. Submit at https://www.reddit.com/r/golang/submit
2. Tag with `flair: show` (Show & Tell) if you have the option.
3. Avoid emojis and link-bait in the title.
4. Engage every top-level comment in the first hour; Reddit punishes
   low-engagement threads.
5. **No** cross-posting to r/programming until the r/golang thread has
   settled.
