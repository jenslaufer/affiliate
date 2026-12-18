-- migrate:fkoff
-- A program is the tenant: every product and partner belongs to exactly one. The service
-- picks the program from the request host. This migration adds the programs table, seeds the
-- existing data as program 'solytics', and scopes partner uniqueness to (program_id, sub) and
-- (program_id, ref). OIDC and terms columns of 'solytics' stay empty here; serve/migrate fill
-- them from the legacy env (OIDC_*, TERMS_VERSION) on start (store.ConfigureLegacyProgram).
-- Runs with foreign keys off so the partners table can be rebuilt (SQLite cannot drop a
-- column's inline UNIQUE in place).

CREATE TABLE programs (
  id               TEXT PRIMARY KEY,
  slug             TEXT NOT NULL UNIQUE,
  name             TEXT NOT NULL,
  hosts            TEXT NOT NULL DEFAULT '[]',   -- JSON array of lowercase hostnames
  oidc_issuer      TEXT NOT NULL DEFAULT '',
  oidc_jwks_uri    TEXT NOT NULL DEFAULT '',
  oidc_client_id   TEXT NOT NULL DEFAULT '',
  oidc_audience    TEXT NOT NULL DEFAULT '',
  terms_version    TEXT NOT NULL DEFAULT '',
  terms_text       TEXT,
  logo_url         TEXT,
  primary_color    TEXT,
  background_color TEXT,
  text_color       TEXT,
  font             TEXT NOT NULL DEFAULT 'system',
  created_at       TEXT NOT NULL
);

INSERT INTO programs (id, slug, name, hosts, font, created_at)
VALUES ('0193e5a0-0000-7000-8000-000000000001', 'solytics', 'Solytics',
        '["affiliate.solytics.de"]', 'system', strftime('%Y-%m-%dT%H:%M:%SZ', 'now'));

ALTER TABLE products ADD COLUMN program_id TEXT NOT NULL DEFAULT '' REFERENCES programs(id);
UPDATE products SET program_id = '0193e5a0-0000-7000-8000-000000000001';

-- Rebuild partners: drop the single-column UNIQUE on sub and ref, add program_id and the
-- composite uniques. NULL ref stays allowed for partners that have not applied yet.
CREATE TABLE partners_new (
  id                TEXT PRIMARY KEY,
  program_id        TEXT NOT NULL REFERENCES programs(id),
  sub               TEXT NOT NULL,
  email             TEXT NOT NULL,
  ref               TEXT,
  status            TEXT NOT NULL DEFAULT 'none'
                    CHECK (status IN ('none', 'applied', 'active', 'suspended', 'rejected')),
  suspend_mode      TEXT CHECK (suspend_mode IN ('new_only', 'all')),
  terms_version     TEXT,
  terms_accepted_at TEXT,
  application_note  TEXT,
  account_holder    TEXT,
  iban              TEXT,
  bic               TEXT,
  legal_name        TEXT,
  address_line1     TEXT,
  address_line2     TEXT,
  postal_code       TEXT,
  city              TEXT,
  country           TEXT,
  vat_id            TEXT,
  tax_number        TEXT,
  small_business    INTEGER NOT NULL DEFAULT 0 CHECK (small_business IN (0, 1)),
  vat_rate_bp       INTEGER,
  tax_note          TEXT,
  created_at        TEXT NOT NULL,
  UNIQUE (program_id, sub),
  UNIQUE (program_id, ref)
);

INSERT INTO partners_new (id, program_id, sub, email, ref, status, suspend_mode, terms_version,
  terms_accepted_at, application_note, account_holder, iban, bic, legal_name, address_line1,
  address_line2, postal_code, city, country, vat_id, tax_number, small_business, vat_rate_bp,
  tax_note, created_at)
SELECT id, '0193e5a0-0000-7000-8000-000000000001', sub, email, ref, status, suspend_mode,
  terms_version, terms_accepted_at, application_note, account_holder, iban, bic, legal_name,
  address_line1, address_line2, postal_code, city, country, vat_id, tax_number, small_business,
  vat_rate_bp, tax_note, created_at
FROM partners;

DROP TABLE partners;
ALTER TABLE partners_new RENAME TO partners;
