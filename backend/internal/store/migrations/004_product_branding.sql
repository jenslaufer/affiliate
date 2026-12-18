-- Branding of the product's partner page /p/<slug>. All optional; NULL means none.
ALTER TABLE products ADD COLUMN partner_headline TEXT;
ALTER TABLE products ADD COLUMN partner_pitch TEXT NOT NULL DEFAULT '[]'; -- JSON array
ALTER TABLE products ADD COLUMN logo_url TEXT;
ALTER TABLE products ADD COLUMN brand_color TEXT;
