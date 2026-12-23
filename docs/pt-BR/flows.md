# Flows

> **Languages:** [English](../flows.md) · **Português** (atual)

Um **Flow** é um workflow event-driven sobre estado tipado `S`. **Não**
substitui Sequential / Hierarchical / Staged / waves Async — isso continua no
`Crew`. Um step pode chamar `crew.Kickoff` (composição, não aninhamento).

## Builder

```go
type MyState struct {
    mu    sync.Mutex
    Notes []string
    Route string
}

f := crewai.NewFlow[MyState]().
    Start("bootstrap", stepBootstrap).
    Listen("research", stepResearch, "bootstrap").
    Listen("news", stepNews, "bootstrap").
    Router("choose", stepChoose, "research", "news").
    Listen("write", stepWrite, "choose")

res, err := f.Run(ctx, MyState{})
```

- `Start(name, fn)` — listen zero-dep (D-F4). `Start` **com** deps é erro.
- `Listen(name, fn, deps...)` — corre depois de **todos** os deps (D-F10). Sem deps ⇒ também é start.
- `Router(name, fn, deps...)` — devolve nomes exatos dos próximos steps (D-F6). Nome desconhecido falha.

Assinatura de step: `func(ctx context.Context, state *S) error`.
Assinatura de router: `func(ctx context.Context, state *S) ([]string, error)`.

## Contratos

| Tópico | Regra |
|---|---|
| Lock de estado | A lib **não** trava `S`. Steps paralelos compartilham `*S`; o app dono do sync (D-F5). |
| Join paralelo | Steps prontos da mesma barreira correm juntos; traces fazem fold por **ordem de registro** (D-F12). |
| Fail-fast | Default: o primeiro erro aborta na **próxima barreira** (D-F11). `WithFlowContinueOnError` grava `FlowResult.Errors` e pula dependentes (D-F8). |
| Cancel | `ctx` é checado na próxima barreira — steps em voo não são hard-killed (D-F11). |
| Single-flight | `Run` concorrente no mesmo `*Flow` devolve `ErrFlowRunning` (D-F9). |
| Ciclos | Detectados antes de qualquer step (`ErrFlowCycle`). |
| Eventos | `flow_started`, `flow_step_started`, `flow_step_completed`, `flow_completed` e, com store, `flow_checkpointed` / `flow_resumed` — só metadados (D-F7 / D-C4). |
| Persistência | Opcional: `WithStore` faz checkpoint em toda barreira; `Resume` continua uma execução (D-P1–D-P12). Veja abaixo. |

`FlowResult.Steps` é o trace do fold da barreira (ordem de registro,
incluindo branches skipped do router). `FlowResult.Errors` só preenche com
`WithFlowContinueOnError`.

## Checkpoints e retomada

Disponível desde a **v1.4.0**.


Anexe um `FlowStore` e o flow salva um **checkpoint** em toda barreira: o
estado, o status de cada passo, as seleções dos routers, os traces, os
erros redigidos e o uso de tokens. Se o processo cai, é reimplantado, ou a
execução é cancelada ou falha, o `Resume` continua do último checkpoint em
vez de recomeçar.

```go
store, err := crewai.OpenFileFlowStore("/var/lib/myapp/flows", crewai.WithFlowKeep(50))
if err != nil { ... }
f := crewai.NewFlow[MyState]().WithStore(store).
    Start("research", stepResearch).
    Listen("write", stepWrite, "research")

res, err := f.Run(ctx, MyState{})
// Depois, talvez em outro processo, com os mesmos passos registrados:
res, err = f.Resume(ctx, res.RunID)
```

- **Quando:** um checkpoint do estado inicial, um depois de cada barreira
  e um final com o status da execução: `completed`, `failed` (erro
  fail-fast) ou `interrupted` (ctx cancelado). Uma execução cujo último
  checkpoint ainda está `running` caiu. `FlowResult.RunID` identifica a
  execução e `FlowResult.Seq` é o último checkpoint dela.
- **O que retoma:** passos que terminaram não rodam de novo. Passos
  pendentes, em andamento no crash, que falharam ou foram pulados rodam de
  novo. As seleções dos routers são mantidas, e o `FlowResult.Usage`
  inclui o uso registrado antes da retomada. O `FlowResult.Duration` cobre
  só a parte retomada.
- **O que é recusado:** o `Resume` devolve `ErrFlowNoStore` sem store, um
  erro que casa com `ErrFlowNotFound` para uma execução desconhecida,
  `ErrFlowMismatch` quando o grafo de passos mudou (nomes, tipos, marcas de
  início, deps ou a ordem deles) e `ErrFlowCompleted` para uma execução
  concluída. Mudar o que um passo *faz* é permitido; migrar estado antigo é
  responsabilidade do app.
- **Fail-closed:** se um checkpoint não pode ser salvo, a execução falha
  com um erro que casa com `ErrFlowStore`, mesmo com
  `WithFlowContinueOnError`; um erro de passo ou de ctx da mesma execução
  vai junto, então `errors.Is` ainda acha os dois. Um estado que não pode
  ser codificado faz a execução falhar antes de qualquer passo rodar. Os
  salvamentos ignoram o cancelamento do ctx da execução, para que uma
  execução interrompida ainda registre onde parou, mas cada salvamento
  tem o limite de `FlowSaveTimeout` (30 s): um store que trava não impede
  o `Run` ou o `Resume` de voltar.

### Codificação do estado

O estado é salvo com `encoding/json` e decodificado num `S` novo na
retomada. Só os campos exportados sobrevivem; os não exportados (inclusive
um `sync.Mutex`) começam no valor zero, o que serve para um mutex. Canais,
funções e ciclos não podem ser codificados. Mantenha credenciais fora de
`S`: os checkpoints são guardados como estão.

### Passos idempotentes

Um passo interrompido por um crash, ou cuja barreira nunca foi salva,
**roda de novo** na retomada: a execução é pelo menos uma vez. Dois
processos retomando a mesma execução ao mesmo tempo também rodam passos
até um deles não conseguir salvar (`ErrFlowConflict`). Escreva os passos
de modo que rodar duas vezes seja seguro: confira o estado antes de agir,
use chaves de idempotência em chamadas externas, ou registre o efeito em
`S` e pule-o quando já estiver lá.

### Stores

| Store | Uso |
|---|---|
| `NewMemoryFlowStore()` | Testes, e execuções que só precisam sobreviver a um cancelamento dentro de um processo. Cresce sem limite. |
| `OpenFileFlowStore(dir, opts...)` | Durável, só stdlib. `{dir}/{runID}/0000000001.json`, um arquivo por checkpoint. |
| Seu próprio `FlowStore` | SQL, Redis, object storage, criptografia. Implemente `Save` / `Load` / `History`. |

Detalhes do `FileFlowStore`:

- Cada checkpoint é escrito num arquivo temporário, gravado em disco e
  publicado com um hard link que falha se o nome já existe. Leitores nunca
  veem um arquivo pela metade, e dois processos compartilhando o diretório
  não conseguem salvar o mesmo checkpoint. O sistema de arquivos precisa
  suportar hard links.
- Diretórios novos são criados com 0700 e arquivos com 0600; um diretório
  existente mantém o modo dele. Os run IDs são limitados a
  `[A-Za-z0-9_-]`.
- Arquivos temporários deixados por um escritor que morreu antes de
  publicar são apagados pelo próximo salvamento quando têm mais de uma
  hora.
- As mensagens de erro mostram caminhos relativos ao diretório do store.
- `WithFlowKeep(n)` mantém os últimos `n` checkpoints de cada execução.
  `WithFlowMaxCheckpointBytes(n)` (padrão 8 MiB) limita um checkpoint, ao
  salvar e antes de decodificar ao carregar.
- `WithFlowReadOnly()` abre um store existente só para leitura; veja
  [Inspecionando execuções](#inspecionando-execuções).

Um store próprio precisa fazer o `Save` falhar com um erro que case com
`ErrFlowConflict` a menos que o `Seq` do checkpoint seja exatamente o
último salvo mais um: é essa checagem que impede dois escritores de se
intercalarem.

### Histórico

```go
page, err := store.History(ctx, runID, 0, 50) // checkpoints depois do seq 0, do mais antigo
cp, err := store.Load(ctx, runID, 3)          // um checkpoint; seq <= 0 é o último
```

O histórico é só leitura e paginado por `Seq` (limite padrão 50, máximo
500).

### Comparando checkpoints

O `CompareFlowCheckpoints` mostra o que mudou entre dois checkpoints de uma
execução: o status da execução, o estado, os status dos passos e o uso
gasto no intervalo. O `CompareFlowState` compara dois estados JSON
diretamente.

```go
paused, _ := store.Load(ctx, runID, 3)
latest, _ := store.Load(ctx, runID, 0)
d, err := crewai.CompareFlowCheckpoints(paused, latest)
for _, c := range d.State {
    fmt.Println(c.Kind, c.Path, string(c.Before), "->", string(c.After))
}
// changed /status "draft" -> "approved"
// added /reviewer  -> "qa"
```

- Objetos são comparados chave a chave; arrays e escalares como um valor
  só, então uma mudança dentro de uma lista mostra a lista inteira (como o
  `compare_flow_states` do CrewAI Python).
- O `Path` é um JSON Pointer (RFC 6901): `/draft/title`, com `~0` para `~`
  e `~1` para `/` dentro das chaves. As mudanças saem ordenadas por path.
- Números comparam pelo valor: `1`, `1.0` e `1e0` são iguais.
- Estados iguais não geram mudanças. JSON inválido e aninhamento além de
  `MaxFlowStateDepth` (64) são erros; checkpoints de execuções diferentes
  retornam um erro que casa com `ErrFlowMismatch`. O `GraphChanged` vem
  marcado quando as impressões digitais do grafo de passos diferem.

Disponível desde a **v1.5.0**.

### Inspecionando execuções

O `cmd/crewai-flow` lê um `FileFlowStore` pelo terminal. Ele abre o store
só para leitura: nunca cria, escreve nem apaga nada, então pode ser
apontado para um diretório em que um flow está escrevendo.

```sh
go install github.com/rhgs/crewai-go/cmd/crewai-flow@latest

crewai-flow runs   DIR [-after RUNID] [-limit N] [-json]
crewai-flow states DIR RUNID [-after SEQ] [-limit N] [-json]
crewai-flow state  DIR RUNID [SEQ] [-json] [-redact]   # sem SEQ = o último
crewai-flow diff   DIR RUNID FROM TO [-json] [-redact]
```

Saída para o `examples/flow_approval` rodado com `FLOW_DIR=/tmp/flows`:

```text
$ crewai-flow states /tmp/flows 18ef7edcc0910949a0fc2b6af1de3b12
1	2026-12-23T14:58:48Z	running	0/2 steps done
2	2026-12-23T14:58:48Z	running	1/2 steps done
3	2026-12-23T14:58:48Z	paused	1/2 steps done, 1 paused
4	2026-12-23T14:58:48Z	running	2/2 steps done
5	2026-12-23T14:58:48Z	completed	2/2 steps done

$ crewai-flow diff /tmp/flows 18ef7edcc0910949a0fc2b6af1de3b12 3 5
Run: 18ef7edcc0910949a0fc2b6af1de3b12  from seq 3 (paused) to seq 5 (completed)
~ /result: "" -> "published: v1.4.0: flow checkpoints, resume and pause"
steps: release pending -> done
usage: +0 tokens in +0 requests
```

`+` marca uma chave adicionada, `-` uma removida e `~` um valor alterado.
O `-json` imprime `[]string`, um resumo por checkpoint, um
`FlowCheckpoint` ou um `FlowCheckpointDiff`. O código de saída é 1 em erro
e 2 em erro de uso.

- **Segredos.** Os checkpoints guardam o estado como foi salvo, e a CLI o
  imprime. O `-redact` mascara valores com cara de token (chaves de API,
  bearer tokens, parâmetros secretos de query) com o
  `RedactFlowCheckpoint`; é best-effort, não uma barreira de
  confidencialidade.
- **Segurança do terminal.** A saída em texto escapa caracteres de
  controle e de direção bidirecional (`\x1b`, `\u202e`, ...), então um
  valor do estado não consegue mover o cursor nem reordenar o que o
  terminal mostra. O `-json` também os escapa.

As mesmas peças em Go:

```go
store, err := crewai.OpenFileFlowStore(dir, crewai.WithFlowReadOnly())
ids, err := store.Runs(ctx, "", 50)            // IDs ordenados; passe o último como after para a próxima página
cp, err := store.Load(ctx, ids[0], 0)
safe, err := crewai.RedactFlowCheckpoint(cp)   // cópia com texto de cara de token mascarado
```

- `WithFlowReadOnly()`: o diretório precisa existir; o `Save` falha com um
  erro que casa com `ErrFlowStore`; arquivos temporários antigos ficam
  onde estão.
- `Runs` lista os diretórios cujo nome é um run ID válido (arquivos e
  links simbólicos são ignorados), 50 por padrão e 500 no máximo. É um
  método do `FileFlowStore`, fora da interface `FlowStore`.

### Eventos

O `flow_checkpointed` segue cada checkpoint salvo (attrs `seq`, `status`).
Uma execução retomada emite `flow_started` e depois `flow_resumed` (attrs
`seq`, `status` do checkpoint de onde retomou), com o mesmo `KickoffID` da
execução original.

### Pausa e aprovação

Um passo, um hook ou um aprovador pode parar a execução para esperar uma
decisão sem deixar uma goroutine bloqueada: retorne
`crewai.Pause(key, reason)`. O flow termina a onda, salva um checkpoint
com status `paused` e retorna um `*PausedError`
(`errors.Is(err, crewai.ErrPaused)`) com o que está esperando; o
`FlowResult.Paused` traz a mesma lista. Passe as decisões ao `Resume`,
talvez horas depois e em outro processo:

```go
f := crewai.NewFlow[Doc]().WithStore(store).
    Start("draft", draft).
    Listen("approve", func(ctx context.Context, s *Doc) error {
        fb, ok := crewai.FlowFeedbackFor(ctx, "publish")
        if !ok {
            return crewai.Pause("publish", "publicar este rascunho?")
        }
        if !fb.Approved {
            return fmt.Errorf("rejeitado: %s", fb.Reason)
        }
        s.Approved = true
        return nil
    }, "draft")

res, err := f.Run(ctx, Doc{})
if errors.Is(err, crewai.ErrPaused) {
    save(res.RunID, res.Paused) // mostre as pausas a uma pessoa
}
// depois:
res, err = f.Resume(ctx, runID, crewai.FlowFeedback{Key: "publish", Approved: true})
```

- **O passo pausado roda de novo desde o início** na retomada, com o
  feedback no ctx (`FlowFeedbackFor`). O que ele escreveu no estado antes
  de pausar fica, então pause antes de mudar o estado. Os outros passos da
  mesma onda mantêm seus resultados.
- **Toda pausa aberta precisa de feedback.** Sem ele, o `Resume` retorna
  um `*PausedError` com as pausas ainda abertas, sem rodar nem salvar
  nada; feedback para outras chaves é ignorado. O feedback fica nos
  checkpoints pelo resto da execução, então um passo que pergunta duas
  vezes recebe de novo a primeira resposta.
- **Chaves** precisam ser estáveis: a mesma pergunta precisa ter a mesma
  chave quando o passo roda de novo. Uma pausa sem chave faz o passo
  falhar. Uma falha na mesma onda vence a pausa: a execução fica `failed`.
- `WithFlowContinueOnError` não esconde uma pausa. Sem store a execução
  pausa mesmo assim, mas não há de onde retomar: o erro também casa com
  `ErrFlowNoStore`.

**Aprovação de tool dentro de uma crew.** `crewai.PausingApproval` é um
`ApproveFunc` para o `RequireApproval` que pausa em vez de esperar:

```go
crew.WithHooks(crewai.RequireApproval([]string{"publish"},
    crewai.PausingApproval(func(t *crewai.ToolInvocation) string {
        return "publicar " + t.Input + "?"
    })))
```

Sem feedback a tool não roda, o modelo não é chamado de novo e o Kickoff
para com o `*PausedError`; num passo de flow, retorne esse erro e o flow
pausa. O `FlowPause.Detail` traz a entrada da tool, para o aprovador.
Monte a crew dentro do passo: na retomada ela roda de novo desde o início
(as tarefas antes da chamada também), e quando o modelo pede a mesma
chamada (mesmo agente, tarefa, tool e entrada) a decisão é encontrada pela
chave. Aprovada, a tool roda; negada, o modelo vê
`Tool "publish" blocked: not approved: <motivo>` e continua. Uma decisão
vale para **uma chamada**: se o agente faz a mesma chamada de novo na
mesma execução do passo, ela pausa de novo com uma chave nova
(`<chave>#2`). Um flow rodado dentro de um passo não vê o feedback do pai.

`flow_paused` reporta cada pausa (Task é o passo; attrs `key` e o
`reason` redigido, nunca o detail), e o `flow_completed` leva
`status: paused`.

Demos offline: `examples/flows_research`, `examples/flow_resume`,
`examples/flow_approval`.
