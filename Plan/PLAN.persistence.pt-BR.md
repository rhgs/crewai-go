# Plano — Persistência de Flow, checkpoints e pausa/retomada

> **Idiomas:** [English](PLAN.persistence.md) · **Português** (atual)

> **Status:** **Em andamento** — alvo **v1.4.0**. PR 1 checkpoints + `Resume` #73 (mergeado), PR 2 `FileFlowStore` #74 com docs e `examples/flow_resume` (mergeado); PR 3 `Pause` / `PausingApproval` com docs e `examples/flow_approval` aberto; PR 4 release a seguir.
> **Decisões:** D-P1–D-P12 **confirmadas** (2026-12-12, §9).
> **Relacionados:** `flow.go` (`Flow[S]`, ondas e barreiras), `filestore.go` (store JSONL, 0600/0700, lock), `internal/pathjail` (jail de diretório), `hooks.go` (`RequireApproval`, `ApproveFunc`, fail-closed), `invoke.go` (`toolRun.Abort`, como um erro interrompe um Kickoff), `usage.go` (`UsageCollector`), `event.go` (`KickoffID`, eventos).
> **Referência upstream:** CrewAI Python 1.15.46–1.15.51 (lido em 2026-12-11): `Flow.install_persistence` (backend ligado depois), pausa para aprovação antes de tools listadas (exige armazenamento persistente do flow), "approval stand-in" com motivo ao retomar, histórico de estado paginado e só leitura em SQLite, busca de estado histórico por id de linha, retenção com prune de checkpoints.
> **Restrições:** zero dependências externas (nada de driver SQLite no núcleo); **a v1.x é aditiva** — nenhuma mudança em `Flow`, `FlowStep`, `FlowRouter`, `LLM`, `Tool` ou qualquer assinatura exportada. Gates de qualidade: cobertura ≥ 90% nos pacotes tocados, sem race, docs EN + pt-BR, CHANGELOG.

---

## 0. Por quê

| Necessidade | Hoje (v1.3.0) | Lacuna |
|---|---|---|
| **Aprovações demoradas** | O `RequireApproval` precisa responder enquanto o `Kickoff` roda. Uma pessoa que responde em uma hora mantém viva uma goroutine, um ctx e a conversa com o LLM. | Não dá para parar, persistir e retomar depois. |
| **Segurança contra crash / deploy** | Um `Flow` que cai no passo 7 de 10 recomeça do passo 1 e paga de novo cada chamada ao LLM. | Sem checkpoint. |
| **Auditoria** | `FlowResult.Steps` só existe em memória, depois da execução. | Sem histórico do estado entre os passos. |
| **Paridade** | O CrewAI Python persiste flows (SQLite), pausa antes de tools que exigem aprovação e retoma com um motivo. | A maior lacuna que sobrou depois dos hooks. |

---

## 1. Linha de base (o código na v1.3.0)

- `Flow[S].Run(ctx, initial S)` roda **ondas**: cada passo pronto roda na própria goroutine, e uma **barreira** junta os resultados na ordem de registro (`foldWave`). O estado é um único `S` compartilhado por ponteiro; a biblioteca nunca o trava (D-F5).
- Entre barreiras, a execução inteira é descrita por: `state S`, `status []flowStatus` (pending/done/failed/skipped), `routerSel []map[string]bool`, `traces []FlowStepTrace`, `errs map[string]error` e o total do `UsageCollector`. É tudo o que um checkpoint precisa guardar.
- O cancelamento do ctx é checado na barreira seguinte (D-F11); passos em andamento terminam.
- Um `Run` por `*Flow` por vez (`runMu`, D-F9).
- Cada execução ganha um `KickoffID` (32 caracteres hex) usado nos eventos.
- O `RequireApproval` chama uma `ApproveFunc`; qualquer erro bloqueia a tool (fail-closed, D-H5). Não existe como dizer "ainda não".
- O `FileStore` (memória) já faz append em JSONL com arquivos 0600, diretórios 0700 e um mutex; o `internal/pathjail` mantém caminhos dentro de uma raiz.

---

## 2. Objetivos

1. **Checkpoint** de um flow em toda barreira num `FlowStore` plugável, e **retomada** de uma execução interrompida (crash, cancelamento, falha) a partir da última barreira.
2. **Pausa** a partir de qualquer passo — ou de uma aprovação de tool lá dentro de uma crew —, persistência, retorno ao caller e **retomada depois** com a decisão (aprovar/negar + motivo + texto).
3. **Histórico**: listar os checkpoints de uma execução, paginado e só leitura; carregar um pelo número de sequência.
4. Stores embutidos sem dependências: em memória e em arquivo (um arquivo JSON por checkpoint). O usuário pluga SQL/Redis/S3 pela interface.
5. Nenhuma mudança de comportamento quando não há store.

---

## 3. Esboço da API pública (pacote raiz)

```go
// Armazenamento
type FlowStore interface {
    // Save anexa cp. Deve falhar com ErrFlowConflict a menos que
    // cp.Seq == último Seq salvo para cp.RunID + 1 (concorrência otimista).
    Save(ctx context.Context, cp FlowCheckpoint) error
    // Load devolve o checkpoint seq de runID; seq <= 0 significa o último.
    Load(ctx context.Context, runID string, seq int) (FlowCheckpoint, error)
    // History lista checkpoints depois do seq `after`, no máximo limit, do mais antigo ao mais novo.
    History(ctx context.Context, runID string, after, limit int) ([]FlowCheckpoint, error)
}

func NewMemoryFlowStore() *MemoryFlowStore
func OpenFileFlowStore(dir string, opts ...FileFlowStoreOption) (*FileFlowStore, error)
func WithFlowKeep(n int) FileFlowStoreOption        // prune: mantém os últimos n checkpoints por execução
func WithFlowMaxCheckpointBytes(n int) FileFlowStoreOption

type FlowCheckpoint struct {
    Version     int               `json:"v"`          // versão do formato, 1
    RunID       string            `json:"run_id"`
    Seq         int               `json:"seq"`        // 1, 2, 3… por execução
    Time        time.Time         `json:"time"`
    Status      FlowRunStatus     `json:"status"`     // running | paused | interrupted | failed | completed
    Fingerprint string            `json:"fingerprint"` // hash dos nomes, tipos e deps dos passos
    State       json.RawMessage   `json:"state"`
    Steps       []FlowStepStatus  `json:"steps"`      // por nó: nome, status, seleção do router
    Traces      []FlowStepTrace   `json:"traces"`
    Errors      map[string]string `json:"errors,omitempty"` // texto redigido
    Usage       Usage             `json:"usage"`
    Pauses      []FlowPause       `json:"pauses,omitempty"`
}

type FlowPause struct {
    Step   string `json:"step"`
    Key    string `json:"key"`    // id estável do que está sendo pedido, ex.: "approve:http_fetch:<hash>"
    Reason string `json:"reason"` // mostrado a quem decide
    Detail string `json:"detail,omitempty"` // ex.: a entrada da tool; redigido nos eventos
}

// Opções do Flow (ligação tardia: pode ser definida a qualquer momento antes de Run/Resume)
func (f *Flow[S]) WithStore(s FlowStore) *Flow[S]

// Execução
func (f *Flow[S]) Run(ctx context.Context, initial S) (*FlowResult[S], error)          // assinatura inalterada
func (f *Flow[S]) Resume(ctx context.Context, runID string, fb ...FlowFeedback) (*FlowResult[S], error)
// FlowResult ganha RunID string, Paused []FlowPause, Seq int.

// Pausa
func Pause(key, reason string) error            // devolve *PausedError
var  ErrPaused = errors.New("crewai: paused")    // errors.Is(err, ErrPaused)
type PausedError struct{ RunID string; Pauses []FlowPause }

type FlowFeedback struct {
    Key      string // casa com FlowPause.Key
    Approved bool
    Reason   string // o porquê (o "stand-in com motivo")
    Text     string // texto livre para o passo
}
// Dentro de um passo (ou de uma ApproveFunc) ao retomar:
func FlowFeedbackFor(ctx context.Context, key string) (FlowFeedback, bool)

// Aprovações de tool que podem esperar
func PausingApproval(reason func(t *ToolInvocation) string) ApproveFunc
```

`PausingApproval` é uma `ApproveFunc` para o `RequireApproval`: se há feedback para a chave da chamada, devolve `Approved` (e uma negação vira um bloqueio normal com o motivo dado); senão, devolve `Pause(key, reason)`. A chave sai do papel do agente, do nome da tool e de um hash da entrada, então a mesma chamada recebe a mesma decisão depois que a crew roda de novo.

---

## 4. Integração no núcleo

### 4.1 Checkpoints (PR 1)

- Depois de cada `foldWave`, se houver store, monta um `FlowCheckpoint` (`json.Marshal(state)`, status, traces, erros redigidos, uso) e faz `Save` com `Seq = anterior + 1`. O primeiro save, com `Seq = 1`, vem logo depois do `flow_started` (status `running`, estado inicial), para que até um crash na onda 1 seja retomável.
- Um erro no save **faz a execução falhar** (fail-closed: uma execução que o app acha durável não pode deixar de ser durável em silêncio). O erro embrulha `ErrFlowStore`.
- Uma falha em `json.Marshal(state)` é detectada no primeiro save, antes de qualquer passo rodar.
- Checkpoint final: `completed`, `failed` (erro fail-fast) ou `interrupted` (ctx cancelado numa barreira).

### 4.2 Retomada (PR 1)

- `Resume(ctx, runID, fb...)` carrega o último checkpoint, confere `Version` e `Fingerprint` (diferença → `ErrFlowMismatch`), decodifica `State` num `S` novo, restaura status, seleções de router, traces, erros (como `errors.New(text)`) e uso (somado ao coletor novo) e continua o mesmo loop.
- Status retomáveis: `running` (crash), `interrupted`, `paused`, `failed`. Retomar `failed` roda de novo os passos que falharam (o status deles volta a pending). `completed` → `ErrFlowCompleted`.
- Mesmo `RunID` (= o `KickoffID` da execução), para eventos e traces se correlacionarem entre processos. Evento novo `flow_resumed` com `seq`.

### 4.3 Pausa (PR 3)

- Um passo que devolve um erro que casa com `ErrPaused` não é uma falha: na barreira o status dele volta a **pending**, as entradas `FlowPause` são coletadas, os outros passos da onda são incorporados normalmente, e a execução para com status `paused` depois de salvar. `Run`/`Resume` devolvem o `FlowResult` parcial e um `*PausedError` (`errors.Is(err, ErrPaused)`).
- Sem store, o `Pause` ainda para a execução e devolve `*PausedError`, mas não há de onde retomar; os docs dizem isso e o `Run` acrescenta `ErrFlowNoStore` ao erro.
- Ao retomar, o feedback vai no ctx (`FlowFeedbackFor`); o passo pausado **roda de novo desde o início** (Go não tem continuations). Os passos precisam ser idempotentes até o ponto da pausa — documentado com o padrão "confira o feedback primeiro, depois aja".
- Feedback para uma chave desconhecida é ignorado; falta de feedback para uma pausa pendente pausa de novo (sem loop de erro: a execução devolve `ErrPaused` com as mesmas pausas).

### 4.4 Pausa de dentro de uma crew (PR 3)

- Um hook ou `ApproveFunc` que devolve um `*PausedError` precisa parar o Kickoff inteiro, como o `ErrBlocked` de um coworker delegado já faz hoje (`toolRun.Abort`): a tool **não** roda (continua fail-closed), nenhuma observação vai ao modelo, o `Kickoff` devolve um erro que casa com `ErrPaused`, o passo o devolve e o flow pausa.
- O `callHook` precisa manter o `*PausedError` como está (hoje todo erro vira `*BlockedError`). O `asBlocked` pula erros que casam com `ErrPaused`; o `hook_blocked` não é emitido para pausas — o `flow_paused` é.
- Fora de um flow (um `Kickoff` simples), uma pausa devolve `ErrPaused` ao caller com a lista de pausas; não há retomada (documentado).
- Ao retomar, a crew começa do zero; o `PausingApproval` acha a decisão pela chave e a tool roda. As chamadas ao LLM anteriores à pausa são pagas de novo (D-P7).

### 4.5 Histórico (PR 2)

- `History(runID, after, limit)` e `Load(runID, seq)` são só leitura. O `FileFlowStore` pagina por seq e nunca devolve mais que `limit` (padrão 50, máximo 500).

---

## 5. Mudanças de arquivos (esperadas)

| Arquivo | Mudança |
|---|---|
| `flow.go` | opção de store, checkpoint nas barreiras, `Resume`, tratamento de pausa, `FlowResult.RunID/Seq/Paused` |
| `flow_store.go` (novo) | `FlowStore`, `FlowCheckpoint`, status, erros, `MemoryFlowStore`, fingerprint |
| `flow_filestore.go` (novo) | `FileFlowStore`: um diretório por execução, um arquivo JSON por checkpoint publicado de forma atômica (arquivo temporário + hard link que falha se o nome existe, então a checagem de seq vale entre processos sem arquivo de lock), run IDs restritos a `[A-Za-z0-9_-]`, 0600/0700, limite de tamanho, prune keep-N. *Mudou no PR 2 de "um JSONL por execução + arquivo de lock": o hard link dá escrita atômica e conflito entre processos sem o problema de lock órfão.* |
| `pause.go` (novo) | `Pause`, `PausedError`, `ErrPaused`, `FlowFeedback`, `FlowFeedbackFor`, `PausingApproval` |
| `hooks.go`, `invoke.go` | manter o `*PausedError` no `callHook`; interromper o Kickoff na pausa como num bloqueio delegado |
| `event.go` | `flow_checkpointed`, `flow_paused`, `flow_resumed` |
| `examples/flow_approval` (novo) | offline: o flow pausa numa aprovação, o processo "reinicia", retoma com uma decisão |
| testes | `flow_store_test.go`, `flow_filestore_test.go`, `flow_resume_test.go`, `pause_test.go` |

---

## 6. Segurança

- **O estado em disco pode ter segredos** (prompts, saída de tools, resultados de API). O `FileFlowStore` grava arquivos 0600 num diretório 0700; os docs dizem para não guardar credenciais em `S` e que um `FlowStore` próprio pode criptografar.
- **Os run IDs são validados** (`^[0-9a-f]{32}$` para ids gerados; o store rejeita qualquer coisa com separador de caminho) e os caminhos passam pelo `pathjail`.
- **Arquivos de checkpoint não confiáveis**: limite de tamanho (`WithFlowMaxCheckpointBytes`, padrão 8 MiB) antes de decodificar, `Version` e `Fingerprint` conferidos, decodificação num `S` novo. Um checkpoint é dado confiável da aplicação, mas um arquivo corrompido ou truncado precisa falhar limpo, sem panic.
- **Os eventos continuam só com metadados** (D-C4): o `flow_paused` leva chaves e motivos redigidos, nunca `State` ou `Detail`.
- **A pausa é fail-closed**: uma chamada de tool pausada nunca roda; uma retomada sem aprovação a mantém pausada ou a bloqueia.
- **Feedback não é autorização por si só**: ele vem do app; os docs dizem para autenticar quem aprova antes de chamar `Resume`.
- **Concorrência**: dois processos retomando a mesma execução disputam o `Save`; o perdedor recebe `ErrFlowConflict` e precisa parar (os passos dele podem já ter rodado — documentado como pelo menos uma vez).

---

## 7. Testes e gates

- Checkpoint depois de toda barreira (contagem, seq, status, traces) — sequencial, ondas paralelas, routers, ramos pulados, continue-on-error.
- Retomada depois de: crash injetado (store mantido, objeto do flow descartado), cancelamento do ctx, erro fail-fast, pausa. Estado final e traces iguais aos de uma execução sem interrupção.
- Fingerprint diferente, versão diferente, execução concluída, run id desconhecido, estado que não serializa, erro no save (a execução falha), conflito de CAS.
- Pausa: num de vários passos paralelos; aninhada numa crew via `RequireApproval(…, PausingApproval(…))` com tools ReAct e nativas; aprovar → a tool roda uma vez; negar → observação de bloqueio com o motivo; sem feedback → pausa de novo; pausa fora de um flow.
- Store em arquivo: permissões, jail, linhas corrompidas/truncadas, limite de tamanho, prune, paginação, saves concorrentes (`-race`), fuzz na decodificação.
- O uso soma entre retomadas. Eventos: um `flow_resumed`, `flow_paused`, um `flow_checkpointed` por barreira.
- Gates: cobertura ≥ 90%, `-race` no Go 1.26 e 1.27, `govulncheck`, benchmark mostrando execuções sem store inalteradas.

---

## 8. Ordem de implementação

| PR | Conteúdo |
|---|---|
| **PR 1** | `FlowStore`, `MemoryFlowStore`, checkpoints nas barreiras, `Resume` para crash/cancelamento/falha, fingerprint, eventos |
| **PR 2** | `FileFlowStore` (arquivo por checkpoint, publicação atômica, permissões, CAS, prune, paginação, limite de tamanho, fuzz) |
| **PR 3** | `Pause`, `PausedError`, `FlowFeedback`, `PausingApproval`, integração com hooks/Kickoff, `examples/flow_approval` |
| **PR 4** | docs (`flows.md`, `hooks.md`, `concurrency.md`, README, SECURITY) EN/PT, CHANGELOG v1.4.0, decisões, marketing |

---

## 9. Decisões (confirmadas em 2026-12-12)

| ID | Decisão | Proposta | Alternativas |
|---|---|---|---|
| **D-P1** | Granularidade do checkpoint | Em toda barreira (depois de cada onda) mais o estado inicial | Por passo (passos paralelos compartilham `S`, então um snapshot no meio da onda não é consistente); só na pausa (sem recuperação de crash) |
| **D-P2** | Codificação do estado | `encoding/json` de `S` (só campos exportados; documentado) | `encoding/gob`; uma interface de codec do usuário (pode entrar depois sem quebrar) |
| **D-P3** | Stores no núcleo | Interface `FlowStore` + store em memória + store em arquivo | SQLite (exige driver cgo ou externo — quebra o P-DEPS) |
| **D-P4** | Identidade da execução | Run ID = o `KickoffID` da execução, devolvido em `FlowResult.RunID` / `PausedError` | Id escolhido pelo caller (pode virar opção depois) |
| **D-P5** | Retomar um passo pausado | Rodar o passo de novo desde o início com o feedback no ctx; os passos precisam ser idempotentes até a pausa | Continuations (impossível em Go sem manter a goroutine viva) |
| **D-P6** | Pausa de dentro de uma crew | Um `*PausedError` de um hook/aprovador para o Kickoff (a tool não roda), como um bloqueio delegado; distinto de `ErrBlocked` | Tratar pausa como bloqueio (perde o sentido de "retomar depois") |
| **D-P7** | Progresso da crew antes da pausa | Rodar a crew de novo do zero ao retomar; as aprovações são achadas pela chave | Cache da saída por task dentro do checkpoint (depois, plano próprio) |
| **D-P8** | Formato do feedback | `FlowFeedback{Key, Approved, Reason, Text}` casado pela chave da pausa, vários por retomada | `map[string]any` livre; um feedback por execução |
| **D-P9** | Mudança no grafo entre execuções | O fingerprint (nomes, tipos, deps) precisa bater, senão `ErrFlowMismatch`; migração de estado é responsabilidade do app | Retomada "best effort" pelos nomes que batem (resultados errados em silêncio) |
| **D-P10** | Retomadas concorrentes | Otimista: `Save` exige `seq = último + 1`, senão `ErrFlowConflict`; execução de passo pelo menos uma vez, documentada | Lock distribuído na interface (demais para uma biblioteca) |
| **D-P11** | Falha do store | Faz a execução falhar (`ErrFlowStore`) | Registrar e continuar (deixa de ser durável em silêncio) |
| **D-P12** | API de histórico | `Load(runID, seq)` + `History(runID, after, limit)`, só leitura; prune `WithFlowKeep(n)` no store em arquivo | API de consulta completa (filtros por status/tempo) — depois |

### 9.1 Correções da revisão (2026-12-12, PR #74)

Uma revisão de código e segurança dos PRs #73/#74 antes do PR 3 trouxe: cada salvamento com limite de `FlowSaveTimeout` (30 s), ainda ignorando o cancelamento da execução; erro de passo/ctx somado a um erro final do store; arquivos `.tmp-*` antigos (checkpoints completos) apagados depois de uma hora; caminhos relativos à raiz nos erros do store; `Load` recusando o que não é arquivo regular, como a listagem já fazia; impressão digital do grafo com prefixo de tamanho; testes de retomadas concorrentes da mesma execução (`ErrFlowConflict`, pelo menos uma vez) e do conflito do hard link dentro do `Save`.


### 9.2 Notas de implementação da pausa (PR 3)

- Os checkpoints também guardam `Feedback`: todas as decisões dadas nas retomadas até ali. Um passo que pausa duas vezes recebe de novo a primeira decisão ao rodar pela terceira vez, sem o chamador repassá-la.
- Uma retomada sem feedback para uma pausa aberta não roda nem salva nada e retorna `*PausedError` com as pausas ainda abertas (o "pausa de novo" do §4.3).
- O `callHook` continua embrulhando o erro do hook em `*BlockedError`; a pausa é achada via `Unwrap` (`pausedOf`), o que mantém intacto o caminho fail-closed de todos os outros erros.
- Uma pausa sem chave faz o passo falhar (nunca poderia ser respondida). Uma falha na mesma onda vence a pausa (`failed`). `WithFlowContinueOnError` continua retornando a pausa.
- O `PausingApproval` deriva a chave de agente, tarefa, tool e entrada (SHA-256 com prefixo de tamanho), mais `#n` para a n-ésima chamada idêntica na mesma execução do passo (contador por execução de passo), então uma aprovação nunca cobre uma chamada repetida. Cada execução de flow põe o próprio feedback no ctx (vazio inclusive), então um flow aninhado não herda as decisões do pai. Os dois vieram de uma revisão de segurança do PR 3. O `RequireApproval` agora mantém o motivo de um `*BlockedError` do próprio aprovador (usado no motivo da negação).

---

## 10. Plano de documentação

- `docs/flows.md` (EN/PT): seções novas "Checkpoints e retomada", "Pausando para uma decisão", "Stores", "Passos idempotentes".
- `docs/hooks.md` (EN/PT): `PausingApproval`, pausa vs bloqueio.
- `docs/concurrency.md`: pelo menos uma vez em retomadas concorrentes; snapshot de `S` nas barreiras.
- `SECURITY.md` (EN/PT): estado em disco, permissões do store em arquivo, autenticar aprovadores.
- README "Novidades da v1.4.0", CHANGELOG, `Plan/DECISIONS` (D-P\*), `examples/README`, marketing.

---

## 11. Versionamento e compatibilidade

Aditivo: tipos, funções, métodos de `Flow`, campos de `FlowResult` e eventos novos. O `Run` mantém assinatura e comportamento quando não há store e nenhum passo pausa. Um hook que devolve `Pause(...)` só é comportamento novo para quem optar por ele. Sai como **v1.4.0**.

---

## 12. Fora de escopo / depois

- Agentes de conversa com estado tipado e chamadas de tool persistidas entre turnos (Python 1.15.46/1.15.48) — próximo plano, em cima do `FlowStore`.
- Checkpoints por task dentro de uma crew (alternativa do D-P7).
- Stores SQL/Redis/S3 (o usuário implementa `FlowStore`; talvez um módulo `x/` depois).
- Artifacts (`save_artifact`, arquivos versionados) e Skills (`load_skill`) — pequenos, planos separados.
- Criptografia em repouso no store em arquivo.

---

## 13. Resumo

Checkpoint do `Flow[S]` em toda barreira num store plugável, retomada depois de crashes, e qualquer passo — ou uma aprovação de tool lá dentro de uma crew — pode pausar e retomar depois com uma decisão. Quatro PRs, doze decisões para confirmar, zero dependências, v1.4.0 aditiva.
