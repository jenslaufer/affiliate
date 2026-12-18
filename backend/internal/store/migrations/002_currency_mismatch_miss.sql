-- Allow reason currency_mismatch: a bound customer whose fixed rule has another currency.
-- SQLite cannot alter a CHECK, so the table is rebuilt.
CREATE TABLE attribution_misses_new (
  id          TEXT PRIMARY KEY,
  product_id  TEXT NOT NULL REFERENCES products(id),
  invoice_id  TEXT NOT NULL UNIQUE,
  reason      TEXT NOT NULL CHECK (reason IN
              ('click_expired', 'click_partner_mismatch', 'partner_not_active', 'unknown_ref', 'unknown_code',
               'currency_mismatch')),
  amount      INTEGER NOT NULL,
  currency    TEXT NOT NULL,
  created_at  TEXT NOT NULL
);
INSERT INTO attribution_misses_new SELECT id, product_id, invoice_id, reason, amount, currency, created_at FROM attribution_misses;
DROP TABLE attribution_misses;
ALTER TABLE attribution_misses_new RENAME TO attribution_misses;
