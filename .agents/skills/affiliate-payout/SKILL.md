---
name: affiliate-payout
description: Run the monthly affiliate payout - preview, create payouts, export the bank CSV, mark paid. Use when asked to "run payouts", "monthly payout", "pay partners", "export payout CSV", "mark payout paid", or "create credit notes".
---

# Monthly payout

`program` is a slug from `listPrograms` (the admin program's slug is `ADMIN_PROGRAM_SLUG`). An unknown slug returns 404 `not_found`. Run after the month ends, once holding periods have passed. Run only for a closed period. Do each program separately.

## 1. Preview

```sh
node tools/affiliate-admin.mjs createPayoutRun --env .env --json '{"period": "2026-11", "program": "acme", "dry_run": true}'
```

Read `created` and `skipped`. A partner is skipped below `PAYOUT_MINIMUM` or with incomplete payout or tax data (including `vat_rate_bp`). Show the human the list.

## 2. Create payouts (irreversible)

Ask the human. Only after their yes:

```sh
node tools/affiliate-admin.mjs createPayoutRun --env .env --confirm --json '{"period": "2026-11", "program": "acme", "dry_run": false}'
```

It books matured entries and assigns credit-note numbers. A rerun creates nothing new.

## 3. Export

```sh
node tools/affiliate-admin.mjs exportPayoutsCsv --env .env --param period=2026-11 --param program=acme > payouts-2026-11.csv
```

The CSV holds unpaid payouts only. It contains IBANs: keep it private, never commit it, never print it. The human pays each row by SEPA transfer from the issuer's bank account. You do not move money.

## 4. Mark paid (irreversible)

Ask the human to confirm each transfer is done. Then, per payout:

```sh
node tools/affiliate-admin.mjs markPayoutPaid --env .env --param id=<payout id> --confirm
```

## 5. Verify

```sh
node tools/affiliate-admin.mjs listPayouts --env .env --param period=2026-11 --param program=acme
node tools/affiliate-admin.mjs exportPayoutsCsv --env .env --param period=2026-11 --param program=acme
```

Paid payouts show `paid_at`. The second call lists none of them.
