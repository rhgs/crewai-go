# Contribuindo para o crewai-go

> **Languages:** [English](CONTRIBUTING.md) · **Português** (atual)

Obrigado pelo interesse em contribuir. Este projeto busca permanecer pequeno,
auditável e sem dependências externas, sem deixar de ser útil para cargas
multi-agente reais.

## Código de Conduta

Ao participar, você concorda em seguir o nosso
[Código de Conduta](CODE_OF_CONDUCT.pt-BR.md) ([EN](CODE_OF_CONDUCT.md)).

## Formas de contribuir

- Reportar bugs e pedir features via [GitHub Issues](https://github.com/rhgs/crewai-go/issues)
- Melhorar a documentação (espelhos em inglês e português)
- Adicionar exemplos, testes ou features pequenas e focadas
- Revisar pull requests

Abra uma issue antes de mudanças grandes de design para alinharmos o escopo.

## Ambiente de desenvolvimento

Requisitos:

- Go **1.26+**
- `git`

```bash
git clone https://github.com/rhgs/crewai-go.git
cd crewai-go
go test ./...
```

Não há dependências externas de módulo (`go.mod` é apenas stdlib).

## Convenções do projeto

| Regra | Detalhe |
|------|---------|
| Zero dependências externas | Não adicione entradas ao `go.mod` sem discussão e justificativa. |
| Inglês no código | Godoc, identificadores, mensagens de erro e prompts em inglês (sem acentos). |
| Docs bilíngues | Docs de usuário (`README`, `docs/`, planos, changelogs) mantêm espelhos EN + PT-BR. |
| Sentinel errors | Prefira `var Err… = errors.New(...)` no pacote e `errors.Is`. |
| Context em I/O | Propague `context.Context` em toda chamada de LLM, tool e rede. |
| Opções funcionais | Prefira opções `WithX(...)` para configuração opcional. |
| Testes herméticos | Use `llm/mock` e fakes locais; sem rede real em testes unitários. |
| Segurança de race | Provedores e tipos compartilhados devem ser seguros para uso concorrente; o CI roda `-race`. |

## Fluxo de trabalho

1. Faça um fork do repositório (ou crie uma branch se tiver acesso de escrita).
2. Crie uma branch focada: `feat/…`, `fix/…`, `docs/…`.
3. Faça commits pequenos e fáceis de revisar.
4. Mantenha o comportamento padrão backward compatible. **v1.x é aditiva** —
   não renomeie/remova identificadores exportados, não mude assinaturas,
   defaults documentados nem a identidade de sentinel errors (`errors.Is`)
   sem um path de módulo `v2` intencional. Bug fixes que restauram o contrato
   documentado são permitidos. Veja a seção
   [Compatibilidade](README.pt-BR.md#compatibilidade) do README.
5. Atualize docs e CHANGELOG quando o comportamento visível ao usuário mudar.
6. Abra um pull request contra `main` e preencha o template do PR.

### Checagens locais (devem passar)

```bash
gofmt -l .
go vet ./...
go build ./...
go test -race ./...
go test -cover ./...
```

O CI roda os mesmos portões em todo pull request.

O hook de pre-commit versionado também roda `gofmt` nos arquivos Go
staged e `govulncheck ./...` (toolchain Go 1.26.x fixado, para CVEs da
stdlib já corrigidas não falharem o commit). Instale uma vez por clone:

```bash
ln -sf ../../scripts/pre-commit .git/hooks/pre-commit
```

### Cobertura

O CI mede cobertura de statements apenas nos pacotes de biblioteca
(`go list ./...` excluindo `/examples`). O portão do projeto é **≥ 90%** no
total. Código novo deve vir com testes. Prefira testes table-driven e o mock
LLM para fluxos multi-fase de agentes.

## Checklist do pull request

- [ ] `gofmt`, `go vet`, `go build` e `go test -race` limpos
- [ ] Testes cobrem o novo comportamento (incluindo caminhos de falha)
- [ ] Docs atualizados (EN + PT-BR quando aplicável)
- [ ] Entrada no CHANGELOG na seção unreleased / próxima versão quando relevante
- [ ] v1.x aditiva: sem exports renomeados/removidos, mudança de assinatura, troca de default documentado ou identidade de sentinel (ver Compatibilidade no README)
- [ ] Sem segredos, API keys ou credenciais no diff
- [ ] A descrição do PR explica o *porquê*, não só o *o quê*

## Reportar problemas de segurança

**Não** abra uma issue pública para vulnerabilidades. Siga o [SECURITY.pt-BR.md](SECURITY.pt-BR.md).

## Licença

Ao contribuir, você concorda que suas contribuições serão licenciadas sob a
[Licença MIT](LICENSE) que cobre este projeto.
