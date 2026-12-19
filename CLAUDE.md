# affiliate

Affiliate service: partner links and codes, Stripe webhooks, commission ledger, monthly payouts. Everything else: [README.md](README.md).

## Commands

- `make check` — regenerate, lint, test, fail on stale generated code. Run before every commit.
- `make gen` — after any change to `api/openapi.yaml`.
- `cd frontend && npm test` — Vitest unit tests (part of `make check`).
- `node --test tools/*.test.mjs` — tests of the operator tools (`tools/`, no deps).
- `make e2e` — Playwright against a real backend and a mock OIDC. Needs `npx playwright install chromium`. Not part of `make check`.

Operator skills for running an instance: `.agents/skills/affiliate-*` (Claude Code reads them via the `.claude/skills` symlink). Keep their commands in step with `tools/`.

## Rules

- Spec first: change `api/openapi.yaml`, then `make gen`. Never edit `backend/internal/api/*.gen.go` or the copied `backend/internal/api/openapi.yaml`. Why: the contract is the source of truth for the frontend types.
- Tests never call Stripe or Launch Kit. Use `stripex.Fake` and the test JWKS in `internal/testutil`. Why: deterministic, offline tests.
- Never log emails or IBANs. Log Stripe and partner IDs only. Why: GDPR.
- The ledger is append-only: no UPDATE/DELETE on `ledger_entries` except setting `payout_id` and `blocked`. Corrections are new entries. Why: payouts and credit notes must stay reproducible.
- Money is int64 minor units. Rounding only in `money.Percent` and `money.Ratio`.
- Never call Stripe inside a write transaction. Why: `BEGIN IMMEDIATE` holds the SQLite write lock, so a slow call blocks every writer.

## Quirks

- e2e uses fixed ports: mock OIDC 9099, API 18181, app 14173 (`frontend/e2e/ports.mjs`). Free them before `make e2e`.
- The SPA's `VITE_OIDC_*` values are baked in at build time. Changing them needs `docker compose build affiliate-web`.
- `frontend/src/api/schema.d.ts` is committed, so the web image builds without Go.
- Bumping stripe-go changes `stripe.APIVersion`. Re-pin the Stripe webhook endpoints first, or every webhook gets 400 `api_version_mismatch`.
- Go cannot embed files outside its module: the spec is copied into `backend/internal/api/`, and the snippet's canonical source is `backend/internal/snippet/s.js` (JS tests live in `snippet/`).
- The DB path must not contain `#` or `?`. Why: it goes into a `file:` URL unescaped.
- The image is distroless (no shell). Run CLI commands as `docker compose exec affiliate-api /affiliate <cmd>`.
