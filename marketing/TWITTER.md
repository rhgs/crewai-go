# Twitter/X draft

## Thread

> 1/ Just shipped crewai-go v1.5.0 — an idiomatic Go port of CrewAI.
>    Multi-agent LLM orchestration. **Zero external dependencies** —
>    pure Go stdlib. Stable v1 API, single binary, ms cold start.
>    https://github.com/rhgs/crewai-go

> 2/ New in v1.5.0: **see what a flow did**.
>    `crewai-flow diff DIR RUN 3 5` shows how the state changed between
>    two checkpoints, which steps finished and the tokens spent.
>    Read-only, `-json`, `-redact`. Built on v1.4.0's durable flows:
>    `Resume` after a crash, approvals that pause.

> 3/ What's already there:
>    • Execution hooks: redact, filter tools, block; fail-closed (v1.3.0)
>    • Token usage per task, agent and crew (v1.2.0)
>    • Sequential / Hierarchical / Staged processes + Async waves (DAG)
>    • ReAct by default, opt-in native tool calling, MCP tools
>    • Typed `Flow[S]`, streaming, lifecycle events, JSONL traces
>    • Structured output (JSON Schema + repair), guardrails, memory

> 4/ Providers: OpenAI (+ compatible: Ollama, Groq, Azure…), Anthropic,
>    xAI and the OrcaRouter gateway — or your own `LLM` interface.
>    Custom LLMs report usage with one call: `crewai.ReportUsage(ctx, u)`.

> 5/ Try it offline — `go run ./examples/flow_approval` or
>    `go run ./examples/hooks` use the bundled mock LLM.
>    No API key needed. 32 examples, ~95% coverage, `-race` in CI on Go 1.26 and 1.27.
>    Bilingual docs (EN + pt-BR).

> 6/ Thanks to @joaomdmoura and the CrewAI Python team for the original
>    design. If you use CrewAI in Python and want a stdlib-only Go
>    version, give it a ⭐ and tell me what you'd improve.

## Single-tweet alt

> crewai-go v1.5.0 — idiomatic Go port of CrewAI, with checkpointed flows you can resume after a crash or deploy, approvals that pause instead of block, and a CLI that diffs checkpoints. Multi-agent orchestration, native tool calling, MCP, flows, streaming. **Zero dependencies, stdlib only.** Stable v1 API, ~95% coverage.
>
> https://github.com/rhgs/crewai-go

## Posting tips

- Best times: weekdays 9–11am or 1–3pm US Eastern.
- Reply to every reply in the first hour.
- Pin the thread to your GitHub profile briefly.
- Hashtags: `#golang` `#llm` `#agents`
