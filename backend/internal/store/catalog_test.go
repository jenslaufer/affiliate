package store_test

import (
	"errors"
	"testing"
	"time"

	"github.com/jenslaufer/affiliate/backend/internal/commission"
	"github.com/jenslaufer/affiliate/backend/internal/money"
	"github.com/jenslaufer/affiliate/backend/internal/store"
	"github.com/jenslaufer/affiliate/backend/internal/testutil"
)

func TestProductLookups(t *testing.T) {
	ctx, db, now := t.Context(), testutil.NewDB(t), time.Date(2026, 11, 23, 10, 0, 0, 0, time.UTC)
	iss := store.IssuerRecord{LegalName: "A", AddressLine1: "x", PostalCode: "1", City: "c", Country: "DE", CreditNotePrefix: "A-"}
	if err := store.InsertIssuer(ctx, db, &iss, now); err != nil {
		t.Fatal(err)
	}
	p := store.Product{ProgramID: store.SeedProgramID, Slug: "app", Name: "App", IssuerID: iss.ID, StripeAccount: "acme", AppKey: "app-key",
		PriceIDs: []string{"price_a", "price_b"}, CookieDays: 30, HoldDays: 30, LandingURL: "https://x.test", Active: true}
	if err := store.InsertProduct(ctx, db, &p, now); err != nil {
		t.Fatal(err)
	}
	for name, get := range map[string]func() (store.Product, error){
		"id":    func() (store.Product, error) { return store.ProductByID(ctx, db, p.ID) },
		"slug":  func() (store.Product, error) { return store.ProductBySlug(ctx, db, "", "app") },
		"app":   func() (store.Product, error) { return store.ProductByAppKey(ctx, db, "acme", "app-key") },
		"price": func() (store.Product, error) { return store.ProductByPriceID(ctx, db, "acme", "price_b") },
	} {
		if got, err := get(); err != nil || got.ID != p.ID || len(got.PriceIDs) != 2 || !got.Active {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
	for name, get := range map[string]func() (store.Product, error){
		"slug":    func() (store.Product, error) { return store.ProductBySlug(ctx, db, "", "nope") },
		"account": func() (store.Product, error) { return store.ProductByAppKey(ctx, db, "other", "app-key") },
		"price":   func() (store.Product, error) { return store.ProductByPriceID(ctx, db, "acme", "price_x") },
	} {
		if _, err := get(); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("%s: err = %v, want ErrNotFound", name, err)
		}
	}
	// An inactive product with the same key and prices is never resolved; the active replacement is.
	old := p
	old.Active = false
	if err := store.UpdateProduct(ctx, db, old); err != nil {
		t.Fatal(err)
	}
	repl := p
	repl.Slug = "app-v2"
	if err := store.InsertProduct(ctx, db, &repl, now); err != nil {
		t.Fatal(err)
	}
	for name, get := range map[string]func() (store.Product, error){
		"app":   func() (store.Product, error) { return store.ProductByAppKey(ctx, db, "acme", "app-key") },
		"price": func() (store.Product, error) { return store.ProductByPriceID(ctx, db, "acme", "price_b") },
	} {
		if got, err := get(); err != nil || got.ID != repl.ID {
			t.Errorf("%s after replacement: %+v, %v, want %s", name, got, err, repl.ID)
		}
	}
	dup := p
	dup.Slug = "app-dup"
	if err := store.InsertProduct(ctx, db, &dup, now); !store.IsUnique(err) {
		t.Errorf("second active product with app key: err = %v, want UNIQUE violation", err)
	}
	if _, err := store.Issuer(ctx, db, "nope"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("issuer: %v", err)
	}

	capM := 6
	for _, r := range []commission.DatedRule{
		{Rule: commission.Rule{Kind: commission.KindPercent, ValueBP: 2000, Recurring: true}, ValidFrom: now.Add(-48 * time.Hour)},
		{Rule: commission.Rule{Kind: commission.KindFixed, Value: money.Money{Amount: 700, Currency: "eur"}, CapMonths: &capM}, ValidFrom: now},
	} {
		if _, err := store.InsertRule(ctx, db, p.ID, r, now); err != nil {
			t.Fatal(err)
		}
	}
	rules, err := store.RulesForProduct(ctx, db, p.ID)
	if err != nil || len(rules) != 2 || rules[0].Kind != commission.KindFixed || *rules[0].CapMonths != 6 ||
		rules[0].Value.Amount != 700 || rules[1].ValueBP != 2000 || !rules[1].Recurring {
		t.Fatalf("rules: %+v, %v", rules, err)
	}
}

func TestProductBrandingColumns(t *testing.T) {
	ctx, db, now := t.Context(), testutil.NewDB(t), time.Date(2026, 11, 23, 10, 0, 0, 0, time.UTC)
	iss := store.IssuerRecord{LegalName: "A", AddressLine1: "x", PostalCode: "1", City: "c", Country: "DE", CreditNotePrefix: "A-"}
	if err := store.InsertIssuer(ctx, db, &iss, now); err != nil {
		t.Fatal(err)
	}
	headline, logo, color := "Earn with us", "https://x.test/logo.png", "#112233"
	p := store.Product{ProgramID: store.SeedProgramID, Slug: "app", Name: "App", IssuerID: iss.ID, StripeAccount: "acme", AppKey: "app", CookieDays: 30,
		HoldDays: 30, LandingURL: "https://x.test", Active: true, PartnerHeadline: &headline, PartnerPitch: []string{"a", "b"},
		LogoURL: &logo, BrandColor: &color}
	if err := store.InsertProduct(ctx, db, &p, now); err != nil {
		t.Fatal(err)
	}
	got, err := store.ProductByID(ctx, db, p.ID)
	if err != nil || *got.PartnerHeadline != headline || *got.LogoURL != logo || *got.BrandColor != color || len(got.PartnerPitch) != 2 {
		t.Fatalf("got %+v, %v", got, err)
	}
	// A product without branding (as after the migration) reads as empty, not as an error.
	p.Slug, p.AppKey, p.PartnerHeadline, p.PartnerPitch, p.LogoURL, p.BrandColor = "bare", "bare", nil, nil, nil, nil
	if err := store.InsertProduct(ctx, db, &p, now); err != nil {
		t.Fatal(err)
	}
	if got, err := store.ProductBySlug(ctx, db, "", "bare"); err != nil || got.PartnerHeadline != nil || len(got.PartnerPitch) != 0 {
		t.Fatalf("bare: %+v, %v", got, err)
	}
}
