# Security

A short threat model for fotografia.app: what it protects, from whom, how, and what is still open. It is the skeleton's version; each feature adds its own section when it lands (uploads, shares, thumbnails).

To report a vulnerability, use GitHub's private reporting (Security > Report a vulnerability). Do not open a public issue.

## What it protects

- The photos and videos in the private Backblaze B2 bucket, once the app reaches them (Task 3 onwards).
- The one admin account: password (bcrypt) and session tokens (only the SHA-256 is stored).
- The production server and the deploy path into it.

## From whom

- Someone on the internet with no account.
- A malicious or hijacked dependency, GitHub Action or npm package.
- A coding agent with too much access to secrets on the developer's machine.

## Controls in place

**HTTP** (`internal/api/server.go`, `internal/api/middleware.go`, `internal/api/auth/`, `internal/api/httpx/`)

- Security headers on every response: CSP, `X-Frame-Options: DENY`, `X-Content-Type-Options: nosniff`, `Referrer-Policy: same-origin`, and HSTS when cookies are secure.
- CSRF: the session cookie is `SameSite=Lax` and `HttpOnly`, writes accept only JSON, and unsafe requests from another site are rejected by `Sec-Fetch-Site`.
- Login is rate-limited by IP and by e-mail (10 per 15 minutes). An unknown e-mail takes as long as a wrong password.
- JSON bodies are capped at 1 MB and reject unknown fields.
- `ReadHeaderTimeout` against slow clients.

**Authorization**

- There is one admin and no sign-up and no invite flow: the account is created on the server, outside the app. Every route except `/healthz` and the login needs the session.

**Data**

- SQLite on the server, with daily local backups kept by the app.
- `schema.sql` is frozen after the first deploy; later changes are additive migrations, with a copy of the database saved before the first pending one runs.

**Supply chain** (OWASP Top 10 2025, A03)

- Every GitHub Action is pinned to a commit SHA. Workflows default to `contents: read`. Checkouts do not keep the token.
- zizmor audits the workflows, CodeQL scans Go and TypeScript, golangci-lint runs gosec, `govulncheck` and `npm audit` run on every push.
- npm install scripts are off, and no dependency version younger than 7 days is taken (`web/.npmrc`, Dependabot cooldown).
- The release binary is built without a dependency cache.
- Deploys need the `production` environment, and only master deploys.

**Development machine**

- `.claude/settings.json` keeps the default plugins on. Keys, tokens and the domain never go into the repository.

## Known gaps

- No admin command exists yet, so there is no way to create the account until the next task adds it.
- Nothing here covers shares, presigned URLs or thumbnails. Each of those tasks adds its threats (leaked link, guessed token, hotlinked thumbnail, GPS leak) before it ships.

## When to update this file

When a change adds a new kind of data, a new external service, a new way in (route, upload, webhook), or a new secret.
