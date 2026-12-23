# Plano — Port do CrewAI para Go (crewai-go)

> **Languages:** [English](PLAN.md) · **Português** (atual)  
> **Registro de decisões (vivo):** [`DECISIONS.pt-BR.md`](DECISIONS.pt-BR.md) ([EN](DECISIONS.md)) — todos os IDs fechados/abertos com opções; atualizar quando houver nova decisão.

Documento vivo do planejamento, decisões de arquitetura, status e roadmap do
port do [CrewAI](https://github.com/crewAIInc/crewAI) (Python) para Go.

---

## 1. Objetivo

Portar o **núcleo** do framework CrewAI para Go de forma **idiomática**,
**sem dependências externas** (apenas stdlib), com **documentação e testes
completos** e **exemplos** de instalação/uso.

## 2. Princípios de design

| Princípio | Decisão |
|-----------|---------|
| Zero dependências | Só biblioteca padrão do Go — fácil auditar, instalar e testar. |
| LLM-agnóstico | Interface `LLM` mínima; provedores em subpacotes. |
| Ferramentas via texto | Protocolo **ReAct** (Thought/Action/Observation/Final Answer) — sem depender de _function calling_ nativo de cada provedor. |
| Testável | LLM `mock` + `httptest`; testes hermeticos (sem rede real). |
| Idiomático | `context.Context` em toda I/O, erros sentinela, _functional options_. |

## 2.1 Convenções de documentação

| Convenção | Regra |
|-----------|-------|
| Docs bilíngues | `README.md`, `PLAN.md` e todos os `*.md` são mantidos em **ambos** os idiomas: inglês (padrão) e português (`*.pt-BR.md` / `docs/pt-BR/`). |
| Troca de idioma | Cada doc tem um link `> **Languages:** …` no topo para alternar entre EN/PT. |
| Comentários no código | Sempre em **inglês, sem acentos**. Vale para godoc, mensagens de erro, prompts e strings de identificadores. |
| Idioma padrão | Inglês é a versão primária/autoritativa; PT é um espelho fiel mantido em sincronia. |

## 3. Mapeamento CrewAI → crewai-go

| CrewAI (Python)          | crewai-go                          |
|--------------------------|------------------------------------|
| `Agent`                  | `crewai.Agent` / `NewAgent`        |
| `Task`                   | `crewai.Task` / `NewTask`          |
| `Crew`                   | `crewai.Crew` / `NewCrew`          |
| `crew.kickoff(inputs)`   | `crew.Kickoff(ctx, inputs)`        |
| `Process.sequential`     | `crewai.Sequential`                |
| `Process.hierarchical`   | `crewai.Hierarchical`              |
| `BaseTool` / `@tool`     | `crewai.Tool` / `NewTool`          |
| memória de curto prazo   | `crewai.Memory` / `Crew.Memory`    |
| memória de longo prazo   | `MemoryStore`, `FileStore`, `MemoryPolicy`, `EmbeddingFunc` |

| litellm                  | interface `LLM` + subpacotes `llm/*` |

## 3.1 Recursos exclusivos do crewai-go (ausentes no CrewAI Python)

Os recursos a seguir sao originais do crewai-go e nao tem equivalente direto
no framework CrewAI em Python:

| Recurso | O que faz | Por que importa |
|---|---|---|
| **Saida estruturada com validacao por JSON Schema** | `Task.Structured` (`*StructuredOutput`) exige que o modelo emita JSON validado contra um JSON Schema, com loop de reparo limitado (`RepairMax`). Validacao em Go, nao via prompt. | Garante dados tipados e confiaveis para pipelines que persistem facts em bancos de dados. Sem dependencia de validador externo. |
| **Guardrails pos-saida** | `Crew.Guardrails` e `Task.Guardrail` sao hooks de validacao pos-saida em codigo que bloqueiam a publicacao de saidas que violam invariantes de negocio. Retorna `ErrBlockedByGuardrail`. | A "barreira anti-alucinacao como garantia de codigo". Decisoes de bloqueio sao feitas em Go, nao via prompt. Complementa a validacao de schema (forma vs. significado). |
| **Modelo de Facts e proveniencia** | Tipo `Fact` de primeira classe, populado APENAS por ferramentas conectoras deterministas (`FactSource`), nunca pelo LLM. Facts carregam organizacao fonte, URL fonte, momento de coleta e hash SHA-256 do payload. Helper `AllFactsProvenanced` para guardrails. | Um valor errado nunca pode ser apresentado como "um fato que o modelo lembrou". Facts sao deduplicados por hash do payload e carregam proveniencia completa para auditoria. |
| **Zero dependencias externas** | O framework inteiro usa apenas a biblioteca padrao do Go. Sem pip install, sem conflitos de versao. | Facil de auditar, instalar e testar. `go.mod` tem zero diretivas require. |
| **Waves async sob Sequential/Hierarchical** | `Task.Async` + DAG via `Task.Context`; agendador de waves; fold por ordem de declaração; `AsyncMaxWorkers` padrão 8. | Semântica de barreira first-class sem sair de Sequential/Hierarchical nem migrar para Staged. |
| **Memória de longo prazo plugável (stdlib)** | `MemoryStore` + `FileStore` JSONL + embeddings opcionais por cosseno; barreira D-M7. | Persistência entre runs e recall semântico sem Chroma/cgo nem deps extras de módulo. |

## 4. Arquitetura (pacotes)

```
crewai (raiz)          Agent, Task, Crew, Process, Tool, Memory/MemoryStore/MemoryPolicy,
                       FileStore, EmbeddingFunc, Task.Async / agendador de waves, LLM,
                       executor ReAct/native, StructuredOutput, Guardrails, Facts,
                       Progress, RedactHandler, DelegationTool
├── llm/openai         OpenAI e compatíveis + ToolCallingLLM + WebSearcher
├── llm/anthropic      Claude + ToolCallingLLM + WebSearcher
├── llm/ollama         Ollama local/cloud — /api/chat + tools + web search
├── llm/xai            Grok: API key + OAuth de assinatura (Device Flow RFC 8628 + PKCE)
├── llm/mock           LLM determinístico para testes
├── mcp                Cliente MCP Streamable HTTP, LoadConfig, ToolAdapter, FilterTools
├── tools              Calculadora, hora, contador, WebSearchTool + provedores de busca
├── examples           basic, sequential, hierarchical, staged, async_tasks, tools,
                       native_tools, agentic_loop, facts, guardrails, logging,
                       delegation, mcp, memory_file, memory_embed, …
└── docs               getting-started, agents, tasks, crews, tools, llms, memory, mcp
```

### Fluxo de execução

1. `Crew.Kickoff` garante single-flight (`ErrCrewRunning` se reentrante),
   anexa opcionalmente `delegate_to_coworker` se `EnableDelegationTool`,
   interpola `{inputs}` e injeta progress + role do agent no `ctx`.
2. Processo: Sequential | Hierarchical (manager escolhe agent) | Staged
   (estágios em ordem; tasks do estágio em paralelo). Em Sequential/
   Hierarchical, tasks `Task.Async` agendam como waves de DAG (arestas
   `Task.Context`); resultados agregam por ordem de declaração após cada
   barreira. AutoSave de Memory bufferiza por wave/stage e commit na
   barreira (D-M7).
3. Por tarefa: AgenticLoop (se houver) → StructuredOutput (AllowTools
   gather→capture / emit_result) → native ToolCallingLLM → ReAct. Facts,
   tool traces e warnings agregam em `CrewOutput`.

## 5. Status atual — ✅ CONCLUÍDO (fase 1)

- [x] Núcleo: Agent, Task, Crew, Process, Tool, Memory, executor ReAct.
- [x] Processos sequencial e hierárquico (com delegação por LLM).
- [x] Contexto entre tarefas (`WithContext`) e interpolação de `{inputs}`.
- [x] Provedores: OpenAI(+compatíveis), Anthropic, Ollama local, Ollama Cloud, xAI (API key + OAuth), OrcaRouter (gateway: auto + fallback), mock.
- [x] OAuth de assinatura do xAI: Device Flow (RFC 8628) + PKCE + refresh + persistência.
- [x] Ferramentas embutidas (calculadora com parser próprio, hora, contador).
- [x] Testes herméticos (~90% núcleo; provedores via httptest) e `Example`s.
- [x] **Saida estruturada** — `Task.Structured` com validacao JSON Schema,
  loop de reparo, `WithToolCall` (emit_result), `WithAllowTools`, keywords
  expandidas (v0.5.0).
- [x] Documentação: README + guias bilíngues + MCP + SECURITY + flows/rag/declarative/training; 27 exemplos.
- [x] `go build`, `go vet` e `go test ./...` limpos.

### Snapshot de maturidade (2026-12-23 — v1.5.0)

| Métrica | Valor |
|---------|-------|
| Última release | **v1.5.0** (2026-12-23) — inspeção de estado de Flow: diff de checkpoints e a CLI `crewai-flow` (PRs #77–#80) |
| Release anterior | v1.4.0 (2026-12-22) — persistência de Flow e pausa/retomada (PRs #72–#76) |
| LOC Go (aprox.) | ~25k+ |
| Dependências externas | 0 (stdlib) |
| Cobertura — núcleo (`crewai`) | ~95% |
| Cobertura — `mcp` / `tools` / `llm/*` / `internal/pathjail` | todos ≥ 90% |
| Exemplos executáveis | 32 (+ espelhos pt-BR): +flow_resume, +flow_approval |
| Documentação | README + guias bilíngues + MCP + SECURITY + flows/rag/declarative/training/hooks |
| CI | GitHub Actions (`gofmt`, `vet`, `test -race`, cobertura ≥ 90%) em Go 1.26.x + 1.27.x + CodeQL |

### Compatibilidade v1 (freeze da superfície v0.9.0)

`v1.0.0` **não** é um epic novo. Congela a superfície exportada da v0.9.0 sob
[versionamento semântico de módulos Go](https://go.dev/doc/modules/version-numbers):
só APIs aditivas em 1.x; breaking changes exigem `github.com/rhgs/crewai-go/v2`.
Tudo exportado de `crewai`, `llm/*`, `tools` e `mcp` é suportado (sem API
experimental). `internal/`, exemplos e texto de log ficam fora do contrato.
Suporte de segurança: v1.x atual (a v0.9.x saiu de suporte em 2026-12-21; ver `SECURITY.pt-BR.md`).
Entregue no freeze: **M5** e **A5**. Ainda adiado (D-S10, D-J9, P-XAI-OAUTH) é **1.1+** se houver
demanda — não bloqueia o freeze.

### Limitações conhecidas (pós v0.9.0)

- **Streaming é opt-in** — sem `WithStream` / `StreamingLLM`, `LLM.Call`
  ainda devolve a resposta completa. Stream cobre só texto final / caminhos
  sem tools (ver [`PLAN.streaming.pt-BR.md`](PLAN.streaming.pt-BR.md));
  entregue na **v0.7.0**.
- **JSON Schema ainda é um subconjunto** — a v0.8.0 adiciona `$ref` local,
  allowlist de `format`, `const`/`not`/`if`/`then`/`else`, contagens de
  properties, `uniqueItems`. `format: time` entregue como D-JT1. Ainda sem
  `unevaluated*`, `$ref` remoto, `dependent*`, etc.
- **Servidores MCP são confiáveis** — descriptions/resultados entram no
  contexto do modelo; use `FilterTools`, allowlists de rede e least privilege
  (ver threat model MCP).
- **Flows / YAML / training entregues na v0.9.0** — `Flow[S]`, `LoadCrew`
  subconjunto JSON, `TraceRecorder`. YAML completo (âncoras/blocos) fica fora
  do core (`P-DEPS`). Bodies de trace são opt-in. OpenTelemetry não vem no core.
- **Eventos de lifecycle são só metadados** — `WithEvents` não carrega corpos
  de prompt (de propósito).
- **HTTPFetch sempre envia GET na v1** — `WithHTTPMethods` decide se GET é
  permitido; não envia POST/PUT nem corpo. RAG é padrão de docs/exemplo (sem
  vector DB no core). Web search já existe (v0.3+).

> **Fechado na **v0.6.0** (PR #31):** memória de longo prazo
> (`MemoryStore` + FileStore JSONL + embeddings) e `Task.Async` com waves
> além do Staged. Ver [`PLAN.memory-async.pt-BR.md`](PLAN.memory-async.pt-BR.md).

## 6. Roadmap — próximos passos (fora do escopo atual)

Recursos avançados do CrewAI original ainda **não** portados, por prioridade
sugerida (maior impacto / menor esforço primeiro):

- [x] **Agentic loop** (`AgenticLoop`) — estratégia de execução
  Planejar-Executar-Avaliar-Refinar, opt-in via `Agent.Loop`/`Task.Loop`. Veja
  `PLAN.agentic-loop.md` para o design completo.

- [x] **Residuais de security & code review (pós PR #27)** — **feitos na
  v0.5.0** (PR #28): timeout MCP + guards de catálogo + threat model, jail
  OutputFile, `RedactHandler`, single-flight do Kickoff, keywords de schema,
  `WithAllowTools`, `delegate_to_coworker`. Arquivo de design:
  [`PLAN.security-residuals.pt-BR.md`](PLAN.security-residuals.pt-BR.md)
  ([EN](PLAN.security-residuals.md)).

### Concluído até a v0.5.0 (não reabrir)

- [x] **Processo Staged** + estágios opcionais.
- [x] **Native function calling** (`ToolModeNative` + `ToolCallingLLM`) com fallback ReAct.
- [x] **Web search** — agent-driven + model-driven + SSRF.
- [x] **Cliente MCP** (`mcp/`) + SchemaProvider.
- [x] **Progress** + warnings por tarefa.
- [x] **Structured `emit_result`** + **`WithAllowTools`**.
- [x] **JSON Schema expandido** + `WithStrictSchema`.
- [x] **`RedactHandler`**, jail OutputFile, single-flight do Kickoff.
- [x] **Tool de delegação** `delegate_to_coworker` + `EnableDelegationTool`.
- [x] Tags **v0.1.0 … v1.5.0**; docs bilíngues; CI + CodeQL.

### P0 — Publicação e fundamentos

- [x] **`git init` + repositório público** — versionar, CI, tags até **v0.5.0**.
  - [x] **`git init` + push** — feito em `https://github.com/rhgs/crewai-go.git`.
  - [x] **Module path corrigido** — `github.com/rodolphosa/crewai-go` →
    `github.com/rhgs/crewai-go` em `go.mod` + 27 arquivos (imports, docs,
    exemplos). Publicação consistente com o remote.
  - [x] **G306 (gosec) corrigido** — `Task.setOutput` agora grava com `0600`.
  - [x] Definir CI (GitHub Actions: lint, `go vet`, `go test`, build de exemplos)
    — **feito (2026-08-04):** `.github/workflows/ci.yml` (gofmt, vet, build, `go test -race`).
    Badges de teste adicionados ao README EN/PT.
  - [x] Tag `v0.1.0` — **publicada (2026-08-04)** com CHANGELOG bilíngue.
  - [x] **Pin de toolchain para CVEs da stdlib** — `go.mod` declara
    `toolchain go1.26.12`, linguagem `go 1.26` (desde a v1.1.0). A matriz
    do CI roda `1.26.x` e `1.27.x` com `GOTOOLCHAIN=local`, para cada job
    testar de fato a própria versão. O hook de pre-commit roda o
    `govulncheck` fixado em `go1.26.12`. **2026-12-04:** saída das linhas
    EOL 1.24/1.25 — ver `Plan/PLAN.go-upgrade.pt-BR.md` (Fases 1–4).
    **2026-12-11:** `go1.26.11` → `go1.26.12` por GO-2026-7049/7051/7052
    (`net/http`), na v1.3.0.
- [x] **Confirmar module path** (`github.com/rodolphosa/crewai-go` → destino
  final) e atualizar import paths nos exemplos/docs. **Resolvido (2026-08-04).**
- [x] **Documentar o `go vet` e `-race` no CI** (testes já usam concorrência).
  `go test -race ./...` limpo.

## 6.1 Code review e validação de segurança (2026-08-04)

**Ferramentas:** `go vet` ✅ · `gofmt -l` ✅ · `go test -race` ✅ · `gosec` ·
`govulncheck`.

### gosec — 2 findings restantes (falsos positivos, sem `//nolint`)

| ID | Arquivo | Veredito |
|----|---------|----------|
| G304 | `llm/xai/oauth.go:314` `os.ReadFile(path)` | **Falso positivo.** `path` é
  fornecido pelo chamador da biblioteca (ex.: `~/.crewai-xai-token.json`), não
  por atacante. Uma lib não pode restringir o caminho que o usuário escolhe. |
| G117 | `llm/xai/oauth.go:305` marshal de `AccessToken` | **Falso positivo.** O
  propósito do arquivo é justamente persistir o token; não há exposição. |

Não há diretivas `//nolint` no código (campo `Nosec: 0`). Decidido deixar os
falsos positivos sem supressão para não mascarar findings reais no futuro.

### govulncheck — CVEs da stdlib (nota histórica Go 1.24.4)

Scans em Go 1.24.4 reportaram várias issues na stdlib (crypto/tls, crypto/x509,
etc.) nos caminhos TLS de providers/MCP. **Mitigação (higiene v0.5.0):**
`toolchain go1.24.9` no `go.mod`; CI usa `1.24.x`. Sem vuln no código da
aplicação. Re-scan após upgrades do SDK local. **Substituído
(2026-12-04):** toolchain `go1.26.11` (`go1.26.12` desde 2026-12-11), `govulncheck` limpo — ver
`Plan/PLAN.go-upgrade.pt-BR.md`.

### Code review manual — pontos de atenção

- **`Crew.Kickoff` single-flight (v0.5.0)** — Kickoff concorrente no mesmo
  `*Crew` retorna `ErrCrewRunning`. Reuso sequencial é suportado.
- **OAuth Device Flow** (`llm/xai/oauth.go`): implementação correta — PKCE com
  `crypto/rand` (32 bytes), S256, polling honra `authorization_pending`/`slow_down`
  (RFC 8628 §3.5), `refreshingSource` com `sync.Mutex`, persistência `0600`.
  Sem hardcoded de `client_id`/endpoints (configuráveis via options).
- **Auth dos provedores** (`llm/openai`): `TokenSource` dinâmico (OAuth) tem
  prioridade sobre chave estática; token resolvido por chamada → renovação
  automática. Correto.
- **`delegate` (hierárquico)** faz fallback gracioso para o 1º agente em caso de
  erro do LLM — não trava a execução.
- Nenhum `TODO`/`FIXME`/`HACK` no código de produção.

### Validação de segredos

Varredura completa (arquivos rastreados + histórico de commits): **nenhuma
chave, token ou credencial publicada.** Menções a segredos são apenas
placeholders (`sk-...`, `xai-...`) e nomes de variáveis de ambiente em
docs/README. `.gitignore` protege `.claude/`, `.env`, `*token.json`.

### P1 — Extensibilidade do núcleo

- [x] **Function calling nativo** por provedor (OpenAI/Anthropic/Ollama/xAI)
  via `ToolModeNative` + `ToolCallingLLM` — ReAct continua default/fallback.
- [x] **Delegação real** entre agentes — `NewDelegationTool` /
  `delegate_to_coworker` + `EnableDelegationTool` (v0.5.0). Atribuição do
  manager hierárquico permanece separada.
- [x] **Async/paralelismo além do Staged** — `Task.Async` + DAG via
  `Task.Context`, agendador de waves, `AsyncMaxWorkers` (padrão 8; 0=ilimitado),
  `AsyncFailFast`. Staged dourado inalterado. **Entregue na v0.6.0 (PR #31).**
  Arquivo de design: [`PLAN.memory-async.pt-BR.md`](PLAN.memory-async.pt-BR.md)
  ([EN](PLAN.memory-async.md)). Follow-up opcional **M5** tools de memória
  do agente **entregue**; **A5** alias `Process=DAG` **entregue** (D-A7).
- [x] **Streaming** — `StreamingLLM` opcional (`CallStream` → `<-chan StreamChunk`)
  via type assertion (não quebra implementadores de `LLM`); `Crew.WithStream`
  / sink no context; v1 streama só texto final / caminhos sem tools com
  fallback para Call. **Entregue na v0.7.0** (PRs #35/#36). Design:
  [`PLAN.streaming.pt-BR.md`](PLAN.streaming.pt-BR.md) ([EN](PLAN.streaming.md));
  decisões D-S1–D-S14.

### P2 — Persistência e observabilidade

- [x] **Memória de longo prazo** — `MemoryStore`, `FileStore` JSONL (stdlib),
  `MemoryPolicy` + barreira D-M7, `EmbeddingFunc` opcional + recall por
  cosseno; `Memory bool` permanece o alias v0.x. **Entregue na v0.6.0 (PR #31).**
  Arquivo de design: [`PLAN.memory-async.pt-BR.md`](PLAN.memory-async.pt-BR.md)
  ([EN](PLAN.memory-async.md)). SQLite fica fora do core.
- [x] **Guardrails** — loop de reparo da saída estruturada (`Task.Structured` +
  `StructuredOutput.RepairMax`).
- [x] **Guardrails pós-saída** — `Crew.Guardrails` / `Task.Guardrail`,
  `ErrBlockedByGuardrail`.
- [x] **Facts e proveniência** — `Fact` / `FactSource` apenas (nunca autorados
  pelo LLM).
- [x] **Extensões da saída estruturada (parcial — v0.5.0)** — validador:
  `additionalProperties`, bounds, `pattern`, `oneOf`/`anyOf`/`allOf`,
  `WithStrictSchema`; `WithAllowTools` gather→capture; `WithToolCall`
  emit_result.
- [x] **Callbacks e telemetria** — `CrewEvent` + `WithEvents`; eventos llm_call /
  react_iteration / structured_repair / loop_phase / guardrail / wave;
  metadata-safe; dual-emit com Progress. **Entregue na v0.8.0** (PR #39).
  Design: [`PLAN.p2-callbacks-schema.pt-BR.md`](PLAN.p2-callbacks-schema.pt-BR.md) Parte C.
- [x] **Remainder de JSON Schema** — `$ref` local, allowlist de format, `const`/
  `not`/`if`/`then`/`else`, contagens de properties, `uniqueItems`;
  `unevaluated*` ainda strict-fail. **Entregue na v0.8.0** (PR #39). Parte J.

### P3 — Orquestração avançada, tools e packaging

- [x] **Flows** — orquestração event-driven com estado explícito e roteamento
  (CrewAI-style Flows), sem substituir Sequential/Hierarchical/Staged/
  waves Async. **Plano de design:** [`PLAN.p3-flows-tools-yaml-training.pt-BR.md`](PLAN.p3-flows-tools-yaml-training.pt-BR.md)
  Trem F (D-F1–D-F12 fechadas 2026-09-16) **entregue**.
- [x] **Mais tools embutidas** — cliente HTTP (SSRF-safe, allowlists),
  leitura/escrita de arquivo com jail, padrões RAG (vector DB fora do core).
  **Mesmo plano**, Trem T (D-T1–D-T10) **entregue**.
- [x] **YAML declarativo** — `agents.yaml` / `tasks.yaml` compilados para
  tipos Go existentes; validação no load. v1 = **subconjunto JSON do YAML**
  (sem novas deps). **Mesmo plano**, Trem Y (D-Y1–D-Y10).
- [x] **Training** — few-shot / export de traces a partir de runs
  bem-sucedidas (JSONL). Sem treino de modelo no core. **Mesmo plano**,
  Trem X (D-X1–D-X8).

### Backlog fora do epic (visão única)

Adiados/abertos: [`PLAN.deferred-backlog.pt-BR.md`](PLAN.deferred-backlog.pt-BR.md).

Itens **que não** fazem parte de `PLAN.memory-async` e **não** foram
entregues até a v0.6.0. Agendar cada um com nota de design própria antes de
codar (mesmos gates dos residuals: decisões primeiro, cobertura ≥90%,
race-clean, docs EN+PT, sem novas deps no core salvo aceite explícito).

| Prioridade | Item | Notas |
|---|---|---|
| P1 | **Streaming** | **Entregue na v0.7.0** (PRs #35/#36): [`PLAN.streaming.pt-BR.md`](PLAN.streaming.pt-BR.md) — `StreamingLLM` + `WithStream` |

| P2 | **Callbacks / telemetria** | **Entregue na v0.8.0** (PR #39): [`PLAN.p2-callbacks-schema.pt-BR.md`](PLAN.p2-callbacks-schema.pt-BR.md) Parte C |
| P2 | **Remainder de JSON Schema** | **Entregue na v0.8.0** (PR #39): mesmo plano Parte J |
| P3 | **Flows** | Design: [`PLAN.p3-flows-tools-yaml-training.pt-BR.md`](PLAN.p3-flows-tools-yaml-training.pt-BR.md) Trem F — D-F1–D-F12 **entregue** |
| P3 | **Tools: HTTP, arquivos, padrões RAG** | Mesmo plano Trem T (SSRF/jail) — **entregue** |
| P3 | **Definições YAML de crew** | Mesmo plano Trem Y (subconjunto JSON) — **entregue** |
| P3 | **Training / export de traces** | Mesmo plano Trem X (recorder JSONL) — **entregue** |
| Entregue (memory-async P3) | **M5** `recall_memory` / `remember` | Opt-in `EnableMemoryTools` (D-MT1–D-MT5) |
| Entregue (memory-async P3) | **A5** alias `Process=DAG` | `const DAG = Sequential` + `WithAsyncAll` (D-A7) |
| P1 (v1.2.0) | **Contabilização de uso de tokens** | **Entregue na v1.2.0** (PRs #61–#63): [`PLAN.usage.pt-BR.md`](PLAN.usage.pt-BR.md) — canal `ReportUsage` via context, totais em `TaskOutput` / `CrewOutput`, D-U1–D-U10 |
| P1 (v1.3.0) | **Hooks de execução** | **Entregue na v1.3.0** (PRs #66–#70): [`PLAN.hooks.pt-BR.md`](PLAN.hooks.pt-BR.md) — antes/depois da chamada ao modelo e à tool, bloqueio fail-closed, `RequireApproval`, D-H1–D-H12 |
| P1 (v1.4.0) | **Persistência de Flow e pausa/retomada** | **Entregue na v1.4.0** (PRs #72–#76), decisões confirmadas em 2026-12-12: [`PLAN.persistence.pt-BR.md`](PLAN.persistence.pt-BR.md) — checkpoints nas barreiras, `Resume`, `Pause` / `PausingApproval` para aprovações demoradas, D-P1–D-P12 |
| P1 (v1.5.0) | **Inspeção de estado de Flow** | **Entregue na v1.5.0** (PRs #77–#80), decisões confirmadas em 2026-12-22: [`PLAN.inspect.pt-BR.md`](PLAN.inspect.pt-BR.md) — `CompareFlowState` / `CompareFlowCheckpoints`, `FileFlowStore` só leitura, `Runs`, `cmd/crewai-flow` (runs / states / state / diff); paridade com o CrewAI Python 1.15.52; D-I1–D-I10 |
| P1 (v1.6.0) | **Fallback de LLM** | **Em andamento**, decisões confirmadas em 2026-12-23: [`PLAN.fallback.pt-BR.md`](PLAN.fallback.pt-BR.md) — `NewFallbackLLM(primary, fallbacks, opts...)`, `DefaultFallbackPolicy`, cooldown, capacidades = interseção, evento `llm_fallback`; `*ProviderError` tipado em todos os provedores; D-L1–D-L14 |

## 7. Decisões em aberto

Catálogo: [`DECISIONS.pt-BR.md`](DECISIONS.pt-BR.md). Plano de adiados: [`PLAN.deferred-backlog.pt-BR.md`](PLAN.deferred-backlog.pt-BR.md).

Catálogo completo (fechadas e abertas, com opções): [`DECISIONS.pt-BR.md`](DECISIONS.pt-BR.md).


Escolhas de produto/design ainda abertas para **epics futuros** (não
memory-async):

- **Forma da API de streaming** — **resolvida na v0.7.0:** `StreamingLLM`
  opcional (embute `LLM`) + `Crew.WithStream`; `CallStream` **não** está em
  `LLM` base. Matriz D-S1–D-S14 em
  [`PLAN.streaming.pt-BR.md`](PLAN.streaming.pt-BR.md).
- **Function calling vs ReAct** — **manter os dois**: ReAct continua a camada
  universal de tools; `ToolCallingLLM` nativo permanece opt-in por provider
  (já entregue). Revisitar só se o custo de manter ReAct dominar.
- **Defaults do xAI OAuth** — `client_id` e endpoints exatos não são públicos;
  implementado conforme RFC 8628 com endpoints configuráveis. Fixar defaults
  quando a xAI publicar documentação oficial.
- **Module path** — publicado como `github.com/rhgs/crewai-go` (resolvido).

Entregue do memory-async: **M5** tools de memória (D-MT1–D-MT5) e **A5**
alias `Process=DAG` (D-A7). Ver [`PLAN.memory-async.pt-BR.md`](PLAN.memory-async.pt-BR.md) §10.
