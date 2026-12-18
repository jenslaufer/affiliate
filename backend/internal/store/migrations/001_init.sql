CREATE TABLE issuers (
  id                  TEXT PRIMARY KEY,
  legal_name          TEXT NOT NULL,
  address_line1       TEXT NOT NULL,
  address_line2       TEXT,
  postal_code         TEXT NOT NULL,
  city                TEXT NOT NULL,
  country             TEXT NOT NULL,
  vat_id              TEXT,
  tax_number          TEXT,
  credit_note_prefix  TEXT NOT NULL,
  credit_note_counter INTEGER NOT NULL DEFAULT 0,
  created_at          TEXT NOT NULL
);

CREATE TABLE products (
  id                TEXT PRIMARY KEY,
  slug              TEXT NOT NULL UNIQUE,
  name              TEXT NOT NULL,
  issuer_id         TEXT NOT NULL REFERENCES issuers(id),
  stripe_account    TEXT NOT NULL,
  app_key           TEXT NOT NULL,
  price_ids         TEXT NOT NULL DEFAULT '[]',   -- JSON array
  stripe_coupon_id  TEXT,
  cookie_days       INTEGER NOT NULL DEFAULT 30,
  hold_days         INTEGER NOT NULL DEFAULT 30,
  allowed_origins   TEXT NOT NULL DEFAULT '[]',   -- JSON array
  landing_url       TEXT NOT NULL,
  active            INTEGER NOT NULL DEFAULT 1 CHECK (active IN (0, 1)),
  created_at        TEXT NOT NULL
);
CREATE INDEX products_stripe_app ON products(stripe_account, app_key);

CREATE TABLE commission_rules (
  id              TEXT PRIMARY KEY,
  product_id      TEXT NOT NULL REFERENCES products(id),
  kind            TEXT NOT NULL CHECK (kind IN ('percent', 'fixed')),
  value_bp        INTEGER,
  value_amount    INTEGER,
  value_currency  TEXT,
  recurring       INTEGER NOT NULL CHECK (recurring IN (0, 1)),
  cap_months      INTEGER,
  valid_from      TEXT NOT NULL,
  created_at      TEXT NOT NULL,
  UNIQUE (product_id, valid_from)
);

CREATE TABLE partners (
  id                TEXT PRIMARY KEY,
  sub               TEXT NOT NULL UNIQUE,
  email             TEXT NOT NULL,
  ref               TEXT UNIQUE,
  status            TEXT NOT NULL DEFAULT 'none'
                    CHECK (status IN ('none', 'applied', 'active', 'suspended', 'rejected')),
  suspend_mode      TEXT CHECK (suspend_mode IN ('new_only', 'all')),
  terms_version     TEXT,
  terms_accepted_at TEXT,
  application_note  TEXT,
  -- payout details
  account_holder    TEXT,
  iban              TEXT,
  bic               TEXT,
  -- billing details
  legal_name        TEXT,
  address_line1     TEXT,
  address_line2     TEXT,
  postal_code       TEXT,
  city              TEXT,
  country           TEXT,
  vat_id            TEXT,
  tax_number        TEXT,
  small_business    INTEGER NOT NULL DEFAULT 0 CHECK (small_business IN (0, 1)),
  -- set by the admin
  vat_rate_bp       INTEGER,
  tax_note          TEXT,
  created_at        TEXT NOT NULL
);

CREATE TABLE partner_rates (
  partner_id      TEXT NOT NULL REFERENCES partners(id),
  product_id      TEXT NOT NULL REFERENCES products(id),
  kind            TEXT NOT NULL CHECK (kind IN ('percent', 'fixed')),
  value_bp        INTEGER,
  value_amount    INTEGER,
  value_currency  TEXT,
  recurring       INTEGER NOT NULL CHECK (recurring IN (0, 1)),
  cap_months      INTEGER,
  PRIMARY KEY (partner_id, product_id)
);

CREATE TABLE partner_codes (
  id                       TEXT PRIMARY KEY,
  partner_id               TEXT NOT NULL REFERENCES partners(id),
  product_id               TEXT NOT NULL REFERENCES products(id),
  code                     TEXT NOT NULL,
  stripe_promotion_code_id TEXT,
  active                   INTEGER NOT NULL DEFAULT 1 CHECK (active IN (0, 1)),
  UNIQUE (product_id, code)
);
CREATE INDEX partner_codes_partner ON partner_codes(partner_id);
CREATE INDEX partner_codes_promo ON partner_codes(stripe_promotion_code_id);

-- No IP and no user agent are stored, by design.
CREATE TABLE clicks (
  id          TEXT PRIMARY KEY,
  partner_id  TEXT NOT NULL REFERENCES partners(id),
  product_id  TEXT NOT NULL REFERENCES products(id),
  visitor_id  TEXT NOT NULL,
  path        TEXT,
  referrer    TEXT,  -- host only
  ts          TEXT NOT NULL
);
CREATE INDEX clicks_lookup ON clicks(visitor_id, partner_id, product_id, ts);
CREATE INDEX clicks_partner_ts ON clicks(partner_id, ts);

-- partner_id NULL: the customer's first payment had no attribution; the row
-- keeps later payments from being attributed.
CREATE TABLE referrals (
  id                 TEXT PRIMARY KEY,
  partner_id         TEXT REFERENCES partners(id),
  product_id         TEXT NOT NULL REFERENCES products(id),
  stripe_account     TEXT NOT NULL,
  stripe_customer    TEXT NOT NULL,
  source             TEXT CHECK (source IN ('code', 'link')),
  click_id           TEXT REFERENCES clicks(id),
  bound_at           TEXT NOT NULL,
  binding_invoice_id TEXT,
  rule_kind          TEXT CHECK (rule_kind IN ('percent', 'fixed')),
  rule_value_bp      INTEGER,
  rule_value_amount  INTEGER,
  rule_value_currency TEXT,
  rule_recurring     INTEGER CHECK (rule_recurring IN (0, 1)),
  rule_cap_months    INTEGER,
  blocked            INTEGER NOT NULL DEFAULT 0 CHECK (blocked IN (0, 1)),
  blocked_reason     TEXT,
  UNIQUE (stripe_account, stripe_customer, product_id)
);
CREATE INDEX referrals_partner ON referrals(partner_id);

CREATE TABLE attribution_misses (
  id          TEXT PRIMARY KEY,
  product_id  TEXT NOT NULL REFERENCES products(id),
  invoice_id  TEXT NOT NULL UNIQUE,
  reason      TEXT NOT NULL CHECK (reason IN
              ('click_expired', 'click_partner_mismatch', 'partner_not_active', 'unknown_ref', 'unknown_code')),
  amount      INTEGER NOT NULL,
  currency    TEXT NOT NULL,
  created_at  TEXT NOT NULL
);

CREATE TABLE payouts (
  id                 TEXT PRIMARY KEY,
  partner_id         TEXT NOT NULL REFERENCES partners(id),
  issuer_id          TEXT NOT NULL REFERENCES issuers(id),
  currency           TEXT NOT NULL,
  period             TEXT NOT NULL,   -- YYYY-MM, UTC
  credit_note_number TEXT NOT NULL,
  net                INTEGER NOT NULL,
  vat_rate_bp        INTEGER NOT NULL,
  vat_amount         INTEGER NOT NULL,
  gross              INTEGER NOT NULL,
  tax_note           TEXT,
  issuer_snapshot    TEXT NOT NULL,   -- JSON
  billing_snapshot   TEXT NOT NULL,   -- JSON
  payout_snapshot    TEXT NOT NULL,   -- JSON
  entries_count      INTEGER NOT NULL,
  created_at         TEXT NOT NULL,
  paid_at            TEXT,
  UNIQUE (partner_id, issuer_id, currency, period),
  UNIQUE (issuer_id, credit_note_number)
);
CREATE INDEX payouts_period ON payouts(period, issuer_id);

-- Append-only. Status is derived, never stored.
CREATE TABLE ledger_entries (
  id                TEXT PRIMARY KEY,
  partner_id        TEXT NOT NULL REFERENCES partners(id),
  product_id        TEXT NOT NULL REFERENCES products(id),
  issuer_id         TEXT NOT NULL REFERENCES issuers(id),
  referral_id       TEXT REFERENCES referrals(id),  -- NULL for adjustments
  kind              TEXT NOT NULL CHECK (kind IN ('commission', 'reversal', 'adjustment')),
  amount            INTEGER NOT NULL,               -- signed
  currency          TEXT NOT NULL,
  base_amount       INTEGER,
  invoice_id        TEXT,
  charge_id         TEXT,
  payment_intent_id TEXT,
  dispute_id        TEXT,
  stripe_event_id   TEXT,
  earned_at         TEXT NOT NULL,
  hold_until        TEXT NOT NULL,
  payout_id         TEXT REFERENCES payouts(id),
  blocked           INTEGER NOT NULL DEFAULT 0 CHECK (blocked IN (0, 1)),
  note              TEXT,
  created_at        TEXT NOT NULL
);
CREATE UNIQUE INDEX ledger_commission_per_invoice ON ledger_entries(invoice_id) WHERE kind = 'commission';
CREATE INDEX ledger_charge ON ledger_entries(charge_id);
CREATE INDEX ledger_dispute ON ledger_entries(dispute_id);
CREATE INDEX ledger_partner ON ledger_entries(partner_id);
CREATE INDEX ledger_payout ON ledger_entries(payout_id);
CREATE INDEX ledger_referral ON ledger_entries(referral_id);

CREATE TABLE processed_events (
  account       TEXT NOT NULL,
  event_id      TEXT NOT NULL,
  type          TEXT NOT NULL,
  processed_at  TEXT NOT NULL,
  PRIMARY KEY (account, event_id)
);
