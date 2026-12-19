---
name: affiliate-product
description: Register a product with an issuer and commission rule so partners can promote it. Use when asked to "add a product", "create an issuer", "set a commission rate", "add a commission rule", or "connect a product to affiliate".
---

# Issuer, product, commission rule

Integration of the product's site and checkout: `docs/integration.md`.

## 1. Issuer (the legal entity that issues credit notes)

```sh
node tools/affiliate-admin.mjs listIssuers --env .env
node tools/affiliate-admin.mjs createIssuer --env .env --json '{
  "legal_name": "Acme GmbH", "address_line1": "Main St 1", "postal_code": "10115", "city": "Berlin",
  "country": "DE", "vat_id": "DE123456789", "credit_note_prefix": "GS"
}'
```

Ask the human for the real data. Note the returned `id`.

## 2. Product

`app_key` must equal `metadata.app` in the product's Stripe checkout. `stripe_account` is a name from `STRIPE_ACCOUNTS`; an unconfigured name returns 422 `unknown_stripe_account` (local test mode: see `affiliate-setup` step 8).

```sh
node tools/affiliate-admin.mjs createProduct --env .env --json '{
  "slug": "myapp", "name": "My App", "issuer_id": "<issuer id>", "stripe_account": "acme",
  "app_key": "myapp", "price_ids": ["price_123"], "allowed_origins": ["https://myapp.example"],
  "landing_url": "https://myapp.example", "cookie_days": 30, "hold_days": 30, "active": true
}'
```

The product belongs to the admin program. For another program add `--param program=<slug>`.

Optional: `stripe_coupon_id` (for partner codes), `partner_headline`, `partner_pitch` (array of lines), `logo_url`, `brand_color`. Change with `updateProduct --param id=<id> --json '<full body>'`.

## 3. Commission rule

```sh
node tools/affiliate-admin.mjs createRule --env .env --param id=<product id> --json '{
  "kind": "percent", "value_bp": 2000, "recurring": true, "cap_months": 12, "valid_from": "2026-12-19T00:00:00Z"
}'
```

`valid_from` is an RFC3339 timestamp. `value_bp` is basis points (2000 = 20 %). Fixed amount: `"kind":"fixed","value_amount":{"amount":500,"currency":"EUR"}`. Money is minor units.

## 4. Verify

```sh
node tools/affiliate-admin.mjs listProducts --env .env
node tools/affiliate-admin.mjs listRules --env .env --param id=<product id>
```

`listProducts` and `listRules` return arrays. The product is `active` and the rule appears. Its partner page is `<host>/p/<slug>`.
