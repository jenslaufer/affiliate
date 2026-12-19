package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/jenslaufer/affiliate/backend/internal/commission"
	"github.com/jenslaufer/affiliate/backend/internal/config"
	"github.com/jenslaufer/affiliate/backend/internal/store"
)

// seedData is the file format of `affiliate seed`: programs, issuers, and products that name
// their issuer by key and carry their commission rules. It exists for the e2e tests.
type seedData struct {
	// Programs are upserted by slug, so the admin program can be configured here too.
	Programs []struct {
		Slug            string   `json:"slug"`
		Name            string   `json:"name"`
		Hosts           []string `json:"hosts"`
		OIDCIssuer      string   `json:"oidc_issuer"`
		OIDCJWKSURI     string   `json:"oidc_jwks_uri"`
		OIDCClientID    string   `json:"oidc_client_id"`
		OIDCAudience    string   `json:"oidc_audience"`
		TermsVersion    string   `json:"terms_version"`
		TermsText       string   `json:"terms_text"`
		LogoURL         string   `json:"logo_url"`
		PrimaryColor    string   `json:"primary_color"`
		BackgroundColor string   `json:"background_color"`
		TextColor       string   `json:"text_color"`
		Font            string   `json:"font"`
	} `json:"programs"`
	Issuers []struct {
		Key              string `json:"key"`
		LegalName        string `json:"legal_name"`
		AddressLine1     string `json:"address_line1"`
		PostalCode       string `json:"postal_code"`
		City             string `json:"city"`
		Country          string `json:"country"`
		CreditNotePrefix string `json:"credit_note_prefix"`
	} `json:"issuers"`
	Products []struct {
		// Program slug the product belongs to; defaults to the admin program (by id, so a renamed slug still works).
		Program       string   `json:"program"`
		Issuer        string   `json:"issuer"`
		Slug          string   `json:"slug"`
		Name          string   `json:"name"`
		StripeAccount string   `json:"stripe_account"`
		AppKey        string   `json:"app_key"`
		LandingURL    string   `json:"landing_url"`
		PriceIDs      []string `json:"price_ids"`
		CookieDays    int      `json:"cookie_days"`
		HoldDays      int      `json:"hold_days"`
		// Partner page branding, optional. Not validated: the seed is for tests and local setup.
		PartnerHeadline *string  `json:"partner_headline"`
		PartnerPitch    []string `json:"partner_pitch"`
		LogoURL         *string  `json:"logo_url"`
		BrandColor      *string  `json:"brand_color"`
		Rules           []struct {
			Kind      string    `json:"kind"`
			ValueBP   int       `json:"value_bp"`
			Recurring bool      `json:"recurring"`
			ValidFrom time.Time `json:"valid_from"`
		} `json:"rules"`
	} `json:"products"`
}

func or(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

// seed runs `affiliate seed --file <path>` against the configured database.
func seed(cfg config.Config, args []string) error {
	fs := flag.NewFlagSet("seed", flag.ContinueOnError)
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "usage: affiliate seed --file <json>\nFor tests and local setup only: inserts rows, never updates or deduplicates.")
		fs.PrintDefaults()
	}
	file := fs.String("file", "", "seed JSON file")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *file == "" || cfg.DatabasePath == "" {
		return errors.New("seed needs --file and env DATABASE_PATH")
	}
	db, err := store.Open(cfg.DatabasePath)
	if err != nil {
		return err
	}
	defer db.Close()
	return seedFile(context.Background(), db, *file, time.Now())
}

func seedFile(ctx context.Context, db *sql.DB, path string, now time.Time) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var d seedData
	if err := json.Unmarshal(raw, &d); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Programs: upsert by slug so the admin program can be reconfigured.
	for _, s := range d.Programs {
		p := store.Program{Slug: s.Slug, Name: s.Name, Hosts: s.Hosts, OIDCIssuer: s.OIDCIssuer,
			OIDCJWKSURI: s.OIDCJWKSURI, OIDCClientID: s.OIDCClientID, OIDCAudience: s.OIDCAudience,
			TermsVersion: s.TermsVersion, TermsText: s.TermsText, LogoURL: s.LogoURL, PrimaryColor: s.PrimaryColor,
			BackgroundColor: s.BackgroundColor, TextColor: s.TextColor, Font: or(s.Font, "system")}
		existing, err := store.ProgramBySlug(ctx, tx, s.Slug)
		if errors.Is(err, store.ErrNotFound) {
			if err := store.InsertProgram(ctx, tx, &p, now); err != nil {
				return err
			}
		} else if err != nil {
			return err
		} else {
			p.ID = existing.ID
			if err := store.UpdateProgram(ctx, tx, p); err != nil {
				return err
			}
		}
	}
	issuerIDs := map[string]string{}
	for _, s := range d.Issuers {
		i := store.IssuerRecord{LegalName: s.LegalName, AddressLine1: s.AddressLine1, PostalCode: s.PostalCode,
			City: s.City, Country: s.Country, CreditNotePrefix: s.CreditNotePrefix}
		if err := store.InsertIssuer(ctx, tx, &i, now); err != nil {
			return err
		}
		issuerIDs[s.Key] = i.ID
	}
	for _, s := range d.Products {
		issuerID, ok := issuerIDs[s.Issuer]
		if !ok {
			return fmt.Errorf("product %q: unknown issuer key %q", s.Slug, s.Issuer)
		}
		var prog store.Program
		if s.Program == "" {
			prog, err = store.ProgramByID(ctx, tx, store.SeedProgramID)
			if err != nil {
				return fmt.Errorf("product %q: admin program: %w", s.Slug, err)
			}
		} else if prog, err = store.ProgramBySlug(ctx, tx, s.Program); err != nil {
			return fmt.Errorf("product %q: program %q: %w", s.Slug, s.Program, err)
		}
		p := store.Product{ProgramID: prog.ID, Slug: s.Slug, Name: s.Name, IssuerID: issuerID, StripeAccount: s.StripeAccount,
			AppKey: s.AppKey, PriceIDs: s.PriceIDs, CookieDays: s.CookieDays, HoldDays: s.HoldDays,
			LandingURL: s.LandingURL, Active: true, PartnerHeadline: s.PartnerHeadline, PartnerPitch: s.PartnerPitch,
			LogoURL: s.LogoURL, BrandColor: s.BrandColor}
		if err := store.InsertProduct(ctx, tx, &p, now); err != nil {
			return err
		}
		for _, r := range s.Rules {
			rule := commission.DatedRule{Rule: commission.Rule{Kind: r.Kind, ValueBP: r.ValueBP, Recurring: r.Recurring},
				ValidFrom: r.ValidFrom}
			if _, err := store.InsertRule(ctx, tx, p.ID, rule, now); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}
