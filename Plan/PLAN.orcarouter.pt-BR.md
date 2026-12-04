# Plano — Provedor OrcaRouter (`llm/orcarouter`)

> **Languages:** [English](PLAN.orcarouter.md) · **Português** (atual)

> **Status:** Implementado (não lançado)
> **Escopo:** Adicionar o OrcaRouter (https://www.orcarouter.ai) como opção de
> provedor de primeira classe, como um wrapper fino sobre `llm/openai` (mesmo
> padrão do `llm/xai`), mais dois hooks aditivos pequenos em `llm/openai`
> (headers estáticos e campos `extra_body` de gateway). Zero novas dependências.

---

## 1. Por que OrcaRouter

O OrcaRouter é um gateway de IA compatível com OpenAI: uma chave e uma base
URL na frente de 200+ modelos (OpenAI, Anthropic, Google, DeepSeek, Qwen, Z.AI,
…), com **zero markup por token**, roteamento automático (`orcarouter/auto`),
cadeias de fallback, afinidade de sessão e controles opcionais de
privacidade/segurança.

Para o crewai-go isso significa rodar os mesmos agentes contra vários
fornecedores sem mudar código, e optar por seleção automática de modelo ou uma
cadeia de fallback com duas opções extras.

### 1.1 Fatos verificados do provedor

| Item | Valor |
|---|---|
| Base URL compatível com OpenAI | `https://api.orcarouter.ai/v1` |
| Endpoint de chat | `POST /chat/completions` (formato OpenAI padrão) |
| Base URL do protocolo Anthropic | `https://api.orcarouter.ai/v1` (`POST /v1/messages`; o client anexa `/messages`) |
| Autenticação | `Authorization: Bearer sk-orca-...` |
| Prefixo da chave | `sk-orca-` |
| Nomes de modelo | `vendor/model` (ex.: `anthropic/claude-opus-4.8`, `openai/gpt-6.2-sol`) |
| Roteamento automático | `orcarouter/auto` |
| Cadeia de fallback | `extra_body.models` (máx. 5) + `extra_body.route: "fallback"` |
| Afinidade de sessão | header `X-OrcaRouter-Session-Id` |
| Metadados de resposta | headers `X-Orca-*` (modelo resolvido, nível/modelo de fallback, tier de sessão) |
| Streaming | SSE em Chat Completions (fallback só antes do primeiro byte) |
| Tool calling | formato OpenAI `tools` / `tool_calls` |
| Busca web | `web_search_options` (modelos com busca) |
| Saída estruturada | `response_format` (JSON schema) — fora do escopo deste plano |

Fontes: <https://docs.orcarouter.ai/integrations/overview>,
<https://docs.orcarouter.ai/routing/model-fallbacks>,
<https://docs.orcarouter.ai/routing/session-affinity>,
<https://docs.orcarouter.ai/compatibility/openai-sdk>.

---

## 2. Objetivos e Restrições

### 2.1 Objetivos

1. Pacote `llm/orcarouter` com `New(model)` e `NewAuto()`, usando por padrão
   `ORCAROUTER_API_KEY` e `https://api.orcarouter.ai/v1`.
2. Implementar `LLM`, `ToolCallingLLM`, `StreamingLLM` e `WebSearcher`
   delegando ao `llm/openai` (sem duplicar código HTTP).
3. Helpers tipados para os ajustes específicos do OrcaRouter úteis a agentes:
   afinidade de sessão (`WithSessionID`) e cadeias de fallback
   (`WithFallbackModels`).
4. Reaproveitar todas as propriedades de segurança do client OpenAI: limite de
   tamanho da resposta, sem eco do corpo de erro, contexto em todo I/O,
   `*http.Client` injetável.
5. Testes herméticos (`httptest`), docs bilíngues, exemplo e changelog.

### 2.2 Restrições (devem ser preservadas)

| Restrição | Como é garantida |
|---|---|
| Zero dependências externas | `go.mod` inalterado. |
| Core agnóstico de LLM | Apenas um novo subpacote `llm/*`; nenhuma mudança no core. |
| Comentários em inglês, sem acentos | Godoc, erros e identificadores. |
| Testes herméticos | `httptest.NewServer`; sem rede real. |
| Functional options | Mesmo estilo de `llm/openai` / `llm/xai`. |
| Compatibilidade retroativa | Adições em `llm/openai` são aditivas; requisições existentes ficam byte a byte iguais quando as novas opções não são usadas. |
| Segurança de credenciais | Nunca ecoar corpos de resposta; headers estáticos não podem sobrescrever `Authorization`. |
| Docs bilíngues | `README`, `docs/llms.md`, `PLAN` em EN + PT. |

### 2.3 Fora de escopo (v1)

- Endpoints de imagem / vídeo / TTS / áudio.
- OpenAI Responses API e protocolo nativo Gemini.
- Buscar o catálogo de modelos (`GET /v1/models`).
- Routing DSL, named routers, guardrails, firewall, administração de BYOK.
- Observabilidade de headers de resposta (`X-Orca-*` em `Trace`/eventos) — ver
  decisões em aberto.

---

## 3. Design

### 3.1 Forma

Espelhar o `llm/xai`: um struct `Client` embrulhando `*openai.Client`, expondo
apenas os padrões e opções específicos do OrcaRouter, delegando todas as
chamadas.

```
llm/orcarouter  ──delega──▶  llm/openai  ──HTTP──▶  api.orcarouter.ai/v1
```

### 3.2 Hooks aditivos em `llm/openai`

Duas capacidades genéricas de gateway faltam no client OpenAI atual:

```go
// WithHeader sets a static HTTP header sent with every request. The
// Authorization header cannot be overridden (ignored).
func WithHeader(key, value string) Option

// WithHeaders merges static HTTP headers sent with every request.
func WithHeaders(headers map[string]string) Option

// WithExtraBody merges gateway-specific fields into the JSON request body.
// Core protocol keys (model, messages, temperature, tools, stream, and
// their variants) are reserved and silently ignored in extras.
func WithExtraBody(fields map[string]any) Option
```

Notas de implementação:

- Headers são aplicados **depois** de `Content-Type` e `Authorization`, com
  checagem case-insensitive que descarta qualquer sobrescrita de
  `Authorization`.
- `WithExtraBody` mescla serializando a requisição tipada para JSON,
  decodificando em `map[string]any`, mesclando os extras (chaves reservadas
  ignoradas) e serializando de novo. Um helper compartilhado
  `encodeRequest(payload any, extra map[string]any)` mantém os quatro pontos de
  chamada (Call, CallWithTools, CallStream, WebSearch) consistentes.
- Sem headers/extras configurados, o caminho rápido não muda (sem
  marshal→map), preservando comportamento e alocações atuais.

O OrcaRouter espera a cadeia de fallback **aninhada** em um objeto `extra_body`
de topo (schema OpenAPI `OrcaExtraBody`), então o wrapper passa
`WithExtraBody(map[string]any{"extra_body": ...})` em vez de achatar
`models`/`route` na raiz.

Esses hooks servem além do OrcaRouter (o `HTTP-Referer`/`X-Title` do
OpenRouter, `api-version` do Azure, metadados do LiteLLM), então pertencem ao
`llm/openai`.

### 3.3 API do `llm/orcarouter`

```go
// Package orcarouter implements crewai.LLM for OrcaRouter, an
// OpenAI-compatible AI gateway (https://www.orcarouter.ai).
package orcarouter

const (
    // DefaultBaseURL is the OpenAI-compatible OrcaRouter endpoint.
    DefaultBaseURL = "https://api.orcarouter.ai/v1"

    // AutoModel lets OrcaRouter pick a model per request.
    AutoModel = "orcarouter/auto"
)

type Client struct {
    inner *openai.Client
}

// New creates a client for a vendor/model id (e.g. "anthropic/claude-opus-4.8").
// If no key is passed, ORCAROUTER_API_KEY is used.
func New(model string, opts ...Option) *Client

// NewAuto is New(orcarouter.AutoModel, opts...).
func NewAuto(opts ...Option) *Client

// Options
func WithAPIKey(key string) Option
func WithBaseURL(url string) Option
func WithTemperature(t float64) Option
func WithHTTPClient(h *http.Client) Option
func WithHeaders(headers map[string]string) Option
func WithSessionID(id string) Option                 // X-OrcaRouter-Session-Id
func WithFallbackModels(models ...string) Option     // extra_body.models + route=fallback

// Delegação
func (c *Client) Call(ctx, messages) (string, error)
func (c *Client) CallWithTools(ctx, messages, tools) (*crewai.ToolCallResponse, error)
func (c *Client) CallStream(ctx, messages) <-chan crewai.StreamChunk
func (c *Client) WebSearch(ctx, query string, max int) ([]crewai.SearchHit, error)
func (c *Client) Model() string
```

Asserções em tempo de compilação:

```go
var (
    _ crewai.LLM            = (*Client)(nil)
    _ crewai.ToolCallingLLM = (*Client)(nil)
    _ crewai.StreamingLLM   = (*Client)(nil)
    _ crewai.WebSearcher    = (*Client)(nil)
)
```

### 3.4 Protocolo Anthropic (caminho documentado, sem novo pacote)

Modelos Claude já podem ser acessados pelo `llm/anthropic` apontando a base URL
para o OrcaRouter (o client anexa `/messages`):

```go
llm := anthropic.New("anthropic/claude-opus-4.8",
    anthropic.WithBaseURL("https://api.orcarouter.ai/v1"),
    anthropic.WithAPIKey(os.Getenv("ORCAROUTER_API_KEY")))
```

A v1 documenta isso; um construtor `NewAnthropic` dentro do `llm/orcarouter`
fica adiado (decisão O-4) para evitar dois clients com protocolos de wire
diferentes no mesmo pacote.

### 3.5 Uso

```go
// Roteamento automático, com cadeia de fallback e afinidade de sessão.
llm := orcarouter.NewAuto(
    orcarouter.WithFallbackModels(
        "openai/gpt-6.2-sol",
        "anthropic/claude-opus-4.8",
        "google/gemini-4-carbon",
    ),
    orcarouter.WithSessionID("crew-42"),
)

agent := crewai.NewAgent("Pesquisador", "Encontre a resposta", "Seja preciso", llm)
```

Corpo da requisição gerado (trecho):

```json
{
  "model": "orcarouter/auto",
  "messages": [ ... ],
  "temperature": 0.7,
  "extra_body": {
    "models": ["openai/gpt-6.2-sol", "anthropic/claude-opus-4.8", "google/gemini-4-carbon"],
    "route": "fallback"
  }
}
```

Header: `X-OrcaRouter-Session-Id: crew-42`.

### 3.6 Tabela de mapeamento

| crewai-go | OrcaRouter |
|---|---|
| `orcarouter.New("openai/gpt-6.2-sol")` | `model: "openai/gpt-6.2-sol"` |
| `orcarouter.NewAuto()` | `model: "orcarouter/auto"` |
| `WithFallbackModels(a,b,c)` | `extra_body.models`, `extra_body.route="fallback"` (≤5, excedente ignorado) |
| `WithSessionID(id)` | `X-OrcaRouter-Session-Id: id` |
| `WithHeaders(...)` | headers arbitrários (`Authorization` protegido) |
| `CallWithTools` | `tools` / `tool_calls` (formato OpenAI inalterado) |
| `CallStream` | `stream:true` + SSE (`choices[].delta.content`) |
| `WebSearch` | `web_search_options` (exige modelo com busca) |

### 3.7 Tratamento de erros e segurança

- Credenciais ausentes → `orcarouter: missing credentials (set ORCAROUTER_API_KEY, use WithAPIKey)`.
- Erros delegados mantêm o prefixo `openai:`; o wrapper não re-embrulha (para
  manter `errors.Is`/comparação de string estáveis).
- Nunca ecoar o corpo da resposta em não-200 (herdado do `llm/openai`).
- Limitar leitura com `crewai.MaxProviderResponseBytes` (herdado).
- `WithHeader("Authorization", ...)` é ignorado, evitando troca/leak acidental
  de credencial.
- IDs de sessão são opacos; são hasheados upstream e nunca logados por nós.
- Documentar que cadeias de fallback reduzem a transparência sobre qual modelo
  respondeu; `X-Orca-Fallback-Model` é a fonte da verdade upstream (não exposta
  na v1).

---

## 4. Mudanças de Arquivos

| Arquivo | Mudança | Descrição |
|---|---|---|
| `llm/orcarouter/orcarouter.go` | **Novo** | `Client`, constantes, opções, delegação, asserções de compilação. |
| `llm/orcarouter/orcarouter_test.go` | **Novo** | Testes herméticos: padrões, auth, path, modelo, header de sessão, corpo de fallback, tool calls, streaming, busca web, chave ausente. |
| `llm/orcarouter/coverage_test.go` | **Novo** | Cobertura de opções e caminhos de erro (paridade com `llm/xai`). |
| `llm/openai/openai.go` | **Modificado** | Adicionar `WithHeader`, `WithHeaders`, `WithExtraBody`, helper `encodeRequest`; aplicar headers nos quatro builders de requisição. |
| `llm/openai/headers_test.go` | **Novo** | Headers aplicados; sobrescrita de `Authorization` ignorada; extras mesclados; chaves reservadas ignoradas; caminho rápido sem extras inalterado. |
| `examples/orcarouter/main.go` | **Novo** | Agente com roteamento automático e uma tool, `ORCAROUTER_API_KEY`, override por `ORCAROUTER_MODEL`. |
| `docs/llms.md` | **Modificado** | Seção OrcaRouter (OpenAI + protocolo Anthropic, auto, fallback, sessão). |
| `docs/pt-BR/llms.md` | **Modificado** | Espelho em português. |
| `README.md` | **Modificado** | Lista de imports, snippet, linha na tabela de provedores. |
| `README.pt-BR.md` | **Modificado** | Espelho em português. |
| `doc.go` | **Modificado** | Lista de provedores (`llm/orcarouter` delega ao client compatível com OpenAI). |
| `CHANGELOG.md` | **Modificado** | Entrada em `[Unreleased]` → `### Added`. |
| `CHANGELOG.pt-BR.md` | **Modificado** | Espelho em português. |
| `Plan/PLAN.md` | **Modificado** | Linha do roadmap: provedor entregue. |
| `Plan/PLAN.pt-BR.md` | **Modificado** | Espelho em português. |

Nenhuma mudança em `load.go`: crews declarativas já recebem instâncias de LLM
via `WithLLMMap`, então um client OrcaRouter pode ser registrado com qualquer
nome.

---

## 5. Plano de Testes

Todos os testes usam `httptest.NewServer`; sem rede real.

### 5.1 `llm/orcarouter`

| Teste | Descrição |
|---|---|
| `TestDefaultBaseURL` | Sem `WithBaseURL` → requisição vai para `api.orcarouter.ai/v1/chat/completions` (padrão afirmado por constante/struct; `httptest` onde há override de URL). |
| `TestEnvAPIKey` | `t.Setenv("ORCAROUTER_API_KEY", "sk-orca-x")` → `Authorization: Bearer sk-orca-x`. |
| `TestMissingKey` | Sem chave → erro mencionando `ORCAROUTER_API_KEY`. |
| `TestNewAuto` | `Model() == "orcarouter/auto"` e corpo `model == "orcarouter/auto"`. |
| `TestSessionID` | `WithSessionID("conv-1")` → `X-OrcaRouter-Session-Id: conv-1`. |
| `TestFallbackModels` | `WithFallbackModels("a","b")` → `extra_body.models == ["a","b"]`, `extra_body.route == "fallback"`. |
| `TestFallbackModelsCap` | Mais de 5 modelos → truncado em 5 (regra do provedor espelhada no client). |
| `TestCallWithTools` | Definições de tools encaminhadas; `tool_calls` normalizados em `crewai.ToolCall`. |
| `TestCallStream` | Chunks SSE mapeados para `StreamChunk` e `Done`. |
| `TestWebSearch` | Delega e parseia anotações `url_citation`. |
| `TestHeaders` | Header customizado presente; sobrescrita de `Authorization` ignorada. |
| `TestModel` | `Model()` retorna o id configurado. |

### 5.2 `llm/openai` (novos hooks)

| Teste | Descrição |
|---|---|
| `TestWithHeader` | Header presente em `Call`, `CallWithTools`, `CallStream`, `WebSearch`. |
| `TestWithHeaderAuthorizationIgnored` | `WithHeader("Authorization", "evil")` mantém o bearer token real. |
| `TestWithExtraBody` | Campo extra aparece no JSON junto aos campos padrão. |
| `TestWithExtraBodyReserved` | `model`/`messages`/`temperature`/`tools`/`stream` nos extras são ignorados. |
| `TestNoExtrasFastPath` | Sem as novas opções, o corpo é igual ao anterior (JSON golden). |

### 5.3 Exemplo

`examples/orcarouter/main.go`:

- Usa `orcarouter.NewAuto()` (ou `ORCAROUTER_MODEL` se definido).
- Adiciona uma tool para mostrar `ToolCallingLLM` funcionando pelo gateway.
- Falha com mensagem clara quando `ORCAROUTER_API_KEY` não existe (mantém
  `go run ./examples/...` seguro em CI).

---

## 6. Plano de Documentação

1. `docs/llms.md` — nova seção "OrcaRouter (gateway)" após xAI:
   - Setup de uma linha, `orcarouter/auto`, nomenclatura `vendor/model`.
   - Opções de cadeia de fallback e afinidade de sessão.
   - Snippet do protocolo Anthropic (`anthropic.WithBaseURL`).
   - Nota: streaming suportado; fallback só vale antes do primeiro byte.
2. `README.md` — linha na tabela de provedores (`llm/orcarouter`,
   `ORCAROUTER_API_KEY`), lista de imports, snippet de 5 linhas.
3. `doc.go` — adicionar `llm/orcarouter` à lista de provedores.
4. `Plan/PLAN.md` — marcar o provedor como entregue no roadmap.
5. `CHANGELOG.md` — em `[Unreleased]`:

```
### Added
- **OrcaRouter provider (`llm/orcarouter`)**: OpenAI-compatible gateway
  (`https://api.orcarouter.ai/v1`) with `orcarouter/auto` routing,
  fallback chains (`WithFallbackModels`) and session affinity
  (`WithSessionID`). `llm/openai` gained `WithHeader`/`WithHeaders`/
  `WithExtraBody` for gateway-specific extensions.
```

---

## 7. Ordem de Implementação

1. `llm/openai/openai.go` — `WithHeader`, `WithHeaders`, `WithExtraBody`,
   `encodeRequest`; ligar nos quatro builders.
2. `llm/openai/headers_test.go` — hooks, chaves reservadas, proteção de
   `Authorization`, golden do caminho rápido.
3. `llm/orcarouter/orcarouter.go` — client, constantes, opções, delegação.
4. `llm/orcarouter/orcarouter_test.go` + `coverage_test.go`.
5. `examples/orcarouter/main.go`.
6. `docs/llms.md` + `docs/pt-BR/llms.md`.
7. `README.md` + `README.pt-BR.md` + `doc.go`.
8. `CHANGELOG.md` + `CHANGELOG.pt-BR.md` + `Plan/PLAN.md` + `Plan/PLAN.pt-BR.md`.
9. `go vet ./... && go test ./...` (tudo hermético).

---

## 8. Decisões em Aberto

| ID | Decisão | Opções | Recomendação |
|---|---|---|---|
| O-1 | Modelo padrão quando o chamador omite | Exigir `New(model)` vs adicionar `NewAuto()` | **Adicionar `NewAuto()`** e manter `New(model)` explícito; a constante `AutoModel` documenta o slug. |
| O-2 | Nome da env var | `ORCAROUTER_API_KEY` vs `ORCA_API_KEY` | **`ORCAROUTER_API_KEY`** — casa com o nome do produto e com os exemplos da doc. |
| O-3 | Suporte a cadeia de fallback | v1 vs adiado | **v1** — é o recurso de gateway mais valioso para crews e só precisa de `extra_body`. Limitar a 5 no client. |
| O-4 | Construtor do protocolo Anthropic | Documentar `llm/anthropic` vs adicionar `orcarouter.NewAnthropic` | **Documentar primeiro**; adicionar o construtor só se precisarem de `max_tokens`/paridade de content blocks num único import. |
| O-5 | Expor headers `X-Orca-*` | Ignorar vs expor em `Trace`/eventos | **Ignorar na v1**; a interface `LLM` não tem canal de metadados. Revisitar com uma interface de metadados de provedor. |
| O-6 | Helper de catálogo (`GET /v1/models`) | Adicionar vs pular | **Pular na v1** — adiciona superfície de API sem relação com execução de agente. |
| O-7 | Temperatura padrão | 0.7 (padrão do client OpenAI) vs omitir (padrão do provedor) | **Manter 0.7** por consistência; documentar que `WithTemperature` existe. |
| O-8 | Headers extras no streaming | Suportar vs omitir | **Suportar** — um único caminho de código para todas as requisições; testado explicitamente. |
