# Twitter/X draft

## Thread

> 1/ Just shipped crewai-go v1.2.0 — an idiomatic Go port of CrewAI.
>    Multi-agent LLM orchestration. **Zero external dependencies** —
>    pure Go stdlib. Stable v1 API, single binary, ms cold start.
>    https://github.com/rhgs/crewai-go

> 2/ New in v1.2.0: **token usage accounting**.
>    `out.Usage`, `out.UsageByAgent`, per-task and per-flow totals —
>    input, output, cache and reasoning tokens as the provider billed them,
>    on every call path (ReAct, native tools, repairs, delegation, streaming).

> 3/ What's already there:
>    • Sequential / Hierarchical / Staged processes + Async waves (DAG)
>    • ReAct by default, opt-in native tool calling, MCP tools
>    • Typed `Flow[S]`, streaming, lifecycle events, JSONL traces
>    • Structured output (JSON Schema + repair), guardrails, memory

> 4/ Providers: OpenAI (+ compatible: Ollama, Groq, Azure…), Anthropic,
>    xAI and the OrcaRouter gateway — or your own `LLM` interface.
>    Custom LLMs report usage with one call: `crewai.ReportUsage(ctx, u)`.

> 5/ Try it offline — `go run ./examples/usage` or
>    `go run ./examples/agentic_loop` use the bundled mock LLM.
>    No API key needed. 29 examples, ~94% coverage, `-race` in CI on Go 1.26 and 1.27.
>    Bilingual docs (EN + pt-BR).

> 6/ Thanks to @joaomdmoura and the CrewAI Python team for the original
>    design. If you use CrewAI in Python and want a stdlib-only Go
>    version, give it a ⭐ and tell me what you'd improve.

## Single-tweet alt

> crewai-go v1.2.0 — idiomatic Go port of CrewAI, now with token usage per task, agent and crew. Multi-agent orchestration, native tool calling, MCP, flows, streaming. **Zero dependencies, stdlib only.** Stable v1 API, ~94% coverage.
>
> https://github.com/rhgs/crewai-go

## Posting tips

- Best times: weekdays 9–11am or 1–3pm US Eastern.
- Reply to every reply in the first hour.
- Pin the thread to your GitHub profile briefly.
- Hashtags: `#golang` `#llm` `#agents`
