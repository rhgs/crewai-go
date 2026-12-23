# Examples

> **Languages:** **English** (current) · [Português](pt-BR/README.md)

Each subfolder is a standalone executable program.

| Example         | What it demonstrates                              | Needs an API key?       |
|-----------------|---------------------------------------------------|-------------------------|
| `custom_llm`    | A 100% offline custom LLM                         | ❌ No                   |
| `ollama`        | Local or cloud Ollama (native API)                | ❌ Local / ✅ Cloud     |
| `basic`         | One agent, one task                                | ✅ OpenAI               |
| `sequential`    | Agent pipeline + context + memory                 | ✅ OpenAI               |
| `hierarchical`  | A manager delegating tasks dynamically             | ✅ OpenAI               |
| `staged`        | Stages in sequence, tasks within a stage in parallel | ✅ OpenAI            |
| `events`        | `WithEvents` lifecycle JSON lines (offline mock) | ❌ No |
| `streaming`     | `WithStream` deltas + Async Task demux (offline mock) | ❌ No |
| `usage`         | Token usage per task, agent and crew (offline mock) | ❌ No |
| `hooks`         | Execution hooks: redact prompts, block a tool, approve by policy (offline mock) | ❌ No |
| `async_tasks`   | `Task.Async` waves under Sequential + `WithContext` merge (offline mock) | ❌ No / ✅ OpenAI |
| `memory_file`   | `FileStore` JSONL persistence across two Kickoffs (offline) | ❌ No |
| `memory_embed`  | `AutoEmbed` + cosine Query with mock embedder (offline) | ❌ No |
| `memory_tools`  | Opt-in `recall_memory` / `remember` tools (offline) | ❌ No |
| `agentic_loop`  | Plan-Execute-Evaluate-Refine cycle (mock LLM)      | ❌ No                   |
| `tools`         | An agent using tools via ReAct                     | ✅ OpenAI               |
| `tools_http`    | `HTTPFetch` allowlist + SSRF deny (httptest, offline) | ❌ No                |
| `tools_files`   | `FileRead`/`FileWrite` directory jail (offline)    | ❌ No                   |
| `rag_file`      | RAG pattern: FileStore + embedder as a Tool (offline) | ❌ No                |
| `flows_research`| `Flow[S]` Start/Listen/Router (offline)            | ❌ No                   |
| `flow_resume`   | Flow checkpoints on disk, stop halfway, `Resume` from a new process (offline) | ❌ No |
| `flow_approval` | `PausingApproval`: a crew's tool call pauses the flow; `Resume` with the decision; diff of the checkpoints (offline) | ❌ No |
| `declarative`   | `LoadCrewFile` JSON-subset + Build (offline)       | ❌ No                   |
| `trace_export`  | `TraceRecorder` JSONL metadata-only (offline)      | ❌ No                   |
| `native_tools`  | Provider-native function calling (`ToolModeNative`, mock) | ❌ No            |
| `facts`         | `Fact` provenance from deterministic tools         | ✅ OpenAI               |
| `guardrails`    | Post-output `Guardrail` blocking invalid results   | ✅ OpenAI               |
| `xai_oauth`     | Grok via API key or subscription OAuth             | ✅ xAI                  |
| `orcarouter`    | OpenAI-compatible gateway (`orcarouter/auto`, session affinity) | ✅ OrcaRouter |
| `logging`       | Custom `*slog.Logger` with `RedactHandler`           | ❌ No                   |
| `delegation`    | Inter-agent `delegate_to_coworker` tool (opt-in)   | ✅ OpenAI / wiring only |
| `mcp`           | MCP client wiring (`FilterTools`, description limit) | ❌ wiring / ✅ live MCP |

## Running

```bash
# Without an API key (offline):
go run ./examples/custom_llm
go run ./examples/flows_research  # Flow[S] Start/Listen/Router
go run ./examples/flow_resume     # FileFlowStore + Resume; FLOW_DIR optional
go run ./examples/flow_approval   # pause + Resume with feedback; -deny rejects
go run ./examples/declarative     # LoadCrewFile JSON-subset
go run ./examples/trace_export    # TraceRecorder JSONL
go run ./examples/events          # WithEvents JSONL
go run ./examples/streaming       # mock stream demux
go run ./examples/usage           # token usage totals
go run ./examples/hooks           # redact / block / approve hooks
go run ./examples/async_tasks     # Task.Async waves; USE_OPENAI=1 for live
go run ./examples/memory_file     # FileStore JSONL; MEMORY_DIR optional
go run ./examples/memory_embed    # AutoEmbed + cosine (mock)
go run ./examples/memory_tools    # recall_memory / remember
go run ./examples/agentic_loop    # mock LLM
go run ./examples/native_tools    # ToolModeNative with the mock
go run ./examples/tools_http      # HTTPFetch httptest
go run ./examples/tools_files     # FileRead/FileWrite jail
go run ./examples/rag_file        # RAG pattern FileStore
go run ./examples/logging         # redaction demo
go run ./examples/mcp             # wiring; live with MCP_ENDPOINT
go run ./examples/ollama          # local Ollama (OLLAMA_CLOUD=1 for cloud)

# With OpenAI:
export OPENAI_API_KEY=sk-...
go run ./examples/basic
go run ./examples/sequential
go run ./examples/hierarchical
go run ./examples/staged
go run ./examples/tools
go run ./examples/facts
go run ./examples/guardrails
go run ./examples/delegation      # wiring without the key

# With xAI:
export XAI_API_KEY=xai-...        # or XAI_OAUTH=1 + XAI_CLIENT_ID
go run ./examples/xai_oauth

# With OrcaRouter (OpenAI-compatible gateway):
export ORCAROUTER_API_KEY=sk-orca-...
go run ./examples/orcarouter      # ORCAROUTER_MODEL optional (default: orcarouter/auto)
```

To use another provider (Anthropic, Ollama, Groq…), swap the LLM creation line.
See [`../docs/llms.md`](../docs/llms.md).

