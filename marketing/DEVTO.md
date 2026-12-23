# dev.to draft

**Title:**
From Python to Go: rewriting a CrewAI workflow in pure stdlib

**Cover image suggestion:** use `gopher.jpg` cropped to 1000×420.

**Tags:** `go`, `ai`, `tutorial`, `openai`

---

## Body

In the [CrewAI](https://github.com/crewAIInc/crewAI) Python framework you
assemble teams of agents that collaborate via LLMs. It’s a great model
when tasks require multiple specialists. But pulling in `litellm`,
`langchain`, `pydantic` and friends makes cold starts heavy and
deployment a container story.

A few months ago I started **crewai-go**, an idiomatic Go port with
**zero external dependencies**. The whole core package is pure
`net/http`, `encoding/json`, `log/slog` and friends.

This post walks through a minimal port of the canonical CrewAI “research
→ write” example, side-by-side with the Python version.

### Python (CrewAI)

```python
from crewai import Agent, Crew, Process, Task

researcher = Agent(
    role="Senior Researcher",
    goal="Uncover the best practices in concurrency",
    backstory="You are a veteran engineer with deep distributed-systems chops.",
)

writer = Agent(
    role="Tech Writer",
    goal="Write a concise summary",
    backstory="You turn research into tight prose.",
)

research = Task(description="Research Go concurrency best practices",
                expected_output="Bullet list of 5 best practices", agent=researcher)
write    = Task(description="Write a 1-paragraph summary from the research",
                expected_output="A single paragraph", agent=writer)

crew = Crew(agents=[researcher, writer], tasks=[research, write],
            process=Process.sequential)
print(crew.kickoff().raw)
```

### Go (crewai-go)

```go
package main

import (
    "context"
    "fmt"

    "github.com/rhgs/crewai-go"
    "github.com/rhgs/crewai-go/llm/openai"
)

func main() {
    llm := openai.New("gpt-4o-mini") // uses OPENAI_API_KEY
    researcher := crewai.NewAgent(
        "Senior Researcher",
        "Uncover the best practices in concurrency",
        "You are a veteran engineer with deep distributed-systems chops.",
        llm,
    )
    writer := crewai.NewAgent(
        "Tech Writer",
        "Write a concise summary",
        "You turn research into tight prose.",
        llm,
    )

    research := crewai.NewTask(
        "Research Go concurrency best practices",
        "Bullet list of 5 best practices",
        researcher,
    )
    write := crewai.NewTask(
        "Write a 1-paragraph summary from the research",
        "A single paragraph",
        writer,
    ).WithContext(research) // explicit dependency, like CrewAI’s context

    crew := crewai.NewCrew([]*crewai.Agent{researcher, writer},
                           []*crewai.Task{research, write})
    out, _ := crew.Kickoff(context.Background(), nil)
    fmt.Println(out.Final)
}
```

### Same surface, different runtime

- Same concepts: `Agent`, `Task`, `Crew`, `Process`, plus a typed `Flow[S]`.
- Sequential, Hierarchical and **Staged** processes, and **Async waves**
  (independent tasks overlap; results merge in declaration order).
- ReAct by default, opt-in provider-native tool calling (OpenAI, Anthropic,
  Ollama, xAI, OrcaRouter), and **MCP** servers exposed as tools.
- **Agentic loop** (opt-in Plan–Execute–Evaluate–Refine) with an
  independent evaluator and bounded refinements.
- Streaming, lifecycle events, JSONL trace export, memory with a durable
  store, web search, structured output with a JSON Schema repair loop,
  guardrails, facts & provenance — all of it built on stdlib only.

### Surviving crashes and deploys (v1.4.0)

A `Flow[S]` can checkpoint its state at every barrier and resume later,
in the same or another process:

```go
store, _ := crewai.OpenFileFlowStore("/var/lib/myapp/flows")
res, err := flow.WithStore(store).Run(ctx, State{})
res, err = flow.Resume(ctx, res.RunID) // after a restart
```

Finished steps do not run again. The file store writes one JSON file per
checkpoint and publishes it with a hard link, so readers never see a
partial file and two processes cannot both save the same checkpoint.

The same checkpoints make long human approvals cheap: wrap a tool with
`RequireApproval(tools, crewai.PausingApproval(nil))` and the flow pauses
when the agent asks for it, then resumes with the decision:

```go
res, err := flow.Run(ctx, State{})          // errors.Is(err, crewai.ErrPaused)
// ...hours later, after someone clicks "approve":
res, err = flow.Resume(ctx, res.RunID,
    crewai.FlowFeedback{Key: res.Paused[0].Key, Approved: true})
```

### Seeing what a run did (new in v1.5.0)

Checkpoints are only useful if you can read them. `crewai-flow` lists runs
and checkpoints and diffs two of them, read-only:

```bash
go install github.com/rhgs/crewai-go/cmd/crewai-flow@latest
crewai-flow states /var/lib/myapp/flows RUNID
crewai-flow diff   /var/lib/myapp/flows RUNID 3 5 -redact
```

The diff shows state changes as JSON Pointer paths (numbers compared by
value, like CrewAI Python's `compare_flow_states`), the steps that moved
and the tokens spent. In Go it is `crewai.CompareFlowCheckpoints(from, to)`.

### Keeping the agents in check (v1.3.0)

Execution hooks run before and after every model and tool call. They can
redact what the model sees, filter the tools it may use, rewrite tool input
and output, or block:

```go
noWrites := crewai.ForTools([]string{"write_file"}, crewai.Hooks{
    BeforeToolCall: func(context.Context, *crewai.ToolInvocation) error {
        return crewai.Block("writing files is disabled", "policy")
    },
})
approval := crewai.RequireApproval([]string{"http_fetch"}, askOperator)
crew.WithHooks(noWrites, approval)
```

Hooks are **fail-closed**: an error or a panic blocks the call. A blocked
tool is reported to the model and the run continues; a blocked model call
fails the Kickoff with `crewai.ErrBlocked`. Hooks see every call path —
ReAct, native tools, structured output, the manager, delegation, memory
and MCP tools — and `ForAgents` also catches calls an agent makes through
a coworker it delegated to.

### Knowing what it costs (v1.2.0)

Every result carries the tokens the provider billed, so you can budget per
crew, task or agent:

```go
out, _ := crew.Kickoff(ctx, nil)
fmt.Printf("crew: %d tokens in %d requests\n",
    out.Usage.TotalTokens(), out.Usage.Requests)
for role, u := range out.UsageByAgent {
    fmt.Printf("%s: in=%d out=%d cached=%d\n",
        role, u.InputTokens, u.OutputTokens, u.CacheReadTokens)
}
```

It covers every call path — ReAct, native tools, structured-output
repairs, the manager, delegation and streaming. A custom `LLM` reports
with one call, `crewai.ReportUsage(ctx, u)`; no interface changes.

### Why port it?

- **Single binary** (`GOOS=linux GOARCH=arm64 go build` from your laptop).
- **Millisecond** cold start and a small footprint: the offline
  `examples/usage` binary is ~5 MB and peaks at ~7 MB RSS.
- **Thread-safe** end-to-end; CI runs `go test -race` on Go 1.26 and 1.27.
- **~95% test coverage**, hard 90% gate.
- **Stable v1 API** since v1.0.0 (semver).

### Try it

```bash
git clone https://github.com/rhgs/crewai-go
cd crewai-go
export OPENAI_API_KEY=sk-...
go run ./examples/sequential
```

There are 32 examples; `examples/flow_approval`, `examples/flow_resume`, `examples/hooks`, `examples/usage`, `examples/streaming` and
`examples/agentic_loop` run **fully offline** with a mock LLM — no API key
needed.

If you’re a Go developer working on LLM orchestration, give it a star,
file an issue, or open a PR. The CONTRIBUTING guide is bilingual
(English + Brazilian Portuguese) and the PR checklist is short.

Repo: https://github.com/rhgs/crewai-go
v1.5.0 release: https://github.com/rhgs/crewai-go/releases/tag/v1.5.0

Happy hacking.
