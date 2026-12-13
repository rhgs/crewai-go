# Crews

> **Languages:** [English](../crews.md) · **Português** (atual)

Uma **Crew** reúne agentes e tarefas e os orquestra segundo um **Process**.

## Concorrencia do Kickoff

Apenas **um** `Kickoff` pode rodar por vez em um dado `*Crew`. Uma chamada concorrente retorna `ErrCrewRunning` imediatamente (fail fast — nao enfileira). Crie valores `Crew` separados para runs paralelos. Reuso sequencial do mesmo Crew e suportado.

Para **semantic races** (ordem de conclusão vs ordem de fold), Memory D-M7 e como grupos Staged/Async ficam determinísticos, veja o **[modelo de concorrência](concurrency.md)**.

## Criando e executando

```go
crew := crewai.NewCrew(
	[]*crewai.Agent{pesquisador, redator},
	[]*crewai.Task{pesquisa, artigo},
)
crew.Verbose = true

out, err := crew.Kickoff(context.Background(), nil)
```

Para logging estruturado, injete um `*slog.Logger` em vez de usar `Verbose`:

```go
import "log/slog"

log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
    Level: slog.LevelDebug,
}))
crew := crewai.NewCrew(agentes, tarefas).WithLogger(log)
```

Veja [LLMs > Logging](llms.md#logging) para a referência completa.

## Campos

| Campo          | Tipo           | Descrição |
|----------------|----------------|-----------|
| `Agents`       | `[]*Agent`     | Membros da equipe. |
| `Tasks`        | `[]*Task`      | Tarefas a executar. |
| `Process`      | `Process`      | `Sequential` (padrão), `Hierarchical` ou `Staged`. `DAG` é alias de `Sequential` (D-A7). |
| `Stages`       | `[]Stage`      | Estágios do processo `Staged` (têm prioridade sobre `Tasks`). |
| `Verbose`      | `bool`         | Ativa logs detalhados (mapeia para `LevelDebug` quando nenhum logger é injetado via `WithLogger`). |
| `logger`       | `*slog.Logger` | Interno — definido via `WithLogger`. Quando nil, `Kickoff` cria um logger de texto padrão no stderr. |
| `Memory`       | `bool`         | Garante store InMemory quando `MemoryStore` é nil (alias permanente v0.x). |
| `MemoryStore`  | `MemoryStore`  | Backend de longo prazo opcional; app faz `Close`. |
| `MemoryPolicy` | `*MemoryPolicy`| Política de AutoSave/inject; nil ⇒ defaults de `NewMemoryPolicy()`. |
| `Embed`        | `EmbeddingFunc`| Embedder opcional da app; usado quando `AutoEmbed` é true (série na barreira). |
| `Name`         | `string`       | Id opcional da crew; `MemoryPolicy.Scope` padrão quando definido. |
| `AsyncMaxWorkers` | `int`       | Teto de Async concorrentes por wave (padrão 8 via `NewCrew`; **0 = ilimitado**). Prefira `NewCrew` — um literal `Crew{}` deixa 0 (ilimitado) por design. |
| `AsyncFailFast` | `bool`        | Cancela a wave na primeira falha (padrão true). |
| `ManagerLLM`   | `LLM`          | LLM do gerente (processo hierárquico). |
| `ManagerAgent` | `*Agent`       | Gerente explícito (tem prioridade sobre `ManagerLLM`). |
| `Guardrails`   | `[]Guardrail`  | Hooks de validação pós-saída no nível da crew. |
| `OutputDir` | `string` | Jail opcional para `Task.OutputFile` quando a task nao define o seu. Symlink-aware; ver tasks. |
| `EnableDelegationTool` | `bool` | Se true, anexa `delegate_to_coworker` a cada agent no Kickoff (default false). Alvos ainda precisam de `AllowDelegation`. |
| `EnableMemoryTools` | `bool` | Se true, anexa `recall_memory` e `remember` no Kickoff (default false). `Memory=true` sozinho não anexa. |
| `stream`       | `StreamFunc`   | Interno — set via `WithStream` (deltas de texto do LLM). |
| `events`       | `EventFunc`    | Interno — set via `WithEvents` (lifecycle só metadados). |
| `progress`     | `ProgressFunc` | Interno — definido via `WithProgress`. |

## O resultado: `CrewOutput`

```go
type CrewOutput struct {
	Final       string        // saída da última tarefa
	TasksOutput []TaskOutput  // saída de cada tarefa (incl. Facts, ToolTraces, Warnings)
	Duration    time.Duration // tempo total
	Facts       []Fact        // facts coletados de tools FactSource (deduplicados)
	Warnings    []string      // diagnósticos não-fatais de tarefas bem-sucedidas
	Usage        Usage            // tokens de todas as chamadas ao LLM neste Kickoff
	UsageByAgent map[string]Usage // Usage separado por Agent.Role
}
```

`TaskOutput` também carrega `Facts`, `ToolTraces` (apenas native tool
calling), `Warnings` e `Usage` por tarefa.

### Uso de tokens

Toda chamada ao LLM feita durante o `Kickoff` é contada, seja qual for o
caminho: ReAct, tools nativas, reparos de saída estruturada, o avaliador do
loop agêntico, o gerente hierárquico, coworkers via delegação e guardrails da
crew.

```go
out, _ := crew.Kickoff(ctx, nil)
fmt.Println(out.Usage.TotalTokens(), out.Usage.Requests)
for role, u := range out.UsageByAgent {
	fmt.Printf("%s: in=%d out=%d cached=%d\n", role, u.InputTokens, u.OutputTokens, u.CacheReadTokens)
}
```

- As contagens vêm do provider (`ReportUsage`, ver [LLMs](llms.md#uso-de-tokens));
  nada é estimado. LLMs que não reportam deixam tudo em zero.
- Tokens de chamadas que falharam depois são contados: eles foram cobrados.
- Um `Kickoff` que falha não devolve `CrewOutput`; para não perder o uso, anexe
  seu próprio coletor: `ctx = crewai.ContextWithUsage(ctx, &crewai.UsageCollector{})`.
- Os eventos `llm_call_completed` trazem o uso da chamada em `Attrs`
  (`input_tokens`, `output_tokens`, …), e `TaskTraceRecord.Usage` guarda o
  total da tarefa. `FlowResult.Usage` soma um flow inteiro.

## Processo sequencial

As tarefas rodam na ordem definida. Se uma tarefa não tem `Agent`, a crew usa
o agente na mesma posição da lista de agentes.

```go
crew.Process = crewai.Sequential
```

## Processo hierárquico

Um **gerente** decide qual agente executa cada tarefa sem `Agent` fixo. Defina
o gerente de uma destas formas:

```go
// A) A crew cria um gerente automático a partir de um LLM:
crew.Process = crewai.Hierarchical
crew.ManagerLLM = llm

// B) Você fornece um agente gerente customizado:
crew.ManagerAgent = crewai.NewAgent(
	"Diretor de Projeto", "Coordenar a equipe", "...", llm,
)
```

Para cada tarefa sem agente, o gerente recebe a lista de membros (papel +
objetivo) e a descrição da tarefa, e responde com o papel do membro escolhido.
Se a tarefa já tem `Agent`, ele é respeitado.

> Se houver apenas um agente, ele é escolhido automaticamente. Se a delegação
> falhar (erro do LLM), a crew usa o primeiro agente como _fallback_.

## Tarefas assíncronas em Sequential / Hierarchical (A3)

Marque uma tarefa `Async` para sobrepor tarefas independentes sem migrar para
`Staged`. Dependências continuam via `Task.Context`, e a agregação é sempre
por **índice de declaração após a barreira da wave** — nunca por ordem de
conclusão (o mesmo contrato do processo staged).

```go
pesquisa := crewai.NewTask("pesquisar", "notas", agente).WithAsync()
esboco   := crewai.NewTask("esboço", "pontos", agente).WithAsync()
redacao  := crewai.NewTask("escrever artigo", "markdown", agente).
    WithContext(pesquisa, esboco) // roda depois das duas

crew := crewai.NewCrew([]*crewai.Agent{agente}, []*crewai.Task{pesquisa, esboco, redacao})
out, _ := crew.Kickoff(ctx, nil)
```

- `NewCrew` usa `AsyncMaxWorkers = DefaultAsyncMaxWorkers` (**8**) e
  `AsyncFailFast = true`. Sobrescreva com `crew.WithAsyncMaxWorkers(n)`; **0 =
  ilimitado** (opt-out explícito — o fan-out de LLM é sua responsabilidade).
- `AsyncFailFast: false` continua os ramos independentes após uma falha e
  ignora apenas os dependentes da tarefa que falhou, com erro (D-A3).
- As arestas `Task.Context` definem a DAG; ciclo, auto-dependência ou ponteiro
  de tarefa duplicado falham no Kickoff com `ErrTaskDependencyCycle` (G12).
- Em `Staged` o flag é ignorado com um Warn único (D-A5/G5) — os estágios já
  controlam o paralelismo.
- `crewai.DAG` é um **alias de nome** para `Sequential` (mesmo valor
  `"sequential"`). Não muda o agendamento. `crew.Process = "dag"` **não** é
  válido — use a constante `crewai.DAG`. Combine com `crew.WithAsyncAll()`
  quando todas as tasks devem ser elegíveis a wave:

```go
crew := crewai.NewCrew(agentes, tarefas)
crew.Process = crewai.DAG
crew.WithAsyncAll()
```

O JSON-subset declarativo aceita `"process": "dag"` e mapeia para Sequential;
as tasks ainda precisam de `"async": true` (ou um `WithAsyncAll` depois) para
rodar em waves.

## Processo em estágios (Staged)

O processo `Staged` agrupa tarefas em **estágios**: os estágios rodam em
sequência, mas as tarefas dentro de um mesmo estágio rodam concorrentemente.
Pares no mesmo estágio são **independentes em voo** (sem merge via outputs
vivos uns dos outros). Após a barreira do estágio, os resultados são
agregados em **ordem de declaração** (não ordem de conclusão) em
`TasksOutput` / Facts / Warnings. O próximo estágio só começa depois desse
fold. Dependências entre estágios usam `Task.Context` (apenas estágios
anteriores). Veja [concurrency.md](concurrency.md).

```go
crew := crewai.NewCrew(agentes, nil)
crew.Process = crewai.Staged
crew.Stages = []crewai.Stage{
    {Name: "coleta", Tasks: []*crewai.Task{pesquisaA, pesquisaB}},
    {Name: "sintese", Tasks: []*crewai.Task{redacao}},
}
```

Cada `Stage` tem:

| Campo      | Tipo      | Descrição |
|------------|-----------|-----------|
| `Name`     | `string`  | Identificador curto usado em logs. |
| `Tasks`    | `[]*Task` | Tarefas que rodam concorrentemente neste estágio. |
| `Optional` | `bool`    | Se `true`, uma falha não aborta o `Kickoff` (vira aviso). |

- A saída de um estágio alimenta os seguintes: uma tarefa do estágio N pode
  listar, em `Context`, tarefas de estágios anteriores (não do mesmo estágio,
  que rodam em paralelo).
- `CrewOutput.Final` é a saída da última tarefa do último estágio.
- Se `Process == Staged` e `Stages` estiver vazio, `Kickoff` retorna
  `ErrNoStages`.

## Interpolação de inputs

O segundo argumento de `Kickoff` alimenta a interpolação `{chave}` de todas as
tarefas:

```go
crew.Kickoff(ctx, map[string]string{"cliente": "Acme"})
```

## Cancelamento e timeouts

`Kickoff` respeita o `context.Context`:

```go
ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
defer cancel()
out, err := crew.Kickoff(ctx, nil)
```

## Guardrails

Guardrails sao hooks de validacao pos-output aplicados em codigo. Eles rodam
depois que a crew (ou tarefa) produz a saida e BLOQUEIAM a publicacao se uma
invariante de negocio for violada. Diferente de instrucoes no prompt,
guardrails sao uma garantia em codigo: a saida nunca e retornada se um
guardrail falhar.

### Guardrails de crew

Defina `Crew.Guardrails` para validar o `CrewOutput` completo apos todas as
tarefas:

```go
crew.Guardrails = []crewai.Guardrail{
    func(_ context.Context, out *crewai.CrewOutput) error {
        if len(out.Final) < 50 {
            return fmt.Errorf("saida muito curta: %d chars", len(out.Final))
        }
        return nil
    },
}
```

### Guardrails de task

Defina `Task.Guardrail` para validar a saida de uma unica tarefa assim que ela
termina (antes da proxima):

```go
tarefa := crewai.NewTask("...", "...", agente).
    WithGuardrail(func(_ context.Context, out *crewai.CrewOutput) error {
        if !strings.Contains(out.Final, "http") {
            return fmt.Errorf("faltando URL de origem")
        }
        return nil
    })
```

### Semantica de bloqueio

- Se qualquer guardrail retornar um erro nao-nil, `Kickoff` retorna
  `crewai.ErrBlockedByGuardrail` envolvendo o erro do guardrail.
- A saida parcialmente validada NAO e retornada.
- Guardrails de task rodam na conclusao da tarefa; guardrails de crew rodam
  apos todas as tarefas. Primeira falha interrompe (short-circuit).
- Guardrails NAO DEVEM mutar a saida.

### Guardrails vs. saida estruturada

| Recurso | O que checa | Quando | Falha |
|---|---|---|---|
| Saida estruturada | Forma JSON (schema) | Durante chamada LLM | Loop de reparo, depois `ErrRepairBudgetExceeded` |
| Guardrails | Significado de negocio (invariantes) | Apos saida | `ErrBlockedByGuardrail` (sem retry) |

A validacao de schema checa a **forma**; guardrails checam o **significado**.
Use ambos para maxima seguranca.

## Streaming (deltas do LLM)

Registre um `StreamFunc` com `WithStream` para receber deltas de texto da
resposta final nos caminhos sem tools. Tasks concorrentes podem chamar o
callback em paralelo — DEVE ser concurrency-safe. Chunks carregam `Task` e
`Agent` para demux. Panics são recuperados. Veja [llms.md](llms.md#streaming).

## Eventos de lifecycle (`WithEvents`)

Registre um `EventFunc` com `WithEvents` para registros de lifecycle só com
metadados (`CrewEvent`): kickoff, task/stage/wave, `llm_call_*`,
`react_iteration`, `structured_repair`, `loop_phase`, `guardrail_blocked`,
`hook_blocked` (veja [Hooks de execução](hooks.md#bloqueando)).
Runs de Flow emitem `flow_started` / `flow_step_*` / `flow_completed` via
`Flow.WithEvents` (mesmo tipo `CrewEvent`, só metadados), mais
`flow_checkpointed` / `flow_resumed` / `flow_paused` com um store (veja
[Flows](flows.md#eventos)).

Toda chamada ao modelo feita pela crew emite um par `llm_call_started` /
`llm_call_completed`. `Attrs["purpose"]` diz qual é: `react`, `answer`,
`tools` (tool calling nativo), `gather` / `structured` (saída estruturada),
`plan` / `evaluate` / `rewrite` (loop agêntico) ou `manager` (delegação
hierárquica); `Attrs["model"]` e as chaves de uso de tokens vêm junto. O
mesmo valor é o `ModelCall.Purpose` dos [hooks de execução](hooks.md#purpose)
(constantes `crewai.PurposeReact`, …).

```go
crew.WithEvents(func(ev crewai.CrewEvent) {
    fmt.Println(ev.Type, ev.Task, ev.KickoffID)
})
```

- Funciona junto com `WithProgress` (dual-emit dos eventos no formato Progress).
- **Sem corpos de prompt** por padrão. Texto de stream fica em `WithStream`.
- Veja `examples/events`.

## Observabilidade de progresso

`Kickoff` e uma caixa-preta ate retornar. Para expor eventos em tempo
real a um frontend (ex.: via SSE), defina um callback de progresso com
`WithProgress`:

```go
crew := crewai.NewCrew(agentes, tarefas).
    WithProgress(func(p crewai.Progress) {
        // p carrega: Stage, Task, Agent, Event, Tool, Duration, Err
        // Event e um de: "stage_started", "stage_completed",
        //                "task_started",  "task_completed",
        //                "tool_invoked"
        w.Header().Set("Content-Type", "text/event-stream")
        fmt.Fprintf(w, "data: %s %s %s\n\n", p.Event, p.Task, p.Tool)
    })
```

O callback e invocado de multiplas goroutines quando estagios rodam em
paralelo — deve ser thread-safe, como um `slog.Handler`. Um panic
dentro do callback e recuperado e logado via `slog.Default()`; o
`Kickoff` roda ate o fim independentemente.

Eventos de progresso nunca contem corpo de prompt, saida do LLM nem
input de ferramenta — apenas metadados. Erros de falha de tarefa em
`task_completed` passam por `redactError` antes do callback (tokens
longos e credenciais Bearer sao mascarados). Se precisar expor
inputs ou saidas de ferramentas, logue explicitamente com as partes
sensiveis mascaradas.
