# Exemplos

> **Languages:** [English](../README.md) · **Português** (atual)

Cada subpasta é um programa executável independente.

| Exemplo         | O que demonstra                                   | Precisa de API?         |
|-----------------|---------------------------------------------------|-------------------------|
| `custom_llm`    | Um LLM customizado 100% offline                   | ❌ Não                  |
| `ollama`        | Ollama local ou cloud (API nativa)                | ❌ Local / ✅ Cloud     |
| `basic`         | Um agente, uma tarefa                             | ✅ OpenAI               |
| `sequential`    | Pipeline de agentes + contexto + memória          | ✅ OpenAI               |
| `hierarchical`  | Gerente delegando tarefas dinamicamente           | ✅ OpenAI               |
| `staged`        | Estágios em sequência, tarefas de um estágio em paralelo | ✅ OpenAI        |
| `events`        | Lifecycle `WithEvents` em JSON lines (mock offline) | ❌ Não |
| `streaming`     | Deltas `WithStream` + demux de Task Async (mock offline) | ❌ Não |
| `usage`         | Uso de tokens por tarefa, agente e crew (mock offline) | ❌ Não |
| `hooks`         | Hooks de execução: redigir prompts, bloquear uma tool, aprovar por política (mock offline) | ❌ Não |
| `async_tasks`   | Waves `Task.Async` sob Sequential + merge com `WithContext` (mock offline) | ❌ Não / ✅ OpenAI |
| `memory_file`   | Persistência `FileStore` JSONL entre dois Kickoffs (offline) | ❌ Não |
| `memory_embed`  | `AutoEmbed` + Query por cosseno com embedder mock (offline) | ❌ Não |
| `memory_tools`  | Tools opt-in `recall_memory` / `remember` (offline) | ❌ Não |
| `agentic_loop`  | Ciclo Planejar-Executar-Avaliar-Refinar (mock LLM)| ❌ Não                  |
| `tools`         | Agente usando ferramentas via ReAct               | ✅ OpenAI               |
| `tools_http`    | `HTTPFetch` allowlist + SSRF deny (httptest, offline) | ❌ Não              |
| `tools_files`   | Jail `FileRead`/`FileWrite` (offline)              | ❌ Não                  |
| `rag_file`      | Padrão RAG: FileStore + embedder como Tool (offline) | ❌ Não               |
| `flows_research`| `Flow[S]` Start/Listen/Router (offline)            | ❌ Não                  |
| `flow_resume`   | Checkpoints de Flow em disco, parar no meio, `Resume` de um processo novo (offline) | ❌ Não |
| `flow_approval` | `PausingApproval`: a chamada de tool de uma crew pausa o flow; `Resume` com a decisão; diff dos checkpoints (offline) | ❌ Não |
| `declarative`   | `LoadCrewFile` subconjunto JSON + Build (offline)  | ❌ Não                  |
| `trace_export`  | `TraceRecorder` JSONL metadata-only (offline)      | ❌ Não                  |
| `native_tools`  | Function calling nativo do provedor (`ToolModeNative`, mock) | ❌ Não         |
| `facts`         | Proveniência `Fact` via tools determinísticas      | ✅ OpenAI               |
| `guardrails`    | `Guardrail` pós-saída bloqueando resultados inválidos | ✅ OpenAI            |
| `xai_oauth`     | Grok por chave de API ou OAuth de assinatura      | ✅ xAI                  |
| `orcarouter`    | Gateway compatível com OpenAI (`orcarouter/auto`, afinidade de sessão) | ✅ OrcaRouter |
| `logging`       | `*slog.Logger` customizado com `RedactHandler`     | ❌ Não                  |
| `delegation`    | Tool inter-agent `delegate_to_coworker` (opt-in)   | ✅ OpenAI / só wiring   |
| `mcp`           | Wiring do client MCP (`FilterTools`, limit de description) | ❌ wiring / ✅ MCP live |

## Rodando

```bash
# Sem chave de API (offline):
go run ./examples/custom_llm
go run ./examples/flows_research  # Flow[S] Start/Listen/Router
go run ./examples/flow_resume     # FileFlowStore + Resume; FLOW_DIR opcional
go run ./examples/flow_approval   # pausa + Resume com feedback; -deny rejeita
go run ./examples/declarative     # LoadCrewFile subconjunto JSON
go run ./examples/trace_export    # TraceRecorder JSONL
go run ./examples/events          # WithEvents JSONL
go run ./examples/streaming       # demux de stream mock
go run ./examples/usage           # totais de uso de tokens
go run ./examples/hooks           # hooks de redação / bloqueio / aprovação
go run ./examples/async_tasks     # waves Task.Async; USE_OPENAI=1 para live
go run ./examples/memory_file     # FileStore JSONL; MEMORY_DIR opcional
go run ./examples/memory_embed    # AutoEmbed + cosseno (mock)
go run ./examples/memory_tools    # recall_memory / remember
go run ./examples/agentic_loop    # LLM mock
go run ./examples/native_tools    # ToolModeNative com o mock
go run ./examples/tools_http      # HTTPFetch httptest
go run ./examples/tools_files     # jail de FileRead/FileWrite
go run ./examples/rag_file        # padrão RAG com FileStore
go run ./examples/logging         # demo de redação
go run ./examples/mcp             # wiring; live com MCP_ENDPOINT
go run ./examples/ollama          # Ollama local (OLLAMA_CLOUD=1 para cloud)

# Com OpenAI:
export OPENAI_API_KEY=sk-...
go run ./examples/basic
go run ./examples/sequential
go run ./examples/hierarchical
go run ./examples/staged
go run ./examples/tools
go run ./examples/facts
go run ./examples/guardrails
go run ./examples/delegation      # só wiring sem a chave

# Com xAI:
export XAI_API_KEY=xai-...        # ou XAI_OAUTH=1 + XAI_CLIENT_ID
go run ./examples/xai_oauth

# Com OrcaRouter (gateway compatível com OpenAI):
export ORCAROUTER_API_KEY=sk-orca-...
go run ./examples/orcarouter      # ORCAROUTER_MODEL opcional (padrão: orcarouter/auto)
```

Para usar outro provedor (Anthropic, Ollama, Groq…), troque a linha de criação
do LLM. Veja [`../../docs/pt-BR/llms.md`](../../docs/pt-BR/llms.md).
