# Plano — Fallback de LLM (provedor secundário quando o primeiro falha)

> **Languages:** [English](PLAN.fallback.md) · **Português** (atual)

> **Status:** **Em andamento** — alvo **v1.6.0**. Plano #81 (mergeado); PR 1 erros tipados dos provedores #82 (mergeado); PR 2 wrapper de fallback aberto.
> **Decisões:** D-L1–D-L14 **confirmadas** (2026-12-23, §9).
> **Relacionados:** `llm.go` (`LLM`), `toolcall.go` (`ToolCallingLLM`), `stream.go` (`StreamingLLM`), `websearch.go` (`WebSearcher`), `invoke.go` (`hookedModelCall`, `withModelCallEvents`), `usage.go` (`ReportUsage`), provedores em `llm/*`, `redact.go`.
> **Referência upstream:** o CrewAI Python não tem configuração documentada de fallback no `LLM` nem na `Crew` (conferido em 2026-12-23). Quem precisa escreve um wrapper que captura a exceção do provedor e chama um segundo `LLM`, ou usa um `Router` do LiteLLM com `fallbacks` (a DataRobot oferece um helper para CrewAI baseado nele). Este plano traz o wrapper para dentro da biblioteca.
> **Restrições:** zero dependências externas; **a v1.x é aditiva** — nenhuma mudança na interface `LLM` nem em assinaturas exportadas, e as **mensagens de erro dos provedores continuam as mesmas**. Gates: cobertura ≥ 90% nos pacotes tocados, sem race, docs EN + pt-BR, CHANGELOG.

---

## 0. Por quê

Um agente tem um `LLM`. Quando esse provedor cai, limita a chave (429),
fica sem cota ou estoura o tempo, a chamada falha e com ela a tarefa, o
Kickoff e o passo de flow em volta. Hoje a única saída é um wrapper feito
à mão, e esse wrapper não consegue fazer o que depende do núcleo: manter
tool calling nativo e streaming funcionando, emitir um evento dizendo que
houve fallback, ou separar uma falha passageira de um pedido inválido.

Objetivo: configurar uma lista ordenada de modelos — por exemplo OpenAI
primeiro, Anthropic em segundo, um Ollama local por último — e fazer cada
chamada passar para o próximo quando o atual falha com um erro que vale
tentar em outro lugar.

## 1. Base (o código na v1.5.0)

- `LLM` é `Call(ctx, messages) (string, error)` + `Model() string`. As
  capacidades extras são interfaces opcionais descobertas por type
  assertion: `ToolCallingLLM` (`toolcall.go`, `structured.go`,
  `invoke.go`), `StreamingLLM` (`stream.go`), `WebSearcher`
  (`websearch.go`).
- Toda chamada de modelo passa por `hookedModelCall` →
  `withModelCallEvents` (`invoke.go`): os hooks rodam uma vez,
  `llm_call_started` / `llm_call_completed` levam `model = LLM.Model()`, e
  o uso é coletado por chamada a partir do `ReportUsage` no ctx.
- **Os erros dos provedores não têm tipo.** Os provedores devolvem strings
  de `fmt.Errorf`: `openai: unexpected status 503`, `openai: API error:
  <mensagem>` (o status se perde nesse caminho), `openai: sending request:
  <erro de rede>`. Anthropic e Ollama fazem igual; xAI e OrcaRouter
  embrulham o cliente OpenAI. Nada expõe o status nem o `Retry-After`,
  então o código não distingue 429/503 de 400.
- Não há retry em lugar nenhum: uma chamada que falha devolve o erro ao
  executor.
- `Agent.LLM`, `Crew.ManagerLLM`, avaliadores e memória recebem um valor
  `LLM`, então um wrapper que também é `LLM` funciona em todos.

## 2. Objetivos

1. **Fallback ordenado**: `NewFallbackLLM(primary, fallbacks...)` é um
   `LLM` que tenta cada modelo em ordem até um responder.
2. **Seguro por padrão**: só passa adiante em erros que outro provedor
   pode resolver (queda, rate limit, cota, timeout, rede); nunca em
   cancelamento de quem chamou; não em pedidos inválidos em qualquer lugar
   (400/422), a menos que a app peça.
3. **Mesmas capacidades**: o wrapper oferece tool calling nativo,
   streaming e busca web quando os modelos oferecem, então os agentes
   mantêm o modo.
4. **Visível**: um evento `llm_fallback` e o modelo que respondeu no
   `llm_call_completed`; um erro tipado listando todas as tentativas
   quando todas falham.
5. **Erros tipados dos provedores** (`*ProviderError`: provedor, status,
   código, `Retry-After`) para apps e a política classificarem falhas.

Fora do objetivo: balanceamento de carga, pedidos em paralelo (hedging),
retry com backoff no mesmo provedor (veja D-L5), escolher modelo por
custo ou latência.

## 3. Esboço da API pública (pacote raiz)

```go
// Erros tipados dos provedores (PR 1). Devolvidos (embrulhados) por todo
// cliente llm/*. Error() mantém o texto de hoje, então logs e checagens
// por string não mudam.
type ProviderError struct {
    Provider   string        // "openai", "anthropic", "ollama", "xai", "orcarouter"
    Model      string
    StatusCode int           // status HTTP; 0 quando não chegou resposta
    Code       string        // tipo/código do erro do provedor, se houver ("rate_limit_error", "insufficient_quota")
    Message    string        // mensagem do provedor, como no texto de hoje
    RetryAfter time.Duration // Retry-After lido; 0 quando ausente
    Err        error         // erro de baixo (rede, decodificação), se houver
}
func (e *ProviderError) Error() string
func (e *ProviderError) Unwrap() error

// Fallback (PR 2)
type FallbackOption func(*fallbackConfig)

// NewFallbackLLM devolve um LLM que manda cada chamada para primary e,
// quando ele falha com um erro aceito pela política, para o próximo modelo
// em ordem. O resultado implementa ToolCallingLLM / StreamingLLM /
// WebSearcher só quando todos os modelos implementam (D-L2). Model() é
// primary.Model().
func NewFallbackLLM(primary LLM, fallbacks []LLM, opts ...FallbackOption) (LLM, error)

// WithFallbackPolicy troca a DefaultFallbackPolicy.
func WithFallbackPolicy(next func(err error) bool) FallbackOption
// WithFallbackCooldown pula um modelo por d depois que ele falhou com um
// erro aceito pela política (D-L6). 0 (padrão) desliga.
func WithFallbackCooldown(d time.Duration) FallbackOption

// DefaultFallbackPolicy: true para erros de rede e timeouts (não do ctx de
// quem chamou), status 0/401/403/404/408/409/425/429/5xx, respostas vazias
// ou nil, ErrStreamIncomplete, e erros de LLMs próprios que não são
// *ProviderError; false para context.Canceled / DeadlineExceeded de quem
// chamou, 400/413/422, ErrStreamResponseTooLarge, ErrBlocked, ErrPaused.
func DefaultFallbackPolicy(err error) bool

// Quando todos os modelos falham, o erro é um *FallbackError; errors.Is /
// As enxergam o erro de cada tentativa via Unwrap() []error.
type FallbackError struct{ Attempts []FallbackAttempt }
type FallbackAttempt struct {
    Model string
    Err   error
}
```

Uso:

```go
primary := openai.New("gpt-4o-mini")
backup  := anthropic.New("claude-haiku-4-5")
local   := ollama.New("llama3.1")

llm, err := crewai.NewFallbackLLM(primary, []crewai.LLM{backup, local},
    crewai.WithFallbackCooldown(30*time.Second))
agent := crewai.NewAgent("Researcher", goal, backstory, llm)
```

## 4. Comportamento

### 4.1 Uma chamada

1. Monta a ordem: primeiro os modelos fora de cooldown, na ordem
   configurada; os em cooldown depois deles (assim uma chamada nunca é
   recusada porque todos estão em cooldown).
2. Chama o modelo com o ctx de quem chamou e as mesmas mensagens (e specs
   de tools). Cada provedor reporta o próprio uso via `ReportUsage`.
3. Sucesso → devolve. Erro → se o ctx acabou, devolve `ctx.Err()` na hora.
   Se a política diz não, devolve esse erro sem mudança. Senão emite
   `llm_fallback`, inicia o cooldown e tenta o próximo modelo.
4. Todos falharam → `*FallbackError` com todas as tentativas.

### 4.2 Capacidades (D-L2)

O executor decide o modo por type assertion, então o wrapper não pode
anunciar uma capacidade que um dos modelos não tem. O `NewFallbackLLM`
devolve um de oito tipos pequenos (tool calling × streaming × busca web),
cada um embutindo o núcleo comum, escolhido pela interseção das
capacidades dos modelos. Um agente com `NativeToolCalling` e uma cadeia
que inclui um modelo sem `ToolCallingLLM` falha como falha hoje
(`ErrNativeToolsUnsupported`) — a doc recomenda cadeias homogêneas.

### 4.3 Streaming (D-L7)

O `CallStream` passa para o próximo modelo só enquanto nada foi enviado a
quem chamou: um erro de setup ou um chunk `Err` antes do primeiro chunk de
conteúdo. Depois do primeiro chunk de conteúdo, um erro encerra o stream
como hoje (trocar nesse ponto repetiria ou misturaria texto).

### 4.4 Tool calling entre provedores (D-L8)

Um fallback no meio de um loop de tools nativas manda a conversa,
incluindo `ToolCalls` anteriores e seus IDs, para outro provedor. Cada
cliente já converte `Message.ToolCalls` para o formato dele; o PR 2
acrescenta um replay com httptest (IDs gerados pela OpenAI enviados aos
clientes Anthropic e Ollama e de volta) e normaliza os IDs só se algum
provedor recusar IDs de fora.

### 4.5 Hooks, eventos e uso (D-L9–D-L11)

- Os hooks rodam uma vez por chamada lógica (antes da primeira tentativa,
  depois da última); `ModelCall.Model` é o nome do primário. Para os
  hooks, um fallback não é uma nova chamada de modelo.
- Evento `llm_fallback`: `from`, `to`, `attempt`, `reason` (uma classe
  curta como `status 503`, `timeout`, `network`; nunca a mensagem do
  provedor).
- O `llm_call_completed` ganha o atributo `served_by` quando o modelo que
  respondeu não é o primário (reporter interno no ctx, como o coletor de
  uso).
- Uso: conta o que cada tentativa reportou (uma tentativa que falhou mas
  reportou tokens foi cobrada). Os totais por tarefa/agente/crew mantêm o
  formato.

## 5. Mudanças de arquivos (previstas)

| Arquivo | Mudança |
|---|---|
| `errors.go` / `provider_error.go` (novo) | `ProviderError`, helper para ler `Retry-After` |
| `llm/openai`, `llm/anthropic`, `llm/ollama` | Devolver `*ProviderError` em falhas HTTP/API/rede, mesmo texto; manter o status no caminho `API error` |
| `llm/xai`, `llm/orcarouter` | Preencher `Provider` nos erros do cliente OpenAI embrulhado |
| `llm_fallback.go` (novo) | `NewFallbackLLM`, opções, política, os oito tipos de capacidade, `FallbackError` |
| `invoke.go`, `event.go` | `EventLLMFallback`, reporter de `served_by` |
| testes | status/`Retry-After` por provedor (httptest); fallback: ordem, política, cooldown, cancelamento, todos falhando, capacidades, streaming antes/depois do primeiro chunk, replay de tool calls entre provedores, eventos, uso, race |
| docs | `docs/llms.md` "Fallback" (EN/PT), README, SECURITY, CHANGELOG; `examples/llm_fallback` (offline, mock) |

## 6. Segurança

- **Os dados vão para outro provedor.** Um fallback manda o mesmo prompt,
  saída de tools e estado para uma segunda empresa. É opt-in, não existe
  cadeia padrão, e a doc e o SECURITY dizem isso: só liste provedores para
  os quais você pode mandar esses dados.
- Os eventos levam os nomes dos modelos e uma classe de motivo redigida,
  nunca a mensagem do provedor nem o corpo do pedido.
- Cancelamento nunca é repetido: um Kickoff cancelado para na tentativa
  atual.
- 400/422 não passam adiante por padrão, então um prompt que um provedor
  recusa (inclusive por política de conteúdo) não é reenviado em silêncio
  para o próximo.
- O `RetryAfter` é informado, não esperado (sem esperas escondidas).

## 7. Testes e gates

Tabela da política (todo status, erros de rede, erros de ctx, erros de
LLMs próprios). Ordem e cooldown com relógio falso. Capacidades: cada uma
das oito combinações confere as interfaces certas. Streaming: falha antes
e depois do primeiro chunk. Replay de tool calls entre provedores
(httptest). Eventos e uso por tentativa. Race com chamadas concorrentes no
mesmo wrapper (estado do cooldown). Erros dos provedores: `errors.As(err,
&pe)` com o status certo para 429, 500, um corpo de API error e uma falha
de conexão, e `err.Error()` sem mudança. Cobertura ≥ 90%.

## 8. Ordem de implementação

| PR | Conteúdo |
|---|---|
| **PR 0** | Este plano |
| **PR 1** | `ProviderError` em todos os provedores (sem mudança de comportamento) |
| **PR 2** | `NewFallbackLLM`, política, cooldown, capacidades, streaming, eventos, testes |
| **PR 3** | Docs (EN/PT), `examples/llm_fallback`, SECURITY, CHANGELOG v1.6.0, release |

## 9. Decisões (confirmadas em 2026-12-23)

| ID | Decisão | Proposta | Alternativas |
|---|---|---|---|
| **D-L1** | Formato | Um wrapper `LLM`, `NewFallbackLLM(primary, fallbacks, opts...)` — serve para agentes, gerente, avaliador, qualquer lugar que recebe `LLM` | Um campo `Agent.FallbackLLMs` (só agentes; mexe no executor) |
| **D-L2** | Capacidades | Interseção das capacidades dos modelos, um tipo concreto por combinação (type assertions honestas) | Anunciar tudo e falhar na chamada; ou uma checagem escondida no executor (errada para código do usuário que faz assertion) |
| **D-L3** | Onde | Pacote raiz `crewai` (precisa do evento e do reporter internos) | Subpacote `llm/fallback` (sem eventos) |
| **D-L4** | Política padrão | Fallback em rede/timeouts, 401/403/404/408/409/425/429/5xx, respostas vazias, erros sem tipo de LLMs próprios; não em ctx de quem chamou, 400/413/422, streams grandes demais | Fallback em qualquer erro exceto ctx (reenvia pedidos inválidos); só em 429/5xx (não ajuda quando uma chave é revogada) |
| **D-L5** | Retry no mesmo modelo | Nenhum nesta release; o `RetryAfter` fica exposto para apps que quiserem | `WithFallbackRetries(n, backoff)` respeitando `Retry-After` (esperas escondidas; mais para testar) |
| **D-L6** | Cooldown | `WithFallbackCooldown(d)` opcional, desligado por padrão; modelos em cooldown são tentados por último, nunca pulados de vez | Sempre ligado com tempo fixo; um circuit breaker completo (sondas half-open) |
| **D-L7** | Streaming | Fallback só antes do primeiro chunk de conteúdo | Bufferizar o stream inteiro para permitir fallback depois (anula o streaming) |
| **D-L8** | IDs de tool calls entre provedores | Enviar como estão; normalizar só se um provedor recusar (descoberto pelo teste de replay) | Sempre reescrever os IDs por provedor |
| **D-L9** | Hooks | Uma vez por chamada lógica; `ModelCall.Model` = primário | Hooks por tentativa (um bloqueio na tentativa 2 confunde; edições em dobro) |
| **D-L10** | Eventos | Novo `llm_fallback` + atributo `served_by` no `llm_call_completed` | Um par `llm_call_*` por tentativa (muda a contagem de eventos de que as apps dependem) |
| **D-L11** | Uso | Contar o uso reportado de toda tentativa; sem divisão por modelo por enquanto | Só o uso do modelo que respondeu (subnotifica a cobrança) |
| **D-L12** | Erros tipados | `*ProviderError` em todos os provedores, texto do `Error()` sem mudança | Classificar lendo a string do erro (frágil) |
| **D-L13** | Crews declarativas | Fora desta release; monte o wrapper em Go e passe nos mapas do `Build` | `"llm": ["primary", "backup"]` no arquivo de config agora |
| **D-L14** | Versão | v1.6.0, aditiva | Release de patch (API nova ⇒ minor) |

### 9.1 Notas de implementação (PR 1)

- Os construtores ficam em `internal/providererr` (`Wrap`, `API`, `RetryAfter`), então o pacote raiz não importa `net/http` nem ganha API auxiliar.
- O `ProviderError.Err` é o erro do cliente com o texto antigo; o `Error()` o devolve, então as mensagens ficam idênticas byte a byte.
- Erros dentro de um stream que começou com 200 OK (eventos de erro, chunks inválidos, falhas de leitura) têm `StatusCode` 0, para uma política não confundi-los com um status de sucesso.
- xAI e OrcaRouter informam o próprio nome por uma opção nova, `openai.WithProviderName`, em vez de reescrever os erros (inclusive os de stream).
- Não são ProviderError: credenciais ausentes, codificação do pedido, uma lista `choices` vazia. A política de fallback trata erros sem tipo como dignos de fallback (D-L4).
- O OrcaRouter já oferece fallback no gateway (`orcarouter.WithFallbackModels`); o `NewFallbackLLM` cobre também falhas do próprio gateway como provedor.

### 9.2 Notas de implementação (PR 2)

- **IDs de tool calls (D-L8).** O teste de replay achou o caso que o plano temia: o Ollama não atribui IDs, e OpenAI e Anthropic recusam um tool result sem ID. Para todo modelo que não é o primário, o `CallWithTools` manda uma cópia do histórico com os IDs ausentes preenchidos (`call_fb_<mensagem>_<chamada>`, estáveis entre turnos; resultados casados pelo nome da tool, senão pela primeira chamada aberta). IDs atribuídos pelo provedor vão como estão; as mensagens de quem chamou nunca são alteradas.
- Quando a política recusa um erro depois de um fallback anterior, o resultado é um `*FallbackError` com as tentativas até ali; uma tentativa só devolve o erro dela sem mudança.
- O `ErrEmptyResponse` (exportado, para políticas próprias poderem casá-lo) substitui um texto vazio do `Call` ou uma resposta nil do `CallWithTools`.
- O `llm_fallback` leva tarefa, agente, iteração e propósito da chamada por um valor interno no ctx definido pelo `withModelCallEvents`, que também lê de volta o `served_by`. Um LLM de fallback usado fora de um Kickoff emite o evento sem esses campos.
- `DeadlineExceeded` é motivo de fallback (um timeout do cliente HTTP parece um); o deadline do próprio chamador é pego pela checagem do ctx antes da política.
- O `invoke_guard_test.go` libera o `llm_fallback.go`: as chamadas dele acontecem dentro da chamada de modelo que o `invoke.go` já embrulhou.

## 10. Plano de documentação

- `docs/llms.md` (EN/PT): "Fallback" — cadeia, tabela da política,
  cooldown, capacidades, regra do streaming, eventos, o aviso de
  compartilhamento de dados.
- README (EN/PT): "Novidades da v1.6.0", uma linha na seção de LLMs.
- SECURITY (EN/PT): o fallback manda dados para todo provedor listado.
- `examples/llm_fallback`: mock primário falhando com 503, mock reserva
  respondendo; imprime o evento `llm_fallback`. Offline.
- CHANGELOG (EN/PT).

## 11. Versionamento e compatibilidade

Aditivo: tipos, funções, opções, um tipo de evento e um atributo novos. Os
erros dos provedores passam a ser `*ProviderError` com o mesmo texto no
`Error()`; `errors.Is` em erros já embrulhados (ex.: `context.Canceled`
dentro de um erro de rede) continua funcionando via `Unwrap`. Go 1.26+ sem
mudança.

## 12. Fora do escopo / depois

- Balanceamento de carga ou pedidos em paralelo entre provedores.
- Uso e custo divididos por modelo.
- Listas de fallback em arquivos de crew declarativa (D-L13).
- Retry no mesmo modelo com backoff (D-L5).

## 13. Resumo

Um wrapper, `NewFallbackLLM`, dá a qualquer agente uma lista ordenada de
modelos: a chamada passa para o próximo em quedas, rate limit, cota e
erros de rede, mantém tool calling e streaming funcionando, e mostra o que
aconteceu por eventos e um erro tipado — depois de um PR pequeno, sem
mudança de comportamento, que dá a todo provedor um erro tipado.
