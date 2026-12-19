# affiliate

A self-hosted partner and affiliate program for SaaS products that bill through Stripe.

Partners get a link (`?via=<ref>`) and optional Stripe promotion codes. A small snippet records clicks in a first-party cookie, and your product passes the reference into Stripe Checkout. The service listens to Stripe webhooks and books commissions into an append-only ledger: pending, then payable, then paid, with holding periods, refunds and disputes. Each month it produces payouts with credit-note (Gutschrift) data. One instance runs several fully separate programs (tenants).

It is built to be run by agents as much as by people. Every admin action is an API call described in [`api/openapi.yaml`](api/openapi.yaml), and service clients can act as admins without a user login.

- Backend: Go, `net/http`, SQLite. One distroless binary.
- Frontend: Vue 3 SPA for partners and admins, served by nginx.
- Auth: OIDC access tokens (RS256, JWKS). See [Requirements](#requirements).
- Payments: Stripe (Checkout, invoices, promotion codes, webhooks).

## Set up with an agent

Clone the repo, open it in your coding agent and paste this prompt:

```text
Set up this affiliate service for production on this server. Use the affiliate-setup skill in .agents/skills (or follow its steps if you cannot load skills). Ask me for the Launch Kit URL, tenant, admin email and domain; I type the password into .env.agent myself. Never print secrets.
```

The skills in `.agents/skills/` (Claude Code reads them via the `.claude/skills` symlink) then cover the rest: `affiliate-program`, `affiliate-product`, `affiliate-partners`, `affiliate-payout`. They call the tools in `tools/`. Irreversible steps (approve, reject, suspend, payout run, mark paid, program edits) ask you first. The Launch Kit login and the agent client secret live in `.env.agent` (mode 600, git-ignored, from `.env.agent.example`), which Compose never loads, so they stay out of the API container. See [AGENTS.md](AGENTS.md).

## Quickstart

```sh
git clone https://github.com/jenslaufer/affiliate.git && cd affiliate
cp .env.example .env   # fill in the OIDC_*, VITE_OIDC_* and OIDC_ISSUER_ORIGIN values; Stripe can wait
docker compose up -d --build
curl localhost:8080/healthz   # API
# then browse to http://localhost:3000 (SPA; it reaches the API through /v1)
```

For a local run set `PUBLIC_BASE_URL=http://localhost:3000` in `.env`. Otherwise the placeholder host of `.env.example` becomes the admin program's host and the SPA answers 404.

Every `/v1` request resolves to a program by its `Host` header. A fresh database contains one default admin program (slug `solytics`), bound to the upstream host `affiliate.solytics.de`. Name it for your deployment before the first start: set `PUBLIC_BASE_URL` (its host becomes the program's host), `ADMIN_PROGRAM_SLUG` and `ADMIN_PROGRAM_NAME` in `.env`, then start (or restart) the API. The rename applies once, while the program still has its original values.

Then sign in with an account that has `role: admin`, and create issuers, products, commission rules and further programs in the admin UI. To connect a product, follow [docs/integration.md](docs/integration.md).

## Requirements

- **OIDC provider.** The API accepts RS256 access tokens with `iss`, `aud`, `sub` and `exp`, plus an `email` claim for partners and `role: admin` for admins. It was built against [Launch Kit](https://github.com/jenslaufer/launch-kit), the upstream OIDC provider. The SPA expects Launch Kit's endpoint paths (`<issuer>/auth/authorize`, `/auth/token`, `/auth/logout`) and does not read OIDC discovery yet. Other providers need that change.
- **Stripe.** You need one webhook endpoint and one restricted API key per Stripe account. See [Stripe setup](#stripe-setup).
- **Docker** to run it, and **Go 1.27 plus Node** to develop it.

## Architecture

```mermaid
flowchart TB
    subgraph product["Your product"]
        site["Product site<br/>snippet s.js"]
        app["Product app"]
    end

    users["Partners and admins<br/>browser"]
    agent["AI agent or script<br/>service client"]

    subgraph affiliate["affiliate"]
        web["Web SPA<br/>nginx"]
        api["API<br/>Go, one binary"]
        db[("SQLite<br/>append-only ledger")]
    end

    stripe["Stripe"]
    lk["Launch Kit<br/>OIDC tenant"]

    site -- "click ?via=ref" --> api
    app -- "Checkout with aff_ref<br/>or promotion code" --> stripe
    stripe -- "webhooks" --> api
    users --> web
    web -- "Bearer JWT" --> api
    agent -- "admin API<br/>client_credentials JWT" --> api
    api --> db
    users -. "sign in" .-> lk
    agent -. "token" .-> lk
    api -. "verify JWKS" .-> lk
```

The partner's reference travels from the link click (first-party cookie `aff_ref` on the product domain) into Stripe Checkout metadata, or comes from a promotion code or a manual invoice (`metadata.aff_partner`). Stripe's webhooks tell the API what was paid, refunded or disputed, and the API books it into the ledger.

- Go backend, `net/http`, SQLite (WAL). One binary: `serve`, `migrate`, `healthcheck`, `reconcile`.
- One instance runs several fully separate programs (tenants); see [Programs](#programs-tenants). Every request resolves to a program by its `Host` header.
- `api/openapi.yaml` is the contract. Code in `backend/internal/api` is generated from it.
- The ledger is append-only. Entry status (pending, payable, in payout, paid, blocked) is derived.
- Webhook events are processed inline in one transaction. Duplicates are no-ops.
- The snippet source is `backend/internal/snippet/s.js`, served at `/s.js`. Its tests are in `snippet/`.
- Product integration: [docs/integration.md](docs/integration.md).

## Product partner pages

A program (tenant), many products. Each active product has a public partner page at `/p/<slug>` (`ProductPartnerView`, data from `GET /v1/products/public/{slug}`, scoped to the host's program, 404 for unknown or inactive products). It shows the product's optional branding (`partner_headline`, `partner_pitch`, `logo_url`, `brand_color`, set by an admin in the product form) and the commission rule in force now; without a rule it shows no numbers. Its button leads into the one program-wide application: a visitor signs in and lands on `/apply?product=<slug>`, an active partner on `/links?product=<slug>`, other statuses on `/status`.

- The brand colour is the only exception to the role tokens. It reaches only `ProductPartnerView`, as the custom properties `--brand` and `--on-brand` set with `:style` (CSSOM, allowed under `style-src 'self'`). The text colour is black or white, whichever has the higher WCAG contrast (`src/utils/brand.js`). `designGuard.test.js` fails any other `.vue` file that uses them.
- Logos load from external https origins, so the CSP allows `img-src 'self' data: https:`. An image cannot run script; the logo host sees the visitor's IP. The `<img>` sends no referrer.
- Product sites link "Partner werden" to `https://<your-host>/p/<slug>` ([docs/integration.md](docs/integration.md#7-link-partner-werden-to-the-products-partner-page)).

## Programs (tenants)

One instance runs several fully separate programs. A **program is the tenant**: products and partners carry a `program_id`, and clicks, referrals, ledger entries and payouts follow their product or partner. Partner uniqueness is per program — `(program_id, sub)` and `(program_id, ref)` — so the same person can be a partner in two programs with their own ref in each. A webhook books a commission only when the partner's program matches the invoiced product's program; otherwise it records an attribution miss (`unknown_ref` or `unknown_code`). Admin pairings of a partner with a product (codes, rate overrides, adjustments) across programs fail with `409 program_mismatch`. Payout runs, CSV exports and credit-note numbering are per program (numbering stays per issuer).

- **Host resolution.** Every `/v1` request resolves to a program by its `Host` header (port ignored). An unknown host is `404`; a token whose issuer or audience does not match the host's program is `401`. The webhook and `GET /v1/openapi.yaml` are the exceptions and need no program.
- **Runtime config.** `GET /v1/program` returns the host's program — name, OIDC issuer and client ID, terms, and branding. The SPA reads this at startup: it signs in at that program's Launch Kit client and applies the branding, so the `VITE_OIDC_*` build args are only a dev fallback.
- **Branding.** A program sets `primary_color`, `background_color`, `text_color` (`#RRGGBB`) and a `font`. The SPA applies them as role tokens via CSSOM (`src/program.js`), so the CSP `style-src 'self'` holds. Fonts come only from the fixed, self-hosted list in `frontend/public/fonts` (`system` and `fredoka`; Fredoka is OFL, see `public/fonts/OFL.txt`); no external font URL is loaded.
- **Admin.** One admin (role `admin` in the `affiliate` Launch Kit tenant) manages every program. `/v1/admin` verifies tokens against the admin program's client on any host; an admin role in another program's tenant counts for nothing (401 on `/v1/admin`, `is_admin: false`). Agents and scripts use a Launch Kit service client of the `affiliate` tenant instead of a user login: its client_credentials token is an admin when its client ID is in `ADMIN_CLIENT_IDS` (never on `/v1/me`, which needs an email). The admin SPA has a program switcher that scopes the partner, product and payout lists, and a **Programs** view to create and edit programs (`GET/POST /v1/admin/programs`, `PUT /v1/admin/programs/{id}`).
- **Add a program and host.** Create it in the admin Programs view (or `POST /v1/admin/programs`) with a `slug`, one or more `hosts`, the program's Launch Kit OIDC client (`oidc_issuer`, `oidc_jwks_uri` — both https — `oidc_client_id`, `oidc_audience`), `terms_version`, and branding. Point the new host's DNS and the reverse proxy at this instance. A host belongs to exactly one program; a reused host is rejected (`409 host_taken`).
- **Default program.** Migration `006_programs.sql` creates the admin program (slug `solytics`) on host `affiliate.solytics.de` and moves pre-existing data into it. `serve` fills its empty OIDC and terms fields from the `OIDC_*` and `TERMS_VERSION` env (`ConfigureLegacyProgram`). It is the admin program. On start, `ConfigureAdminProgram` renames it from `ADMIN_PROGRAM_SLUG`, `ADMIN_PROGRAM_NAME` and the host of `PUBLIC_BASE_URL`, but only while its slug, name and hosts are still the migration's values (`solytics`, `Solytics`, `affiliate.solytics.de`). Once an admin edited it, or an earlier start renamed it, env no longer changes it (serve logs one INFO line when the env values differ). A slug or host that another program holds stops the start with an error. Empty variables change nothing.

## Environment variables

Copy `.env.example` to `.env`. The service refuses to start without `TERMS_VERSION`, and `serve` needs `DATABASE_PATH`, `OIDC_ISSUER`, `OIDC_JWKS_URI` and `OIDC_AUDIENCE`. These `OIDC_*` values seed the admin program only; further programs carry their own OIDC settings in the database.

| Variable | Default | Meaning |
|---|---|---|
| `LISTEN_ADDR` | `:8080` | Listen address. |
| `DATABASE_PATH` | `/data/affiliate.db` in the image | SQLite file. No `#` or `?` in the path. |
| `PUBLIC_BASE_URL` | none | Public URL of the service. Its host also becomes the admin program's host on a fresh database. |
| `ADMIN_PROGRAM_SLUG` | none | Renames the default admin program's slug (`solytics`) on a fresh database only. |
| `ADMIN_PROGRAM_NAME` | none | Renames the default admin program's name (`Solytics`) on a fresh database only. |
| `OIDC_ISSUER` | none | Token issuer of the admin program (Launch Kit). Seeds that program; other programs store their own. |
| `OIDC_JWKS_URI` | none | JWKS URL for RS256 keys, admin program. Refreshed every 5 minutes. |
| `OIDC_CLIENT_ID` | none | Public PKCE client ID of the admin program, returned by `GET /v1/program` so the SPA can sign in. |
| `OIDC_AUDIENCE` | none | Expected audience of the admin program (required to serve). Tokens the tenant issued to its other clients fail the check. `/v1/me` rejects tokens without an `email` claim (403). |
| `TERMS_VERSION` | required | Partner terms version a partner accepts. |
| `PAYOUT_MINIMUM` | `5000` | Minimum payout, minor units. |
| `ADMIN_CLIENT_IDS` | empty | Comma-separated service client IDs of the `affiliate` tenant whose client_credentials tokens (aud = sub = client ID) act as admins. For agents and scripts. |
| `TRUSTED_PROXIES` | empty | CIDRs whose `X-Forwarded-For` is believed. Set to the proxy network, else the click rate limit sees the proxy IP only (`serve` warns). One proxy hop only. See [docs/integration.md](docs/integration.md#deployment-behind-caddy). |
| `VITE_OIDC_ISSUER_URL` | dev fallback | Issuer URL used only when `GET /v1/program` is unreachable (e.g. `vite dev` with no backend). At runtime the SPA reads the issuer from the host's program. |
| `VITE_OIDC_CLIENT_ID` | dev fallback | Client ID used only as the dev fallback, like `VITE_OIDC_ISSUER_URL`. |
| `OIDC_ISSUER_ORIGIN` | `affiliate-web`, required | Origin of the issuer URL, no path. nginx renders it into the Content-Security-Policy `connect-src` at container start. A wrong value blocks login. |
| `STRIPE_ACCOUNTS` | empty | Comma-separated account names, e.g. `myaccount`. |
| `STRIPE_<NAME>_WEBHOOK_SECRET` | required per account | Signing secret of the account's endpoint. |
| `STRIPE_<NAME>_API_KEY` | required per account | Restricted API key. |

`<NAME>` is the account name in upper case. Secrets live in env only, never in the database or logs.

## Stripe setup

Per Stripe account:

1. Add the name to `STRIPE_ACCOUNTS`.
2. Create a webhook endpoint at `https://<your-host>/v1/webhooks/stripe/<name>` with `api_version` equal to `stripe.APIVersion` (`2026-11-18.endive`) and the events `invoice.paid`, `charge.refunded`, `charge.dispute.created`, `charge.dispute.updated`, `charge.dispute.closed`. Command and key permissions: [docs/integration.md](docs/integration.md#5-create-the-webhook-endpoint).
3. Store the signing secret and a restricted API key in `.env`.

Events with another API version get 400 `api_version_mismatch`. Stripe retries them for 3 days.

## Deployment

The upstream instance runs behind a shared Caddy reverse proxy on an external Docker network `deploy_default`. Adapt the names to your setup.

- `docker-compose.yml` runs `affiliate-api` (named volume, port 8080) and `affiliate-web` (nginx serving the SPA, port 3000), both bound to `127.0.0.1`.
- `docker-compose.prod.yml` publishes no ports, attaches both services to `deploy_default` with the aliases `affiliate-api` and `affiliate-web`, and mounts `./data:/data`. Set `COMPOSE_FILE=docker-compose.yml:docker-compose.prod.yml` in the server's `.env`.
- The server's `.env` (mode 600) needs everything under [Environment variables](#environment-variables), notably `OIDC_AUDIENCE`, `OIDC_CLIENT_ID`, `TERMS_VERSION`, `TRUSTED_PROXIES` (the proxy network's subnet, see [docs/integration.md](docs/integration.md#deployment-behind-caddy)) and `OIDC_ISSUER_ORIGIN`.
- The API container runs as uid 10001: run `chown 10001:10001 data` on the host once. The web container runs as uid 101.
- Caddy: [deploy/Caddyfile.snippet](deploy/Caddyfile.snippet) is an example site block. `/v1/*`, `/s.js`, `/healthz` and `/llms.txt` go to `affiliate-api:8080`, the rest to `affiliate-web:8080`.
- The API image has no shell. The healthcheck is `/affiliate healthcheck`.
- Seed data: `affiliate seed --file <path>` upserts programs, issuers and products from a JSON file (format: `backend/cmd/affiliate/seed.go`).
- Partner terms: the default program shows the terms in `frontend/src/locales/*.json` (`terms.*`); the German source is `docs/partner-terms-2026-11-24.de.md`. They are the upstream operator's terms. Set your own per program (`terms_text`, `terms_version`). A changed text needs a new `TERMS_VERSION`, so partners accept it again.

## Monthly payout routine

Needs an admin token (`role: admin`). Do it after the month ends, once the holding periods of the month's earnings have passed.

1. Preview: `POST /v1/admin/payout-runs {"period": "2026-11", "dry_run": true}`. Check `created` and `skipped`. A partner is skipped when the balance is below `PAYOUT_MINIMUM` or payout or tax data is incomplete (including `vat_rate_bp`).
2. Run: the same call with `"dry_run": false`. It books every unblocked, unpaid entry with `hold_until <= min(period end, now)`, assigns credit-note numbers per issuer, and snapshots partner and issuer data. Running it again for the period creates nothing. Run it only for a closed period: a run during the month books what has matured so far, and a rerun after month end skips partners already paid for that period (`already_paid_out_for_period`), so the rest of the month waits for the next period's run.
3. Export: `GET /v1/admin/payouts.csv?period=2026-11` (optional `issuer`). The CSV lists unpaid payouts only.
4. Transfer: pay each row from the issuer's business bank account by SEPA transfer.
5. Mark paid: `POST /v1/admin/payouts/{id}/paid` per payout. A paid payout drops out of the CSV, so a re-export cannot pay it twice.
6. Credit notes: `GET /v1/admin/payouts` or `GET /v1/me/payouts/{id}` returns the credit-note data (number, period, partner and issuer snapshot, net, VAT, gross, tax note). v1 delivers data, not PDFs.

A refund or dispute after payout books a negative entry. The next payout absorbs it. A refund or dispute processed before its commission was booked (for example while `invoice.paid` failed and was retried) is reversed when the commission is booked: `invoice.paid` reads the charge's refunded amount and disputes.

## Reconcile

Run after an outage longer than Stripe's 3-day retry window, or after a wrong endpoint setup:

```sh
docker compose exec affiliate-api /affiliate reconcile --account myaccount --from 2026-11-01
```

`--from` is a UTC date. Stripe keeps events for 30 days, so older gaps cannot be replayed. The command feeds events through the webhook processor and prints `seen`, `processed` and `skipped`. It is idempotent: run it any time.

## Development

Needs Go 1.27, Node (lint, snippet tests) and Docker (image).

- `make gen`: copy the spec into the Go module and regenerate the server code. Run after every change to `api/openapi.yaml`.
- `make lint`: redocly lint plus `go vet`.
- `make test`: Go tests, snippet tests and frontend unit tests (vitest).
- `make e2e`: Playwright against a built SPA, the real backend and a mock OIDC issuer (`cd frontend && npm run e2e`).
- `make check`: gen, lint, test, and fail if generated code is stale. Run before every commit.
- Run locally: `cd backend && go run ./cmd/affiliate serve` with the env from `.env.example` exported.
- Frontend dev server: `cd frontend && npm run dev` (port 3000). It proxies `/v1` to `http://localhost:8080`; set `VITE_DEV_API` for another backend. With a backend reachable the SPA takes its OIDC config from `GET /v1/program`; set `VITE_OIDC_ISSUER_URL` and `VITE_OIDC_CLIENT_ID` only as the offline fallback.

Spec first: change `api/openapi.yaml`, run `make gen`, then write the failing test and the handler.

## Testing

- Go tests in `backend/internal/*`. Webhook fixtures are in `backend/testdata/stripe/*.json`, signed in-test.
- Tests never call Stripe or Launch Kit. Stripe goes through `stripex.Fake`, Launch Kit through a test JWKS server (`internal/testutil`).
- Contract tests validate real responses against `api/openapi.yaml`.
- Snippet tests: `cd snippet && npm test` (vitest).
- Manual end-to-end with Stripe test mode: `stripe listen --forward-to localhost:8080/v1/webhooks/stripe/<account>`, create a product, rule, partner and code via the API, pay a test Checkout with the code (one commission entry), refund it (one reversal).

## Contributing, security, license

- Contributions: [CONTRIBUTING.md](CONTRIBUTING.md).
- Security issues: please report them privately, as described in [SECURITY.md](SECURITY.md).
- License: [AGPL-3.0](LICENSE), © Solytics GmbH. Offering a modified version to users over a network
  requires publishing your changes under the same license; a commercial license without that
  obligation is available from Solytics GmbH (solytics.de).
