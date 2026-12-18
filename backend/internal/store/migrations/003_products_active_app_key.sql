-- One active product per (stripe_account, app_key): invoice.paid resolves its product by
-- this key. An inactive product keeps its key, so a replacement can reuse it.
CREATE UNIQUE INDEX products_active_app ON products(stripe_account, app_key) WHERE active = 1;
