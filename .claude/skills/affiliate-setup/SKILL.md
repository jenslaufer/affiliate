---
name: affiliate-setup
description: Set up this affiliate service for production or local testing against a Launch Kit (OIDC) instance. Use when asked to "set up affiliate", "install the affiliate service", "deploy the partner program", "connect Launch Kit", or "configure Stripe webhooks for affiliate".
---

# Set up the affiliate service

Never print secrets. Write them into `.env` yourself without echoing them, or let the human type them there.

## 1. Preflight

- `docker --version && docker compose version` works.
- `node --version` is 22 or higher.
- Production: the domain's DNS points at this server. Local test mode: use `http://localhost:8080` as `PUBLIC_BASE_URL` and skip Stripe (step 8).

## 2. Launch Kit

Ask the human whether a Launch Kit instance runs. If not, send them to https://github.com/jenslaufer/launch-kit (Quick Start). They create a tenant and a tenant admin there first. Wait for them.

## 3. Create `.env`

```sh
cp .env.example .env && chmod 600 .env
```

Ask the human for: Launch Kit URL, tenant slug, tenant-admin email and password, and the public domain. Write them into `.env` as `LAUNCH_KIT_URL`, `LAUNCH_KIT_TENANT`, `LAUNCH_KIT_ADMIN_EMAIL`, `LAUNCH_KIT_ADMIN_PASSWORD`, `PUBLIC_BASE_URL` (`https://<domain>`, no trailing slash).

## 4. Connect Launch Kit

```sh
node tools/launch-kit.mjs connect --env .env
```

It creates the clients `affiliate-web` and `affiliate-agent` and writes the `OIDC_*`, `VITE_OIDC_*`, `OIDC_ISSUER_ORIGIN`, `ADMIN_CLIENT_IDS` and `AFFILIATE_AGENT_*` values into `.env`.

- Exit 1 with a rotate hint: the agent client exists but its secret is not stored. Ask the human to rotate it in Launch Kit, then rerun.
- Check: `grep -c '^OIDC_AUDIENCE=.' .env` prints `1`.

## 5. Name the admin program

Set in `.env`: `ADMIN_PROGRAM_SLUG` (lowercase, e.g. `acme`), `ADMIN_PROGRAM_NAME`, and `TERMS_VERSION` (the partner terms version, e.g. `2026-12-19`). Ask the human for slug and name. Their own terms text comes later per program (`affiliate-program`).

The rename applies once, on a fresh database.

## 6. Start

Production behind Caddy: set `COMPOSE_FILE=docker-compose.yml:docker-compose.prod.yml` and `TRUSTED_PROXIES` in `.env`, run `mkdir -p data && chown 10001:10001 data`, and add the site block from `deploy/Caddyfile.snippet`. Details: README, Deployment.

```sh
docker compose up -d --build
```

## 7. Check the instance

```sh
B=$(grep '^PUBLIC_BASE_URL=' .env | cut -d= -f2-)
for p in /healthz /v1/program /llms.txt; do curl -s -o /dev/null -w "$p %{http_code}\n" "$B$p"; done
```

All three must print 200. `/v1/program` answers 404 when the host matches no program: recheck `PUBLIC_BASE_URL` and step 5. On failure read `docker compose logs affiliate-api`.

## 8. Stripe (skip in local test mode)

Ask the human for the Stripe account name (e.g. `acme`), a restricted API key and a webhook signing secret. Follow `docs/integration.md` section 5: the human (or you, with their key) creates the endpoint `<PUBLIC_BASE_URL>/v1/webhooks/stripe/<name>` with the pinned `api_version`.

Write into `.env`: `STRIPE_ACCOUNTS=<name>`, `STRIPE_<NAME>_WEBHOOK_SECRET`, `STRIPE_<NAME>_API_KEY` (name in upper case). Then:

```sh
docker compose up -d
```

## 9. Final check

```sh
node tools/affiliate-admin.mjs getOverview --env .env
```

It must print JSON (HTTP 200). A 401 means `ADMIN_CLIENT_IDS` lacks the agent client: rerun step 4 and restart the API.

Next: `affiliate-program`, `affiliate-product`.
