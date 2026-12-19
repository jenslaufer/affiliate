# affiliate

Self-hosted partner and affiliate program for SaaS products on Stripe: partner links and codes, webhooks, an append-only commission ledger, monthly payouts. Go backend (SQLite), Vue 3 SPA, OIDC through Launch Kit.

## Commands

- `make check` — regenerate, lint, test. Run before every commit.
- `node --test tools/*.test.mjs` — tests of the operator tools.

## Rules

Read [CLAUDE.md](CLAUDE.md) before changing code. The API contract is `api/openapi.yaml`. Never edit generated code.

## Operate an instance

- Skills in `.agents/skills/` (Agent Skills standard; Claude Code reads them through the `.claude/skills` symlink): `affiliate-setup`, `affiliate-program`, `affiliate-product`, `affiliate-partners`, `affiliate-payout`. Each is plain steps; follow them by hand if your agent cannot load skills.
- Tools in `tools/`: `launch-kit.mjs` connects Launch Kit, `affiliate-admin.mjs` calls one admin operation per OpenAPI `operationId`.
- Every instance serves `/llms.txt` and `/v1/openapi.yaml`.
- Never print secrets. Container config lives in `.env`, agent secrets (Launch Kit login, agent client) in `.env.agent`, both mode 600. Compose loads `.env` only, so the agent secrets stay out of the API container. `affiliate-admin.mjs` asks first (`--confirm`) before `updateProgram`, approve, reject, suspend, mark paid and a real payout run.
