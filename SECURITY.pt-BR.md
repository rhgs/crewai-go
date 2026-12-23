# Política de segurança

> **Languages:** [English](SECURITY.md) · **Português** (atual)

## Versões suportadas

Correções de segurança entram na linha atual **v1.x**. A linha de patches
**v0.9.x** teve suporte por 90 dias depois da `v1.0.0` e saiu de suporte em
2026-12-21; todas as linhas 0.x estão fora de suporte. Migre para a v1.x.

| Versão  | Suportada          |
|---------|--------------------|
| v1.x    | ✅                 |
| v0.9.x  | ❌ (encerrado em 2026-12-21) |
| < v0.9  | ❌                 |

## Reportando uma vulnerabilidade

Se você encontrar uma vulnerabilidade, **não abra uma issue pública**.

Reporte de forma privada:

1. Vá até a [aba Security](https://github.com/rhgs/crewai-go/security) e clique em **"Report a vulnerability"**, ou
2. Mande um e-mail direto para o mantenedor.

Inclua:

- Descrição da vulnerabilidade e do impacto
- Passos para reproduzir
- Versões / commits afetados
- Sugestão de correção (se houver)

Confirmamos o recebimento em até **72 horas** e buscamos entregar correção ou mitigação em até **7 dias**, conforme a gravidade.

## Escopo

Esta política vale para o pacote núcleo `crewai-go` e seus provedores de LLM embutidos (`llm/openai`, `llm/anthropic`, `llm/ollama`, `llm/xai`, `llm/orcarouter`, `llm/mock`), as tools (`tools/`) e o client MCP (`mcp/`).

Problemas nas APIs de LLM de terceiros (OpenAI, Anthropic, xAI, Ollama, OrcaRouter) ou em servidores MCP de terceiros devem ser reportados aos respectivos provedores.

## Notas de hardening (operadores)

- **Segredos em logs.** Logs de debug incluem a saída completa do LLM e as entradas das tools. Em produção use `LevelInfo`/`LevelError` (ou embrulhe com `crewai.RedactHandler`). Mensagens de erro dos provedores passam por `redactError` antes de serem logadas ou expostas via `Progress.Err`.
- **SSRF.** O `WebSearchTool` filtra as URLs dos resultados (não-http(s), userinfo, loopback/privado/link-local/unspecified/multicast/CGNAT, DNS rebinding, fail-closed). Ele **não** busca essas URLs — só as apresenta. O `tools.HTTPFetch` **busca**: allowlist negada por padrão, só GET por padrão, no máximo 3 redirects revalidados a cada salto, corpo limitado a `MaxToolOutputBytes`. Hosts link-local / de metadata não podem entrar na allowlist. Nunca passe uma URL controlada pelo modelo com allowlist vazia.
- **MCP.** Trate servidores MCP remotos como código confiável (veja o modelo de ameaças em `docs/pt-BR/mcp.md`). O client usa timeout HTTP de 30s por padrão (`DefaultHTTPTimeout`); mude com `WithHTTPTimeout`, `WithHTTPClient` ou `servers[].timeout` no JSON (`"0s"` desliga). Proteja arquivos JSON de configuração com bearer tokens (`0600`). Prefira `FilterTools` / anexar o mínimo de tools; `WithDescriptionLimit` é opcional para higiene das descriptions.
- **Arquivos de saída.** `Task.OutputFile` é gravado com modo `0600`. Os paths são limpos; paths vazios são rejeitados. `Task.OutputDir` / `Crew.OutputDir` opcionais criam um jail para as gravações (ciente de symlinks via `EvalSymlinks`, fail closed com `ErrOutputPathRejected`). Ainda assim trate os paths como confiáveis pela app — nunca passe saída do modelo sem validar como `OutputFile`.
- **Tools de arquivo.** `tools.FileRead` / `tools.FileWrite` reaproveitam o mesmo helper de jail (`internal/pathjail`). A escrita fica desligada até `WithAllowWrite`. Leituras binárias (NUL) são rejeitadas, a menos que haja `WithAllowBinary`. A raiz do jail é confiável pelo caller; nunca passe uma raiz controlada pelo modelo.
- **Memory FileStore.** As raízes de `OpenFileStore(dir)` são **confiáveis pelo caller** — nunca passe paths controlados pelo modelo. A v1 tem um writer por raiz; a app é dona do `Close`. Arquivos `0600`, diretórios `0700`. Linhas JSONL corrompidas são puladas na abertura (`CorruptSkipped()`).
- **Tools de memória.** `recall_memory` / `remember` são opt-in (`EnableMemoryTools` ou anexo explícito). `Memory=true` não as anexa. `remember` faz Put na hora (visível para irmãos em paralelo) — não use como canal de merge entre irmãos. A entrada é limitada a `MaxToolArgsBytes`; a saída do recall a `MaxToolOutputBytes`; o Put do store continua aplicando `MaxMemoryEntryBytes`. Erros de store/embed na observação passam por `redactError`. `Crew.Embed` é serializado (`embedMu`), então AutoEmbed (G8) e as tools nunca rodam o embedder em paralelo. O `Content` recuperado fica visível para o modelo — trate o store como vizinho do prompt. Nenhuma das duas tools é FactSource.
- **Eventos de ciclo de vida.** `Crew.WithEvents` / `CrewEvent` são **só metadados** por padrão (sem corpos de prompt, args de tools nem texto de stream). Strings de erro são redigidas. Mesmas regras de concorrência do Progress.
- **`$ref` de JSON Schema.** Só refs de fragmento local (`#/...`) são resolvidas — nunca buscas HTTP/arquivo (SSRF).
- **Crews declarativas.** `LoadCrew` / `LoadCrewFile` aceitam só o subconjunto JSON (sem parser YAML, sem interpolação de env). Entrada limitada a 1 MiB. `llm`/`tools`/`guardrail` são referências por string a mapas do caller — nomes desconhecidos falham fechado. O arquivo nunca executa código.
- **Exportação de traces.** O `TraceRecorder` é só metadados por padrão (sem prompt/saída/args de tools). `WithTraceBodies(true)` é opt-in e redige as strings de prompt/saída/claim de fact/arg de tool/saída de tool via `redactString` (`payload_hash` é um hash e fica como está). `Save` grava JSONL com modo `0600` num path confiável pelo caller.
- **Sinks de stream.** `Crew.WithStream` / `StreamFunc` recebem deltas de **texto cru do modelo** (e erros terminais redigidos). Diferente do `Progress`, o conteúdo do stream é de propósito a própria resposta — filtre/redija na app antes de expor a clientes multi-tenant não confiáveis. O `RedactHandler` não embrulha a StreamFunc. Os leitores de stream dos provedores limitam os **bytes crus do corpo HTTP** a `MaxProviderResponseBytes` (igual ao modo sem stream).
- **Kickoff single-flight.** `Kickoff` concorrente no mesmo `*Crew` devolve `ErrCrewRunning` (falha rápido; não enfileira). `Flow.Run` concorrente devolve `ErrFlowRunning`.
- **Flows.** Os eventos de `Flow[S]` são só metadados. A biblioteca não trava o estado `S` do usuário — passos em paralelo compartilham `*S` e a app cuida da sincronização. O cancelamento é checado na próxima barreira (passos em andamento não são mortos à força).
- **Hooks de execução.** Hooks são código confiável da app e veem prompts e entradas de tool completos; não os registre em log sem redigir. São fail-closed: qualquer erro num hook (inclusive um `*BlockedError` nil tipado) ou panic bloqueia a chamada, um bloqueio dentro de um coworker delegado faz o Kickoff inteiro falhar, e o `RequireApproval` bloqueia em erro do aprovador e em ctx cancelado. Erros comuns de hook chegam ao modelo só como `blocked by policy`. O `ForAgents` também casa com chamadas feitas em nome de um agente da lista via delegação (`DelegatedBy`). Edições dos hooks não driblam as checagens existentes: a entrada nativa editada é validada de novo, a saída editada é truncada de novo, uma tool tirada de `ModelCall.Tools` não roda (nativo e ReAct), o `ToolTrace.Args` registra a entrada editada, e as checagens internas das tools (SSRF, jail de arquivos) continuam valendo. Os motivos nos eventos `hook_blocked` são redigidos.
- **Pausas e aprovações.** Um `Pause` (ou o `PausingApproval`) é fail-closed: a chamada de tool pausada não roda, nada chega ao modelo e o Kickoff para, também vindo de um coworker delegado ou do gerente. Na retomada, uma tool só roda com feedback `Approved: true` para a chamada exata (agente, tarefa, tool e entrada); uma decisão vale para uma chamada, então a mesma chamada feita de novo na execução pausa de novo, e um flow aninhado não herda as decisões do pai. Quem pode chamar `Flow.Resume` com feedback pode aprovar: autentique os aprovadores na sua app e confira que o run ID pertence a eles. O `Detail` da pausa (entrada da tool) fica nos checkpoints, mas nunca nos eventos; os motivos do `flow_paused` são redigidos.
- **Checkpoints de Flow.** Com `Flow.WithStore`, o estado do flow é gravado no store como JSON em toda barreira e pode conter prompts, saída de tools e outros dados sensíveis; mantenha credenciais fora do estado. O `FileFlowStore` cria diretórios 0700 e arquivos 0600 (um diretório existente mantém o modo dele), limita os run IDs a `[A-Za-z0-9_-]`, grava de forma atômica e limita cada checkpoint (`WithFlowMaxCheckpointBytes`, 8 MiB por padrão) antes de decodificá-lo. Trate o diretório do store como confiável: um checkpoint é decodificado no seu tipo de estado no `Resume`. Os erros dos checkpoints são redigidos; os eventos levam só metadados. Um checkpoint que não pode ser salvo faz a execução falhar.
- **Inspeção de checkpoints.** O `crewai-flow` e o `WithFlowReadOnly()` abrem um store só para leitura: nada é criado, escrito ou apagado (arquivos temporários incluídos). A CLI imprime o estado como foi salvo, segredos incluídos; o `-redact` (`RedactFlowCheckpoint`) mascara valores com cara de token, em regime best-effort. A saída em texto escapa caracteres de controle C0/C1 e bidirecionais, e o `-json` escapa C1, bidi e UTF-8 inválido, então um valor do estado não consegue comandar o terminal. A comparação de estados limita o aninhamento em `MaxFlowStateDepth` (64).
- **Tool calling nativo.** Tamanho/profundidade dos argumentos e tamanho da saída das tools são limitados (`MaxToolArgsBytes`, `MaxToolArgsDepth`, `MaxToolOutputBytes`). Corpos de resposta dos provedores são limitados a `MaxProviderResponseBytes` (10 MiB).
