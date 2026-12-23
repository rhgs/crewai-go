# crewai-go

> **Languages:** [English](README.md) · **Português** (atual)

[![Go Reference](https://pkg.go.dev/badge/github.com/rhgs/crewai-go.svg)](https://pkg.go.dev/github.com/rhgs/crewai-go)
[![CI](https://github.com/rhgs/crewai-go/actions/workflows/ci.yml/badge.svg)](https://github.com/rhgs/crewai-go/actions/workflows/ci.yml)
[![codecov](https://codecov.io/gh/rhgs/crewai-go/graph/badge.svg)](https://codecov.io/gh/rhgs/crewai-go)
[![Release](https://img.shields.io/github/v/release/rhgs/crewai-go?label=release)](https://github.com/rhgs/crewai-go/releases)
[![Go Version](https://img.shields.io/github/go-mod/go-version/rhgs/crewai-go)](https://github.com/rhgs/crewai-go/blob/main/go.mod)
[![Last Commit](https://img.shields.io/github/last-commit/rhgs/crewai-go)](https://github.com/rhgs/crewai-go/commits)
[![Zero Dependencies](https://img.shields.io/badge/dependencies-zero-success)](https://pkg.go.dev/github.com/rhgs/crewai-go)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](https://github.com/rhgs/crewai-go/blob/main/LICENSE)
[![Mentioned in Awesome Go](https://awesome.re/mentioned-badge.svg)](https://github.com/avelino/awesome-go)

<p align="center">
  <img src="gopher.jpg" alt="capa do crewai-go" width="600">
</p>

**Orquestração de agentes de IA autônomos e colaborativos, em Go.**

`crewai-go` é um port idiomático em Go do framework [CrewAI](https://github.com/crewAIInc/crewAI). Ele permite montar equipes (_crews_) de agentes com papéis distintos que colaboram — de forma sequencial ou hierárquica — para concluir tarefas complexas usando modelos de linguagem (LLMs).

> Feito com **zero dependências externas** — apenas a biblioteca padrão do Go. Fácil de instalar, auditar e integrar.

---

## Sumário

- [Por que crewai-go](#por-que-crewai-go)
- [Conceitos](#conceitos)
- [Instalação](#instalação)
- [Início rápido](#início-rápido)
- [Provedores de LLM](#provedores-de-llm)
- [Ferramentas](#ferramentas)
- [Native tool calling](#native-tool-calling)
- [Web search](#web-search)
- [Logging](#logging)
- [Processos: sequencial, hierárquico e em estágios](#processos-sequencial-hierárquico-e-em-estágios)
- [Agentic loop](#agentic-loop)
- [Saída estruturada](#saída-estruturada)
- [Guardrails](#guardrails)
- [Hooks de execução](#hooks-de-execução)
- [Facts e proveniência](#facts-e-proveniência)
- [MCP](#mcp-model-context-protocol)
- [Flows](#flows)
- [Progresso e warnings](#progresso-e-warnings)
- [Delegação entre agents](#delegação-entre-agents)
- [Memória](#memória)
- [Exemplos](#exemplos)
- [Documentação](#documentação)
- [Testes](#testes)
- [Comparação com o CrewAI (Python)](#comparação-com-o-crewai-python)
- [Compatibilidade](#compatibilidade)
- [Escopo da v1 (de propósito)](#escopo-da-v1-de-propósito)
- [Contribuindo](#contribuindo)
- [Licença](#licença)
- [Changelog](#changelog)

---

## Por que crewai-go

- 🧩 **API simples e composável** — `Agent`, `Task`, `Crew`, `Tool`, `LLM`, mais `Flow[S]` tipado.
- ⚡ **Sem dependências** — só stdlib; builds pequenos e rápidos.
- 🔌 **Qualquer LLM** — OpenAI (e compatíveis: Ollama, Groq, Azure…), Anthropic (Claude), OrcaRouter (gateway) e qualquer implementação sua da interface `LLM`.
- 🛠️ **Ferramentas via ReAct** — agentes raciocinam e chamam ferramentas em texto.
- 📋 **Saída estruturada** — tarefas podem exigir JSON validado contra um JSON Schema, com loop de reparo limitado.
- 🛡️ **Guardrails** — validação pós-saída em código que bloqueia publicação de saídas que violam invariantes de negócio.
- 📌 **Facts e proveniência** — tipo Fact de primeira classe, populado apenas por ferramentas conectoras determinísticas, nunca pelo LLM, com metadados de proveniência completos.
- 🔧 **Native tool calling** — use function calling nativa do provedor (OpenAI, Anthropic, Ollama, xAI, OrcaRouter) em vez de ReAct baseado em texto (opt-in via `Agent.ToolMode`), com observabilidade de traces.
- 🔍 **Web search** — busque a web via `WebSearcher` (Ollama, OpenAI, Anthropic, xAI, OrcaRouter) com `crewai.SearchWeb`, ou via `WebSearchTool` no loop ReAct com 6 provedores (Wikipedia, LangSearch, Serpstack, DuckDuckGo, Google, Brave) e proteção SSRF.
- 📝 **Logging estruturado** via `log/slog` da stdlib — injetar `*slog.Logger` customizado em `Crew` e `Agent`, com fallback para o `Verbose` legado.
- ⚡ **Waves assíncronas (v0.6)** — `Task.Async` se sobrepõe em
  Sequential/Hierarchical; `Task.Context` é a DAG; **fold por ordem de
  declaração após a barreira da wave** (nunca ordem de conclusão). `NewCrew`
  usa `AsyncMaxWorkers = 8`.
- 🧱 **Paralelismo seguro a semantic races** — grupos Staged/Async são
  independentes em voo; barreira + merge por índice de declaração; AutoSave de
  Memory commita na barreira em ordem de declaração (D-M7). `-race` é
  necessário, não suficiente — veja
  [docs/pt-BR/concurrency.md](docs/pt-BR/concurrency.md).
- 🧠 **Memória** entre tarefas e **contexto** encadeável — `MemoryStore`
  plugável, `FileStore` durável (JSONL), embeddings opcionais + recall por
  cosseno. Prefira `WithContext` para merge de irmãos paralelos; inject de
  Memory vê só o snapshot **commitado**.
- 👔 **Processo hierárquico** com gerente que delega dinamicamente.
- 🪜 **Processo em estágios (Staged)** — estágios em sequência, tarefas do
  estágio em paralelo; mesmo contrato de barreira/fold das waves Async.
- 🔁 **Agentic loop** — ciclo opcional Planejar-Executar-Avaliar-Refinar com autoavaliação e refinamento iterativo.
- 🔌 **MCP** — conecte a servidores Model Context Protocol e exponha as tools como `crewai.Tool` (schema preservado).
- 📡 **Progresso e warnings** — callbacks `WithProgress` em tempo real e warnings não-fatais por tarefa.
- 🌊 **Streaming** — `StreamingLLM` opcional + `Crew.WithStream` para deltas de tokens da resposta final (ReAct/native sem tools); demux Task/Agent em waves Async.
- 🧮 **Uso de tokens** — tokens reportados pelo provider (entrada, saída, cache, reasoning) por tarefa, agente e crew em todo caminho de chamada, inclusive streaming.
- 🪝 **Hooks de execução** — interceptam toda chamada ao modelo e às tools para observar, editar ou bloquear: aprovação de tools, redação de prompts, filtro de respostas. Fail-closed.
- 🔀 **Flows** — runner event-driven tipado `Flow[S]` (`Start` / `Listen` / `Router`) que compõe crews como steps sem substituir Sequential/Hierarchical/Staged; checkpoints opcionais e `Resume` depois de um crash ou deploy.
- 📊 **Eventos de lifecycle** — `WithEvents` / `CrewEvent` telemetria de metadados (llm_call, turns ReAct, repairs) junto com Progress.
- ✅ **Testável** — LLM mock incluído; ~90% de cobertura no núcleo.

## Conceitos

| Conceito     | O que é                                                                 |
|--------------|-------------------------------------------------------------------------|
| **Agent**    | Um trabalhador com papel, objetivo, história, um LLM e ferramentas.     |
| **Task**     | Uma unidade de trabalho com descrição, saída esperada e responsável.    |
| **Crew**     | A equipe: agrupa agentes e tarefas e as orquestra.                      |
| **Process**  | Estratégia de execução: `Sequential` (alias `DAG`), `Hierarchical` ou `Staged`. |
| **Tool**     | Uma capacidade que o agente pode invocar (cálculo, busca, API…).        |
| **LLM**      | Abstração do modelo de linguagem. Vários provedores prontos.            |
| **Memory**   | Bag de curto prazo + `MemoryStore` plugável (FileStore, embeddings).   |
| **StructuredOutput** | Configura uma tarefa para exigir JSON validado por um JSON Schema. |
| **Guardrail** | Hook de validacao pos-saida que bloqueia publicacao de saidas invalidas. |
| **Fact** | Dado de um conector deterministico com proveniencia (fonte, hash). |
| **FactSource** | Interface opcional para tools que produzem Facts. |
| **ToolMode** | Estrategia de execucao de tools: `"react"` (padrao) ou `"native"`. |
| **ToolCallingLLM** | Interface LLM opcional para function calling nativo. |
| **StreamingLLM** | Interface opcional de LLM para streaming de tokens (`CallStream`). |
| **StreamChunk** | Unidade de stream: `Delta`, `Task`, `Agent`, `Done`, `Err`. |
| **CrewEvent** | Registro de lifecycle (só metadados) para telemetria `WithEvents`. |
| **Flow[S]** | Runner event-driven sobre estado tipado (`Start` / `Listen` / `Router`). |
| **ToolTrace** | Registra cada chamada nativa de tool (nome, args, output, duracao). |

## Instalação

Requer **Go 1.26+**.

```bash
go get github.com/rhgs/crewai-go@latest
```

No seu código:

```go
import "github.com/rhgs/crewai-go"
```

## Início rápido

```go
package main

import (
	"context"
	"fmt"
	"log"

	"github.com/rhgs/crewai-go"
	"github.com/rhgs/crewai-go/llm/openai"
)

func main() {
	// 1. Escolha um LLM (usa OPENAI_API_KEY do ambiente).
	llm := openai.New("gpt-4o-mini")

	// 2. Crie um agente.
	poeta := crewai.NewAgent(
		"Poeta",
		"Escrever poemas curtos e memoráveis",
		"Você é um poeta premiado, mestre da concisão.",
		llm,
	)

	// 3. Defina uma tarefa.
	tarefa := crewai.NewTask(
		"Escreva um haikai sobre a linguagem Go.",
		"Um haikai (3 versos) em português.",
		poeta,
	)

	// 4. Monte a crew e execute.
	crew := crewai.NewCrew([]*crewai.Agent{poeta}, []*crewai.Task{tarefa})
	out, err := crew.Kickoff(context.Background(), nil)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(out.Final)
}
```

```bash
export OPENAI_API_KEY=sk-...
go run .
```

## Provedores de LLM

Qualquer tipo que implemente a interface abaixo funciona:

```go
type LLM interface {
	Call(ctx context.Context, messages []Message) (string, error)
	Model() string
}
```

Prontos para uso:

```go
import (
	"github.com/rhgs/crewai-go/llm/openai"
	"github.com/rhgs/crewai-go/llm/anthropic"
	"github.com/rhgs/crewai-go/llm/ollama"
	"github.com/rhgs/crewai-go/llm/orcarouter"
	"github.com/rhgs/crewai-go/llm/xai"
	"github.com/rhgs/crewai-go/llm/mock" // para testes
)

// OpenAI (e compatíveis: Groq, Azure, Together…)
llm := openai.New("gpt-4o-mini")

// Anthropic (Claude)
llm := anthropic.New("claude-sonnet-5")

// Ollama local (sem chave)
llm := ollama.New("llama3.2")

// Ollama Cloud (usa OLLAMA_API_KEY)
llm := ollama.NewCloud("gpt-oss:120b")

// xAI (Grok) por chave de API
llm := xai.New("grok-4")

// xAI (Grok) por OAuth de assinatura (SuperGrok / X Premium) — sem chave cobrada
df := xai.NewDeviceFlow(clientID)
ts, _ := xai.LoadTokenSource("~/.crewai-xai-token.json", df)
llm := xai.NewWithOAuth("grok-4", ts)

// OrcaRouter (gateway compatível com OpenAI: 200+ modelos, roteamento automático)
llm := orcarouter.NewAuto() // usa ORCAROUTER_API_KEY
```

| Provedor | Pacote | Autenticação |
|----------|--------|--------------|
| OpenAI (e compatíveis) | `llm/openai` | `OPENAI_API_KEY` / `WithTokenSource` |
| Anthropic (Claude) | `llm/anthropic` | `ANTHROPIC_API_KEY` |
| Ollama local | `llm/ollama` (`New`) | nenhuma |
| Ollama Cloud | `llm/ollama` (`NewCloud`) | `OLLAMA_API_KEY` |
| xAI (Grok) — API key | `llm/xai` (`New`) | `XAI_API_KEY` |
| xAI (Grok) — assinatura | `llm/xai` (`NewWithOAuth`) | OAuth Device Flow |
| OrcaRouter (gateway) | `llm/orcarouter` (`New` / `NewAuto`) | `ORCAROUTER_API_KEY` |
| Mock (testes) | `llm/mock` | nenhuma |

> **Link de parceria OrcaRouter:** [crie sua chave aqui](https://www.orcarouter.ai/ref/ref_254822a9fa2fcbb44486)
> para apoiar o projeto sem custo extra — o OrcaRouter não adiciona markup por
> token. É um link de afiliado/parceria; o preço para você é o mesmo.

Veja [`docs/pt-BR/llms.md`](docs/pt-BR/llms.md) para todas as opções.

## Ferramentas

Crie uma ferramenta a partir de qualquer função Go:

```go
busca := crewai.NewTool(
	"busca_web",
	"Busca um termo na web. Entrada: o termo de busca.",
	func(ctx context.Context, termo string) (string, error) {
		// ... sua lógica ...
		return resultado, nil
	},
)

agente.WithTools(busca)
```

Ferramentas embutidas no pacote `tools`:

```go
import "github.com/rhgs/crewai-go/tools"

agente.WithTools(
	tools.Calculator(),        // avalia expressões aritméticas
	tools.CurrentTime(""),     // data/hora atual
	tools.WordCount(),         // conta palavras/caracteres
	tools.NewHTTPFetch(tools.WithHTTPAllowlist("api.example.com")),
	tools.NewFileRead("/var/data"),
)
```

O agente usa ferramentas via o protocolo **ReAct** (`Thought → Action → Action Input → Observation → Final Answer`). Detalhes em [`docs/pt-BR/tools.md`](docs/pt-BR/tools.md).

## Native tool calling

Para provedores que suportam function calling nativo (OpenAI, Anthropic, Ollama, xAI, OrcaRouter; também `llm/mock` para testes), defina `Agent.ToolMode` para usar o tool calling embutido do provedor em vez do ReAct baseado em texto:

```go
llm := ollama.New("llama3.2")

agent := crewai.NewAgent("Pesquisador", "Encontrar respostas", "Voce e um pesquisador.", llm)
agent.ToolMode = crewai.ToolModeNative
agent.WithTools(
    tools.Calculator(),
    tools.CurrentTime(""),
)

task := crewai.NewTask("Quanto e 15% de 200?", "Uma resposta curta.", agent)
crew := crewai.NewCrew([]*crewai.Agent{agent}, []*crewai.Task{task})
out, _ := crew.Kickoff(context.Background(), nil)

// ToolTraces registram cada chamada nativa de tool para observabilidade.
for _, trace := range out.TasksOutput[0].ToolTraces {
    fmt.Printf("%s(%s) -> %s\n", trace.Tool, string(trace.Args), trace.Output)
}
```

Quando `ToolMode` é `"native"` mas o LLM não implementa `ToolCallingLLM`, o executor retorna `ErrNativeToolsUnsupported`. O padrão (`""` ou `"react"`) usa o loop ReAct existente — sem mudanças no código existente. Detalhes em [`docs/pt-BR/tools.md`](docs/pt-BR/tools.md#tool-calling-nativo).

## Web search

Web search esta disponivel em dois padroes — agent-driven (codigo Go controla as queries) e model-driven (o LLM decide quando buscar via loop ReAct).

### Agent-driven: interface `WebSearcher`

Para provedores LLM que tem API nativa de web search (Ollama Cloud, OpenAI, Anthropic, xAI, OrcaRouter), chame `SearchWeb` diretamente do codigo Go:

```go
import "github.com/rhgs/crewai-go"

// OpenAI requer um modelo de busca (ex: gpt-4o-search-preview).
llm := openai.New("gpt-4o-search-preview")

hits, err := crewai.SearchWeb(ctx, llm, "Go programming language", 5)
if err != nil {
    // Retorna ErrWebSearchUnsupported se o LLM nao implementa WebSearcher.
    log.Fatal(err)
}
for _, hit := range hits {
    fmt.Printf("%s -- %s\n%s\n\n", hit.Title, hit.URL, hit.Content)
}
```

| Provedor | Como funciona |
|----------|--------------|
| **Ollama Cloud** | `POST /api/web_search` — endpoint puro de busca, sem invocar o modelo, sem consumir tokens |
| **OpenAI** | `web_search_options` no Chat Completions (NAO `tools`); requer modelos de busca (`gpt-4o-search-preview`, `gpt-5-search-api`); resultados como annotations `url_citation` aninhadas |
| **Anthropic** | tool `web_search_20250305` (server tool); resultados como blocos `web_search_tool_result` com `encrypted_content` |
| **xAI (Grok)** | Delega para o cliente compativel com OpenAI |
| **OrcaRouter** | Delega para o cliente compatível com OpenAI; exige modelo com suporte a busca |

### Model-driven: `WebSearchTool`

Para o loop ReAct, use `WebSearchTool` para o LLM decidir quando buscar. Implementa `Tool` e `FactSource`, entao os resultados sao coletados como `Fact`s com proveniencia.

```go
import "github.com/rhgs/crewai-go/tools"

// Wikipedia (default, gratuito, sem API key) — busca apenas artigos da Wikipedia.
search := tools.NewWebSearch(nil)

// LangSearch (100% gratuito, summaries semanticos) — web search generalista.
// Obtenha uma key gratuita em https://langsearch.com
search := tools.NewWebSearch(tools.NewLangSearch("")) // lê LANGSEARCH_API_KEY

// Serpstack (1000 buscas gratuitas/mes) — dados do Google SERP.
search := tools.NewWebSearch(tools.NewSerpstack("")) // lê SERPSTACK_API_KEY

// Google Custom Search (requer API key + CSE ID).
search := tools.NewWebSearch(tools.NewGoogleSearch("", "")) // lê GOOGLE_API_KEY / GOOGLE_CSE_ID

// Brave Search (requer API key).
search := tools.NewWebSearch(tools.NewBraveSearch("")) // lê BRAVE_API_KEY

// DuckDuckGo — deprecated (costuma ser bloqueado por captcha); prefira Wikipedia ou Brave.
search := tools.NewWebSearch(tools.NewDuckDuckGoSearch())

agente.WithTools(search)
```

Todos os resultados de busca tem **protecao SSRF**: URLs apontando para localhost, IPs privados/CGNAT/multicast, `0.0.0.0`, enderecos link-local (`169.254.x`), aliases de metadata, userinfo e enderecos nao especificados sao filtrados. Nomes de dominio sao resolvidos via DNS para prevenir ataques de DNS rebinding (fail-closed).

Detalhes em [`docs/pt-BR/llms.md`](docs/pt-BR/llms.md) (WebSearcher) e [`docs/pt-BR/tools.md`](docs/pt-BR/tools.md) (WebSearchTool).

## Logging

crewai-go usa [`log/slog`](https://pkg.go.dev/log/slog) (logging estruturado, Go 1.21+) da biblioteca padrao. Cada chamada de log e estruturada (pares chave-valor), nao strings de formato.

Injete um `*slog.Logger` customizado via `WithLogger` em `Crew` e `Agent`:

```go
log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
    Level: slog.LevelDebug,
}))

crew := crewai.NewCrew(agentes, tarefas).WithLogger(log)
agente := crewai.NewAgent("a", "g", "b", llm).WithLogger(log)
```

Se nenhum logger for injetado, `Kickoff` cria um logger de texto no stderr. O nivel padrao depende de `Crew.Verbose`:

| `Verbose` | Nivel padrao | Efeito                                                   |
|-----------|--------------|----------------------------------------------------------|
| `false`   | `LevelError` | Apenas erros (equivalente ao nop legado).                 |
| `true`    | `LevelDebug` | Tudo: debug, info, warn, error.                          |

Quando `WithLogger` e usado, o logger injetado e usado como esta — o chamador controla o nivel e o handler. `Agent.Execute` (standalone, sem crew) usa `slog.Default()` a menos que `Agent.WithLogger` seja definido.

Para mascarar segredos provaveis em mensagens e atributos de log (best-effort, opt-in):

```go
log := slog.New(crewai.RedactHandler(
    slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}),
))
crew := crewai.NewCrew(agentes, tarefas).WithLogger(log)
```

Veja [`examples/logging/`](examples/logging/) para um exemplo completo. Prefira `LevelInfo` (ou mais alto) em producao; `LevelDebug` pode incluir output completo do LLM e args de tools.

Os subpackages (`llm/*`, `tools/*`) nao logam internamente — eles retornam erros que o executor loga no nivel apropriado.

### Segurança de logging

> Logs em nivel Debug incluem a saida completa do LLM (`agent thought` → resposta inteira do modelo) e inputs de ferramentas. Se o destino do log for compartilhado (agregador remoto, por exemplo), a saida pode conter PII ou respostas proprietarias do modelo. Erros de provedores (logados em `WARN` em falhas de delegacao, por exemplo) podem incluir API keys na mensagem.
>
> Mitigacoes:
>
> - Escolha o destino adequado (sink em arquivos locais, nao streams compartilhados, quando lidar com dados de usuario).
> - Use filtro de nivel (ex.: somente `LevelError`) para manter secrets fora dos logs por padrao.
> - Envolva o seu handler com um redator. Veja [`examples/logging/`](examples/logging/) para um handler redator que mascara secrets provaveis (API keys, bearer tokens, tokens alfanumericos longos).

### Thread-safety

`WithLogger` **nao e concorrente-safe**. Defina o logger antes de chamar `Kickoff`/`Execute` e nao o mude concorrentemente. Multiplas chamadas sequenciais a `WithLogger` sao idempotentes — a ultima vence.

## Processos: sequencial, hierárquico e em estágios

**Sequencial** — tarefas em ordem, cada saída vira contexto da próxima:

```go
crew := crewai.NewCrew(agentes, tarefas)
crew.Process = crewai.Sequential
```

**Hierárquico** — um gerente delega cada tarefa ao agente mais adequado:

```go
crew.Process = crewai.Hierarchical
crew.ManagerLLM = llm // ou crew.ManagerAgent = meuGerente
```

**Em estágios (Staged)** — os estágios rodam em sequência, mas as tarefas
dentro de um mesmo estágio rodam concorrentemente. A saída de cada estágio
fica disponível como contexto para as tarefas dos estágios seguintes. Um
estágio marcado como `Optional` não aborta o crew quando uma de suas tarefas
falha; caso contrário, a primeira falha aborta o `Kickoff`.

```go
crew := crewai.NewCrew(agentes, nil)
crew.Process = crewai.Staged
crew.Stages = []crewai.Stage{
    {Name: "coleta", Tasks: []*crewai.Task{pesquisaA, pesquisaB}},
    {Name: "sintese", Tasks: []*crewai.Task{redacao}},
}
```

Encadeie contexto explicitamente com `WithContext`:

```go
analise := crewai.NewTask("Analise os dados", "insights", analista).
	WithContext(coleta) // recebe a saída da tarefa 'coleta'
```

**Waves assíncronas (Sequential / Hierarchical)** — marque tarefas
independentes com `WithAsync()` (ou `crew.WithAsyncAll()`) para sobrepô-las sem migrar para Staged. `crewai.DAG` é um alias de nome para `Sequential`.
`Task.Context` é a DAG; cada wave agrega por **ordem de declaração** após a
barreira. `NewCrew` usa `AsyncMaxWorkers = 8` por padrão (`0` = ilimitado).
Ignorado em Staged (Warn único). Veja
[docs/pt-BR/crews.md](docs/pt-BR/crews.md) e `examples/async_tasks`.

```go
pesquisa := crewai.NewTask("pesquisar tema", "notas", agente).WithAsync()
esboco   := crewai.NewTask("rascunhar esboço", "bullets", agente).WithAsync()
redacao  := crewai.NewTask("escrever artigo", "markdown", agente).
	WithContext(pesquisa, esboco)
```

## Agentic loop

Por padrao um agente usa o executor ReAct de passagem unica. Para tarefas que
se beneficiam de autoavaliacao e refinamento iterativo, defina `Agent.Loop`
(ou `Task.Loop`) com um `AgenticLoop`:

```go
agent.Loop = crewai.NewAgenticLoop(
    crewai.WithMaxRefinements(3),
    crewai.WithPassThreshold(80),
    crewai.WithEvaluator(avaliador), // avaliador independente opcional
)
```

O loop segue o ciclo **Planejar → Executar → Avaliar → Refinar**. Se a saida
nunca passar na avaliacao, `Kickoff` retorna `ErrEvaluationFailed`. Veja
[docs/pt-BR/agents.md](docs/pt-BR/agents.md) e
[examples/agentic_loop](examples/agentic_loop).

## Saída estruturada

Quando uma tarefa precisa de dados tipados e confiaveis (ex. para
persistir em um banco de dados), defina o campo `Structured` com um JSON
Schema. O executor instrui o modelo a responder apenas com JSON, valida a
saida em Go, e tenta reparar ate `RepairMax` vezes se a validacao falhar.

```go
schema := map[string]any{
    "type": "object",
    "properties": map[string]any{
        "name":  map[string]any{"type": "string"},
        "count": map[string]any{"type": "integer"},
    },
    "required": []string{"name", "count"},
}

structured, _ := crewai.NewStructuredOutput(schema, crewai.WithRepairMax(3))

tarefa := crewai.NewTask("Extraia o nome e a contagem do produto.", "JSON", agente)
tarefa.Structured = structured
```

Em caso de sucesso, `tarefa.Output()` retorna o JSON **canonizado**
(compactado, estavel). Se o modelo nunca produzir JSON valido dentro do
budget de reparo, a tarefa falha com `crewai.ErrRepairBudgetExceeded`. O
executor nunca retorna JSON invalido ou inventa dados.

O validador embutido e um subconjunto stdlib do JSON Schema: `type`,
`properties`, `required`, `enum`, `const`, `items`,
`additionalProperties`, `minLength`/`maxLength` (**bytes**), bounds
numericos/de array, `pattern`, `format` (date-time, date, time, email,
uri, uri-reference, uuid, ipv4, ipv6), `oneOf`/`anyOf`/`allOf`, `not`,
`if`/`then`/`else`, contagens de properties, `uniqueItems` e `$ref`
local. Use `WithStrictSchema()` para rejeitar keywords nao suportadas
na construcao (`unevaluated*` ainda falha). `WithAllowTools()` opcional
roda uma fase gather de tools antes do capture JSON. Detalhes em
[`docs/pt-BR/tasks.md`](docs/pt-BR/tasks.md).

## Guardrails

Guardrails sao hooks de validacao pos-output aplicados em codigo. Eles rodam
depois que a crew (ou tarefa) produz a saida e bloqueiam a publicacao se uma
invariante de negocio for violada. Diferente de instrucoes no prompt,
guardrails sao uma garantia em codigo.

```go
crew.Guardrails = []crewai.Guardrail{
    func(_ context.Context, out *crewai.CrewOutput) error {
        if !strings.Contains(out.Final, "http") {
            return fmt.Errorf("faltando URL de origem")
        }
        return nil
    },
}
```

Guardrails de task tambem podem ser definidos via `tarefa.WithGuardrail(...)`.
Em caso de falha, `Kickoff` retorna `crewai.ErrBlockedByGuardrail` — a saida
nunca e parcialmente retornada. Detalhes em [`docs/pt-BR/crews.md`](docs/pt-BR/crews.md).

## Hooks de execução

Os hooks interceptam toda chamada ao modelo e às tools, antes e depois de ela
rodar. Eles podem observar, editar (mensagens, entrada da tool, respostas,
saída da tool) ou bloquear. Diferente dos guardrails, agem antes de os efeitos
colaterais acontecerem.

```go
crew.WithHooks(
    // Pergunta antes de qualquer requisição web.
    crewai.RequireApproval([]string{"http_fetch"}, func(ctx context.Context, t *crewai.ToolInvocation) (bool, error) {
        return askOperator(ctx, t.Tool, t.Input)
    }),
    // Nunca deixa o modelo gravar arquivos.
    crewai.ForTools([]string{"write_file"}, crewai.Hooks{
        BeforeToolCall: func(context.Context, *crewai.ToolInvocation) error {
            return crewai.Block("writing files is disabled", "policy")
        },
    }),
)
```

Uma chamada de tool bloqueada chega ao modelo (`Tool "write_file" blocked: …`)
e a execução continua; uma chamada ao modelo bloqueada, ou um bloqueio dentro
de um coworker delegado, faz o Kickoff falhar com `crewai.ErrBlocked`. Os hooks são fail-closed: qualquer erro ou panic
bloqueia. Anexe por crew (`WithHooks`) ou por contexto (`ContextWithHooks`).
Detalhes em [`docs/pt-BR/hooks.md`](docs/pt-BR/hooks.md).

## Facts e proveniência

Um **Fact** e uma peca de dado produzida por um conector deterministico, nao
pelo LLM. Carrega proveniencia (fonte, URL, timestamp, hash do payload) para
que um valor errado nunca possa ser apresentado como um "fato que o modelo
lembrou".

```go
tool := crewai.NewFactSourceTool(
    "cnpj_lookup",
    "Consulta status do CNPJ. Entrada: o numero do CNPJ.",
    func(_ context.Context, cnpj string) (string, error) { /* ... */ },
    func(_ context.Context, output string) []crewai.Fact {
        return []crewai.Fact{
            crewai.NewFact(output, "Receita Federal", "https://...", []byte(rawPayload)),
        }
    },
)
```

Facts vem apenas de tools, nunca do modelo. Sao deduplicados por PayloadHash
e aparecem em `CrewOutput.Facts` e `TaskOutput.Facts`. Use
`crewai.AllFactsProvenanced` em um guardrail para exigir proveniencia. Detalhes
em [`docs/pt-BR/tools.md`](docs/pt-BR/tools.md).

## MCP (Model Context Protocol)

Conecte a servidores MCP externos via Streamable HTTP e exponha as tools
como valores `crewai.Tool`. O `inputSchema` original e preservado
(`SchemaProvider`) para o native tool calling.

```go
import "github.com/rhgs/crewai-go/mcp"

clients, err := mcp.LoadConfig(ctx, "/etc/mcp.json", "meu-app", "1.0.0")
// ou: client := mcp.New(endpoint, mcp.WithHTTPTimeout(30*time.Second),
//     mcp.WithHeader("Authorization", "Bearer "+tok))
var tools []crewai.Tool
for _, c := range clients {
    ts, _ := c.ListTools(ctx)
    // Filtro opcional least-privilege (deny-by-default para nomes nao listados):
    // ts = mcp.FilterTools(ts, map[string]struct{}{"search_docs": {}})
    for _, t := range ts {
        tools = append(tools, mcp.NewToolAdapter(c, t, mcp.WithDescriptionLimit(500)))
    }
}
agent.WithTools(tools...)
```

Timeout HTTP default e 30s (`DefaultHTTPTimeout`); o JSON aceita
`"timeout"` por servidor. Veja [`docs/pt-BR/mcp.md`](docs/pt-BR/mcp.md) para
configuracao, modelo de ameaca, guards de catalogo e a API programatica.

## Flows

Runner event-driven tipado sobre estado `S`. **Não** substitui Sequential /
Hierarchical / Staged — um step pode dar `Kickoff` num Crew.

```go
f := crewai.NewFlow[MyState]().
    Start("boot", stepBoot).
    Listen("work", stepWork, "boot")
res, err := f.Run(ctx, MyState{})
```

Contratos: a lib não trava `S`; traces paralelos fazem fold por ordem de
registro; `Run` concorrente devolve `ErrFlowRunning`.

Com um store, o flow salva um checkpoint em toda barreira e pode ser
retomado depois de um crash, um deploy ou um cancelamento, neste ou em
outro processo:

```go
store, _ := crewai.OpenFileFlowStore("/var/lib/myapp/flows")
res, err := f.WithStore(store).Run(ctx, MyState{})
// depois: f.Resume(ctx, res.RunID)
```

Passos que terminaram não rodam de novo; os passos devem ser idempotentes,
porque um passo interrompido no meio roda de novo. Detalhes em
[`docs/pt-BR/flows.md`](docs/pt-BR/flows.md#checkpoints-e-retomada).

Um passo, um hook ou um aprovador de tool também pode **pausar** a
execução para esperar uma pessoa, sem prender uma goroutine:
`crewai.Pause(key, reason)` salva um checkpoint `paused`, e
`f.Resume(ctx, runID, crewai.FlowFeedback{Key: key, Approved: true})`
continua, horas depois se for preciso. O `crewai.PausingApproval` faz isso
para chamadas de tool com `RequireApproval` dentro de uma crew
([pausa e aprovação](docs/pt-BR/flows.md#pausa-e-aprovação)). Demos
offline: `examples/flows_research`, `examples/flow_resume`,
`examples/flow_approval`.

Para ver o que uma execução fez, o `crewai-flow` lista execuções e
checkpoints, mostra um e compara dois, só leitura (`go install
github.com/rhgs/crewai-go/cmd/crewai-flow@latest`); em Go,
`crewai.CompareFlowCheckpoints` ([inspecionando execuções](docs/pt-BR/flows.md#inspecionando-execuções)).

## Progresso e warnings

**Progresso.** Exponha eventos de execucao em tempo real para um frontend
via `Crew.WithProgress`. Eventos: `stage_started`, `stage_completed`,
`task_started`, `task_completed`, `tool_invoked`. Os payloads carregam
apenas metadados (nunca prompts, saidas ou inputs de tools). O callback
deve ser seguro para goroutines; panics sao recuperados.

```go
crew.WithProgress(func(p crewai.Progress) {
    fmt.Printf("%s %s/%s tool=%s\n", p.Event, p.Stage, p.Task, p.Tool)
})
```

**Warnings.** Uma tarefa que sucede ainda pode registrar diagnosticos
nao-fatais (`Task.AddWarning` / `crewai.AddWarningFromCtx`). Eles se
agregam em `TaskOutput.Warnings` e `CrewOutput.Warnings` — distintos de
`Stage.Optional`, que engole *falhas* de tarefa.

```go
crewai.AddWarningFromCtx(ctx, "fonte secundaria em timeout")
```

Detalhes em [`docs/pt-BR/crews.md`](docs/pt-BR/crews.md) e
[`docs/pt-BR/tasks.md`](docs/pt-BR/tasks.md).

## Delegação entre agents

```go
researcher.AllowDelegation = true // alvo elegivel
crew.EnableDelegationTool = true  // auto-anexa delegate_to_coworker
// ou: writer.WithTools(crewai.NewDelegationTool(crew))
```

Guardas de profundidade/ciclo/auto (`DefaultMaxDelegationDepth` = 2). Veja
[`docs/pt-BR/agents.md`](docs/pt-BR/agents.md) e
[`examples/delegation`](examples/delegation).

## Memória

```go
crew.Memory = true // alias permanente v0.x → garante store InMemory
// ...
crew.Kickoff(ctx, nil)

for _, r := range crew.MemorySnapshot().Records() {
	fmt.Printf("[%s] %s\n", r.Agent, r.Content)
}
```

`*Memory` também implementa o contrato plugável `crewai.MemoryStore`
(Put/Query/Delete/Close com tetos). Ligue backends de longo prazo com
`Crew.MemoryStore` + `Crew.MemoryPolicy` (`NewMemoryPolicy()` para os
padrões). Em waves/stages paralelas, o AutoSave só commit na barreira em
ordem de declaração (D-M7) — o inject da próxima wave não vê irmãos em voo.

```go
store, _ := crewai.OpenFileStore("/var/lib/myapp/crew-memory") // app faz Close
defer store.Close()
crew.MemoryStore = store
crew.MemoryPolicy = crewai.NewMemoryPolicy()
// Recall semântico opcional (embedder da app; serial na barreira):
// crew.Embed = meuEmbedder; crew.MemoryPolicy.AutoEmbed = true
```

Tools acionadas pelo agente (opt-in, default off):

```go
crew.EnableMemoryTools = true // anexa recall_memory + remember no Kickoff
// ou: agente.WithTools(crewai.NewRecallMemoryTool(crew), crewai.NewRememberTool(crew))
```

`remember` faz Put imediato (visível a um `recall_memory` posterior no mesmo
run, inclusive irmãos paralelos). `Memory=true` sozinho não anexa as tools.
Veja [docs/pt-BR/memory.md](docs/pt-BR/memory.md), `examples/memory_file`,
`examples/memory_embed` e `examples/memory_tools`.

## Exemplos

Execute os exemplos incluídos:

```bash
go run ./examples/custom_llm     # offline, sem chave
go run ./examples/flows_research # Flow[S] Start/Listen/Router (offline)
go run ./examples/flow_resume    # checkpoints de Flow + Resume do disco (offline)
go run ./examples/flow_approval  # pausa para aprovar uma tool, retoma com a decisão (offline)
go run ./examples/ollama         # Ollama local (ou OLLAMA_CLOUD=1)
go run ./examples/streaming     # deltas WithStream (mock offline)
go run ./examples/hooks          # hooks de redação / bloqueio / aprovação (mock offline)
go run ./examples/async_tasks    # waves Task.Async (mock offline)
go run ./examples/memory_file    # FileStore JSONL entre Kickoffs
go run ./examples/memory_embed   # AutoEmbed + Query por cosseno (mock)
go run ./examples/memory_tools   # recall_memory / remember (offline)
go run ./examples/agentic_loop   # offline, mock LLM
go run ./examples/logging        # demo RedactHandler
go run ./examples/mcp            # wiring MCP (live com MCP_ENDPOINT)

export OPENAI_API_KEY=sk-...
go run ./examples/basic
go run ./examples/sequential
go run ./examples/hierarchical
go run ./examples/staged
go run ./examples/tools
go run ./examples/delegation

export XAI_API_KEY=xai-...        # ou XAI_OAUTH=1 + XAI_CLIENT_ID
go run ./examples/xai_oauth
```

## Documentação

> 📖 Toda a documentação está disponível em **Português** (este) e **English** (padrão, `docs/*.md` / `*.md`). Cada arquivo tem um link de troca de idioma no topo.

### Guias principais

| Guia | Português | English |
|------|-----------|---------|
| Getting Started | [PT](docs/pt-BR/getting-started.md) | [EN](docs/getting-started.md) |
| Agents | [PT](docs/pt-BR/agents.md) | [EN](docs/agents.md) |
| Tasks | [PT](docs/pt-BR/tasks.md) | [EN](docs/tasks.md) |
| Crews | [PT](docs/pt-BR/crews.md) | [EN](docs/crews.md) |
| Tools | [PT](docs/pt-BR/tools.md) | [EN](docs/tools.md) |
| Hooks de execução | [PT](docs/pt-BR/hooks.md) | [EN](docs/hooks.md) |
| Flows | [PT](docs/pt-BR/flows.md) | [EN](docs/flows.md) |
| Padrão RAG | [PT](docs/pt-BR/rag.md) | [EN](docs/rag.md) |
| Crews declarativos | [PT](docs/pt-BR/declarative.md) | [EN](docs/declarative.md) |
| Training / traces | [PT](docs/pt-BR/training.md) | [EN](docs/training.md) |
| LLMs | [PT](docs/pt-BR/llms.md) | [EN](docs/llms.md) |
| Memory | [PT](docs/pt-BR/memory.md) | [EN](docs/memory.md) |
| MCP | [PT](docs/pt-BR/mcp.md) | [EN](docs/en/mcp.md) |
| Registro de decisões | [PT](Plan/DECISIONS.pt-BR.md) | [EN](Plan/DECISIONS.md) |
| Plano / Roadmap | [PT](Plan/PLAN.pt-BR.md) | [EN](Plan/PLAN.md) |
| Política de segurança | [PT](SECURITY.pt-BR.md) | [EN](SECURITY.md) |

### Novidades da v1.5.0

Release aditiva sobre o contrato v1. Exige Go 1.26+ (sem mudança desde a v1.1.0).

| Recurso | Descrição | Docs (PT) | Docs (EN) |
|---------|-----------|-----------|-----------|
| **Comparação de checkpoints** | `CompareFlowCheckpoints(from, to)` mostra o que mudou entre dois checkpoints de uma execução: status, estado (paths JSON Pointer, números pelo valor), status dos passos, uso gasto. `CompareFlowState` compara dois estados JSON. | [docs/pt-BR/flows.md](docs/pt-BR/flows.md#comparando-checkpoints) | [docs/flows.md](docs/flows.md#comparing-checkpoints) |
| **CLI `crewai-flow`** | `runs`, `states`, `state`, `diff` sobre um `FileFlowStore`, só leitura; `-json`, `-redact`; escapa caracteres de controle e bidi. | [docs/pt-BR/flows.md](docs/pt-BR/flows.md#inspecionando-execuções) | [docs/flows.md](docs/flows.md#inspecting-runs) |
| **Stores só leitura** | `WithFlowReadOnly()`, `(*FileFlowStore).Runs` (IDs paginados), `RedactFlowCheckpoint`. | [docs/pt-BR/flows.md](docs/pt-BR/flows.md#inspecionando-execuções) | [docs/flows.md](docs/flows.md#inspecting-runs) |
| **Exemplo** | O `examples/flow_approval` agora imprime a diferença entre a pausa e o fim da execução. | [examples/](examples/pt-BR/) | [examples/](examples/) |

#### Antes, na v1.4.0

Release aditiva sobre o contrato v1. Exige Go 1.26+ (sem mudança desde a v1.1.0).

| Recurso | Descrição | Docs (PT) | Docs (EN) |
|---------|-----------|-----------|-----------|
| **Checkpoints e retomada de Flow** | `Flow.WithStore(store)` salva um checkpoint em toda barreira (estado em JSON, status dos passos, traces, uso); `Flow.Resume(ctx, runID)` continua depois de um crash, um deploy ou um cancelamento, neste ou em outro processo. Fail-closed em erros do store. | [docs/pt-BR/flows.md](docs/pt-BR/flows.md#checkpoints-e-retomada) | [docs/flows.md](docs/flows.md#checkpoints-and-resume) |
| **Stores** | Interface `FlowStore`; `NewMemoryFlowStore()` e `OpenFileFlowStore(dir)` (stdlib, um arquivo por checkpoint, atômico, seguro entre processos, `WithFlowKeep`). | [docs/pt-BR/flows.md](docs/pt-BR/flows.md#stores) | [docs/flows.md](docs/flows.md#stores) |
| **Pausa e aprovação** | `Pause(key, reason)` para uma execução para esperar uma pessoa sem prender uma goroutine; `Resume(ctx, runID, FlowFeedback{...})` continua com a decisão. O `PausingApproval` faz isso para chamadas de tool com `RequireApproval` dentro de uma crew. | [docs/pt-BR/flows.md](docs/pt-BR/flows.md#pausa-e-aprovação) | [docs/flows.md](docs/flows.md#pause-and-approval) |
| **Eventos** | `flow_checkpointed`, `flow_resumed`, `flow_paused`. | [docs/pt-BR/flows.md](docs/pt-BR/flows.md#eventos) | [docs/flows.md](docs/flows.md#events) |
| **Exemplos** | `examples/flow_resume`, `examples/flow_approval` (offline). | [examples/](examples/pt-BR/) | [examples/](examples/) |

#### Antes, na v1.3.0

Release aditiva sobre o contrato v1. Exige Go 1.26+ (sem mudança desde a v1.1.0).

| Recurso | Descrição | Docs (PT) | Docs (EN) |
|---------|-----------|-----------|-----------|
| **Hooks de execução** | `Hooks` com `BeforeModelCall` / `AfterModelCall` / `BeforeToolCall` / `AfterToolCall` em toda chamada ao modelo e às tools. Observam, editam ou bloqueiam; fail-closed. Anexe com `Crew.WithHooks` ou `ContextWithHooks`. | [docs/pt-BR/hooks.md](docs/pt-BR/hooks.md) | [docs/hooks.md](docs/hooks.md) |
| **Bloqueio** | `Block(reason, source)`, `*BlockedError`, `ErrBlocked`. Tools bloqueadas chegam ao modelo e a execução continua; um bloqueio numa chamada ao modelo, no gerente ou num coworker delegado faz o Kickoff falhar. `ToolTrace.Blocked`; evento `hook_blocked`. | [docs/pt-BR/hooks.md](docs/pt-BR/hooks.md#bloqueando) | [docs/hooks.md](docs/hooks.md#blocking) |
| **Helpers** | `ForTools`, `ForAgents` (também casa com chamadas feitas em nome do agente via delegação, `DelegatedBy`), `RequireApproval` (aprovação humana de tools). | [docs/pt-BR/hooks.md](docs/pt-BR/hooks.md#helpers) | [docs/hooks.md](docs/hooks.md#helpers) |
| **Eventos** | Toda chamada ao modelo (inclusive saída estruturada, loop agêntico e gerente) agora emite `llm_call_*` com o atributo `purpose`. | [docs/pt-BR/crews.md](docs/pt-BR/crews.md) | [docs/crews.md](docs/crews.md) |
| **Exemplo** | `examples/hooks` (offline). | [examples/](examples/) | [examples/](examples/) |

#### Antes, na v1.2.0

Release aditiva sobre o contrato v1. Exige Go 1.26+ (sem mudança desde a v1.1.0).

| Recurso | Descrição | Docs (PT) | Docs (EN) |
|---------|-----------|-----------|-----------|
| **Uso de tokens** | `CrewOutput.Usage`, `UsageByAgent`, `TaskOutput.Usage`, `FlowResult.Usage`: tokens de entrada, saída, cache e reasoning reportados pelo provider em todo caminho de chamada (ReAct, tools nativas, reparos, avaliador do loop, gerente, delegação, streaming). | [docs/pt-BR/crews.md](docs/pt-BR/crews.md#uso-de-tokens) | [docs/crews.md](docs/crews.md#token-usage) |
| **`ReportUsage`** | Uma chamada para LLMs próprios; nenhuma interface muda. `ContextWithUsage` + `UsageCollector` observam o uso fora do `Kickoff`. | [docs/pt-BR/llms.md](docs/pt-BR/llms.md#uso-de-tokens) | [docs/llms.md](docs/llms.md#token-usage) |
| **Providers** | OpenAI / xAI / OrcaRouter, Anthropic (com cache) e Ollama reportam em `Call`, `CallWithTools`, `WebSearch` e `CallStream`. Requisições de streaming da OpenAI enviam `stream_options.include_usage` (`WithStreamUsage(false)` para desligar). | [docs/pt-BR/llms.md](docs/pt-BR/llms.md#uso-de-tokens) | [docs/llms.md](docs/llms.md#token-usage) |
| **Exemplo** | `examples/usage` (offline). | [examples/](examples/) | [examples/](examples/) |

#### Antes, na v1.1.0

Release aditiva sobre o contrato v1. **Exige Go 1.26+** (Go 1.24/1.25 já saíram do suporte; fique na `v1.0.0` se não puder atualizar o Go).

| Recurso | Descrição | Docs (PT) | Docs (EN) |
|---------|-----------|-----------|-----------|
| **Provedor OrcaRouter** | `llm/orcarouter`: gateway compatível com OpenAI com roteamento `orcarouter/auto`, cadeias de fallback (`WithFallbackModels`) e afinidade de sessão (`WithSessionID`). Tool calling, streaming e busca web funcionam sem mudança. | [docs/pt-BR/llms.md](docs/pt-BR/llms.md#orcarouter-gateway) | [docs/llms.md](docs/llms.md#orcarouter-gateway) |
| **Hooks de gateway** | `llm/openai`: `WithHeader` / `WithHeaders` / `WithExtraBody` para qualquer gateway compatível com OpenAI. `Authorization` e `Content-Type` continuam protegidos. | [docs/pt-BR/llms.md](docs/pt-BR/llms.md#hooks-de-gateway) | [docs/llms.md](docs/llms.md#gateway-hooks) |
| **Go suportado** | Mínimo `go 1.26`, toolchain `go1.26.12` (`govulncheck` limpo); CI em 1.26.x e 1.27.x. A linha toolchain não vale para módulos que importam o crewai-go: compile-os com Go 1.26.12+ ou 1.27.x. | [CHANGELOG](CHANGELOG.pt-BR.md) | [CHANGELOG](CHANGELOG.md) |
| **Exemplo** | `examples/orcarouter`. | [examples/](examples/) | [examples/](examples/) |

#### Antes, na v1.0.0

Freeze da API da v0.9.0. **v1.x é aditiva** — breaking change exige path de módulo `v2`. Não é um epic novo.

| Recurso | Descrição | Docs (PT) | Docs (EN) |
|---------|-----------|-----------|-----------|
| **Contrato de estabilidade** | Identificadores exportados, defaults documentados e identidade de sentinel (`errors.Is`) não quebram em 1.x. | [Compatibilidade](#compatibilidade) | [Compatibility](README.md#compatibility) |
| **M5 tools de memória** | `recall_memory` / `remember` opt-in (`EnableMemoryTools`, default false). | [docs/pt-BR/memory.md](docs/pt-BR/memory.md) | [docs/memory.md](docs/memory.md) |
| **A5 `Process=DAG`** | Alias de Sequential (mesmo valor no fio). `WithAsyncAll()` marca todas as tasks Async. | [docs/pt-BR/crews.md](docs/pt-BR/crews.md) | [docs/crews.md](docs/crews.md) |
| **Escopo da v1** | Streaming, subset de schema, HTTPFetch só GET, declarativo JSON-subset, FileStore, MCP confiável — contratos, não feature faltando. | [Escopo da v1](#escopo-da-v1-de-propósito) | [v1 scope](README.md#v1-scope-by-design) |
| **Exemplo** | `examples/memory_tools`. | [examples/](examples/) | [examples/](examples/) |

**Também na v0.9.0**: `Flow[S]`, HTTPFetch / FileRead / FileWrite, crews declarativos JSON-subset, `TraceRecorder`.

**Também na v0.8.0**: `WithEvents` / `CrewEvent`, remainder de JSON Schema, guia de concorrência, registro de decisões.

**Também na v0.7.0**: `StreamingLLM` + `WithStream`, `CallStream` nos providers, `CollectStream`.

**Também na v0.6.0**: waves `Task.Async`, `MemoryStore` / `MemoryPolicy` / D-M7, `FileStore`, embeddings + Query por cosseno.

**Também na v0.5.0**: MCP hardening, jail OutputFile, `RedactHandler`, single-flight Kickoff, keywords de schema, `delegate_to_coworker`.

**Também na v0.4.x**: processo staged, agentic loop, cliente MCP, progress callbacks, warnings por tarefa, structured `emit_result`.

**Também na v0.3.0**: native tool calling, web search, logging estruturado via `log/slog`, redação de segredos.

Veja o [CHANGELOG](CHANGELOG.pt-BR.md) para a lista completa de mudanças e o [release v1.3.0](https://github.com/rhgs/crewai-go/releases/tag/v1.3.0) para detalhes.


## Testes

```bash
go test ./...            # todos os testes
go test ./... -cover     # com cobertura
go vet ./...             # análise estática
```

Os testes são **hermeticos**: usam o LLM `mock` e `httptest`, sem chamadas de rede reais.

## Comparação com o CrewAI (Python)

### Mapeamento de API

| CrewAI (Python)        | crewai-go                         |
|------------------------|-----------------------------------|
| `Agent(role=...)`      | `crewai.NewAgent(role, ...)`      |
| `Task(description=...)`| `crewai.NewTask(desc, ...)`       |
| `Crew(agents, tasks)`  | `crewai.NewCrew(agents, tasks)`   |
| `crew.kickoff(inputs)` | `crew.Kickoff(ctx, inputs)`       |
| `Process.sequential`   | `crewai.Sequential`               |
| `Process.hierarchical` | `crewai.Hierarchical`             |
| `Process.staged`       | `crewai.Staged`                   |
| `@tool` / `BaseTool`   | `crewai.NewTool` / `crewai.Tool`  |
| hooks `@before_tool_call` / `@on(...)` | `crewai.Hooks` + `Crew.WithHooks` / `ContextWithHooks` |
| `@start` / `@listen` / `@router` | `Flow[S].Start` / `Listen` / `Router` |
| litellm                | interface `LLM` (openai/anthropic)|

### Recursos do crewai-go que o CrewAI original NÃO tem

| Recurso | crewai-go | CrewAI (Python) |
|---------|-----------|-----------------|
| **Zero dependências** | ✅ apenas stdlib — nenhum pacote externo | ❌ 50+ pacotes PyPI (litellm, langchain, pydantic, chromadb, etc.) |
| **Processo Staged** | ✅ estágios em sequência, tarefas de um estágio em paralelo; estágios opcionais continuam em falha | ❌ sem processo staged/paralelo-dentro-do-estágio |
| **Streaming de deltas do LLM** | ✅ `StreamingLLM` opcional + `WithStream`; caminhos de texto final; demux Task/Agent | ⚠️ SDKs de provider streamam; sink no nível de orquestração é da app |
| **Waves async sob Sequential/Hierarchical** | ✅ `Task.Async` + DAG via `Task.Context`; agregação por ordem de declaração; teto de workers padrão 8 | ⚠️ async existe via asyncio / event loops, não como agendador de waves first-class com fold na barreira |
| **Memória de longo prazo plugável (stdlib)** | ✅ `MemoryStore` + `FileStore` JSONL + embeddings opcionais por cosseno; zero deps extras | ⚠️ tipicamente exige Chroma/stores vetoriais externos |
| **Agentic loop** | ✅ ciclo opt-in Planejar-Executar-Avaliar-Refinar com avaliador independente e refinamentos limitados | ⚠️ workflows agenticos existem, mas não como loop first-class Plan-Execute-Evaluate-Refine com limiar de score |
| **Fatos & proveniência** | ✅ tipo `Fact` first-class com `source_org`, `source_url`, `payload_hash`, `collected_at` — populado apenas por ferramentas determinísticas, nunca pelo LLM | ❌ sem rastreamento de proveniência; o LLM pode alucinar "fatos" |
| **Guardrails** | ✅ validação pós-output a nível de crew (`Crew.Guardrails`) e de task (`Task.Guardrail`) que bloqueia a publicação de outputs inválidos | ❌ sem hooks de validação pós-output |
| **Output estruturado com loop de reparo** | ✅ validação JSON Schema com loop de reparo limitado (`RepairMax`, padrão 2) e `ErrRepairBudgetExceeded` | ⚠️ parcial — usa Pydantic, sem loop de reparo |
| **Web search (agent-driven)** | ✅ interface `WebSearcher` + `SearchWeb(ctx, llm, query, max)` — busca direta do código Go via Ollama, OpenAI, Anthropic, xAI, OrcaRouter | ❌ sem API de busca direta; exige ferramentas |
| **Web search (model-driven)** | ✅ `WebSearchTool` com 6 provedores plugáveis (Wikipedia, LangSearch, Serpstack, DuckDuckGo, Google, Brave) | ⚠️ exige SerperDev ou ferramenta externa similar |
| **Proteção SSRF** | ✅ bloqueia não-http(s), userinfo, loopback, IPs privados/CGNAT/multicast, link-local, não-especificados, aliases de metadata; prevenção de DNS rebinding via `net.LookupIP` (fail-closed) | ❌ sem filtragem de URLs em resultados de busca |
| **Redação de segredos em logs** | ✅ `redactError`/`redactString` + `RedactHandler` opt-in para mensagens/attrs do `slog` | ❌ sem redação de logs |
| **Logging estruturado** | ✅ `log/slog` — injete qualquer `*slog.Logger` com handler, nível e output customizados | ❌ módulo `logging` do Python, injeção de handler menos flexível |
| **Limites de segurança em tool calls** | ✅ tamanho máximo de args, output, resposta, profundidade JSON, validação de args — todos configuráveis | ❌ sem limites de tamanho/profundidade em tool calls |
| **Tool traces** | ✅ `ToolTrace` em `TaskOutput` — observabilidade completa de cada chamada (nome, args, resultado, duração) | ❌ sem tipo de trace por chamada |
| **Propagação de contexto** | ✅ `context.Context` em toda parte — cancelamento, deadlines, tracing propagados para todas as chamadas LLM e tools | ❌ sem contexto/cancelamento nativo; async exige `asyncio` |
| **Execução thread-safe** | ✅ todos os provedores são seguros para uso concorrente; testado com `-race` | ❌ GIL do Python limita concorrência real |
| **Verificação em tempo de compilação** | ✅ `var _ crewai.WebSearcher = (*Client)(nil)` — detecta métodos faltantes em tempo de build | ❌ duck-typing em runtime, sem verificações em compilação |
| **Deploy de binário único** | ✅ compila para um binário estático único — sem runtime, sem VM, sem interpretador | ❌ exige runtime Python + virtualenv + dependências |
| **Cold start** | ✅ milissegundos (binário nativo) | ❌ segundos (import Python + carregamento de modelo) |
| **Consumo de memória** | ✅ ~10-20 MB típico | ❌ ~100-300 MB típico (Python + deps) |
| **Cross-compilation** | ✅ `GOOS=linux GOARCH=arm64 go build` — qualquer alvo a partir de qualquer host | ❌ exige Python da plataforma alvo ou container |

Este port cobre o núcleo do CrewAI (agentes, tarefas, crews, processos, ferramentas, memória) mais vários recursos originais não presentes na versão Python. Flows event-driven embarcam como `Flow[S]` tipado (ver [`docs/pt-BR/flows.md`](docs/pt-BR/flows.md)). Training / export de traces (`TraceRecorder`) e crews declarativos em subconjunto JSON (`LoadCrew`) embarcaram na **v0.9.0** (ver [`docs/pt-BR/training.md`](docs/pt-BR/training.md) e [`docs/pt-BR/declarative.md`](docs/pt-BR/declarative.md)). YAML completo (anchors, block scalars) permanece fora do núcleo.

## Compatibilidade

`crewai-go` segue o [versionamento semântico de módulos Go](https://go.dev/doc/modules/version-numbers). **v1.x é aditiva**: identificadores exportados, comportamento default e contratos documentados não quebram sem um path de módulo `v2` (`github.com/rhgs/crewai-go/v2`).

- **Só aditivo** — tipos, campos, opções e pacotes novos são ok em 1.x.
- **Breaking changes** — renomear/remover exports, mudar assinaturas, mudar defaults documentados ou a identidade de sentinel errors (`errors.Is`) exigem `v2`.
- **Bug fixes** — corrigir comportamento que já violava o contrato documentado é permitido em 1.x.
- **Sem API experimental** — tudo exportado de `crewai`, `llm/*`, `tools` e `mcp` é suportado. Helpers como `DelegationRoster`, `ContextWithAgentRole`, `ContextWithEvents` e `ContextWithKickoffID` fazem parte dessa superfície.
- **Fora do contrato** — pacotes `internal/`, código de exemplos e o texto de mensagens de log.
- **Versão mínima do Go** — acompanha as duas releases do Go suportadas pelo time do Go. Subir o mínimo só acontece numa minor, com aviso no topo do CHANGELOG; não é quebra de API.

`v1.0.0` congela a superfície da **v0.9.0**; não é um epic novo. Veja [CONTRIBUTING.pt-BR.md](CONTRIBUTING.pt-BR.md) para como isso vale em PRs e [SECURITY.pt-BR.md](SECURITY.pt-BR.md) para a janela de suporte.

## Escopo da v1 (de propósito)

Isto é contrato documentado, não feature faltando. Não bloqueia `v1.0.0`. Racional completo: [Plan/PLAN.pt-BR.md](Plan/PLAN.pt-BR.md) (Limitações conhecidas).

- **Streaming** — opt-in `WithStream` / `StreamingLLM`; só texto final / caminhos sem tools. ReAct+tools e structured output continuam em `Call`.
- **JSON Schema** — subconjunto: `$ref` local, allowlist de `format`, `const` / `not` / `if`/`then`/`else`, contagens de properties, `uniqueItems`. Sem `unevaluated*`, `$ref` remoto ou `dependent*`.
- **HTTPFetch** — sempre envia GET. `WithHTTPMethods` só decide se GET é permitido; não envia POST, PUT nem corpo de request.
- **Crews declarativos** — subconjunto JSON (`LoadCrew`); sem parser YAML, sem interpolação de `${ENV}`. Fora da v1: `Loop`, `StructuredOutput`, `Stages` (process `staged`), wiring de Embed / MemoryStore, e `WithProgress` / `WithStream` / `WithEvents` (configure no `*Crew` já construído). YAML completo (anchors, block scalars) permanece fora do núcleo.
- **FileStore** — um writer por root (sem flock). O path é confiável pelo caller.
- **Eventos / traces** — só metadados por default. Corpos de prompt e args de tool são opt-in (`WithTraceBodies`) e redigidos.
- **MCP** — servidores são confiáveis; descriptions e resultados entram no contexto do modelo. Use `FilterTools`, allowlists de rede e least privilege.
- **RAG / vector DB / OpenTelemetry** — fora do núcleo. RAG é padrão de docs/exemplo.

Entregue no freeze da v1.0.0: **M5** `recall_memory` / `remember` (opt-in) e **A5** `Process=DAG` (alias de Sequential). Ainda adiado (depois da v1.3, se houver demanda): stream parcial de tool-call, `unevaluated*`, defaults OAuth da xAI — ver [Plan/PLAN.deferred-backlog.pt-BR.md](Plan/PLAN.deferred-backlog.pt-BR.md).

## Contribuindo

Contribuicoes sao bem-vindas. Veja [CONTRIBUTING.pt-BR.md](CONTRIBUTING.pt-BR.md)
(PT) / [CONTRIBUTING.md](CONTRIBUTING.md) (EN) para setup, convencoes e o
checklist do PR. Leia tambem o nosso
[Codigo de Conduta](CODE_OF_CONDUCT.pt-BR.md) ([EN](CODE_OF_CONDUCT.md)).

## Licença

[MIT](LICENSE).

## Changelog

Veja [CHANGELOG.pt-BR.md](CHANGELOG.pt-BR.md) (PT) / [CHANGELOG.md](CHANGELOG.md) (EN).
