package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jenslaufer/affiliate/backend/internal/store"
	"github.com/jenslaufer/affiliate/backend/internal/testutil"
)

const seedJSON = `{
  "issuers": [{"key": "main", "legal_name": "Demo GmbH", "address_line1": "Main St 1", "postal_code": "10115",
               "city": "Berlin", "country": "DE", "credit_note_prefix": "GS-"}],
  "products": [{"issuer": "main", "slug": "demo", "name": "Demo", "stripe_account": "test", "app_key": "demo",
                "price_ids": ["price_demo"], "cookie_days": 30, "hold_days": 30, "landing_url": "https://demo.test",
                "partner_headline": "Earn with Demo", "partner_pitch": ["Fast", "Fair"], "brand_color": "#0a7cff",
                "rules": [{"kind": "percent", "value_bp": 3000, "recurring": true, "valid_from": "2026-01-01T00:00:00Z"}]}]
}`

func TestSeedFile(t *testing.T) {
	ctx, db := t.Context(), testutil.NewDB(t)
	file := filepath.Join(t.TempDir(), "seed.json")
	if err := os.WriteFile(file, []byte(seedJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := seedFile(ctx, db, file, time.Date(2026, 11, 23, 10, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	p, err := store.ProductBySlug(ctx, db, "", "demo")
	if err != nil || !p.Active || p.CookieDays != 30 || p.PriceIDs[0] != "price_demo" {
		t.Fatalf("product = %+v, %v", p, err)
	}
	if *p.PartnerHeadline != "Earn with Demo" || len(p.PartnerPitch) != 2 || *p.BrandColor != "#0a7cff" || p.LogoURL != nil {
		t.Errorf("branding = %+v", p)
	}
	if iss, err := store.Issuer(ctx, db, p.IssuerID); err != nil || iss.LegalName != "Demo GmbH" {
		t.Errorf("issuer = %+v, %v", iss, err)
	}
	rules, err := store.ListRules(ctx, db, p.ID)
	if err != nil || len(rules) != 1 || rules[0].ValueBP != 3000 || !rules[0].Recurring {
		t.Errorf("rules = %+v, %v", rules, err)
	}
}

func TestSeedFileUnknownIssuer(t *testing.T) {
	file := filepath.Join(t.TempDir(), "seed.json")
	if err := os.WriteFile(file, []byte(`{"products":[{"issuer":"nope","slug":"x"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := seedFile(t.Context(), testutil.NewDB(t), file, time.Now()); err == nil {
		t.Error("want an error for an unknown issuer key")
	}
}

func TestSeedProductDefaultsToAdminProgramAfterRename(t *testing.T) {
	ctx, db := t.Context(), testutil.NewDB(t)
	if err := store.ConfigureAdminProgram(ctx, db, "acme", "Acme", "affiliate.acme.test"); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "seed.json")
	if err := os.WriteFile(file, []byte(seedJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := seedFile(ctx, db, file, time.Now()); err != nil {
		t.Fatal(err)
	}
	p, err := store.ProductBySlug(ctx, db, store.SeedProgramID, "demo")
	if err != nil || p.ProgramID != store.SeedProgramID {
		t.Fatalf("product = %+v, %v", p, err)
	}
}
