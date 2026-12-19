---
name: affiliate-setup
description: Set up this affiliate service for production or local testing against a Launch Kit (OIDC) instance. Use when asked to "set up affiliate", "install the affiliate service", "deploy the partner program", "connect Launch Kit", or "configure Stripe webhooks for affiliate".
---

# Set up the affiliate service

Never print secrets. Write them into `.env` yourself without echoing them, or let the human type them there.

## 1. Preflight

- `docker --version && docker compose version` works.
- `node --version` is 22 or higher.
- Production: the domain's DNS points at this server.
- Local test mode: `PUBLIC_BASE_URL` is the **web** port (`http://localhost:3000`); the web container proxies the API. Skip real Stripe (step 8).
- Ports 8080 or 3000 busy (`ss -ltn`)? Add `docker-compose.override.yml` with `ports: !override` for each service, e.g. `affiliate-api: {ports: !override ["127.0.0.1:18080:8080"]}` and `affiliate-web: {ports: !override ["127.0.0.1:13000:8080"]}`, then use `http://localhost:13000`.
- `all predefined address pools have been fully subnetted`: pin a subnet in the override: `networks: {default: {ipam: {config: [{subnet: 10.77.93.0/24}]}}}`.

## 2. Launch Kit

Ask the human whether a Launch Kit instance runs. If not, send them to https://github.com/jenslaufer/launch-kit (Quick Start). They create a tenant and a tenant admin there first. Wait for them.

## 3. Create `.env`

```sh
cp .env.example .env && chmod 600 .env
```

`.env.example` already holds these keys as empty `KEY=` lines (and `PUBLIC_BASE_URL` with a placeholder). Edit each existing line. Never append a second line for a key: duplicates make tools and Compose disagree.

Ask the human for: Launch Kit URL, tenant slug, tenant-admin email and the public domain. Set `LAUNCH_KIT_URL`, `LAUNCH_KIT_TENANT`, `LAUNCH_KIT_ADMIN_EMAIL`, `PUBLIC_BASE_URL` (`https://<domain>`, no trailing slash; `connect` derives the OIDC redirect URI from it).

The password: the human edits `LAUNCH_KIT_ADMIN_PASSWORD=` in `.env` themselves. You never see it. Wait for them to confirm, then check only that it is set: `grep -c '^LAUNCH_KIT_ADMIN_PASSWORD=.' .env` prints `1`.

## 4. Connect Launch Kit

```sh
node tools/launch-kit.mjs connect --env .env
```

It creates the clients `affiliate-web` and `affiliate-agent` and writes the `OIDC_*`, `VITE_OIDC_*`, `OIDC_ISSUER_ORIGIN`, `ADMIN_CLIENT_IDS` and `AFFILIATE_AGENT_*` values into `.env`.

- Exit 1, "secret is not in .env": the agent client exists but its secret is not stored. Rotation invalidates the old secret for anything else that uses it. Ask the human first. On their yes, rerun `node tools/launch-kit.mjs connect --rotate-agent-secret --env .env`. It writes the new secret and client ID into `.env` without printing them.
- Check: `grep -c '^OIDC_AUDIENCE=.' .env` prints `1`.

## 5. Name the admin program

Ask the human for slug (lowercase, e.g. `acme`) and name. In `.env`, uncomment `# ADMIN_PROGRAM_SLUG=` and `# ADMIN_PROGRAM_NAME=` and set them. Replace the existing `TERMS_VERSION=` line with today's date. Their own terms text comes later per program (`affiliate-program`).

The rename applies once, on a fresh database.

## 6. Start

Production behind Caddy (`TRUSTED_PROXIES`: `docker network inspect <proxy-network> -f '{{(index .IPAM.Config 0).Subnet}}'`): set `COMPOSE_FILE=docker-compose.yml:docker-compose.prod.yml` (append `:docker-compose.override.yml` if you made an override) and `TRUSTED_PROXIES` in `.env`, run `mkdir -p data && sudo chown 10001:10001 data` (needs root), and add the site block from `deploy/Caddyfile.snippet`. Details: README, Deployment.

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

Production: ask the human for the Stripe account name (e.g. `acme`), a restricted API key and a webhook signing secret. Follow `docs/integration.md` section 5: the human (or you, with their key) creates the endpoint `<PUBLIC_BASE_URL>/v1/webhooks/stripe/<name>` with the pinned `api_version`.

Local test mode: the service needs a configured Stripe account before `createProduct` works (422 `unknown_stripe_account`). Set the fakes before step 6, or run `docker compose up -d` again. `.env.example` lacks the two `STRIPE_ACME_*` lines: append them. Use fakes: `STRIPE_ACCOUNTS=acme`, `STRIPE_ACME_WEBHOOK_SECRET=whsec_fake`, `STRIPE_ACME_API_KEY=rk_test_fake`. The service starts; no webhook arrives.

Production: write into `.env`: `STRIPE_ACCOUNTS=<name>`, `STRIPE_<NAME>_WEBHOOK_SECRET`, `STRIPE_<NAME>_API_KEY` (name in upper case). Then:

```sh
docker compose up -d
```

## 9. Final check

```sh
node tools/affiliate-admin.mjs getOverview --env .env
```

It must print JSON (HTTP 200). A 401 means `ADMIN_CLIENT_IDS` lacks the agent client: rerun step 4 and restart the API.

Next: `affiliate-program`, `affiliate-product`.
