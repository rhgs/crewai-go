# Plano — Hooks de execução (interceptar chamadas ao modelo e a tools)

> **Idiomas:** [English](PLAN.hooks.md) · **Português** (atual)

> **Status:** **Entregue na v1.3.0** (2026-12-11): PR 1 pontos únicos #66, PR 2 hooks no núcleo #67, PR 3 helpers + exemplo #68, PR 4 docs + release #69.
> **Decisões:** D-H1–D-H12 **confirmadas** (§9).
> **Relacionados:** `executor.go` (loop ReAct; seus `callLLMTextEvent` / `callLLMPlainEvent` foram trocados pelo `invoke.go` no PR 1), `toolcall.go` (tools nativas, `ToolTrace`), `structured.go` (gather + captura estruturada), `loop.go` (plan / evaluate / rewrite), `crew.go` (chamada do gerente, `execute`), `stream.go` (`callLLMText`), `delegation.go` / `memory_tools.go` (tools que alcançam outros agentes e stores), `event.go`, `usage.go` (o padrão de cadeia no ctx que este plano reaproveita).
> **Referência upstream:** "Execution Hooks" do CrewAI Python (`crewai.hooks`, `@on(InterceptionPoint.…)`, os legados `@before_llm_call` / `@after_llm_call` / `@before_tool_call` / `@after_tool_call`), docs.crewai.com/en/learn/execution-hooks, llm-hooks, tool-hooks (lidos em 2026-12-04).
> **Restrições:** zero dependências externas; **v1.x é aditiva** — nenhuma mudança em `LLM`, `ToolCallingLLM`, `StreamingLLM`, `Tool` ou qualquer assinatura exportada. Gates de qualidade: cobertura ≥ 90% nos pacotes tocados, sem race, docs EN + pt-BR, CHANGELOG.

---

## 0. Por quê

| Capacidade | Hoje (v1.2.0) | Lacuna |
|---|---|---|
| **Observar** | `WithEvents` / `WithProgress` veem chamadas a LLM e a tools depois que acontecem. | Só leitura; não altera nem impede nada. |
| **Validar a saída** | Guardrails de task e de crew checam a saída *final*. | Tarde demais para efeitos colaterais: a tool que manda e-mail, grava arquivo ou chama uma API já rodou. |
| **Aprovar uma tool** | Impossível. | Não há aprovação humana antes de `http_fetch`, `write_file`, tools MCP, delegação. |
| **Reescrever prompt / resposta** | Só escrevendo um `LLM` wrapper por agente, que perde as interfaces opcionais `ToolCallingLLM` / `StreamingLLM` se não forem reimplementadas. | Redação, injeção de política e limpeza da resposta exigem boilerplate. |
| **Paridade** | O CrewAI Python tem hooks de modelo/tool desde 2025 e unificou tudo no `@on` na 1.15.x. | Segunda lacuna mais visível depois do uso de tokens (entregue na v1.2.0). |

**Fora do escopo (deste plano):**
- Hooks de fronteira de execução e de passo (`EXECUTION_START`, `INPUT`, `OUTPUT`, `PRE_STEP` / `POST_STEP`). Em Go quem chama é dono do código em volta do `Kickoff`, e os passos de Flow são funções comuns, então eles agregam pouco; os eventos já cobrem a observação (§12).
- Um registro global de hooks no processo (o padrão do `@on` no Python). Hooks ficam no escopo de uma crew ou de um ctx (D-H2).
- Um prompt interativo embutido. A aprovação é uma func Go; a app lê stdin, um chat ou uma fila (D-H9).
- Hooks declarativos no loader JSON/YAML de crews.
- Fail-open: erro em hook nunca deixa uma chamada passar em silêncio (D-H5).

---

## 1. Linha de base (verdade do código na v1.2.0)

### 1.1 Onde o núcleo chama um LLM

| Local | Caminho | Chamada |
|---|---|---|
| `executor.go` `callLLMPlainEvent` | loop ReAct (com tools) | `LLM.Call` |
| `executor.go` `callLLMTextEvent` → `stream.go` `callLLMText` | resposta sem tools, ciente de streaming | `CallStream` ou `Call` |
| `toolcall.go:224` | tool calling nativo | `CallWithTools` |
| `structured.go:214` / `:278` / `:424` | saída estruturada: gather ReAct, gather nativo, tool de captura | `Call` / `CallWithTools` |
| `loop.go:183` / `:215` / `:227` / `:249` | loop agêntico: plan, evaluate, reparo do evaluate, rewrite | `Call` |
| `crew.go:1281` | delegação do gerente hierárquico | `Call` |

Hoje só os dois locais do `executor.go` emitem eventos `llm_call_*`; os outros chamam o LLM direto.

### 1.2 Onde o núcleo chama uma tool

| Local | Caminho | Entrada |
|---|---|---|
| `executor.go:126` | loop ReAct | texto do `Action Input:` |
| `structured.go:236` | gather ReAct estruturado | texto |
| `toolcall.go:282` | tool calling nativo | argumentos JSON (tamanho/profundidade checados antes) |
| `structured.go:299` | gather nativo estruturado | argumentos JSON |

Delegação (`delegate_to_coworker`), tools de memória (`recall_memory` / `remember`), tools MCP e `tools/*` passam todas por esses quatro locais, então os hooks de tool as cobrem sem custo extra.

Depois de uma chamada bem-sucedida, cada local trunca a saída (`truncateToolOutput`, `MaxToolOutputBytes`) e coleta os fatos de `FactSource`.

---

## 2. Objetivos

1. Um tipo de hook por fronteira — antes/depois da chamada ao modelo, antes/depois da chamada à tool — que enxerga todos os locais da §1.
2. Hooks podem **observar**, **modificar** (mensagens, entrada da tool, resposta, saída da tool) ou **bloquear**.
3. Uma chamada de tool bloqueada vira observação para o modelo e a execução segue (paridade com o Python); uma chamada ao modelo bloqueada falha a chamada.
4. Helpers prontos para os dois casos comuns: restringir o hook a tools/agentes e exigir aprovação.
5. Custo quase zero sem hooks anexados (uma consulta ao ctx e no máximo uma alocação pequena por chamada; veja `BenchmarkKickoffNoHooks`).
6. Funciona dentro e fora do `Kickoff` (baseado em ctx, como o `ContextWithUsage`).

---

## 3. Esboço da API pública (pacote raiz)

> Esboço como proposto. A API entregue adiciona `ModelCall.Blocked`, `DelegatedBy` (nos dois tipos), `ToolInvocation.Facts`, `BlockedError.Err`, o tipo `ApproveFunc` e `ApprovalSource`; veja `hooks.go`, `docs/pt-BR/hooks.md` e §9.2–§9.3.

### 3.1 Tipos

```go
// ModelCall descreve uma requisição ao LLM. Hooks "before" podem editar
// Messages e Tools; hooks "after" podem editar Response / ToolResponse.
type ModelCall struct {
    Agent     string        // papel no ctx
    Task      string        // rótulo da task, "" fora de uma task
    Model     string
    Purpose   string        // "react", "answer", "tools", "gather", "structured", "plan", "evaluate", "rewrite", "manager" (D-H7)
    Iteration int
    Messages  []Message     // cópia; edições valem só para esta chamada (D-H6)
    Tools     []ToolSpec    // só em chamadas de tool calling nativo; pode ser filtrado
    Response     string            // after: resposta em texto
    ToolResponse *ToolCallResponse // after: resposta nativa
    Err       error         // after: erro da chamada, só leitura
}

// ToolInvocation descreve uma chamada de tool. Hooks "before" podem editar
// Input; hooks "after" podem editar Output.
type ToolInvocation struct {
    Agent, Task, Tool string
    CallID    string // id do tool call nativo, "" no ReAct
    Native    bool
    Iteration int
    Input     string // texto ReAct ou argumentos JSON
    Output    string // after: saída truncada que o modelo vai ver
    Err       error  // after: erro da tool, só leitura
    Blocked   bool   // after: um hook "before" bloqueou a chamada
}

type ModelHook func(ctx context.Context, c *ModelCall) error
type ToolHook  func(ctx context.Context, t *ToolInvocation) error

// Hooks agrupa os quatro pontos de interceptação. Campos nil são pulados.
type Hooks struct {
    BeforeModelCall ModelHook
    AfterModelCall  ModelHook
    BeforeToolCall  ToolHook
    AfterToolCall   ToolHook
}
```

### 3.2 Bloqueio — D-H4, D-H5

```go
// ErrBlocked casa via errors.Is com todo *BlockedError.
var ErrBlocked = errors.New("crewai: blocked by hook")

type BlockedError struct {
    Reason string // mostrado ao modelo em bloqueios de tool
    Source string // ex.: "approval-gate"; para logs/eventos
}
func Block(reason, source string) error // devolve *BlockedError
```

- Hook "before" devolve `nil` → segue (com as edições); devolve erro → **bloqueia**.
- Qualquer erro não nil bloqueia, não só `*BlockedError` (fail-closed, D-H5). Um hook que entra em panic é recuperado e tratado como bloqueio com `Source: "panic"`.
- Bloqueio de tool: a tool não roda; o modelo recebe `Observation: Tool "<nome>" blocked: <motivo>`; a execução segue. O `ToolTrace` registra (campo novo `Blocked bool`).
- Bloqueio de modelo: a chamada devolve o erro, embrulhado como hoje (`agent "X": …`); `errors.Is(err, ErrBlocked)` vale até o retorno do Kickoff.
- Hooks "after" que devolvem erro: modelo → a chamada falha com ele; tool → a saída é trocada pela mensagem de bloqueio (o resultado não chega ao modelo). Mesma regra fail-closed.

### 3.3 Anexando — D-H2, D-H3

```go
func (c *Crew) WithHooks(h ...Hooks) *Crew          // acumulados, rodam em ordem
func ContextWithHooks(ctx context.Context, h Hooks) context.Context
```

- Os hooks encadeiam como os coletores de uso: hooks do ctx (externos, da app) rodam **antes** dos hooks da crew (internos) nos pontos "before" e **depois** deles nos pontos "after" (ordem em cebola, D-H3).
- `Flow.Run` repassa o ctx, então `ContextWithHooks` cobre crews iniciadas dentro de passos de flow.

### 3.4 Helpers — D-H8, D-H9

```go
func ForTools(names []string, h Hooks) Hooks   // pontos de tool só disparam para essas tools
func ForAgents(roles []string, h Hooks) Hooks  // todos os pontos só disparam para esses papéis

// RequireApproval bloqueia as tools citadas a menos que approve devolva true.
// approve pode bloquear (stdin, chat, fila); deve respeitar o ctx.
func RequireApproval(tools []string, approve func(ctx context.Context, t *ToolInvocation) (bool, error)) Hooks
```

### 3.5 Eventos — D-H10

Novo `EventHookBlocked = "hook_blocked"` com `Agent`, `Task` e `Attrs{"point", "tool", "reason", "source"}`. Emitido só em bloqueios (sem evento por despacho).

---

## 4. Integração no núcleo

### 4.1 Um ponto único por tipo de chamada (PR 1, sem mudança de comportamento)

> Como entregue: `modelCall`, `modelCallReAct` (turnos ReAct, devolve as specs oferecidas), `modelCallText` (ciente de streaming), `modelCallWithTools` (devolve as specs oferecidas) e `invokeTool(ctx, a, t, tool, ToolInvocation) toolRun`; os callers registram log, emitem progresso e param em `toolRun.Abort`.

Refatorar todos os locais da §1.1 para passar por três funcs internas, e todos os da §1.2 por uma:

```go
func modelCall(ctx, a *Agent, t *Task, purpose string, iter int, msgs []Message) (string, error)
func modelCallWithTools(ctx, a, t, purpose, iter, msgs, specs) (*ToolCallResponse, error)
func modelCallStream(...)          // embrulha callLLMText
func invokeTool(ctx, a, t, tool Tool, inv *ToolInvocation) (output string, failed bool)
```

`invokeTool` cuida de: hooks "before" → `tool.Call` → truncamento → `FactSource` → hooks "after" → evento de progresso. Isso elimina quatro cópias da mesma lógica e fecha a lacuna em que os caminhos estruturado e do loop não emitem eventos `llm_call_*` (D-H11).

### 4.2 Despacho dos hooks (PR 2)

- `hooksFromCtx(ctx)` percorre a cadeia; cadeia vazia → chamada direta (caminho rápido).
- Before: copia `Messages` (`slices.Clone`) e `Tools`; roda os hooks em ordem; para no primeiro erro.
- After: roda em ordem reversa; o modelo vê o `Response` / `Output` final.
- Trunca `Output` de novo depois dos hooks "after" (um hook não passa de `MaxToolOutputBytes`).
- Edições na entrada de tools nativas são revalidadas (`MaxToolArgsBytes` / profundidade / JSON) antes do `tool.Call`.

### 4.3 Streaming — D-H12

Hooks "before" rodam antes do `CallStream`. Hooks "after" rodam no texto montado; trocar o `Response` muda a saída da task, mas deltas já enviados ao `WithStream` não voltam. Documentado; apps que precisam limpar texto em streaming fazem isso na `StreamFunc`.

### 4.4 Concorrência

Hooks rodam na goroutine da chamada; waves Async e stages paralelos os chamam de forma concorrente. Documentado em `docs/concurrency.md`: hooks precisam ser seguros para uso concorrente. `RequireApproval` não serializa nada — quem decide é a func approve.

---

## 5. Mudanças de arquivos (esperadas)

| Arquivo | Mudança |
|---|---|
| `hooks.go` (novo) | tipos, `Block`, `ErrBlocked`, `ContextWithHooks`, despacho, helpers |
| `invoke.go` (novo) | pontos únicos `modelCall*`, `invokeTool` |
| `executor.go`, `toolcall.go`, `structured.go`, `loop.go`, `crew.go`, `delegation.go` | locais de chamada → pontos únicos; a delegação propaga bloqueios (`stream.go` inalterado) |
| `invoke_guard_test.go`, `invoke_test.go`, `hooks_test.go`, `hooks_helpers_test.go`, `hooks_review_test.go` | proteção contra chamadas diretas; testes dos hooks |
| `toolcall.go` | `ToolTrace.Blocked` (json `blocked,omitempty`) |
| `crew.go` | `Crew.WithHooks`, anexar no `Kickoff` |
| `event.go` | `EventHookBlocked` |
| `examples/hooks` (novo) | offline: redigir um segredo nos prompts, bloquear `write_file`, aprovar `http_fetch` por política |
| docs | `docs/hooks.md` + `docs/pt-BR/hooks.md` (novos), `docs/tools.md`, `docs/concurrency.md`, README, doc.go, CHANGELOG |

---

## 6. Segurança

- **Fail-closed** (D-H5): erros e panics em hooks bloqueiam. O contrário do fail-open do Python, de propósito: um hook de aprovação cujo backend caiu não pode aprovar.
- Edições de hooks nunca furam as proteções existentes: edições na entrada de tools passam pelas mesmas checagens de argumentos; as checagens de SSRF do `HTTPFetch` e o jail de arquivos ficam dentro das tools e continuam rodando.
- Edições na saída são truncadas de novo; motivos de bloqueio passam pelo `redact` antes de chegar a eventos/logs (podem citar a entrada da tool).
- Hooks são código confiável da app; veem prompts e entradas de tools completos. A doc orienta a não logá-los sem redação.
- A espera por aprovação respeita o ctx: um kickoff cancelado destrava o `RequireApproval`.

---

## 7. Testes e gates

### 7.1 Unitários / herméticos (LLM mock, tools falsas)

- Todo local da §1.1/§1.2 chega aos hooks (teste em tabela por purpose e por caminho de tool).
- Semântica de edição: edições em mensagens não vazam para a próxima iteração; edições de entrada/saída de tool são o que a tool/o modelo veem.
- Semântica de bloqueio: bloqueio de tool → observação + execução segue + `ToolTrace.Blocked` + evento `hook_blocked`; bloqueio de modelo → `errors.Is(err, ErrBlocked)` no retorno do Kickoff.
- Fail-closed: erro comum e panic bloqueiam.
- Ordem: hooks do ctx vs. da crew (cebola), vários `WithHooks` em ordem.
- `ForTools` / `ForAgents` / `RequireApproval` (aprova, nega, erro, cancelamento do ctx).
- Delegação e tools de memória são interceptadas.
- Caminho rápido: sem hooks → nenhuma alocação além da atual (benchmark).
- Race: wave Async com hooks sob `-race`.
- Refatoração do PR 1: suíte atual inalterada + novos eventos `llm_call_*` nos caminhos estruturado/loop/gerente.

### 7.2 Gates de qualidade (todo PR)

gofmt, vet, `test -race` no Go 1.26.x e 1.27.x, cobertura ≥ 90% nos pacotes tocados, govulncheck (pre-commit), docs EN + PT.

---

## 8. Ordem de implementação

| PR | Escopo | Risco |
|---|---|---|
| **1** | Pontos únicos (§4.1), `llm_call_*` em todo caminho de modelo, ainda sem hooks | Médio (toca todos os locais de chamada; o comportamento não pode mudar) |
| **2** | `hooks.go`: tipos, despacho, bloqueio, `WithHooks`, `ContextWithHooks`, `ToolTrace.Blocked`, `hook_blocked` | Médio |
| **3** | Helpers (`ForTools`, `ForAgents`, `RequireApproval`), notas de streaming, `examples/hooks` | Baixo |
| **4** | Docs (`docs/hooks.md` EN/PT, README, doc.go, concurrency), CHANGELOG, release v1.3.0 | Baixo |

---

## 9. Decisões

### 9.1 Confirmadas (2026-12-04)

| ID | Decisão | Proposta | Alternativas |
|---|---|---|---|
| **D-H1** | Pontos de interceptação | Quatro: antes/depois de modelo, antes/depois de tool | Catálogo completo do `@on` do Python (fronteiras, passos) — §12 |
| **D-H2** | Escopo | Por crew (`WithHooks`) e por ctx (`ContextWithHooks`); sem registro global | Registro global (padrão do Python) — estado de processo, vazamento entre testes |
| **D-H3** | Ordem | Ordem de registro; ctx (externo) antes da crew (interno) nos pontos "before", invertida nos "after" | Ordem de registro plana nos dois |
| **D-H4** | Mecanismo de bloqueio | Devolver um erro; `Block(reason, source)` / `*BlockedError`, `errors.Is(err, ErrBlocked)` | `return false` (legado do Python) — sem motivo |
| **D-H5** | Erros / panics de hooks | **Fail-closed**: bloqueia | Fail-open (Python) |
| **D-H6** | Edições em mensagens | Valem só para esta chamada (hooks recebem cópia) | Persistir na conversa (o Python altera no lugar) |
| **D-H7** | Campo `Purpose` | Constantes string exportadas (`PurposeReact`, …) para os hooks pularem chamadas do avaliador/gerente | Sem purpose; hooks deduzem pelas mensagens |
| **D-H8** | Restrição de escopo | Wrappers `ForTools` / `ForAgents` | Campos de filtro em `Hooks` |
| **D-H9** | Humano no loop | `RequireApproval` com func da app; sem prompt embutido | `request_human_input` no contexto (Python) |
| **D-H10** | Telemetria | Só o evento `hook_blocked` | Evento por despacho (`HookDispatchedEvent` do Python) — ruidoso |
| **D-H11** | Refatorar antes | PR 1 canaliza toda chamada por pontos únicos antes de existir hook | Pôr hooks em cada um dos ~14 locais |
| **D-H12** | Streaming | Hooks "after" veem o texto montado; deltas já enviados não voltam | Bufferizar o stream quando houver hooks "after" (anula o streaming) |

### 9.2 Resolvido durante a implementação (PRs 2–3)

- `Iteration` é a iteração do loop (react, tools, gather), a tentativa de reparo (structured) ou a rodada de refinamento (evaluate, rewrite); 0 em plan, answer e manager.
- O `AfterModelCall` em tool calling nativo pode editar ou remover `ToolCalls`; cada chamada ainda passa pelas checagens de argumentos antes de uma tool rodar. Pôr `ToolResponse` em nil faz a chamada falhar.
- Os hooks after rodam em toda chamada que chegou ao ponto before, inclusive as que falharam ou foram bloqueadas (`Err`, `Blocked`); numa chamada já bloqueada, os erros deles são ignorados.
- Helpers (PR 3): `ForTools` restringe só os pontos de tool (os pontos de modelo passam inalterados); uma lista vazia de nomes/papéis não casa com nada. `RequireApproval` com lista de tools nil/vazia exige aprovação para toda tool (fail-closed); aprovador nil, erro do aprovador ou ctx cancelado bloqueiam (`Source: "approval"`, exportado como `ApprovalSource`); a assinatura do aprovador é o tipo nomeado `ApproveFunc`.
- Uma chamada bloqueada do gerente hierárquico faz o Kickoff falhar (fail-closed) em vez de cair no primeiro agente, que é o que qualquer outro erro do gerente continua fazendo.
- Uma entrada nativa editada que falha nas checagens de argumentos chega ao modelo como `Error: …` (`ToolTrace.Failed`), não como bloqueio. As checagens rodam em todo caminho nativo depois dos hooks before (o gather nativo da saída estruturada não tinha nenhuma).
- O filtro de `ModelCall.Tools` é aplicado de verdade: uma chamada a uma tool que não foi oferecida naquele turno recebe a resposta de tool inexistente.

### 9.3 Correções da revisão pré-release (2026-12-11)

Uma revisão de plano, código e segurança antes da tag v1.3.0 encontrou lacunas; todas corrigidas no PR de revisão:

- **Fail-closed:** um `*BlockedError` nil tipado agora bloqueia (`Source: "nil-error"`); um erro de hook cujo método `Error` dá panic é recuperado como bloqueio.
- **Delegação (D-H5):** um bloqueio dentro de um coworker delegado faz o Kickoff falhar. A tool de delegação devolve o erro `ErrBlocked`, e o `invokeTool` interrompe o agente que delegou (`toolRun.Abort`), então o motivo nunca chega ao modelo dele. Qualquer tool que devolva um erro que case com `ErrBlocked` se comporta igual.
- **`ForAgents` segue a delegação:** `ModelCall.DelegatedBy` / `ToolInvocation.DelegatedBy` (da pilha de delegação) e o `ForAgents` casa com o agente ou com qualquer um que delegou.
- **Filtro de tools aplicado no ReAct:** `ModelCall.Tools` vem preenchido também nos turnos ReAct (`modelCallReAct`), e a Action é resolvida contra as specs oferecidas. Tirar o `emit_result` de uma captura estruturada por tool-call bloqueia.
- **Precedência de erros:** erros de hooks after são ignorados em chamadas ao modelo que falharam (o erro real é devolvido; o fallback do gerente continua funcionando) e em chamadas de tool que um hook before bloqueou (um evento, observação original).
- **Vazamentos:** erros comuns de hook chegam ao modelo como `blocked by policy` (o original fica em `BlockedError.Err`, no erro do Kickoff e no `Err` redigido do evento); `ToolTrace.Args` e os logs de tool registram a entrada editada pelo hook.
- **Facts:** `ToolInvocation.Facts` permite aos hooks after filtrar facts; chamadas bloqueadas ou que falharam não guardam nenhum.
- **Gather nativo:** os argumentos do modelo são checados (tamanho/profundidade) antes dos hooks, como no loop de tools nativo.
- **Campos descritivos** de `ModelCall` / `ToolInvocation` são restaurados depois de cada hook (um hook não consegue virar `Native` para pular as checagens de argumentos).
- **Progresso:** chamadas de tool bloqueadas não emitem o evento de progresso `tool_invoked`.
- **Testes novos:** hooks after em chamadas que falharam, interceptação da delegação e das tools de memória, os dois caminhos de gather, valores de `Iteration`, `ContextWithHooks` com `Agent.Execute`, bloqueio por erro comum e por nil tipado, benchmarks.

---

## 10. Plano de documentação

- `docs/hooks.md` / `docs/pt-BR/hooks.md`: os quatro pontos, semântica de edição/bloqueio, fail-closed, ordem, helpers, exemplo de aprovação, ressalva de streaming, concorrência.
- `docs/tools.md` (EN/PT): ponteiro "Aprovando tools".
- README (EN/PT): bullet de recurso + "Novidades da v1.3.0".
- `doc.go`: seção "# Execution hooks".
- `examples/hooks` + READMEs de exemplos.

---

## 11. Versionamento e compatibilidade

Minor aditiva (v1.3.0): tipos/funções novos, um tipo de evento novo, um campo novo em `ToolTrace` (`omitempty`). Nenhuma interface muda. O PR 1 adiciona eventos `llm_call_*` em caminhos que não tinham — quem conta eventos vai ver mais deles; isso vai destacado no CHANGELOG. Go mínimo inalterado (1.26).

---

## 12. Fora do escopo / depois

- Hooks de fronteira e de passo (`EXECUTION_START`, `OUTPUT`, `PRE_STEP` / `POST_STEP`).
- Persistência / checkpoint de Flow e pausa-retomada para aprovações longas (próximo candidato; se apoia no `RequireApproval`).
- Limite de orçamento sobre hooks + `ReportUsage` (bloquear uma chamada ao modelo quando o orçamento de tokens acabar).
- Hooks declarativos no loader.

---

## 13. Resumo

Quatro hooks encadeados no ctx (antes/depois da chamada ao modelo e à tool), anexados por crew ou por ctx, que podem observar, editar ou bloquear — fail-closed, custo zero sem uso, cobrindo todo caminho de chamada depois de um PR de refatoração que canaliza as chamadas por pontos únicos. Sai na v1.3.0 em quatro PRs.
