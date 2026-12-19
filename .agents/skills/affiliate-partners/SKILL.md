---
name: affiliate-partners
description: Review and manage affiliate partners. Use when asked to "approve a partner", "reject an application", "suspend a partner", "reactivate a partner", "set a partner rate", "create a partner code", or "list partners".
---

# Partners

## 1. List

```sh
node tools/affiliate-admin.mjs listPartners --env .env --param status=applied
node tools/affiliate-admin.mjs getPartner --env .env --param id=<partner id>
```

`listPartners` returns `{"items": [...]}`. Add `--param program=<slug>` to scope to one program. Statuses: `applied`, `active`, `rejected`, `suspended`.

## 2. Decide (irreversible)

Show the human the partner (`getPartner`) and ask. Only after their yes:

```sh
node tools/affiliate-admin.mjs approvePartner --env .env --param id=<partner id> --confirm
```

Likewise `rejectPartner` (also deactivates the partner's codes). `suspendPartner` needs a body: `--json '{"mode": "new_only"}'` keeps commission on existing customers, `"all"` stops all commission. `reactivatePartner` needs no `--confirm`.

## 3. Rate override (per product)

```sh
node tools/affiliate-admin.mjs setPartnerRate --env .env --param id=<partner id> --param productId=<product id> \
  --json '{"kind": "percent", "value_bp": 3000, "recurring": true, "cap_months": 12}'
```

It applies to customers bound from now on.

## 4. Promotion code

The product needs a `stripe_coupon_id`.

```sh
node tools/affiliate-admin.mjs createPartnerCode --env .env --param id=<partner id> \
  --json '{"product_id": "<product id>", "code": "ANNA20"}'
```

## 5. Verify

```sh
node tools/affiliate-admin.mjs getPartner --env .env --param id=<partner id>
```

Status, rates and codes show the change.
