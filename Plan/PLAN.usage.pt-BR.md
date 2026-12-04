# Plano — Contabilização de uso de tokens

> **Idiomas:** [English](PLAN.usage.md) · **Português** (atual)

> **Status:** **Entregue na v1.2.0** (2026-12-04): PR 1 núcleo #61, PR 2 providers #62, PR 3 streaming #63, PR 4 docs + release. O spike em aberto (§9.2: gateways aceitarem `stream_options`) fica coberto pela opção `WithStreamUsage(false)`.
> **Decisões:** D-U1–D-U10 propostas (§9) — confirmar antes do código da Fase 1.
> **Relacionados:** `llm.go` (`LLM`), `stream.go` (padrão `ContextWithStream`, D-S3), `event.go` (`EventLLMCallCompleted`), `executor.go` / `structured.go` / `loop.go` / `toolcall.go` / `crew.go` (pontos de chamada), `trace.go` (`TaskTraceRecord`), providers em `llm/*`.
> **Referência upstream:** o CrewAI Python expõe `token_usage` / `usage_metrics` nos resultados de agent e crew, somados em todas as chamadas ao LLM, incluindo tokens de cache da Anthropic (releases 1.15.x, 2026).
> **Restrições:** zero dependências externas; **v1.x é aditiva** — nenhuma mudança em `LLM`, `ToolCallingLLM`, `StreamingLLM` ou em qualquer assinatura exportada. Portões de qualidade: cobertura ≥ 90% nos pacotes tocados, sem race, docs EN + pt-BR, CHANGELOG.

---

## 0. Por quê

| Capacidade | Hoje (v1.1.0) | Lacuna |
|---|---|---|
| **Visibilidade de custo** | Nenhuma. Nenhum tipo, campo ou evento carrega contagem de tokens. | Apps não conseguem orçar, alertar ou cobrar por crew/task/agent. |
| **Providers** | OpenAI, Anthropic e Ollama recebem `usage` (ou `prompt_eval_count` / `eval_count`) na resposta e descartam — as structs de resposta nem decodificam o campo. | O dado vem de graça; jogamos fora. |
| **Paridade** | O CrewAI Python tem `usage_metrics` há muito tempo. | É a lacuna mais visível para quem vem do Python. |

**Fora do escopo (este plano):**
- Mudar a assinatura de `LLM.Call` ou adicionar métodos a interfaces existentes.
- Preço / conversão para moeda (tabelas de preço ficam velhas; isso é do app — D-U8).
- Limite de orçamento (abortar ao atingir um teto). Possível continuação sobre este plano (§13).
- Estimativa de tokens no cliente (tokenizers são por modelo e exigiriam dependências). Reportamos o que o provider reporta.
- Exportação OpenTelemetry (fora do núcleo, como antes).

---

## 1. Ponto de partida (o código na v1.1.0)

### 1.1 Interfaces

```go
type LLM interface {
    Call(ctx context.Context, messages []Message) (string, error)
    Model() string
}
// ToolCallingLLM.CallWithTools(...) (*ToolCallResponse, error)
// StreamingLLM.CallStream(...) <-chan StreamChunk
// WebSearcher.WebSearch(...) ([]SearchHit, error)
```

Nenhum retorno tem espaço para o uso, e mudar qualquer um quebra a v1.

### 1.2 Onde o núcleo chama um LLM

Mais de 15 pontos de chamada, nem todos atrás de um único helper:

| Arquivo | Chamadas | Passa por wrapper de evento? |
|---|---|---|
| `executor.go` | `callLLMTextEvent`, `callLLMPlainEvent` | Sim (`llm_call_*`) |
| `toolcall.go` | `CallWithTools` (loop nativo), `callLLMTextEvent` | Em parte |
| `structured.go` | `a.LLM.Call` (ReAct estruturado), `CallWithTools` (emit_result), `callLLMPlainEvent` | Em parte |
| `loop.go` | `a.LLM.Call` (loop agêntico), `Call` do avaliador + reparo | **Não** |
| `crew.go` | `manager.LLM.Call` do processo hierárquico | **Não** |
| `stream.go` | `CallStream` / fallback para `Call` | via `callLLMText` |

Um desenho que só intercepte os wrappers de evento perde o loop, o avaliador e o manager.

### 1.3 O que os providers recebem

| Provider | Sem stream | Stream |
|---|---|---|
| Compatíveis com OpenAI (`llm/openai`; `xai` e `orcarouter` delegam) | `usage.{prompt_tokens, completion_tokens, total_tokens}`, `prompt_tokens_details.cached_tokens`, `completion_tokens_details.reasoning_tokens` | Só com `stream_options: {"include_usage": true}` → chunk final com `choices` vazio e `usage` |
| Anthropic (`llm/anthropic`) | `usage.{input_tokens, output_tokens, cache_creation_input_tokens, cache_read_input_tokens}` | `message_start.message.usage` (entrada) + `message_delta.usage` (saída, cumulativa) |
| Ollama (`llm/ollama`) | `prompt_eval_count`, `eval_count` | Os mesmos campos no objeto final `done: true` |
| Mock (`llm/mock`) | — | — (ganha um uso configurável para testes) |

`stream_options` já é chave reservada no `WithExtraBody`, então defini-la no cliente é coerente.

---

## 2. Objetivos

1. Todo token que o provider reportar numa chamada feita dentro do `Kickoff` (ou do `Flow.Run`) é contado, seja qual for o ponto de chamada.
2. Totais por **task**, por **agent** e por **crew** nos tipos de saída que já existem.
3. Uso por chamada no evento `llm_call_completed`.
4. Implementações de `LLM` de terceiros reportam uso com uma chamada de função, sem implementar interface nova.
5. Custo zero quando ninguém lê o uso: nenhuma alocação extra no caminho quente além de uma consulta ao context.

---

## 3. Esboço da API pública (pacote raiz)

### 3.1 Tipos

```go
// Usage é a contagem de tokens que um provider reportou para uma ou mais
// chamadas ao LLM. Campos que o provider não reporta ficam 0.
type Usage struct {
    InputTokens       int `json:"input_tokens,omitempty"`
    OutputTokens      int `json:"output_tokens,omitempty"`
    CacheReadTokens   int `json:"cache_read_tokens,omitempty"`   // parte de InputTokens (cached_tokens da OpenAI, cache_read da Anthropic)
    CacheWriteTokens  int `json:"cache_write_tokens,omitempty"`  // cache_creation_input_tokens da Anthropic
    ReasoningTokens   int `json:"reasoning_tokens,omitempty"`    // parte de OutputTokens (reasoning da OpenAI)
    Requests          int `json:"requests,omitempty"`            // chamadas ao LLM que reportaram uso
}

func (u Usage) TotalTokens() int    // InputTokens + OutputTokens (+ CacheWriteTokens, ver D-U3)
func (u *Usage) Add(o Usage)        // soma campo a campo
func (u Usage) IsZero() bool
```

### 3.2 Reporte (providers e LLMs próprios) — D-U1

```go
// ReportUsage registra u em todos os coletores presentes em ctx. Os
// providers chamam uma vez por requisição concluída, depois de decodificar
// a resposta. Sem coletor no ctx, não faz nada. Seguro para uso concorrente.
func ReportUsage(ctx context.Context, u Usage)
```

Esse é o contrato inteiro para quem implementa: **repasse o `ctx` recebido e chame `ReportUsage`**. Wrappers que delegam (`xai`, `orcarouter`, decorators do usuário) não mudam nada, porque já repassam o `ctx`.

### 3.3 Coleta (apps e núcleo) — D-U2

```go
// UsageCollector acumula Usage. O valor zero já está pronto para uso.
// Seguro para uso concorrente.
type UsageCollector struct { /* mu sync.Mutex; total Usage */ }

func (c *UsageCollector) Total() Usage

// ContextWithUsage anexa c ao ctx. Os coletores se aninham: um reporte
// chega a todos os coletores da cadeia (chamada → task → crew → app).
func ContextWithUsage(ctx context.Context, c *UsageCollector) context.Context
```

Fora do `Kickoff` (chamada direta a `llm.Call`, passos de `Flow` que chamam um LLM por conta própria), o app anexa seu próprio coletor. Dentro do `Kickoff`, o núcleo anexa os coletores sozinho (§4).

### 3.4 Resultados — D-U4

```go
type TaskOutput struct {
    // ... campos existentes ...
    Usage Usage // tokens de todas as chamadas ao LLM feitas para esta task (inclui retentativas, reparos e o avaliador de guardrail)
}

type CrewOutput struct {
    // ... campos existentes ...
    Usage        Usage            // Kickoff inteiro, inclui o manager hierárquico e chamadas de tasks que falharam
    UsageByAgent map[string]Usage // chave: Agent.Role; o manager aparece sob o seu role
}
```

Adicionar campos a structs exportadas é aditivo no contrato da v1 (quem usa literais com nome de campo não é afetado).

### 3.5 Eventos — D-U5

O `EventLLMCallCompleted` ganha o uso em `Attrs` (sem campo novo na struct):

```go
Attrs: {"input_tokens": 812, "output_tokens": 95, "cache_read_tokens": 512}
```

Só os campos diferentes de zero entram. Contagem de tokens é metadado, não conteúdo, então fica sempre ligada (ao contrário de `WithTraceBodies`).

---

## 4. Integração no núcleo

### 4.1 Cadeia de coletores

```
ctx do app ──(coletor opcional do app)
  └─ Kickoff: coletor da crew           → CrewOutput.Usage
       ├─ coletor por agent (mapa)      → CrewOutput.UsageByAgent
       └─ coletor por task              → TaskOutput.Usage
            └─ coletor por chamada      → Attrs do llm_call_completed (só nos wrappers de evento)
```

O `ReportUsage` percorre a cadeia no `ctx` e soma `u` em cada coletor. Cada coletor tem um mutex; reportes são raros (um por requisição), então a disputa é desprezível mesmo com waves Async.

### 4.2 Onde os coletores são anexados

| Ponto | Coletor |
|---|---|
| entrada do `Kickoff` | crew |
| entrada da execução de uma task (sequencial, staged, waves async, delegação hierárquica) | task + agent |
| chamada do manager hierárquico | agent (role do manager), sem task |
| `callLLMTextEvent` / `callLLMPlainEvent` | por chamada (só para o evento) |

Como o coletor da task está no `ctx`, os pontos sem wrapper em `loop.go`, `structured.go` e `crew.go` são contados sozinhos. Nenhum ponto de chamada precisa ser editado para os totais; só os wrappers de evento mudam, para ler o coletor da chamada.

### 4.3 Falhas e retentativas — D-U6

- O uso é contado quando o provider o reporta, **mesmo que a chamada falhe depois** (erro de parse, guardrail rejeitando, reparo). Os tokens foram cobrados.
- Uma task que falhou continua contando em `CrewOutput.Usage` e `UsageByAgent`, mas não tem `TaskOutput` (comportamento atual mantido); o uso dela só aparece nos totais da crew e nos eventos.
- Erros HTTP sem corpo de uso não reportam nada.

### 4.4 Streaming — D-U7

- `llm/openai`: o `CallStream` envia `stream_options: {"include_usage": true}` e reporta o chunk final de uso. Para gateways que rejeitam o campo, há uma opção para desligar (`WithStreamUsage(false)`), ligada por padrão.
- `llm/anthropic`: junta o uso de entrada do `message_start` com o uso de saída do último `message_delta`; reporta uma vez no `message_stop`.
- `llm/ollama`: reporta a partir do objeto `done: true`.
- O reporte acontece **antes** de enviar o chunk terminal `Done`, então quem para de ler no `Done` já vê os totais.
- Streams cancelados ou incompletos: reportam o uso que chegou (pode ser zero).

### 4.5 Outros consumidores

- **Exportação de traces:** `TaskTraceRecord` ganha `Usage *Usage \`json:"usage,omitempty"\``.
- **WebSearch:** as buscas web da OpenAI e da Anthropic também reportam uso (elas invocam o modelo). O endpoint de busca pura do Ollama não reporta nada.
- **Embeddings:** o `EmbeddingFunc` vem do app; o núcleo não conta. O app pode chamar `ReportUsage` dentro do seu embedder (documentado).
- **Flow:** `FlowResult` ganha `Usage Usage` (coletor anexado no `Run`; crews iniciadas nos passos se aninham sozinhas).

---

## 5. Notas por provider

| Provider | Mudança |
|---|---|
| `llm/openai` | Decodificar `usage` em `chatResponse` e `webSearchChatResponse`; mapear `cached_tokens` → `CacheReadTokens`, `reasoning_tokens` → `ReasoningTokens`; stream: `include_usage` + chunk final. |
| `llm/anthropic` | Decodificar `usage` em `messagesResponse` e na busca web; eventos de stream como no §4.4. |
| `llm/ollama` | Decodificar `prompt_eval_count` / `eval_count`. |
| `llm/xai`, `llm/orcarouter` | Nenhuma mudança (delegam com `ctx`); só testes. |
| `llm/mock` | Campo `Usage` (o mock é configurado por campos): reporta um uso fixo por chamada (para os testes do núcleo). |

Toda decodificação é tolerante: campo ausente ou `null` vale 0, nunca vira erro.

---

## 6. Arquivos afetados (previsão)

| Arquivo | Mudança |
|---|---|
| `usage.go` (novo) | `Usage`, `UsageCollector`, `ContextWithUsage`, `ReportUsage` |
| `crew.go` | `CrewOutput.Usage` / `UsageByAgent`, `TaskOutput.Usage`; anexar coletores no Kickoff, na entrada da task e na chamada do manager |
| `executor.go` | coletor por chamada + `Attrs` do evento |
| `flow.go` | `FlowResult.Usage` |
| `trace.go` | `TaskTraceRecord.Usage` |
| `llm/openai/*.go`, `llm/anthropic/*.go`, `llm/ollama/*.go`, `llm/mock/mock.go` | decodificar + reportar |
| `docs/llms.md`, `docs/crews.md` (+ pt-BR), `README*.md`, `CHANGELOG*.md`, `doc.go` | documentação |
| `examples/usage` (novo) | exemplo offline com mock, imprimindo os totais por task e da crew |

---

## 7. Segurança

- O uso não carrega conteúdo de prompt nem de saída, então é seguro em eventos e traces por padrão.
- O `ReportUsage` nunca pode entrar em pânico com um valor nil ou estranho no context; um tipo de coletor inválido no `ctx` é ignorado.
- Nenhum campo novo na rede, exceto `stream_options.include_usage` nos streams da OpenAI (com opção para desligar).

---

## 8. Testes e portões

### 8.1 Unitários / herméticos
- `Usage.Add` / `TotalTokens` / `IsZero`; concorrência do coletor (`-race`, 100 goroutines).
- Aninhamento: um reporte chega aos coletores da chamada, da task, do agent e da crew exatamente uma vez.
- Cada provider: respostas de fixture com uso completo, parcial e ausente (sem stream e com stream). Campos de cache da Anthropic; tokens em cache e de reasoning da OpenAI; contagens do Ollama.
- Caminhos do núcleo com o campo `Usage` do mock: sequencial, staged, waves async, hierárquico (manager contado sob o seu role), ReAct, tools nativas, saída estruturada com reparo, loop agêntico com avaliador, retentativa de guardrail, task que falhou.
- `Attrs` do evento presentes só quando o uso é diferente de zero.
- Sem coletor anexado: nenhuma alocação a mais no caminho do `Call` (benchmark).

### 8.2 Portões de qualidade (todo PR)
gofmt, vet, `test -race`, cobertura ≥ 90% nos pacotes tocados, govulncheck limpo, docs EN + pt-BR.

### 8.3 Aceitação
Uma crew que mistura ReAct, tools nativas, saída estruturada e loop agêntico reporta `CrewOutput.Usage` igual à soma do uso por chamada do mock, e cada `TaskOutput.Usage` é igual às chamadas feitas para aquela task.

---

## 9. Decisões

### 9.1 Propostas (confirmar antes da Fase 1)

| ID | Tema | Opções | Proposta |
|---|---|---|---|
| **D-U1** | Como os providers reportam | (A) sink no context `ReportUsage(ctx, u)` (B) interface opcional `UsageLLM` devolvendo uso por chamada (C) método `LastUsage()` no cliente | **A** — não muda interface, sobrevive a wrappers, é seguro com concorrência. (C) tem race com waves Async; (B) exige um método paralelo para cada estilo de chamada. |
| **D-U2** | Formato do coletor | (A) `*UsageCollector` concreto (B) interface `UsageSink` | **A** — mais simples; um app que precise de tratamento próprio lê `Total()` ou escuta os eventos. |
| **D-U3** | `TotalTokens` e cache | (A) entrada + saída (B) entrada + saída + escrita de cache | **A**, com `CacheReadTokens` documentado como parte da entrada e `CacheWriteTokens` reportado à parte (a Anthropic cobra por cima). Bate com o "total" de cada provider. |
| **D-U4** | Chave do agent | (A) `Agent.Role` (B) identidade do ponteiro (C) novo `Agent.ID` | **A** — o role já é a chave legível em eventos e saídas; roles repetidos somam juntos (documentado). |
| **D-U5** | Formato do evento | (A) chaves em `Attrs` (B) novo campo `CrewEvent.Usage` | **A** — mantém `CrewEvent` estável; o JSON continua plano. |
| **D-U6** | Chamadas que falham | (A) contar o que o provider reportou (B) contar só saídas bem-sucedidas | **A** — reflete a cobrança. |
| **D-U7** | Uso em stream na OpenAI | (A) ligado por padrão + opção para desligar (B) desligado por padrão | **A** — senão crews com streaming mostram uso zero; a opção serve para gateways que rejeitam `stream_options`. |
| **D-U8** | Custo / preço | (A) fora do núcleo (B) tabela de preços no núcleo | **A** — preços mudam; o app multiplica o `Usage` pela própria tabela. |
| **D-U9** | Totais de Flow | (A) `FlowResult.Usage` (B) nenhum | **A** — barato, mesmo coletor. |
| **D-U10** | Exportação de traces | (A) `TaskTraceRecord.Usage` sempre (B) só com bodies | **A** — é metadado, não conteúdo. |

### 9.2 Em aberto (spike durante a Fase 1)
- Todos os gateways compatíveis com OpenAI que documentamos (OrcaRouter, Groq, Ollama `/v1`) aceitam `stream_options`? Define se o padrão do D-U7 fica ligado.
- Streams da Anthropic via OrcaRouter: mesmo formato de `message_delta.usage`?

---

## 10. Ordem de implementação

1. **PR 1 — núcleo:** `usage.go`, coletores no Kickoff / task / manager / chamada, campos de saída, `Attrs` do evento, trace, flow, campo `Usage` do mock; testes do núcleo.
2. **PR 2 — providers sem stream:** OpenAI, Anthropic, Ollama (+ busca web).
3. **PR 3 — providers com stream:** `include_usage`, eventos de stream da Anthropic, objeto final do Ollama; `WithStreamUsage`.
4. **PR 4 — docs e release:** guias EN + pt-BR, `examples/usage`, CHANGELOG, "What's new" no README, corte da **v1.2.0**.

Cada PR pode ser lançado sozinho: só o PR 1 já funciona para LLMs próprios que chamem `ReportUsage`.

---

## 11. Plano de documentação

- `docs/llms.md`: seção "Token usage" — ler os totais, `ReportUsage` para LLMs próprios, tabela de suporte por provider, notas de streaming e a opção de desligar.
- `docs/crews.md`: `CrewOutput.Usage` / `UsageByAgent`, `TaskOutput.Usage`, semântica de falhas.
- `docs/concurrency.md`: coletores são seguros com concorrência; waves Async somam certo.
- Espelhos pt-BR de tudo acima.

---

## 12. Versionamento e compatibilidade

Só adições: tipos, funções, campos de struct, um atributo de evento e uma opção de provider. Nenhuma assinatura ou default muda, exceto que as requisições de stream da OpenAI passam a enviar `stream_options.include_usage` (D-U7) — uma adição na rede com opção para desligar, avisada no CHANGELOG. Sai como **v1.2.0**.

---

## 13. Fora do escopo / depois

- **Orçamentos:** `Crew.MaxTokens` / limites por task que cancelam o context quando estourados (sobre a mesma cadeia de coletores).
- Helpers de custo com tabela de preços fornecida pelo app.
- Atribuição por tool (qual chamada de tool causou quais tokens de LLM).
- Uso de servidores MCP que chamam LLMs internamente (não dá para observar daqui).

---

## 14. Resumo

Os providers já recebem a contagem de tokens e a descartam. Este plano adiciona um canal de reporte via context (`ReportUsage`) que todo provider e LLM próprio pode usar sem mudar interface nenhuma, coletores que o núcleo anexa por chamada, task, agent e crew, e os resultados em `TaskOutput`, `CrewOutput`, `FlowResult`, eventos e traces. Cabe no contrato aditivo da v1 e sai como v1.2.0 em quatro PRs pequenos.
