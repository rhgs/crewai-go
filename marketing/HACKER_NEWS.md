# Show HN draft — Hacker News

**Title (≤ 80 chars):**
Show HN: crewai-go – idiomatic Go port of CrewAI, zero dependencies

**Body:**

Hi HN,

I just shipped **v1.5.0** of **crewai-go**, an idiomatic Go port of
[CrewAI](https://github.com/crewAIInc/crewAI) (Python). It lets you build
teams of agents that collaborate via LLMs to complete tasks.

The whole library is **zero external dependencies** — pure Go standard
library. No Pydantic, no langchain, no litellm, no vector DB client. The
binary is small, the build is fast, the audit surface is small, and it
cross-compiles to any GOOS/GOARCH with a single command. The API has been
stable since v1.0.0 (semver; breaking changes would need /v2).

What it does today:

- **Sequential**, **Hierarchical** and **Staged** processes, plus **Async
  waves** (independent tasks overlap; results fold in declaration order).
- **ReAct** loop by default, opt-in provider-native tool calling (OpenAI,
  Anthropic, Ollama, xAI, OrcaRouter); **MCP** servers as tools.
- **Durable flows** (v1.4.0): a typed `Flow[S]` saves a checkpoint
  at every barrier and `Resume` continues it after a crash, a deploy or a
  cancellation, in another process if needed. Stdlib-only file store (one
  file per checkpoint, atomic, safe across processes) or bring your own
  `FlowStore`.
- **Approvals that can wait for hours** (v1.4.0): a tool call that
  needs a human pauses the flow instead of blocking a goroutine; resume it
  with the decision whenever it arrives, even after a restart.
- **Inspecting runs** (new in v1.5.0): `CompareFlowCheckpoints` and a
  read-only `crewai-flow` CLI list runs and checkpoints and diff two of
  them — state changes as JSON Pointer paths, step statuses, tokens spent.
  Output escapes terminal control characters; `-redact` masks tokens.
- **Execution hooks** (v1.3.0): before/after every model and tool
  call — observe, redact, filter tools or block. Fail-closed (an error or
  panic in a hook blocks), and `RequireApproval` gives human-in-the-loop
  tool approval in a few lines.
- **Token usage** (v1.2.0): input, output, cache and reasoning tokens per
  task, agent and crew, as reported by the provider, on every call path
  including streaming.
- Typed **`Flow[S]`** runner, **streaming**, lifecycle **events**, JSONL
  **trace export**.
- **Agentic loop** (opt-in Plan–Execute–Evaluate–Refine) with an
  independent evaluator.
- **Structured output** with JSON Schema validation and a bounded repair
  loop; **guardrails**; **facts & provenance**; **memory** with a durable
  JSONL store and optional embeddings.
- Built-in tools (HTTP fetch, files, web search) with SSRF protection and a
  file jail.
- **Bilingual docs** (EN + pt-BR).

It ships with a **mock LLM** so many examples run offline; CI runs `-race`
on Go 1.26 and 1.27, with ~95% coverage and a hard 90% gate.

Repo: https://github.com/rhgs/crewai-go
v1.5.0 release notes: https://github.com/rhgs/crewai-go/releases/tag/v1.5.0

Happy to answer technical questions about the port, the trade-offs vs.
the Python original, or the multi-agent design.

---

## Posting tips

1. Submit to **Show HN** at https://news.ycombinator.com/show
2. The title must start with "Show HN:" (already done above).
3. Best posting hours: weekday 8–10am US Eastern, or Tuesday–Wednesday.
4. Reply to **every comment** within the first 2 hours; that's when HN
   ranks a thread.
5. No promotional wording; HN users punish it.
6. If a Show HN for an earlier version was already posted, check the HN
   guidelines on reposts before submitting again.

---

## Field-tested alt titles (pick one)

- `Show HN: crewai-go – multi-agent LLM orchestration in pure Go, zero deps`
- `Show HN: crewai-go – an idiomatic Go port of CrewAI (zero deps, stdlib)`
- `Show HN: crewai-go – stdlib-only multi-agent orchestration for Go`
