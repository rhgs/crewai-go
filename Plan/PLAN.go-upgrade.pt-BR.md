# Plano — Upgrade do toolchain Go

> **Idiomas:** [English](PLAN.go-upgrade.md) · **Português** (atual)

> **Status:** Implementado. Fases 1–3 (opção A) no PR #59; Fase 4 (opção B,
> mínimo `go 1.26`, CI em 1.26.x + 1.27.x) sai na v1.1.0 (2026-12-04). A
> opção C (1.27) continua esperando o `govulncheck`.
> **Escopo:** tirar o toolchain fixado, a matriz de CI e a documentação das
> linhas EOL Go 1.24/1.25 e levá-los para uma linha suportada e sem CVEs;
> decidir se a versão de linguagem do módulo sobe. Sem mudanças de código de
> aplicação.

---

## 1. Por que agora

O hook de pre-commit versionado (`scripts/pre-commit`) fixa
`GOTOOLCHAIN=go1.25.13`. Esse toolchain está EOL e a stdlib dele tem CVEs
conhecidas, então o `govulncheck` falha e **bloqueia todo commit** — inclusive a
mudança do OrcaRouter que está staged. É um problema de toolchain, não do
módulo: o repositório tem **zero dependências externas** (`go.mod` sem nenhum
`require`, sem `go.sum`), então toda vulnerabilidade reportada vem da stdlib do
Go embarcada no toolchain.

A política de suporte do Go mantém as duas últimas releases principais. Em
dezembro de 2026 as linhas suportadas são **Go 1.27** (atual) e **Go 1.26**;
Go 1.24 e 1.25 não recebem mais patches de segurança.

### 1.1 Matriz de toolchains verificada (esta máquina, dez/2026)

| Toolchain | `govulncheck ./...` | `go build/vet/test -race` |
|---|---|---|
| go1.24.9 (SDK local) | 32 vulns de stdlib | OK |
| go1.25.13 (pin do hook) | 11 vulns de stdlib | OK |
| go1.26.9 | 2 vulns de stdlib | OK |
| **go1.26.11** | **No vulnerabilities found** | **OK** |
| go1.27.4 | `govulncheck` v1.10.0 não consegue analisar a stdlib 1.27 (erros de loader em sintaxe exclusiva de 1.27) | OK |

Conclusão: **go1.26.11 é a maior versão que ao mesmo tempo limpa o
`govulncheck` e continua suportada.** Go 1.27 é válido para build/test, mas não
pode ser usado no gate de vulnerabilidades até o `govulncheck` suportar a stdlib
1.27.

## 2. Estado atual

| Arquivo | Valor atual |
|---|---|
| `go.mod` | `go 1.24`, `toolchain go1.24.9` |
| `.github/workflows/ci.yml` | `go-version: ['1.24.x']` |
| `scripts/pre-commit` | `GOTOOLCHAIN=go1.25.13 govulncheck ./...` |
| `README.md` / `README.pt-BR.md` | "Go 1.24+" |
| `CONTRIBUTING.md` / `CONTRIBUTING.pt-BR.md` | "Go 1.24+"; nota do hook diz "toolchain Go 1.25.x" |
| `docs/getting-started.md` / `docs/pt-BR/getting-started.md` | "Go 1.24+" |
| `Plan/PLAN.md` / `Plan/PLAN.pt-BR.md` | nota do pin de toolchain (`toolchain go1.24.9`, CI `1.24.x`) |

O badge do README lê o `go.mod` dinamicamente, então não precisa de edição.

## 3. Alvo

- **Toolchain (build):** `go1.26.11` — verificado limpo.
- **Diretiva de linguagem (`go`):** decisão **D-G1** abaixo.
- **Não mirar 1.27 ainda** — bloqueado pela lacuna do `govulncheck`.

## 4. Decisões

### D-G1 — Subir ou não a diretiva de linguagem?

| Opção | Mudança | Impacto para consumidores | Recomendação |
|---|---|---|---|
| **A. Manter `go 1.24`, pinar toolchain 1.26.11** | `go 1.24` + `toolchain go1.26.11` | Nenhum. Builds preferem stdlib corrigida; consumidores seguem com o próprio toolchain. | **Fazer agora** — desbloqueia commits sem risco de compatibilidade. |
| **B. Subir para `go 1.26`** | `go 1.26` + `toolchain go1.26.11` | Usuários em Go 1.24/1.25 deixam de compilar o módulo. Ambas são EOL, então é um corte deliberado de janela de suporte. | **Na próxima minor**, com nota no CHANGELOG. |
| C. Subir para `go 1.27` | `go 1.27` + `toolchain go1.27.4` | Maior salto; gate do `govulncheck` inutilizável hoje. | Adiar até o `govulncheck` suportar 1.27. |

Observação: a linha `toolchain` de uma dependência é ignorada pelos
consumidores; só a linha `go` eleva o mínimo. Portanto a Opção A é segura para
uma lib v1.

### D-G2 — Matriz de CI

- Opção A: `['1.24.x', '1.26.x']` — mínimo declarado + linha suportada corrigida.
- Opção B: `['1.26.x', '1.27.x']` — apenas linhas suportadas.

Recomendação: seguir D-G1 (A → primeira linha, B → segunda linha). O job
`1.24.x` valida apenas o mínimo declarado para compatibilidade; não é gate de
segurança (o CI não roda `govulncheck`).

**Obrigatório:** definir `GOTOOLCHAIN: local` no job. Sem isso, a linha
`toolchain go1.26.11` faz o Go 1.24.x instalado pelo `setup-go` trocar
sozinho para a 1.26.11, e a 1.24 nunca é testada de fato.

### D-G3 — Pin do hook

Trocar `go1.25.13` por `go1.26.11` e atualizar o comentário do hook. **Não**
existe fallback para o toolchain local: `GOTOOLCHAIN=goX` força o download,
então offline e sem o toolchain o hook falha — agora ele checa antes e falha
com mensagem clara. Manter o pin explícito em vez de depender da linha
`toolchain` do `go.mod`: com `GOTOOLCHAIN=auto` um Go local mais novo (1.27)
venceria, e o `govulncheck` v1.10.0 não carrega a stdlib 1.27.

## 5. Passos de implementação

### Fase 1 — Desbloquear commits (mínimo)

1. `scripts/pre-commit`: `GOTOOLCHAIN=go1.25.13` → `GOTOOLCHAIN=go1.26.11`;
   atualizar o comentário ("toolchain corrigido (go1.26.x)").
2. `go.mod`: `toolchain go1.24.9` → `toolchain go1.26.11` (manter `go 1.24` na
   Opção A).
3. Verificar: `GOTOOLCHAIN=go1.26.11 govulncheck ./...` → *No vulnerabilities found*.

### Fase 2 — CI

4. `.github/workflows/ci.yml`: atualizar a matriz conforme D-G2.

### Fase 3 — Docs e changelog

5. `CONTRIBUTING.md` / `CONTRIBUTING.pt-BR.md`: "toolchain Go 1.25.x" →
   "toolchain Go 1.26.x" na nota de pre-commit.
6. `Plan/PLAN.md` / `Plan/PLAN.pt-BR.md`: atualizar o parágrafo do pin.
7. `CHANGELOG.md` / `CHANGELOG.pt-BR.md`: entrada em `[Unreleased]`.

### Fase 4 — Corte de política opcional (D-G1 Opção B)

8. `go.mod`: `go 1.24` → `go 1.26`.
9. `README.md`, `README.pt-BR.md`, `CONTRIBUTING*`, `docs/getting-started*`:
   "Go 1.24+" → "Go 1.26+".
10. Nota de release: subir a diretiva `go` é mudança de janela de suporte.

## 6. Verificação

```bash
GOTOOLCHAIN=go1.26.11 gofmt -l .
GOTOOLCHAIN=go1.26.11 go vet ./...
GOTOOLCHAIN=go1.26.11 go build ./...
GOTOOLCHAIN=go1.26.11 go test -race ./...
GOTOOLCHAIN=go1.26.11 govulncheck ./...     # deve imprimir: No vulnerabilities found
```

Rodar também o gate de cobertura do CI (>= 90% total) e confirmar que o hook de
pre-commit passa num commit real.

## 7. Riscos e rollback

- **Builds offline:** a linha `toolchain` pode disparar download em máquinas sem
  go1.26.11. O `setup-go` cacheia no CI; contribuidores baixam uma vez.
- **`govulncheck` no 1.27:** lacuna documentada, não bloqueia 1.26.
- **Subir `go` (Opção B):** quebra usuários em Go 1.24/1.25; fazer em minor com
  nota, nunca em patch.
- **Rollback:** reverter `go.mod`, `scripts/pre-commit` e `ci.yml` num único
  commit; nenhum comportamento de runtime depende desses valores.

## 8. Fora de escopo

- Adotar recursos novos de linguagem de 1.26/1.27 (não há mudança de código
  necessária).
- Trocar o `govulncheck` por outra ferramenta de SCA.
- Pinar GitHub Actions por SHA (tratado separadamente na revisão de segurança).
