---
name: affiliate-program
description: Create or edit an affiliate program (tenant) with its own host, OIDC client, terms and branding. Use when asked to "add a program", "create a tenant", "new partner program", "change program branding", or "add a host".
---

# Programs

A program is a tenant with its own hosts, partners and products. A fresh instance has one admin program; see `affiliate-setup`.

## 1. List

```sh
node tools/affiliate-admin.mjs listPrograms --env .env
```

## 2. Prepare

Each further program needs its own Launch Kit tenant with a public PKCE client. Ask the human for the issuer, JWKS URL (both https), client ID, audience, the host (DNS and proxy must point at this instance) and branding. A host belongs to one program only (409 `host_taken`).

## 3. Create

```sh
node tools/affiliate-admin.mjs createProgram --env .env --json '{
  "slug": "acme", "name": "Acme Partners", "hosts": ["partners.acme.example"],
  "oidc_issuer": "https://auth.example.com/t/acme", "oidc_jwks_uri": "https://auth.example.com/t/acme/.well-known/jwks.json",
  "oidc_client_id": "<public client id>", "oidc_audience": "<audience>",
  "terms_version": "2026-12-19", "terms_text": "<partner terms>",
  "branding": {"primary_color": "#1d4ed8", "background_color": "#ffffff", "text_color": "#111827", "font": "system"}
}'
```

`font` is `system` or `fredoka`. A changed terms text needs a new `terms_version`.

Edit with `updateProgram --param id=<id> --json '<full body>' --confirm` (same fields). It can change hosts and OIDC settings and lock admins out, so **ask the human first**: show which fields change (not secrets), run it only on their yes. The CLI refuses without `--confirm`.

## 4. Verify

```sh
node tools/affiliate-admin.mjs listPrograms --env .env
curl -s -o /dev/null -w "%{http_code}\n" https://<new host>/v1/program
```

The new slug appears in the list. The curl prints 200 once DNS and proxy point here.
