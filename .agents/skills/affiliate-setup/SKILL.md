---
name: affiliate-setup
description: Set up this affiliate service for production or local testing against a Launch Kit (OIDC) instance. Use when asked to "set up affiliate", "install the affiliate service", "deploy the partner program", "connect Launch Kit", or "configure Stripe webhooks for affiliate".
---

# Set up the affiliate service

Never print secrets. Write them into `.env` or `.env.agent` yourself without echoing them, or let the human type them there. `.env` holds the container config (Compose loads it into the API container). `.env.agent` holds the Launch Kit and agent secrets; Compose never loads it.

## 1. Preflight

- `docker --version && docker compose version` works.
- `node --version` is 22 or higher.
- Production: the domain's DNS points at this server.
- Local test mode: `PUBLIC_BASE_URL` is the **web** port (`http://localhost:3000`); the web container proxies the API. Skip real Stripe (step 8).
- Ports 8080 or 3000 busy (`ss -ltn`)? Add `docker-compose.override.yml` with `ports: !override` for each service, e.g. `affiliate-api: {ports: !override ["127.0.0.1:18080:8080"]}` and `affiliate-web: {ports: !override ["127.0.0.1:13000:8080"]}`, then use `http://localhost:13000`.
- `all predefined address pools have been fully subnetted`: pin a subnet in the override: `networks: {default: {ipam: {config: [{subnet: 10.77.93.0/24}]}}}`.

## 2. Launch Kit

Ask the human whether a Launch Kit instance runs. If not, send them to https://github.com/jenslaufer/launch-kit (Quick Start). They create a tenant and a tenant admin there first. Wait for them.

## 3. Create `.env` and `.env.agent`

```sh
cp .env.example .env && chmod 600 .env
cp .env.agent.example .env.agent && chmod 600 .env.agent
```

Both files already hold their keys as empty `KEY=` lines (and `PUBLIC_BASE_URL` with a placeholder). Edit each existing line. Never append a second line for a key: duplicates make tools and Compose disagree.

Ask the human for: Launch Kit URL, tenant slug, tenant-admin email and the public domain. Set `PUBLIC_BASE_URL` in `.env` (`https://<domain>`, no trailing slash; `connect` derives the OIDC redirect URI from it). Set `LAUNCH_KIT_URL`, `LAUNCH_KIT_TENANT`, `LAUNCH_KIT_ADMIN_EMAIL` in `.env.agent`.

The password: the human edits `LAUNCH_KIT_ADMIN_PASSWORD=` in `.env.agent` themselves. You never see it. Wait for them to confirm, then check only that it is set: `grep -c '^LAUNCH_KIT_ADMIN_PASSWORD=.' .env.agent` prints `1`.

An older install may hold `LAUNCH_KIT_*` or `AFFILIATE_AGENT_*` keys in `.env`: `connect` moves them into `.env.agent`.

## 4. Connect Launch Kit

```sh
node tools/launch-kit.mjs connect --env .env
```

It creates the clients `affiliate-web` and `affiliate-agent` and writes the `OIDC_*`, `VITE_OIDC_*`, `OIDC_ISSUER_ORIGIN`, `ADMIN_CLIENT_IDS` values into `.env`, and the `AFFILIATE_AGENT_*` values into `.env.agent` (both mode 600). It blanks `LAUNCH_KIT_ADMIN_PASSWORD` in `.env.agent` itself and says so.

- Exit 1, "secret is not in .env.agent": the agent client exists but its secret is not stored. Rotation invalidates the old secret for anything else that uses it. Ask the human first. On their yes, the human types the password into `.env.agent` again, then rerun `node tools/launch-kit.mjs connect --rotate-agent-secret --env .env`. It writes the new secret and client ID into `.env.agent` without printing them.
- Check: `grep -c '^OIDC_AUDIENCE=.' .env` prints `1`.
- A rerun of `connect` needs the password again: the human types it into `.env.agent`.
- A rerun with a new `PUBLIC_BASE_URL` (local test, then production) adds the new callback to `affiliate-web`.

## 5. Name the admin program

Ask the human for slug (lowercase, e.g. `acme`) and name. In `.env`, uncomment `# ADMIN_PROGRAM_SLUG=` and `# ADMIN_PROGRAM_NAME=` and set them. Replace the existing `TERMS_VERSION=` line with today's date. Their own terms text comes later per program (`affiliate-program`).

The rename applies once, on a fresh database.

## 6. Start

Production runs behind Caddy on the external Docker network `deploy_default` (`docker-compose.prod.yml` joins it; keep that name unless you edit that file). Set `COMPOSE_FILE=docker-compose.yml:docker-compose.prod.yml` (append `:docker-compose.override.yml` if you made an override) and `TRUSTED_PROXIES` (`docker network inspect deploy_default -f '{{(index .IPAM.Config 0).Subnet}}'`) in `.env`. Then `mkdir -p data`. **Ask the human first** before each step below that changes the host outside this repo. Do not run it without a yes:

- `sudo chown 10001:10001 data` (needs root).
- Adding the site block from `deploy/Caddyfile.snippet` with the real domain to an existing Caddy's config, then reloading Caddy.

Details: README, Deployment.

No reverse proxy yet (`docker network ls` lacks `deploy_default`)? **Ask the human first**: creating the network, writing a Caddyfile in `$HOME` and running Caddy on ports 80/443 all change the host. Only on their yes, create all three:

```sh
docker network create deploy_default
mkdir -p "$HOME/caddy" && sed 's/affiliate.example.com/<domain>/' deploy/Caddyfile.snippet > "$HOME/caddy/Caddyfile"
docker run -d --name caddy --restart unless-stopped --network deploy_default -p 80:80 -p 443:443 \
  -v "$HOME/caddy:/etc/caddy:ro" -v caddy_data:/data caddy:2
```

Reload after each Caddyfile edit: `docker exec caddy caddy reload --config /etc/caddy/Caddyfile`.

Then, in both modes:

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

Production: ask the human for the Stripe account name (e.g. `acme`). They create a restricted API key and a webhook signing secret. Follow `docs/integration.md` section 5: the human creates the endpoint `<PUBLIC_BASE_URL>/v1/webhooks/stripe/<name>` with the pinned `api_version`.

Local test mode: the service needs a configured Stripe account before `createProduct` works (422 `unknown_stripe_account`). Set the fakes before step 6, or run `docker compose up -d` again. `.env.example` lacks the two `STRIPE_ACME_*` lines: append them. Use fakes: `STRIPE_ACCOUNTS=acme`, `STRIPE_ACME_WEBHOOK_SECRET=whsec_fake`, `STRIPE_ACME_API_KEY=rk_test_fake`. The service starts; no webhook arrives.

Production: you set `STRIPE_ACCOUNTS=<name>` in `.env`. The human types the secrets `STRIPE_<NAME>_WEBHOOK_SECRET` and `STRIPE_<NAME>_API_KEY` (name in upper case) into `.env` themselves, as with the password (those two belong in `.env`: the API container needs them). Check only that they are set (`grep -c`). Then:

```sh
docker compose up -d
```

## 9. Final check

```sh
node tools/affiliate-admin.mjs getOverview --env .env
```

It must print JSON (HTTP 200). A 401 means `ADMIN_CLIENT_IDS` lacks the agent client: rerun step 4 and restart the API.

Next: `affiliate-program`, `affiliate-product`.
