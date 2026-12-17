[English](README.md) · **Português**

# fotografia.app

App pessoal para enviar, organizar e compartilhar fotos guardadas num bucket privado do Backblaze B2. Um único binário Go serve a API e o app web, e os metadados ficam num único arquivo SQLite. É irmão do gastos.app e usa a mesma stack, o mesmo layout e o mesmo deploy.

O desenho está em [docs/superpowers/specs/2026-12-14-fotografia-design.md](docs/superpowers/specs/2026-12-14-fotografia-design.md) (em inglês).

## Situação

Esqueleto funcional: entrar como o único admin, uma Galeria vazia com os cinco destinos (Galeria, Fotos, Álbuns, Links, Lixeira), Ajustes pelo avatar e `GET /healthz`. Envio de fotos, álbuns, links e a lixeira vêm nas próximas tarefas. Fotos é todas as fotos numa linha do tempo por dia, com filtros (datas, câmera, lente, tipo, favoritas) guardados na URL.

## Stack

- Go (1.27 ou mais novo), `net/http` com o roteador do Go 1.22+, `log/slog`
- SQLite via `modernc.org/sqlite` (Go puro, sem CGO)
- Sessão em cookie httpOnly, senhas com bcrypt
- App web: React, Vite e TypeScript, em `web/`

## Estrutura

```text
cmd/fotografia/    main: configuração, banco, servidor e tarefas em segundo plano
internal/api/      rotas e middleware HTTP; auth para a sessão; httpx para o encanamento comum
internal/config/   variáveis de ambiente (FOTOGRAFIA_*)
internal/db/       schema.sql, migrações, abrir e fazer backup do banco
internal/events/   barramento de eventos por trás do SSE
web/               app web (web/dist vai embutido no binário)
docs/              docs de desenho, operação, segurança e decisões
```

## Rodando

```bash
cd web && npm ci && npm run build && cd ..
FOTOGRAFIA_COOKIE_SECURE=false go run ./cmd/fotografia
```

O servidor escuta em `127.0.0.1:8003`. Confira com `curl localhost:8003/healthz`. Para o front com recarga automática, rode também `npm run dev` em `web/` (o Vite encaminha `/api` ao servidor Go; use `FOTOGRAFIA_DEV=true`).

## Testes

```bash
gofmt -l .             # não imprime nada
go vet ./...
golangci-lint run
go test -race ./...
cd web
npm run lint && npm run typecheck && npm test
npm run build && npm run e2e
```

## Deploy

Um merge em `master` compila, testa e publica pelo GitHub Actions. A configuração única do servidor está em [docs/ops/vps-setup.md](docs/ops/vps-setup.md). A sincronização do PC está em [docs/ops/sync.md](docs/ops/sync.md) e o checklist de aceite em [docs/ops/acceptance.md](docs/ops/acceptance.md). Segurança em [docs/security.md](docs/security.md) e as decisões duradouras em [docs/decisions.md](docs/decisions.md).

## Licença

[AGPL-3.0-only](LICENSE).
