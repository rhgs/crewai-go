# Twitter/X draft

## Thread

> 1/ Just shipped crewai-go v1.3.0 — an idiomatic Go port of CrewAI.
>    Multi-agent LLM orchestration. **Zero external dependencies** —
>    pure Go stdlib. Stable v1 API, single binary, ms cold start.
>    https://github.com/rhgs/crewai-go

> 2/ New in v1.3.0: **execution hooks**.
>    Before/after every model and tool call — redact prompts, filter tools,
>    rewrite tool I/O or block. Fail-closed: a hook error or panic blocks.
>    `RequireApproval` = human-in-the-loop tool approval in a few lines.

> 3/ What's already there:
>    • Token usage per task, agent and crew (v1.2.0)
>    • Sequential / Hierarchical / Staged processes + Async waves (DAG)
>    • ReAct by default, opt-in native tool calling, MCP tools
>    • Typed `Flow[S]`, streaming, lifecycle events, JSONL traces
>    • Structured output (JSON Schema + repair), guardrails, memory

> 4/ Providers: OpenAI (+ compatible: Ollama, Groq, Azure…), Anthropic,
>    xAI and the OrcaRouter gateway — or your own `LLM` interface.
>    Custom LLMs report usage with one call: `crewai.ReportUsage(ctx, u)`.

> 5/ Try it offline — `go run ./examples/hooks` or
>    `go run ./examples/usage` use the bundled mock LLM.
>    No API key needed. 30 examples, ~94% coverage, `-race` in CI on Go 1.26 and 1.27.
>    Bilingual docs (EN + pt-BR).

> 6/ Thanks to @joaomdmoura and the CrewAI Python team for the original
>    design. If you use CrewAI in Python and want a stdlib-only Go
>    version, give it a ⭐ and tell me what you'd improve.

## v1.4.0 — use when released

> 2/ New in v1.4.0: **durable flows**.
>    `Flow[S]` checkpoints its state at every barrier; `Resume` picks up
>    after a crash or deploy, even in another process. Stdlib-only file
>    store with atomic writes and cross-process conflict detection.

> 3/ Human-in-the-loop without a blocked goroutine: a tool approval
>    pauses the flow, you resume it with the decision hours later.

> Single tweet: crewai-go v1.4.0 — idiomatic Go port of CrewAI, now with checkpointed flows you can resume after a crash or deploy, and approvals that pause instead of block. Zero dependencies, stdlib only.

## Single-tweet alt

> crewai-go v1.3.0 — idiomatic Go port of CrewAI, now with fail-closed execution hooks and human-in-the-loop tool approval. Multi-agent orchestration, native tool calling, MCP, flows, streaming. **Zero dependencies, stdlib only.** Stable v1 API, ~94% coverage.
>
> https://github.com/rhgs/crewai-go

## Posting tips

- Best times: weekdays 9–11am or 1–3pm US Eastern.
- Reply to every reply in the first hour.
- Pin the thread to your GitHub profile briefly.
- Hashtags: `#golang` `#llm` `#agents`
