# Registro de decisões (crewai-go)

> **Idiomas:** [English](DECISIONS.md) · **Português** (atual)  
> **Status:** **Documento vivo** — atualizar sempre que uma decisão de produto/design for tomada ou alterada.  
> **Autoridade:** Planos de epic (`PLAN.*.md`) guardam o raciocínio longo; **este arquivo é o índice de IDs fechados e abertos**.  
> **Como adicionar:** anexar na família certa com ID, data, pergunta, opções, escolha, status e ponteiro para o plano/PR. Não renumerar IDs fechados.

O inglês [`DECISIONS.md`](DECISIONS.md) é a fonte autoritativa se houver divergência pontual de redação.

---

## 0. Convenções

| Campo | Significado |
|-------|-------------|
| **ID** | Código estável (`D-M7`, `D-S1`, …). Nunca reutilizar para outra pergunta. |
| **Status** | `closed` · `open` · `deferred` · `superseded` |
| **Escolha** | Letra ou rótulo da opção (ex.: **B**). |
| **Opções** | Alternativas consideradas. |
| **Entregue** | Release/PR que implementou (se houver). |

**Famílias de ID:** D1–D7 (security v0.5), D-M\* (memory), D-A\* (async), G\* (gaps memory-async), D-S\* (streaming), D-C\* (events), D-J\* (JSON Schema), D-JT\* (spikes de format), D-MT\* (tools de memória / M5), D-ST\* (stream parcial de tool-call), D-JE\* (unevaluated\*), D-XA\* (OAuth xAI), D-F/T/Y/X\* (trens P3), D-U\* (uso de tokens), D-H\* (hooks de execução), D-P\* (persistência de Flow), P-\* (produto/roadmap).

---

## 1. Security residuals (D1–D7) — fechadas 2026-08-20 · v0.5.0

Fonte: [`PLAN.security-residuals.md`](PLAN.security-residuals.md).

| ID | Pergunta | Opções | Escolha | Status | Entregue |
|----|----------|--------|---------|--------|----------|
| **D1** | Timeout HTTP default do MCP | (A) 30s (B) outro (C) sem default | **A** — 30s; override prog+JSON; `0` desliga | closed | v0.5.0 |
| **D2** | Jail OutputFile + symlinks | (A) EvalSymlinks no jail (B) só Clean | **A** — fail closed em erro de eval | closed | v0.5.0 |
| **D3** | Onde fica RedactHandler | (A) root crewai (B) subpacote | **A** | closed | v0.5.0 |
| **D4** | Kickoff concorrente no mesmo `*Crew` | (A) TryLock+erro (B) fila | **A** — `ErrCrewRunning` | closed | v0.5.0 |
| **D5** | Anexo da tool de delegação | (A) sempre (B) só manual (C) flag opt-in | **C** — `EnableDelegationTool` default false | closed | v0.5.0 |
| **D6** | Gather structured esgotado | (A) falha dura (B) capture silencioso (C) capture+warning | **C** | closed | v0.5.0 |
| **D7** | Unidade minLength/maxLength | (A) bytes (B) runes | **A** | closed | v0.5.0 |

---

## 2. Memory (D-M1–D-M7) — fechadas 2026-08-21 · v0.6.0

Fonte: [`PLAN.memory-async.md`](PLAN.memory-async.md). PR #31.

| ID | Pergunta | Opções | Escolha | Status | Entregue |
|----|----------|--------|---------|--------|----------|
| **D-M1** | Store default com `Memory=true` e Store nil | (A) InMemory (B) exigir Store | **A** | closed | v0.6.0 |
| **D-M2** | Onde vive FileStore | (A) root (B) subpacote | **A** | closed | v0.6.0 |
| **D-M3** | Inject com Context já setado | (A) nunca (B) sempre (C) flag de policy | **C** — `InjectWhenEmptyContext` default true | closed | v0.6.0 |
| **D-M4** | Texto da query de inject automático | (A) vazio → latest N commitado (B) keywords (C) embed | **A** | closed | v0.6.0 |
| **D-M5** | Linha JSONL corrupta | (A) falha Open (B) skip+warn | **B** | closed | v0.6.0 |
| **D-M6** | Quem faz Close do store externo | (A) app (B) sempre Crew | **A** | closed | v0.6.0 |
| **D-M7** | Quando AutoSave fica visível ao inject do orquestrador? | (A) event-log ao vivo / ordem de conclusão (B) buffer por task + commit na barreira em **ordem de declaração** (C) híbrido Put imediato / leitura commitada | **B** | closed | v0.6.0 |

---

## 3. Async além do Staged (D-A1–D-A6) — fechadas 2026-08-21 · v0.6.0

| ID | Pergunta | Opções | Escolha | Status | Entregue |
|----|----------|--------|---------|--------|----------|
| **D-A1** | Schedule misto Async/sync | (A) waves + fold por declaração (B) serial global exceto subgrafo Async | **A** | closed | v0.6.0 |
| **D-A2** | Resolve de agent no Hierarchical | (A) pré-resolve serial (B) lazy paralelo | **A** | closed | v0.6.0 |
| **D-A3** | FailFast=false após falha | (A) só skip dependents (B) aborta crew | **A** | closed | v0.6.0 |
| **D-A4** | Default AsyncMaxWorkers | (A) 0 ilimitado (B) GOMAXPROCS (C) 8 | **C** default 8; **0 = ilimitado** | closed | v0.6.0 |
| **D-A5** | Task.Async sob Staged | (A) ignora (B) erro | **A** | closed | v0.6.0 |
| **D-A6** | Novo Process vs flags | (A) só Sequential/Hierarchical+Async (B) Process=Async | **A** | closed | v0.6.0 | Alias `Process=DAG` depois como **D-A7** |

---

## 4. Gaps memory-async (G1–G12) — fechadas 2026-08-21 · v0.6.0

| ID | Pergunta | Opções | Escolha | Status | Entregue |
|----|----------|--------|---------|--------|----------|
| **G1** | Chave de ordem de fold/commit | (A) índice em Crew.Tasks (B) Task.ID obrigatório | **A** | closed | v0.6.0 |
| **G2** | AutoSave em falha | (A) só sucesso (B) também falhas | **A** | closed | v0.6.0 |
| **G3** | Scope default da policy | (A) vazio (B) Crew.Name se setado | **B** | closed | v0.6.0 |
| **G4** | Destino de Memory bool | (A) alias permanente v0.x (B) deprecar | **A** | closed | v0.6.0 |
| **G5** | Log Async ignorado no Staged | (A) silêncio (B) Warn único | **B** | closed | v0.6.0 |
| **G6** | CreatedAt vs ordem de commit | (A) CreatedAt=fim; ordem=declaração (B) ordem=wall-clock | **A** | closed | v0.6.0 |
| **G7** | FileStore multi-processo | (A) single-writer v1 (B) flock | **A** | closed | v0.6.0 |
| **G8** | Quando roda AutoEmbed | (A) serial na barreira (B) paralelo nos workers | **A** | closed | v0.6.0 |
| **G9** | Barreira D-M7 no Staged | (A) sim (B) Save ao vivo no Staged | **A** | closed | v0.6.0 |
| **G10** | Empacotamento de release | (A) um minor amplo (B) FileStore atrás | **A** (+M3/M4 em v0.6.0) | closed | v0.6.0 |
| **G11** | Entrada de memória grande demais | (A) reject Put; AutoSave warn (B) truncate (C) abort Kickoff | **A** | closed | v0.6.0 |
| **G12** | Validação do DAG Context | (A) no Kickoff vs waves planejadas (B) mid-wave | **A** | closed | v0.6.0 |

---

## 5. Streaming (D-S1–D-S14) — fechadas 2026-08-21 · v0.7.0

Fonte: [`PLAN.streaming.md`](PLAN.streaming.md). PRs #35–#36.

| ID | Pergunta | Opções | Escolha | Status | Entregue |
|----|----------|--------|---------|--------|----------|
| **D-S1** | Forma da API | (A) CallStream em LLM (B) StreamingLLM opcional | **B** | closed | v0.7.0 |
| **D-S2** | Chunk terminal | (A) delta final pode ir com Done (B) Done vazio depois | **A** | closed | v0.7.0 |
| **D-S3** | Anexo do sink | (A) ctx+WithStream (B) campo Agent (C) no LLM | **A** | closed | v0.7.0 |
| **D-S4** | Quais paths streamam na v1 | (A) todos (B) texto final / sem tools (C) exceto structured | **B** | closed | v0.7.0 |
| **D-S5** | Eventos Progress de stream | (A) nenhum na v1 (B) started/completed | **A** | closed | v0.7.0 |
| **D-S6** | Ordem de PRs de provider | (A) todos juntos (B) mock+openai primeiro | **B** | closed | v0.7.0 |
| **D-S7** | LLM sem stream + sink set | (A) sem deltas (B) um Delta+Done | **B** | closed | v0.7.0 |
| **D-S8** | Teto de tamanho | (A) teto maior (B) só texto (C) texto e body | **C** | closed | v0.7.0 |
| **D-S9** | sink nil | (A) ainda CallStream (B) sempre Call | **B** | closed | v0.7.0 |
| **D-S10** | Stream parcial de tool-call | (A) v1 (B) adiar | **B** | closed | — |
| **D-S11** | Buffer do canal | (A) 0 (B) 16 (C) 64 | **B** | closed | v0.7.0 |
| **D-S12** | Panic no StreamFunc | (A) derruba Kickoff (B) recover | **B** | closed | v0.7.0 |
| **D-S13** | Demux multi-task | (A) só deltas (B) Task/Agent no chunk (C) sinks por task | **B** | closed | v0.7.0 |
| **D-S14** | Contrato de erro CallStream | (A) (chan, error) (B) chan never-nil; setup como Err; close nu → incomplete | **B** | closed | v0.7.0 |

---

## 6. Eventos de lifecycle (D-C1–D-C10) — fechadas 2026-08-21 · v0.8.0

Fonte: [`PLAN.p2-callbacks-schema.md`](PLAN.p2-callbacks-schema.md). PR #39.

| ID | Pergunta | Opções | Escolha | Status | Entregue |
|----|----------|--------|---------|--------|----------|
| **D-C1** | API nova vs Progress | (A) só expandir Progress (B) CrewEvent+EventFunc | **B** | closed | v0.8.0 |
| **D-C2** | Destino do Progress | (A) dual-emit (B) soft-deprecar | **A** | closed | v0.8.0 |
| **D-C3** | Hook ReAct | (A) react_iteration + par llm_call (B) só start/end | **A** | closed | v0.8.0 |
| **D-C4** | Corpos nos events | (A) nunca na v1 (B) tiers | **A** | closed | v0.8.0 |
| **D-C5** | OTEL no core | (A) dependência (B) bridge no example | **B** | closed | v0.8.0 |
| **D-C6** | ID de correlação | (A) nenhum (B) auto no ctx | **B** | closed | v0.8.0 |
| **D-C7** | Vários EventFuncs | (A) um slot (B) slice | **A** | closed | v0.8.0 |
| **D-C8** | Eventos wave_* | (A) pular (B) emitir | **B** | closed | v0.8.0 |
| **D-C9** | llm_call no path stream | (A) um par (B) por delta | **A** | closed | v0.8.0 |
| **D-C10** | Panic no EventFunc | (A) crash (B) recover | **B** | closed | v0.8.0 |

---

## 7. Remainder JSON Schema (D-J1–D-J12) — fechadas 2026-08-21 · v0.8.0

| ID | Pergunta | Opções | Escolha | Status | Entregue |
|----|----------|--------|---------|--------|----------|
| **D-J1** | Escopo $ref | (A) só local (B) arquivo (C) http | **A** | closed | v0.8.0 |
| **D-J2** | $ref + siblings | (A) ignora (B) interseção | **B** | closed | v0.8.0 |
| **D-J3** | Set de format | (A) nenhum (B) allowlist (C) grande | **B** | closed | v0.8.0 |
| **D-J4** | format desconhecido | (A) ignora (B) erro | **A** | closed | v0.8.0 |
| **D-J5** | const | (A) adiar (B) ship | **B** | closed | v0.8.0 |
| **D-J6** | if/then/else | (A) adiar (B) ship básico | **B** | closed | v0.8.0 |
| **D-J7** | not | (A) adiar (B) ship | **B** | closed | v0.8.0 |
| **D-J8** | min/maxProperties, uniqueItems | (A) adiar (B) ship | **B** | closed | v0.8.0 |
| **D-J9** | unevaluated* | (A) ship (B) adiar | **B** | closed | — |
| **D-J10** | schemas booleanos | (A) frouxo (B) draft-accurate | **B** | closed | v0.8.0 |
| **D-J11** | unidade de length | bytes vs runes | **bytes** | closed | v0.8.0 |
| **D-J12** | caps de ref | 32 / 256 | **sim** | closed | v0.8.0 |

---

## 7A. Follow-ups abertos/fechados 2026-08-21 (ack de produto)

| ID | Pergunta | Opções | Escolha | Status | Entregue | Notas |
|----|----------|--------|---------|--------|----------|-------|
| **D-JT1** | `format: time` (spike O-J2) | (A) ship RFC 3339 full-time (B) documentar adiamento | **A** — `HH:MM:SS[.fff][Z\|±offset]` via `time.Parse("15:04:05.999999999Z07:00")` e fallback sem offset | closed | próximo patch ≥ v0.8.x | Offset opcional; componentes de data rejeitados |
| **D-A7** | Mecanismo do alias `Process=DAG` (A5) | (A) `const DAG = Sequential` + `WithAsyncAll` (B) novo valor `"dag"` (C) campo na Crew | **A** — mesmo valor `"sequential"`; `"dag"` no JSON-subset mapeia para Sequential; sem Async implícito | closed | process.go, crew.go, load.go | Só naming; scheduler intacto |

### 7A.1 M5 tools de memória — entregue

Fechado pelo ack de produto (A3); implementado sob pedido:

| ID | Pergunta | Opções | Escolha | Status | Entregue |
|----|----------|--------|---------|--------|----------|
| **D-MT1** | Uma tool vs duas | (A) duas: recall_memory + remember (B) uma tool com action | **A** | closed | memory_tools.go |
| **D-MT2** | Anexação | (A) flag explícita opt-in (B) auto quando Memory=true | **A** — `Crew.EnableMemoryTools` default false; `NewRecallMemoryTool` / `NewRememberTool` sempre funcionam | closed | crew.go |
| **D-MT3** | Query de recall | (A) só texto (B) só embedding (C) texto + embedding | **C** — Query texto; embed da query quando `Crew.Embed` setado | closed | memory_tools.go |
| **D-MT4** | visibilidade de remember vs D-M7 | (A) Put imediato, fora do buffer da wave (B) bufferizado como AutoSave | **A** | closed | memory_tools.go |
| **D-MT5** | Budget de recall | (A) limites de MemoryPolicy (B) arg da tool (C) herda `MaxToolOutputBytes` | **C** — `MaxChars=MaxToolOutputBytes`; Limit da policy | closed | memory_tools.go |

### 7A.2 Follow-up D-S10 — design fechado (aguardando demanda, ack A4)

| ID | Pergunta | Opções | Escolha | Status |
|----|----------|--------|---------|--------|
| **D-ST1** | Shape do chunk parcial de tool-call | (A) estender StreamChunk (B) tipo `ToolCallDelta` separado | **B** | closed (unscheduled) |
| **D-ST2** | JSON parcial | (A) provider monta, emite ao completar (B) passa parciais | **A** | closed (unscheduled) |
| **D-ST3** | Turno final de texto com tools faz stream | (A) sim (B) bufferizado | **A** | closed (unscheduled) |
| **D-ST4** | Escopo de provider | (A) todos de uma vez (B) OpenAI primeiro | **B** | closed (unscheduled) |

### 7A.3 Follow-up D-J9 `unevaluated*` — design fechado (aguardando demanda, ack A5)

| ID | Pergunta | Opções | Escolha | Status |
|----|----------|--------|---------|--------|
| **D-JE1** | Escopo do modelo de anotação | (A) vocabulário 2020-12 completo (B) "evaluated set" mínimo por objeto/array | **B** | closed (unscheduled) |
| **D-JE2** | Interação com $ref/allOf | (A) só por nó (B) eval-set faz merge entre aplicadores resolvidos | **B** | closed (unscheduled) |
| **D-JE3** | Booleanos como unevaluated* | (A) permitir bool só em properties (B) só maps de schema no v1 | **B** | closed (unscheduled) |

## 7B. P3 Fase 0 (ack de produto 2026-08-24 + restante 2026-09-16)

Fonte: [`PLAN.p3-flows-tools-yaml-training.pt-BR.md`](PLAN.p3-flows-tools-yaml-training.pt-BR.md) §9. **Todas as IDs da Fase 0 fechadas** (D-F1–D-F12, D-T1–D-T10, D-Y1–D-Y10, D-X1–D-X8). Trens T, F, Y e X entregues.

| ID | Pergunta | Opções | Escolha | Status | Entregue | Notas |
|----|----------|--------|---------|--------|----------|-------|
| **D-F1** | Estilo do runner | (A) novo `Process` (B) tipo `Flow[S]` separado | **B** | closed | flow.go | Mesmo padrão de `AgenticLoop`; `Process.valid()` intacto (alinha D-A6 / P-A5) |
| **D-F2** | Registro de step | (A) tags/reflection (B) builder `Listen(name, fn, deps...)` | **B** | closed | flow.go | Explícito, tipado, testável; sem reflection |
| **D-F3** | Estado genérico | (A) `any`/map (B) `Flow[S any]` | **B** | closed | flow.go | Generics go1.24; estado tipado, não um bag de Context |
| **D-F4** | Starts | (A) zero-dep implícito (B) só `Start` explícito (C) ambos | **C** | closed | flow.go | Zero-dep é start; `Start` é marcador opcional; `Start` **com** deps é erro |
| **D-F5** | Lock do estado | (A) lib trava por step (B) sync do usuário | **B** | closed | flow.go | Ownership documentada; a lib não trava `S` (mesmo contrato de StreamFunc/EventFunc) |
| **D-F6** | Resultado do router | (A) nomes exatos registrados (B) prefixo | **A** | closed | flow.go | Nome desconhecido → `ErrFlowUnknownStep` |
| **D-F7** | Events | (A) tipos novos `flow_step_*` (B) reusar `Phase` | **A** | closed | event.go | Constantes tipadas; só metadados (D-C4) |
| **D-F8** | Onde guardar continue-on-error | (A) mutar estado do usuário (B) `FlowResult.Errors` | **B** | closed | flow.go | Não poluir `S` |
| **D-F9** | `Run` concorrente no mesmo flow | (A) permitir (B) single-flight | **B** | closed | flow.go | `ErrFlowRunning` (igual `ErrCrewRunning`) |
| **D-F10** | Join multi-dep | (A) todos os deps (B) qualquer dep | **A** | closed | flow.go | “Qualquer” é papel do Router |

Fechados nesta rodada (P3 Fase 0 restante, 2026-09-16):

| ID | Pergunta | Opções | Escolha | Status | Entregue | Notas |
|----|----------|--------|---------|--------|----------|-------|
| **D-F11** | Cancelamento | (A) hard cancel mid-step (B) ctx aborta na próxima barreira + fail-fast default true | **B** | closed | flow.go | Simétrico com barreira D-M7 |
| **D-F12** | Ordem do trace paralelo | (A) por conclusão (B) fold por ordem de registro | **B** | closed | flow.go | Mesma doutrina de D-M7/G1/G6/D-X8 |

### Tools (D-T1–D-T10) — fechadas 2026-09-16

| ID | Pergunta | Opções | Escolha | Status | Entregue | Notas |
|----|----------|--------|---------|--------|----------|-------|
| **D-T1** | HTTP tool no pkg `tools` | sim | **sim** | closed | tools/http.go | `tools.HTTPFetch` |
| **D-T2** | Default da allowlist | (A) deny-by-default (B) public-net allow | **A** | closed | tools/http.go | Lista vazia rejeita tudo |
| **D-T3** | Compartilhar jail | extrair helper interno compartilhado | **sim** | closed | tools/urlguard.go, internal/pathjail | Extraído de websearch.go / task.go |
| **D-T4** | Redirect | máx 3, revalida cada hop | **sim** | closed | tools/http.go | Reusa checagens SSRF |
| **D-T5** | File write | off por default, `AllowWrite` explícito | **sim** | closed | tools/files.go | |
| **D-T6** | Caps de bytes | reusa `MaxToolOutputBytes`; cap separado? | **reuso único** v1 | closed | tools/http.go, tools/files.go | |
| **D-T7** | Binário | rejeitar por default (NUL), opt `AllowBinary` | **rejeitar** | closed | tools/files.go | |
| **D-T8** | Métodos HTTP default | só GET | **sim** | closed | tools/http.go | |
| **D-T9** | Helper RAG | (A) nenhum, só doc (B) `tools.MemoryQueryTool` | **A** v1 | closed | docs/rag.md, examples/rag_file | Exemplo carrega o pattern |
| **D-T10** | Naming | `tools.HTTPFetch`, `tools.FileRead`, `tools.FileWrite` | **como descrito** | closed | tools/http.go, tools/files.go | |

### YAML (D-Y1–D-Y10) — fechadas 2026-09-16

| ID | Pergunta | Opções | Escolha | Status | Entregue | Notas |
|----|----------|--------|---------|--------|----------|-------|
| **D-Y1** | Parser | (A) JSON-subset no core (B) dep yaml (C) submodule | **A**, C deferido | closed | load.go | Preserva `P-DEPS` |
| **D-Y2** | Entry API | `LoadCrew(io.Reader)` / `LoadCrewFile` | **ambos** | closed | load.go | |
| **D-Y3** | Build wiring | reference maps | **sim** | closed | load.go | Fail closed em ref desconhecida |
| **D-Y4** | Validação | JSON Schema via validator P2 | **sim** | closed | load_schema.go | Reusa `schema.go` |
| **D-Y5** | Refs desconhecidas | fail closed no Build | **sim** | closed | load.go | |
| **D-Y6** | Context refs | name-first, index fallback | **name-first** | closed | load.go | |
| **D-Y7** | Paridade de campos | full vs subset | **subset + tabela** | closed | docs/declarative.md | |
| **D-Y8** | Interpolação | nenhuma em v1 | **nenhuma** | closed | load.go | Env vai via Go |
| **D-Y9** | Cap de tamanho | 1 MiB | **sim** | closed | load.go | |
| **D-Y10** | Formato de erro | `ValidationError` pointer paths | **reuso** | closed | load.go | |

### Training/export (D-X1–D-X8) — fechadas 2026-09-16

| ID | Pergunta | Opções | Escolha | Status | Entregue | Notas |
|----|----------|--------|---------|--------|----------|-------|
| **D-X1** | Anexação | `Crew.Tracer` / `WithTracer` | **field + option** | closed | trace.go | |
| **D-X2** | Emissão | post-execute (pre-guardrail? filtro?) | **post-execute, pre-guardrail + filtro** | closed | crew.go | |
| **D-X3** | Formato | JSONL | **sim** | closed | trace.go | |
| **D-X4** | Bodies | metadata-only default; `WithTraceBodies(true)` opt-in | **opt-in** | closed | trace.go | Alinha D-C4 |
| **D-X5** | Save path | caller-trusted + jail | **caller-trusted + 0600** | closed | trace.go | |
| **D-X6** | Filtro | `WithTraceFilter` | **sim** | closed | trace.go | |
| **D-X7** | Concorrência | mutex | **mutex** | closed | trace.go | |
| **D-X8** | Wave async | fold order vs conclusão | **fold order + KickoffID + wave** | closed | crew.go | |

## 7C. Uso de tokens (D-U1–D-U10) — fechadas 2026-12-04 · v1.2.0

Fonte: [`PLAN.usage.pt-BR.md`](PLAN.usage.pt-BR.md) §9. PRs #61–#64.

| ID | Pergunta | Opções | Escolha | Status | Entregue | Notas |
|----|----------|--------|---------|--------|----------|-------|
| **D-U1** | Como os providers reportam | (A) sink no context `ReportUsage(ctx, u)` (B) interface opcional `UsageLLM` devolvendo uso por chamada (C) método `LastUsage()` no cliente | **A** | fechada | v1.2.0 | não muda interface, sobrevive a wrappers, é seguro com concorrência. (C) tem race com waves Async; (B) exige um método paralelo para cada estilo de chamada. |
| **D-U2** | Formato do coletor | (A) `*UsageCollector` concreto (B) interface `UsageSink` | **A** | fechada | v1.2.0 | mais simples; um app que precise de tratamento próprio lê `Total()` ou escuta os eventos. |
| **D-U3** | `TotalTokens` e cache | (A) entrada + saída (B) entrada + saída + escrita de cache | **A** | fechada | v1.2.0 | com `CacheReadTokens` documentado como parte da entrada e `CacheWriteTokens` reportado à parte (a Anthropic cobra por cima). Bate com o "total" de cada provider. |
| **D-U4** | Chave do agent | (A) `Agent.Role` (B) identidade do ponteiro (C) novo `Agent.ID` | **A** | fechada | v1.2.0 | o role já é a chave legível em eventos e saídas; roles repetidos somam juntos (documentado). |
| **D-U5** | Formato do evento | (A) chaves em `Attrs` (B) novo campo `CrewEvent.Usage` | **A** | fechada | v1.2.0 | mantém `CrewEvent` estável; o JSON continua plano. |
| **D-U6** | Chamadas que falham | (A) contar o que o provider reportou (B) contar só saídas bem-sucedidas | **A** | fechada | v1.2.0 | reflete a cobrança. |
| **D-U7** | Uso em stream na OpenAI | (A) ligado por padrão + opção para desligar (B) desligado por padrão | **A** | fechada | v1.2.0 | senão crews com streaming mostram uso zero; a opção serve para gateways que rejeitam `stream_options`. |
| **D-U8** | Custo / preço | (A) fora do núcleo (B) tabela de preços no núcleo | **A** | fechada | v1.2.0 | preços mudam; o app multiplica o `Usage` pela própria tabela. |
| **D-U9** | Totais de Flow | (A) `FlowResult.Usage` (B) nenhum | **A** | fechada | v1.2.0 | barato, mesmo coletor. |
| **D-U10** | Exportação de traces | (A) `TaskTraceRecord.Usage` sempre (B) só com bodies | **A** | fechada | v1.2.0 | é metadado, não conteúdo. |

**Follow-up aberto:** se Groq e Ollama `/v1` aceitam `stream_options` (padrão do D-U7). OrcaRouter confirmado em 2026-12-04; opt-out `WithStreamUsage(false)`.

---

## 7D. Hooks de execução (D-H1–D-H12) — fechadas 2026-12-04 · v1.3.0

Fonte: [`PLAN.hooks.pt-BR.md`](PLAN.hooks.pt-BR.md) §9 (§9.2 detalhes de implementação, §9.3 correções da revisão pré-release). PRs #66–#70.

| ID | Pergunta | Escolha | Alternativa rejeitada | Status | Entregue | Notas |
|----|----------|---------|-----------------------|--------|----------|-------|
| **D-H1** | Pontos de interceptação | Quatro: antes/depois de modelo, antes/depois de tool | Catálogo completo do `@on` do Python (fronteiras, passos) — §12 | fechada | v1.3.0 |  |
| **D-H2** | Escopo | Por crew (`WithHooks`) e por ctx (`ContextWithHooks`); sem registro global | Registro global (padrão do Python) — estado de processo, vazamento entre testes | fechada | v1.3.0 |  |
| **D-H3** | Ordem | Ordem de registro; ctx (externo) antes da crew (interno) nos pontos "before", invertida nos "after" | Ordem de registro plana nos dois | fechada | v1.3.0 |  |
| **D-H4** | Mecanismo de bloqueio | Devolver um erro; `Block(reason, source)` / `*BlockedError`, `errors.Is(err, ErrBlocked)` | `return false` (legado do Python) — sem motivo | fechada | v1.3.0 |  |
| **D-H5** | Erros / panics de hooks | **Fail-closed**: bloqueia | Fail-open (Python) | fechada | v1.3.0 | Ampliada na revisão (PR #70): erros nil tipados e bloqueios dentro de coworkers delegados também são fail-closed |
| **D-H6** | Edições em mensagens | Valem só para esta chamada (hooks recebem cópia) | Persistir na conversa (o Python altera no lugar) | fechada | v1.3.0 |  |
| **D-H7** | Campo `Purpose` | Constantes string exportadas (`PurposeReact`, …) para os hooks pularem chamadas do avaliador/gerente | Sem purpose; hooks deduzem pelas mensagens | fechada | v1.3.0 |  |
| **D-H8** | Restrição de escopo | Wrappers `ForTools` / `ForAgents` | Campos de filtro em `Hooks` | fechada | v1.3.0 | O `ForAgents` também casa com chamadas delegadas (`DelegatedBy`, PR #70) |
| **D-H9** | Humano no loop | `RequireApproval` com func da app; sem prompt embutido | `request_human_input` no contexto (Python) | fechada | v1.3.0 |  |
| **D-H10** | Telemetria | Só o evento `hook_blocked` | Evento por despacho (`HookDispatchedEvent` do Python) — ruidoso | fechada | v1.3.0 |  |
| **D-H11** | Refatorar antes | PR 1 canaliza toda chamada por pontos únicos antes de existir hook | Pôr hooks em cada um dos ~14 locais | fechada | v1.3.0 |  |
| **D-H12** | Streaming | Hooks "after" veem o texto montado; deltas já enviados não voltam | Bufferizar o stream quando houver hooks "after" (anula o streaming) | fechada | v1.3.0 |  |

---

## 7E. Persistência de Flow (D-P1–D-P12) — fechadas 2026-12-12 · v1.4.0

Fonte: [`PLAN.persistence.pt-BR.md`](PLAN.persistence.pt-BR.md) §9. PRs #72 (plano), #73 (checkpoints + `Resume`), #74 (`FileFlowStore`), #75 (pausa: D-P5–D-P8); lançadas na v1.4.0.

| ID | Pergunta | Escolha | Alternativa rejeitada | Status | Entregue | Notas |
|----|----------|---------|-----------------------|--------|----------|-------|
| **D-P1** | Granularidade do checkpoint | Em toda barreira (depois de cada onda) mais o estado inicial | Por passo (passos paralelos compartilham `S`, então um snapshot no meio da onda não é consistente); só na pausa (sem recuperação de crash) | fechada | PR #73 | |
| **D-P2** | Codificação do estado | `encoding/json` de `S` (só campos exportados; documentado) | `encoding/gob`; uma interface de codec do usuário (pode entrar depois sem quebrar) | fechada | PR #73 | |
| **D-P3** | Stores no núcleo | Interface `FlowStore` + store em memória + store em arquivo | SQLite (exige driver cgo ou externo — quebra o P-DEPS) | fechada | PRs #73, #74 | |
| **D-P4** | Identidade da execução | Run ID = o `KickoffID` da execução, devolvido em `FlowResult.RunID` / `PausedError` | Id escolhido pelo caller (pode virar opção depois) | fechada | PR #73 | |
| **D-P5** | Retomar um passo pausado | Rodar o passo de novo desde o início com o feedback no ctx; os passos precisam ser idempotentes até a pausa | Continuations (impossível em Go sem manter a goroutine viva) | fechada | PR #75 | |
| **D-P6** | Pausa de dentro de uma crew | Um `*PausedError` de um hook/aprovador para o Kickoff (a tool não roda), como um bloqueio delegado; distinto de `ErrBlocked` | Tratar pausa como bloqueio (perde o sentido de "retomar depois") | fechada | PR #75 | |
| **D-P7** | Progresso da crew antes da pausa | Rodar a crew de novo do zero ao retomar; as aprovações são achadas pela chave | Cache da saída por task dentro do checkpoint (depois, plano próprio) | fechada | PR #75 | |
| **D-P8** | Formato do feedback | `FlowFeedback{Key, Approved, Reason, Text}` casado pela chave da pausa, vários por retomada | `map[string]any` livre; um feedback por execução | fechada | PR #75 | |
| **D-P9** | Mudança no grafo entre execuções | O fingerprint (nomes, tipos, deps) precisa bater, senão `ErrFlowMismatch`; migração de estado é responsabilidade do app | Retomada "best effort" pelos nomes que batem (resultados errados em silêncio) | fechada | PR #73 | |
| **D-P10** | Retomadas concorrentes | Otimista: `Save` exige `seq = último + 1`, senão `ErrFlowConflict`; execução de passo pelo menos uma vez, documentada | Lock distribuído na interface (demais para uma biblioteca) | fechada | PRs #73, #74 | |
| **D-P11** | Falha do store | Faz a execução falhar (`ErrFlowStore`) | Registrar e continuar (deixa de ser durável em silêncio) | fechada | PR #73 | |
| **D-P12** | API de histórico | `Load(runID, seq)` + `History(runID, after, limit)`, só leitura; prune `WithFlowKeep(n)` no store em arquivo | API de consulta completa (filtros por status/tempo) — depois | fechada | PRs #73, #74 | |

**Nota de implementação (PR #74):** o store em arquivo grava um arquivo JSON por checkpoint publicado com hard link, em vez de um JSONL por execução mais um arquivo de lock; assim a checagem de seq (D-P10) vale entre processos sem lock que possa ficar órfão.

---

## 7F. Inspeção de estado de Flow (D-I1–D-I10) — fechadas 2026-12-22 · v1.5.0

Fonte: [`PLAN.inspect.pt-BR.md`](PLAN.inspect.pt-BR.md) §9. PRs #77 (plano), #78 (comparação), #79 (store só leitura e CLI), #80 (docs); lançadas na v1.5.0.

| ID | Pergunta | Escolha | Alternativa rejeitada | Status | Entregue | Notas |
|----|----------|---------|-----------------------|--------|----------|-------|
| **D-I1** | API de comparação | `CompareFlowState` (JSON cru) e `CompareFlowCheckpoints` (status, estado, passos, uso) | Só uma das duas | fechada | PR #78 | |
| **D-I2** | Granularidade | Objetos chave a chave; arrays e escalares como um valor (paridade com o Python) | Arrays elemento a elemento (precisa de LCS; ruidoso) | fechada | PR #78 | |
| **D-I3** | Formato do path | JSON Pointer (RFC 6901) | Paths pontilhados (ambíguos) | fechada | PR #78 | |
| **D-I4** | Igualdade de números | Valor decimal exato (`1` = `1.0`) | Texto cru; float64 | fechada | PR #78 | Forma canônica, sem `math/big` |
| **D-I5** | CLI | `cmd/crewai-flow` no mesmo módulo | Só API; módulo separado | fechada | PR #79 | |
| **D-I6** | Acesso só leitura | Opção `WithFlowReadOnly()` | Tipo só leitura separado | fechada | PR #79 | |
| **D-I7** | Listar execuções | Só `(*FileFlowStore).Runs` | Incluir no `FlowStore` (quebra stores próprios) | fechada | PR #79 | |
| **D-I8** | Segredos na saída | Imprimir como salvo; `-redact` opcional | Sempre mascarar | fechada | PR #79 | `RedactFlowCheckpoint` exportado |
| **D-I9** | Segurança do terminal | Escapar C0/C1/bidi na saída | Confiar nos dados | fechada | PR #79 | |
| **D-I10** | Versão | v1.5.0, aditiva | Release de patch | fechada | v1.5.0 | |

---

## 8. Escolhas de produto permanentes (P-*)

| ID | Pergunta | Opções | Escolha | Status |
|----|----------|--------|---------|--------|
| **P-DEPS** | Módulos externos no core | (A) permitir (B) só stdlib | **B** | closed |
| **P-FC-REACT** | Native FC vs ReAct | (A) só ReAct (B) só native (C) ambos | **C** | closed |
| **P-MODULE** | Module path | forks vs rhgs/crewai-go | **github.com/rhgs/crewai-go** | closed |
| **P-XAI-OAUTH** | Defaults OAuth xAI | (A) inventar (B) configurável até docs oficiais | **B** | open |
| **P-STREAM-SHAPE** | Forma da API de stream | (A) CallStream em LLM (B) StreamingLLM | **B** | closed (D-S1) |
| **P-M5** | Tools recall_memory/remember | (A) ship (B) adiar | **A** | closed | Entregue (D-MT1–D-MT5) |
| **P-A5** | Alias Process=DAG | (A) ship (B) adiar | **A** | closed | Entregue como D-A7 (`DAG` = Sequential + `WithAsyncAll`) |

---

## 9. Decisões abertas

Itens adiados/abertos com condições de desbloqueio e IDs pré-alocados: [`PLAN.deferred-backlog.pt-BR.md`](PLAN.deferred-backlog.pt-BR.md) ([EN](PLAN.deferred-backlog.md)).

Nada em D1–D7 / D-M\* / D-A\* / G\* / D-S\* / D-C\* / D-J\* / **D-F1–D-F12** / **D-T1–D-T10** / **D-Y1–D-Y10** / **D-X1–D-X8** / **D-U1–D-U10** / **D-H1–D-H12** / **D-P1–D-P12** está aberto para relitigar sem **novo ID**.

| ID | Tópico | Status | Próximo passo |
|----|--------|--------|---------------|
| **P-XAI-OAUTH** | client_id/endpoints oficiais xAI | open | Atualizar defaults quando a xAI documentar (D-XA*) |
| ~~**P-M5**~~ | Tools de memória | **fechado** | Entregue: `EnableMemoryTools` + `recall_memory` / `remember` |
| ~~**P-A5**~~ | Alias `Process=DAG` | **fechado** | Entregue: `const DAG = Sequential` + `WithAsyncAll` (D-A7) |
| **D-S10** follow-up | Stream parcial de tool-call nativo | deferred — design fechado (D-ST1–D-ST4) | Implementar só sob demanda |
| **D-J9** follow-up | unevaluatedProperties/Items | deferred — design fechado (D-JE1–D-JE3) | Implementar só sob demanda |
| ~~**D-F11**~~ | Cancel / fail-fast do Flow | **fechado 2026-09-16** | ctx aborta na próxima barreira + fail-fast default true |
| ~~**D-F12**~~ | Ordem do trace paralelo | **fechado 2026-09-16** | Fold por ordem de registro |
| ~~**D-T1–D-T10**~~ | Tools HTTP/files/RAG | **fechado 2026-09-16** | Ver §7B-tools |
| ~~**D-Y1–D-Y10**~~ | YAML subconjunto JSON | **fechado 2026-09-16** | Ver §7B-yaml |
| ~~**D-X1–D-X8**~~ | TraceRecorder | **fechado 2026-09-16** | Ver §7B-train |
| ~~**O-J2**~~ | `format: time` | **fechado → D-JT1 (ship)** | Implementado em `schema.go` |

---

## 10. Histórico deste documento

| Data | Mudança |
|------|---------|
| 2026-08-21 | Log vivo inicial (espelho de DECISIONS.md) |
| 2026-08-21 | Marcar D-C\* / D-J\* entregues na **v0.8.0** |
| 2026-08-21 | Ack de produto (A1–A5): O-J2 → **D-JT1** (ship time); M5 → D-MT1–D-MT5 fechados sem agenda; D-S10 → D-ST1–D-ST4; D-J9 → D-JE1–D-JE3; A5 permanece adiado |
| 2026-08-24 | P3 Fase 0 parcial: **D-F1–D-F10** fechadas (B/B/B/C/B/A/A/B/B/A). D-F11/D-F12 e D-T\*/D-Y\*/D-X\* seguem abertas. |
| 2026-09-16 | P3 Fase 0 completa: **D-F11/D-F12** + **D-T1–T10** + **D-Y1–Y10** + **D-X1–X8** fechadas (30 IDs). Sem código ainda — trens da Fase 1 seguem não iniciados. |
| 2026-09-16 | P3 Trem T entregue: HTTPFetch + FileRead/FileWrite + extração urlguard/pathjail; D-T1–T10 **Entregue** preenchido. |
| 2026-09-16 | P3 Trem F entregue: `Flow[S]` + Start/Listen/Router; D-F1–D-F12 **Entregue** preenchido. |
| 2026-09-16 | P3 Trem Y entregue: LoadCrew/LoadCrewFile + Build maps; D-Y1–D-Y10 **Entregue** preenchido. |
| 2026-09-16 | P3 Trem X entregue: TraceRecorder JSONL; D-X1–D-X8 **Entregue** preenchido. |
| 2026-09-17 | **v0.9.0** tagueada — trens P3 T+F+Y+X no mesmo bundle (PRs #48–#53). |
| 2026-09-20 | **P-M5** entregue: `recall_memory` / `remember` + `EnableMemoryTools`; D-MT1–D-MT5 **Entregue** preenchido. |
| 2026-09-20 | **P-A5** entregue como **D-A7**: `DAG` alias de Sequential; `WithAsyncAll`; JSON `"dag"` mapeia para Sequential. |
| 2026-12-11 | Registro retroativo: **D-U1–D-U10** (uso de tokens, fechadas 2026-12-04, entregues na v1.2.0) e **D-H1–D-H12** (hooks de execução, fechadas 2026-12-04, entregues na v1.3.0, correções da revisão no PR #70). |
| 2026-12-12 | **D-P1–D-P12** (persistência de Flow) confirmadas; D-P1–D-P4 e D-P9–D-P12 entregues nos PRs #73/#74, D-P5–D-P8 com o PR da pausa. |
| 2026-12-23 | **D-I1–D-I10** (inspeção de estado de Flow, confirmadas em 2026-12-22) entregues nos PRs #78/#79, lançadas na v1.5.0. D-P5–D-P8 marcadas como entregues no PR #75. |

## 11. Relacionados

| Doc | Papel |
|------|-------|
| [`PLAN.md`](PLAN.md) / [`PLAN.pt-BR.md`](PLAN.pt-BR.md) | Roadmap |
| [`docs/concurrency.md`](../docs/concurrency.md) | Contrato runtime (D-M7, D-A1, …) |
| `PLAN.*.md` | Rationale completo |
