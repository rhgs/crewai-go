# Plano — Inspeção e comparação de estado de Flow

> **Idiomas:** [English](PLAN.inspect.md) · **Português** (atual)

> **Status:** **Entregue na v1.5.0** (2026-12-23): plano #77, PR 1 comparação #78, PR 2 store só leitura e CLI #79, PR 3 docs e release #80.
> **Decisões:** D-I1–D-I10 **confirmadas** (2026-12-22, §9).
> **Relacionados:** `flow_store.go` (`FlowCheckpoint`, `FlowStore`, `MemoryFlowStore`), `flow_filestore.go` (`FileFlowStore`, `OpenFileFlowStore`), `Plan/PLAN.persistence.pt-BR.md` (D-P1–D-P12, v1.4.0), `redact.go`.
> **Referência upstream:** CrewAI Python 1.15.52 (2026-12-11): `compare_flow_states(before, after)` com `FlowStateDiff` / `FlowStateChange` (PR #9453), `crewai flow state FLOW_UUID RECORD_ID` (inspeção só leitura, #9482), `crewai flow states FLOW_UUID --limit --offset` (#10318), `crewai flow diff FLOW_UUID BEFORE AFTER [--json]`.
> **Restrições:** zero dependências externas; **v1.x é aditiva** — sem mudança na interface `FlowStore` (um método novo quebraria stores de terceiros) nem em assinaturas exportadas. Gates: cobertura ≥ 90% nos pacotes tocados, sem race, docs EN + pt-BR, CHANGELOG.

---

## 0. Por quê

A v1.4.0 salva um checkpoint em toda barreira e guarda todos (`History`),
mas não há como responder às perguntas de quem opera uma execução: *o que
mudou entre o checkpoint pausado e agora? o que o passo X escreveu? quais
execuções estão neste diretório?* Hoje isso significa abrir arquivos JSON à
mão. O Python trouxe as mesmas três ferramentas (mostrar um estado, listar
estados, comparar dois) na 1.15.52.

## 1. Base (o código na v1.4.0)

- `FlowStore`: `Save`, `Load(runID, seq)` (seq ≤ 0 = o último), `History(runID, after, limit)` (mais antigo primeiro, limite 50 padrão / 500 máximo).
- `FileFlowStore`: `{root}/{runID}/{seq:010d}.json`, 0700/0600, limite de tamanho na leitura, recusa symlinks. O `OpenFileFlowStore` **cria** a raiz (`MkdirAll`) e o `Save` limpa temporários antigos: não existe modo só leitura.
- `FlowCheckpoint` tem `State` (`json.RawMessage`), status dos passos, traces, erros redigidos, uso, pausas e feedback.
- Não há como listar as execuções de um store. Não há ferramenta de linha de comando no módulo (só `examples/`).

## 2. Objetivos

1. **Comparar** dois estados ou dois checkpoints, de forma determinística, a partir de código Go.
2. **Inspecionar** um store só para leitura: listar execuções, listar os checkpoints de uma execução, mostrar um.
3. Uma **CLI** pequena para operação, só stdlib, que nunca escreve no store.
4. Saída segura: valores do estado não injetam sequências de escape no terminal.

## 3. Esboço da API pública (pacote raiz)

```go
// Comparando estados (PR 1)
type FlowStateChangeKind string
const (
    FlowStateAdded   FlowStateChangeKind = "added"
    FlowStateRemoved FlowStateChangeKind = "removed"
    FlowStateChanged FlowStateChangeKind = "changed"
)
type FlowStateChange struct {
    Path   string              `json:"path"`             // JSON Pointer (RFC 6901), "" = o estado inteiro
    Kind   FlowStateChangeKind `json:"kind"`
    Before json.RawMessage     `json:"before,omitempty"`
    After  json.RawMessage     `json:"after,omitempty"`
}
// CompareFlowState compara dois estados JSON. Objetos são comparados chave
// a chave, recursivamente; arrays e escalares, como um valor só. As
// mudanças saem ordenadas por path. Estados iguais devolvem nil.
func CompareFlowState(before, after json.RawMessage) ([]FlowStateChange, error)

type FlowCheckpointDiff struct {
    From, To int                // seqs
    Status   [2]FlowRunStatus   // quando diferentes
    State    []FlowStateChange
    Steps    []FlowStepChange   // nome, status antes/depois
    Usage    Usage              // To.Usage menos From.Usage
}
type FlowStepChange struct{ Name, Before, After string }
func CompareFlowCheckpoints(from, to FlowCheckpoint) (FlowCheckpointDiff, error)

// Store só leitura e listagem de execuções (PR 2)
func WithFlowReadOnly() FileFlowStoreOption       // sem MkdirAll, Save → ErrFlowStore, sem limpeza de temporários
func (s *FileFlowStore) Runs(ctx context.Context, after string, limit int) ([]string, error) // ordenado, paginado
```

CLI (PR 2): `go install github.com/rhgs/crewai-go/cmd/crewai-flow@latest`

```
crewai-flow runs   DIR [-after RUNID] [-limit N] [-json]
crewai-flow states DIR RUNID [-after SEQ] [-limit N] [-json]   # seq, hora, status, passos concluídos
crewai-flow state  DIR RUNID [SEQ] [-json]                     # um checkpoint; sem SEQ = o último
crewai-flow diff   DIR RUNID FROM TO [-json]                   # CompareFlowCheckpoints
```

Saída em texto do `diff` (como no Python):

```
Run: 9c66…  from seq 3 (paused) to seq 6 (completed)
+ /reviewer: "qa"
~ /status: "draft" -> "approved"
- /tmp
steps: approve pending -> done, publish pending -> done
usage: +1240 tokens in 3 requests
```

## 4. Integração no núcleo

### 4.1 Comparação (PR 1)

- Decodifica os dois lados com `json.Decoder.UseNumber`; números comparam
  pelo valor decimal exato (`1` = `1.0`, D-I4). Strings, bools, null e
  arrays comparam como valor; objetos descem recursivamente.
- Profundidade limitada a 64 (mesma família do `MaxToolArgsDepth`); mais
  fundo → erro comum. O tamanho da entrada já é limitado pelo teto de
  checkpoint do store.
- `Before` / `After` trazem o JSON compacto do valor de cada lado.
- `CompareFlowCheckpoints` recusa checkpoints de execuções diferentes e
  reporta status, estado, status dos passos e a diferença de uso.

### 4.2 Store só leitura e listagem (PR 2)

- `WithFlowReadOnly()`: a raiz precisa existir (sem `MkdirAll`); o `Save`
  retorna um erro que casa com `ErrFlowStore`; sem limpeza de temporários.
  `Load`/`History` não mudam.
- `Runs(ctx, after, limit)`: nomes de diretórios que são run IDs válidos e
  diretórios (não symlinks), ordenados, paginados como o `History`.

### 4.3 CLI (PR 2)

- `cmd/crewai-flow/main.go`, `flag` da stdlib, abre o store com
  `WithFlowReadOnly()`; sai com 1 em erro, 2 em uso incorreto.
- `-json` imprime os tipos Go como JSON (nomes de campo estáveis).
- A saída em texto escapa caracteres de controle (C0, C1, overrides bidi)
  em valores e nomes antes de imprimir.

## 5. Arquivos (previsão)

| Arquivo | Mudança |
|---|---|
| `flow_compare.go` (novo) | `CompareFlowState`, `CompareFlowCheckpoints`, tipos |
| `flow_filestore.go` | `WithFlowReadOnly`, `Runs` |
| `cmd/crewai-flow/` (novo) | CLI |
| testes | `flow_compare_test.go` (+ fuzz), `flow_filestore_test.go`, testes da CLI em tabela (só stdlib) |
| docs | `docs/flows.md` "Inspecionando execuções" (EN/PT), README, CHANGELOG, nota no SECURITY |

## 6. Segurança

- A CLI nunca escreve: abertura só leitura, sem limpeza de temporários, sem criar diretórios. Testado com hash do store antes e depois.
- A saída no terminal é escapada (um valor do estado não move o cursor nem esconde texto). O `-json` conta com o escape do JSON mais o de U+2028/2029 e C1.
- O estado pode ter segredos: a CLI imprime o que o store guarda; os docs dizem isso. Um `-redact` opcional aplica `redactString` nos valores (D-I8).
- Os caminhos vêm do operador; run IDs e seqs são validados como no store.

## 7. Testes e gates

Comparação: adicionado/removido/alterado em profundidade, arrays como valor, números `1` vs `1.0`, chaves unicode e escape de `~`/`/` nos pointers, estados iguais → nil, JSON inválido, limite de profundidade, ordem determinística (fuzz: compare(a,a) = nil, simetria de added/removed). Store: abrir só leitura uma raiz inexistente falha e não cria nada; `Save` recusado; paginação do `Runs`, ignora arquivos e symlinks. CLI: todos os comandos, texto e `-json`, store inalterado, saída escapada, argumentos inválidos. Race, cobertura ≥ 90%.

## 8. Ordem de implementação

| PR | Conteúdo |
|---|---|
| **PR 1** | `CompareFlowState`, `CompareFlowCheckpoints`, testes + fuzz |
| **PR 2** | `WithFlowReadOnly`, `Runs`, `cmd/crewai-flow`, testes |
| **PR 3** | Docs (EN/PT), CHANGELOG v1.5.0, release |

## 9. Decisões (confirmadas em 2026-12-22)

| ID | Decisão | Proposta | Alternativas |
|---|---|---|---|
| **D-I1** | API de comparação | As duas: `CompareFlowState` (JSON cru) e `CompareFlowCheckpoints` (estado + status + passos + uso) | Só estado (Python); só checkpoints |
| **D-I2** | Granularidade | Objetos chave a chave; arrays e escalares como um valor (paridade com o Python) | Arrays elemento a elemento (ruidoso em inserções; precisa de LCS) |
| **D-I3** | Formato do path | JSON Pointer (RFC 6901: `/a/b~1c`) | Pontilhado (`a.b`), ambíguo com pontos nas chaves |
| **D-I4** | Igualdade de números | Valor decimal exato (`1` = `1.0`, `1e2` = `100`) via `math/big` | Texto cru (ruído de re-encoding); float64 (perde inteiros grandes) |
| **D-I5** | CLI | `cmd/crewai-flow` no mesmo módulo | Sem CLI (só API); módulo separado |
| **D-I6** | Acesso só leitura | Opção `WithFlowReadOnly()` | Um tipo só leitura separado; só checagens na CLI |
| **D-I7** | Listar execuções | Só `(*FileFlowStore).Runs` (fora do `FlowStore`) | Pôr na interface (quebra stores próprios na v1.x) |
| **D-I8** | Segredos na saída | Imprimir como está guardado; `-redact` opcional | Sempre redigir (esconde o dado que o operador pediu) |
| **D-I9** | Segurança do terminal | Escapar C0/C1/bidi na saída em texto | Confiar nos dados |
| **D-I10** | Versão | v1.5.0, aditiva | Patch (API nova ⇒ minor) |

### 9.1 Notas de implementação (PR 1)

- O `FlowCheckpointDiff` usa `FromStatus` / `ToStatus` em vez do `Status [2]FlowRunStatus` do esboço, e acrescenta `RunID` e `GraphChanged`.
- Números são canonizados como sinal + dígitos significativos + expoente (sem `math/big`): exato, e um expoente enorme não deixa a comparação lenta. Expoentes além de ±2^40 comparam como escritos.
- As listas de pausas e feedback não são comparadas; o `CompareFlowState` cobre o estado, e `Steps` os status dos passos.

### 9.2 Notas de implementação (PR 2)

- O `-redact` precisa do mascaramento da biblioteca em outro pacote, então ele é exportado como `RedactFlowCheckpoint(cp) (FlowCheckpoint, error)`: mascara as strings do estado (as chaves ficam), os erros de passos e traces e o texto de pausas e feedback, sem o limite de 160 caracteres da redação de logs.
- `runs` imprime só os IDs; `states` imprime uma linha por checkpoint (seq, hora, status, passos concluídos, pausas, falhas), e o `-json` dele é esse resumo, não os checkpoints inteiros. `states` de uma execução desconhecida é erro.
- As flags podem vir antes ou depois dos argumentos posicionais. `-h` / `help` mostram o uso e saem com 0.
- O `-json` escapa controles C1, caracteres bidi e UTF-8 inválido além do que o `encoding/json` já faz; a saída em texto também escapa quebras de linha e tabs dentro dos valores.

### 9.3 Notas de implementação (PR 3)

- A saída de exemplo fica no `examples/flow_approval` (ele tem uma pausa que vale comparar) em vez do `examples/flow_resume`.

## 10. Plano de documentação

- `docs/flows.md` (EN/PT): "Inspecionando execuções" — API de comparação, CLI, opção só leitura.
- README (EN/PT): linha da CLI na seção de Flows; "Novidades da v1.5.0".
- SECURITY (EN/PT): a CLI é só leitura; a saída pode conter segredos do estado.
- CHANGELOG (EN/PT).

## 11. Versionamento e compatibilidade

Aditiva: funções, tipos, opção, método e um comando novos. Sem mudança no
`FlowStore` nem no comportamento existente. Go 1.26+ sem mudança.

## 12. Fora do escopo / depois

- Agentes conversacionais sobre checkpoints (Python 1.15.52/1.15.53) — plano próprio.
- Modo Responses API da OpenAI com busca de tools hospedada — plano próprio.
- Ferramentas de decisão "Jev" (exige ler a documentação do Python antes).
- Editar ou apagar checkpoints pela CLI.

## 13. Resumo

Três ferramentas só leitura para operar execuções da v1.4.0 — comparar,
listar, mostrar — como API Go e CLI só stdlib, sem mudar o contrato do
`FlowStore`.
