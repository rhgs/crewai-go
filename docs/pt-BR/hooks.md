# Hooks de execução

> **Languages:** [English](../hooks.md) · **Português** (atual)

Os hooks de execução interceptam toda chamada ao modelo e toda chamada de
tool que uma crew faz. Um hook pode **observar** a chamada, **editá-la** ou
**bloqueá-la**. Use hooks para exigir aprovação humana antes de uma tool,
tirar segredos dos prompts, filtrar o que o modelo pode ver ou limpar uma
resposta antes de ela chegar à saída da tarefa.

Os hooks rodam antes de um efeito colateral acontecer. Os guardrails
(`Crew.Guardrails`, `Task.Guardrail`) checam a saída final, depois que tudo
rodou. Os dois trabalham juntos.

Disponível desde a **v1.3.0**. Exemplo executável:
[`examples/hooks`](../../examples/hooks) (offline).

## Os quatro pontos

```go
type Hooks struct {
    BeforeModelCall ModelHook // func(ctx, *ModelCall) error
    AfterModelCall  ModelHook
    BeforeToolCall  ToolHook  // func(ctx, *ToolInvocation) error
    AfterToolCall   ToolHook
}
```

Campos nil são ignorados. Um hook devolve `nil` para deixar a chamada
seguir, ou um erro para bloqueá-la.

| Ponto | Vê | Pode editar | Um erro… |
|---|---|---|---|
| `BeforeModelCall` | `Agent`, `Task`, `Model`, `Purpose`, `Iteration`, `DelegatedBy`, `Messages`, `Tools` | `Messages`, `Tools` | bloqueia a chamada: o LLM não é chamado e a chamada falha |
| `AfterModelCall` | o mesmo, mais `Response` ou `ToolResponse`, `Err`, `Blocked` | `Response`, `ToolResponse` | faz a chamada falhar |
| `BeforeToolCall` | `Agent`, `Task`, `Tool`, `CallID`, `Native`, `Iteration`, `DelegatedBy`, `Input` | `Input` | bloqueia a chamada: a tool não roda e o modelo é avisado do bloqueio |
| `AfterToolCall` | o mesmo, mais `Output`, `Facts`, `Err`, `Blocked` | `Output`, `Facts` | retém o resultado: o modelo recebe a mensagem de bloqueio no lugar |

Os hooks cobrem todos os pontos de chamada: o loop ReAct, a resposta sem
tools (com ou sem streaming), o tool calling nativo, a saída estruturada
(gather e captura), o loop agêntico (plan, evaluate, rewrite) e o gerente
hierárquico. Toda tool que o modelo pode rodar passa pelos hooks de tool,
inclusive `delegate_to_coworker`, `recall_memory` / `remember`, tools MCP e
o pacote `tools`. Chamadas que o núcleo rejeita antes de a tool rodar (nome
de tool inexistente, ou argumentos nativos do modelo que falham nas
checagens de tamanho ou profundidade) não chegam aos hooks de tool.

Os campos descritivos (`Agent`, `Task`, `Model`, `Purpose`, `Iteration`,
`DelegatedBy`, `Tool`, `CallID`, `Native`) são só leitura: edições neles são
descartadas depois de cada hook. `DelegatedBy` lista os papéis que delegaram
para o `Agent` via `delegate_to_coworker`, do mais externo para o mais
interno.

### Purpose

`ModelCall.Purpose` diz para que serve a chamada, então um hook pode pular
as que não interessam:

| Constante | Valor | Chamada |
|---|---|---|
| `PurposeReact` | `react` | turno do loop ReAct (tools em texto) |
| `PurposeAnswer` | `answer` | resposta sem tools (pode usar streaming) |
| `PurposeTools` | `tools` | turno de tool calling nativo |
| `PurposeGather` | `gather` | saída estruturada: fase de gather com tools |
| `PurposeStructured` | `structured` | saída estruturada: captura ou reparo do JSON |
| `PurposePlan` | `plan` | loop agêntico: plano |
| `PurposeEvaluate` | `evaluate` | loop agêntico: avaliação e seu reparo |
| `PurposeRewrite` | `rewrite` | loop agêntico: refinamento só de reescrita |
| `PurposeManager` | `manager` | gerente hierárquico escolhendo um agente |

O mesmo valor é o atributo `purpose` dos eventos `llm_call_*`.

`Iteration` é a iteração do loop em `react`, `tools` e `gather`, a tentativa
de reparo em `structured` e a rodada de refinamento em `evaluate` e
`rewrite`. É 0 em `plan`, `answer` e `manager`.

## Anexando hooks

Por crew:

```go
crew.WithHooks(redact, approval) // rodam nesta ordem
```

Por contexto, para toda crew iniciada com esse ctx (inclusive crews dentro
de passos de `Flow`):

```go
ctx = crewai.ContextWithHooks(ctx, auditHooks)
out, err := crew.Kickoff(ctx, nil)
```

### Ordem

Os hooks se aninham como uma cebola. Os hooks do contexto são a camada de
fora; os hooks da crew são anexados no `Kickoff`, por dentro deles.

- **Pontos before** rodam de fora para dentro: hooks do contexto, depois os
  hooks da crew na ordem passada ao `WithHooks`.
- **Pontos after** rodam de dentro para fora: o inverso.

Com `ContextWithHooks(ctx, A)` e `crew.WithHooks(B, C)`:

```text
BeforeModelCall: A → B → C → modelo → AfterModelCall: C → B → A
```

O primeiro hook before que devolve erro interrompe a cadeia; os hooks
seguintes não rodam.

## Editando

```go
redact := crewai.Hooks{
    BeforeModelCall: func(_ context.Context, c *crewai.ModelCall) error {
        for i, m := range c.Messages {
            c.Messages[i].Content = strings.ReplaceAll(m.Content, apiKey, "[secret]")
        }
        return nil
    },
}
```

- **`Messages` é uma cópia.** As edições valem só para esta chamada e nunca
  vazam para a conversa do agente. A cópia é rasa: troque a `Message` em vez
  de mexer no slice `ToolCalls` dela.
- **Filtrar `Tools`** vale de verdade nos dois modos de tool. Em chamadas
  nativas, `Tools` são as specs enviadas ao provider; em turnos ReAct, elas
  descrevem as tools listadas no prompt de sistema. Uma tool tirada de
  `ModelCall.Tools` não roda naquele turno nem se o modelo chamá-la; o modelo
  é avisado de que a tool não existe. No ReAct o prompt de sistema continua
  citando a tool, a menos que o hook também edite `Messages`. Tirar o
  `emit_result` de uma captura estruturada por tool-call bloqueia a chamada.
- **`ToolResponse`** (tool calling nativo) pode ser editado, inclusive os
  `ToolCalls`. Cada chamada ainda passa pelas checagens de argumentos antes
  de uma tool rodar. Pôr nil faz a chamada falhar.
- **`Input` editado** em chamadas nativas é checado de novo contra
  `MaxToolArgsBytes` e `MaxToolArgsDepth`. Se falhar, o modelo recebe
  `Error: …` e `ToolTrace.Failed` fica marcado.
- **`Output` editado** é truncado de novo em `MaxToolOutputBytes`.
- **`Facts`** (hooks after) são os facts de `FactSource` de uma chamada que
  deu certo. Eles vêm do resultado cru da tool, então um hook que limpa o
  `Output` deve filtrar os `Facts` também.
- **`ToolTrace`** (só no tool calling nativo) registra a entrada com que a
  tool rodou, depois de qualquer edição de hook; um hook que redige a entrada
  redige o trace também.

## Bloqueando

Devolva um erro para bloquear. `Block` dá um motivo ao modelo e marca a
política:

```go
noWrites := crewai.ForTools([]string{"write_file"}, crewai.Hooks{
    BeforeToolCall: func(context.Context, *crewai.ToolInvocation) error {
        return crewai.Block("writing files is disabled", "policy")
    },
})
```

O que acontece depois depende do ponto:

| Bloqueado | Resultado |
|---|---|
| Chamada de tool (before) | A tool não roda. O modelo recebe `Tool "write_file" blocked: writing files is disabled` e a execução continua. `ToolTrace.Blocked` fica marcado. |
| Resultado da tool (after) | A tool rodou, mas o modelo recebe a mensagem de bloqueio no lugar do resultado. Os facts dessa chamada são descartados. |
| Chamada ao modelo (before ou after) | A chamada falha. O `Kickoff` devolve um erro que casa com `errors.Is(err, crewai.ErrBlocked)`. |
| Chamada do gerente hierárquico | O `Kickoff` falha. Ele **não** cai no primeiro agente (outros erros do gerente continuam caindo). |
| Qualquer chamada dentro de um coworker delegado | O `Kickoff` falha com `ErrBlocked`; o modelo do agente que delegou nunca vê o motivo. De forma geral, uma tool cujo `Call` devolve um erro que casa com `ErrBlocked` interrompe a execução. |

Todo bloqueio emite um evento `hook_blocked` (`WithEvents`) com `Agent`,
`Task`, `Tool` e os atributos `point` (`before_model_call`,
`after_model_call`, `before_tool_call`, `after_tool_call`), `reason`
(redigido) e `source`. Quando o hook devolveu um erro comum, o `Err` do
evento o traz, redigido. Uma chamada de tool bloqueada não emite o evento de
progresso `tool_invoked`.

```go
var be *crewai.BlockedError
if errors.As(err, &be) {
    log.Printf("bloqueado por %s: %s", be.Source, be.Reason)
}
```

### Fail-closed

Os hooks são fail-closed: **qualquer** erro bloqueia, não só um
`*BlockedError`.

- Um erro comum é embrulhado num `*BlockedError` com
  `Reason: "blocked by policy"` e `Err` igual ao original, então `errors.Is`
  ainda o encontra. O modelo só vê o motivo genérico: texto de erro costuma
  ter detalhes internos (hosts, caminhos). O erro do `Kickoff` e o evento
  trazem o original.
- Um `*BlockedError` nil tipado (um erro comum em Go) também bloqueia, com
  `Source: "nil-error"`.
- Um panic num hook, ou no método `Error` do erro dele, é recuperado e
  bloqueia com `Source: "panic"` e `Reason: "hook panicked"`.

Use `Block` quando o modelo deve ver um motivo específico.

É o oposto do CrewAI Python, de propósito: um hook de aprovação cujo backend
caiu não pode aprovar.

### Os hooks after sempre rodam

Os hooks after rodam em toda chamada que chegou ao ponto before, inclusive
as que falharam ou foram bloqueadas. `Err` traz o erro (ou o erro de
bloqueio) e `Blocked` diz que um hook before bloqueou a chamada.

- Numa chamada já bloqueada, os erros devolvidos pelos hooks after são
  ignorados.
- Numa chamada ao modelo que falhou, os erros dos hooks after também são
  ignorados, para o caller ainda receber o erro real (`context.Canceled`,
  erros do provider).
- Numa chamada de tool que falhou, um erro de hook after troca o texto de
  erro que o modelo veria pela mensagem de bloqueio.

## Helpers

### ForTools e ForAgents

```go
crewai.ForTools([]string{"http_fetch", "write_file"}, h) // os pontos de tool só disparam para estas tools
crewai.ForAgents([]string{"Researcher"}, h)             // todos os pontos só disparam para este papel
```

`ForTools` restringe só os pontos de tool; os pontos de modelo de `h` voltam
inalterados. `ForAgents` casa com chamadas feitas por um agente da lista **ou
em nome dele**: uma chamada casa quando o `Agent` ou algum papel em
`DelegatedBy` está na lista, então um agente listado não escapa do hook
delegando para um coworker. Uma lista vazia não casa com nada.

Os nomes casam exatamente. Os nomes das tools MCP vêm do servidor e podem
mudar; para conjuntos de tools não confiáveis, prefira
`RequireApproval(nil, …)` (toda tool) com exceções explícitas no aprovador.

### RequireApproval

```go
approval := crewai.RequireApproval([]string{"http_fetch"},
    func(ctx context.Context, t *crewai.ToolInvocation) (bool, error) {
        return askOperator(ctx, t.Agent, t.Tool, t.Input) // stdin, chat, fila…
    })
crew.WithHooks(approval)
```

- A tool só roda se a `ApproveFunc` devolver `true`. Se devolver `false`, o
  modelo recebe `Tool "http_fetch" blocked: not approved` e a execução
  continua.
- Um erro, uma `ApproveFunc` nil e um ctx cancelado bloqueiam (fail-closed).
  O `Source` do bloqueio é `crewai.ApprovalSource` (`"approval"`).
- Uma lista de tools nil ou vazia exige aprovação para **toda** tool.
- O aprovador pode esperar uma pessoa, mas precisa respeitar o `ctx`:
  cancelar o Kickoff o cancela.
- Mostre ao aprovador os argumentos que a tool vai receber. Em chamadas
  nativas, decodifique `t.Input` e exiba o valor parseado (JSON com chaves
  duplicadas fica com a última; caracteres de controle podem esconder
  texto).
- `ToolTrace.Duration` e as durações de progresso incluem a espera pela
  aprovação.
- Um aprovador que retorna um `*BlockedError` (`crewai.Block`) bloqueia
  com o próprio motivo.

### Pausar em vez de bloquear

Um hook também pode retornar `crewai.Pause(key, reason)`: uma **pausa**
não é um bloqueio. A chamada não roda, nenhum evento `hook_blocked` é
emitido, nada é mostrado ao modelo e o Kickoff para com um `*PausedError`
(`errors.Is(err, crewai.ErrPaused)`, não `ErrBlocked`), também quando a
pausa vem de um coworker delegado ou do gerente hierárquico. Dentro de um
passo de Flow, o flow salva um checkpoint `paused` e o `Flow.Resume`
continua com a decisão. O `crewai.PausingApproval` é o aprovador pronto
para isso: veja [Flows: pausa e aprovação](flows.md#pausa-e-aprovação).

| | Bloqueio | Pausa |
|---|---|---|
| Retorno | `crewai.Block` ou qualquer erro | `crewai.Pause` |
| Chamada de tool | O modelo vê o motivo e a execução continua | O Kickoff para |
| Chamada de modelo | O Kickoff falha com `ErrBlocked` | O Kickoff para com `ErrPaused` |
| Evento | `hook_blocked` | `flow_paused` (num flow) |

## Streaming

Os hooks before rodam antes de o stream começar. Os hooks after veem o texto
completo quando o stream termina. Se um hook after muda `Response`, a saída
da tarefa usa o texto novo, mas os deltas já enviados ao `WithStream` não
podem ser recolhidos. Para limpar o texto do stream, filtre também na
`StreamFunc`.

## Concorrência

Os hooks são chamados na goroutine da chamada que interceptam. Waves Async e
stages paralelos os chamam em paralelo, então **os hooks precisam ser
seguros para uso concorrente**. `RequireApproval` não serializa aprovações;
faça isso na `ApproveFunc` se o seu canal de aprovação precisar. Veja
[Concorrência](concurrency.md).

## Notas de segurança

- Hooks são código confiável da aplicação. Eles veem prompts e entradas de
  tool completos; não os registre em log sem redigir.
- Edições dos hooks nunca driblam as checagens existentes: a entrada nativa
  editada é validada de novo, a saída editada é truncada de novo, e as
  checagens de SSRF do `HTTPFetch` e o jail de arquivos ficam dentro das
  tools, então continuam rodando.
- O `reason` dos eventos `hook_blocked` é redigido, porque pode citar a
  entrada da tool. O modelo vê o motivo como foi escrito.

## Custo

Sem hooks anexados, cada chamada ao modelo ou a uma tool custa uma busca no
contexto e no máximo uma alocação pequena a mais que antes.
`BenchmarkKickoffNoHooks` / `BenchmarkKickoffWithHooks` medem um Kickoff
inteiro.

## Fora do escopo

- Hooks em volta de um `Kickoff` inteiro ou de um passo de `Flow`: em Go o
  código em volta dessas chamadas é seu. Os eventos já as reportam.
- Um registro global de hooks: os hooks valem para uma crew ou um contexto.
- Hooks em crews declarativas (`LoadCrew`): configure no `*Crew` construído.

Notas de design: [`Plan/PLAN.hooks.pt-BR.md`](../../Plan/PLAN.hooks.pt-BR.md).
