package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"time"
)

// SeedProgramID is the fixed id of the admin program created by migration 006, which
// holds all data that existed before multi-program. ConfigureLegacyProgram fills its OIDC
// and terms columns from the legacy env on start; ConfigureAdminProgram renames it.
const SeedProgramID = "0193e5a0-0000-7000-8000-000000000001"

// Fonts are self-hosted in the web image; a program may only choose from this list, so no
// external font URL ever reaches the page and the CSP stays unchanged (see frontend/public/fonts).
var allowedFonts = map[string]bool{"system": true, "fredoka": true}

// FontAllowed reports whether f is one of the self-hosted fonts a program may use.
func FontAllowed(f string) bool { return allowedFonts[f] }

// Program is a tenant: its own login (OIDC), terms, branding and hosts. Products and partners
// belong to exactly one program. Optional text columns are "" when NULL.
type Program struct {
	ID, Slug, Name string
	Hosts          []string
	// OIDC settings of the program's Launch Kit client.
	OIDCIssuer, OIDCJWKSURI, OIDCClientID, OIDCAudience string
	TermsVersion, TermsText                             string
	// Branding. Font is a key from the self-hosted list (FontAllowed).
	LogoURL, PrimaryColor, BackgroundColor, TextColor, Font string
	CreatedAt                                               time.Time
}

const programCols = `id, slug, name, hosts, oidc_issuer, oidc_jwks_uri, oidc_client_id, oidc_audience,
	terms_version, COALESCE(terms_text,''), COALESCE(logo_url,''), COALESCE(primary_color,''),
	COALESCE(background_color,''), COALESCE(text_color,''), font, created_at`

func scanProgram(sc interface{ Scan(...any) error }) (Program, error) {
	var p Program
	var hosts, created string
	if err := sc.Scan(&p.ID, &p.Slug, &p.Name, &hosts, &p.OIDCIssuer, &p.OIDCJWKSURI, &p.OIDCClientID,
		&p.OIDCAudience, &p.TermsVersion, &p.TermsText, &p.LogoURL, &p.PrimaryColor, &p.BackgroundColor,
		&p.TextColor, &p.Font, &created); err != nil {
		return p, err
	}
	if err := json.Unmarshal([]byte(hosts), &p.Hosts); err != nil {
		return p, err
	}
	var err error
	p.CreatedAt, err = ParseTime(created)
	return p, err
}

// Programs returns all programs in creation order.
func Programs(ctx context.Context, q Q) ([]Program, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+programCols+` FROM programs ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Program
	for rows.Next() {
		p, err := scanProgram(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// ProgramByID returns the program with id, or ErrNotFound.
func ProgramByID(ctx context.Context, q Q, id string) (Program, error) {
	p, err := scanProgram(q.QueryRowContext(ctx, `SELECT `+programCols+` FROM programs WHERE id = ?`, id))
	return p, notFound(err)
}

// ProgramBySlug returns the program with slug, or ErrNotFound.
func ProgramBySlug(ctx context.Context, q Q, slug string) (Program, error) {
	p, err := scanProgram(q.QueryRowContext(ctx, `SELECT `+programCols+` FROM programs WHERE slug = ?`, slug))
	return p, notFound(err)
}

func nullIf(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// InsertProgram stores p under a new ID, which it sets on p. IsUnique(err) means the slug is taken.
func InsertProgram(ctx context.Context, q Q, p *Program, now time.Time) error {
	p.ID = NewID()
	_, err := q.ExecContext(ctx, `INSERT INTO programs (id, slug, name, hosts, oidc_issuer, oidc_jwks_uri,
		oidc_client_id, oidc_audience, terms_version, terms_text, logo_url, primary_color, background_color,
		text_color, font, created_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		p.ID, p.Slug, p.Name, hostsJSON(p.Hosts), p.OIDCIssuer, p.OIDCJWKSURI, p.OIDCClientID, p.OIDCAudience,
		p.TermsVersion, nullIf(p.TermsText), nullIf(p.LogoURL), nullIf(p.PrimaryColor), nullIf(p.BackgroundColor),
		nullIf(p.TextColor), p.Font, FormatTime(now))
	return err
}

// UpdateProgram replaces the data of program p.ID. ErrNotFound when missing; IsUnique(err) means
// the slug is taken.
func UpdateProgram(ctx context.Context, q Q, p Program) error {
	res, err := q.ExecContext(ctx, `UPDATE programs SET slug=?, name=?, hosts=?, oidc_issuer=?, oidc_jwks_uri=?,
		oidc_client_id=?, oidc_audience=?, terms_version=?, terms_text=NULLIF(?,''), logo_url=NULLIF(?,''),
		primary_color=NULLIF(?,''), background_color=NULLIF(?,''), text_color=NULLIF(?,''), font=? WHERE id=?`,
		p.Slug, p.Name, hostsJSON(p.Hosts), p.OIDCIssuer, p.OIDCJWKSURI, p.OIDCClientID, p.OIDCAudience,
		p.TermsVersion, p.TermsText, p.LogoURL, p.PrimaryColor, p.BackgroundColor, p.TextColor, p.Font, p.ID)
	return mustAffect(res, err)
}

func hostsJSON(hosts []string) string {
	norm := make([]string, 0, len(hosts))
	for _, h := range hosts {
		if h = strings.ToLower(strings.TrimSpace(h)); h != "" {
			norm = append(norm, h)
		}
	}
	return jsonList(norm)
}

// ConfigureLegacyProgram fills the OIDC and terms columns of the seed admin program from the
// legacy single-tenant env, but only the fields it still leaves empty, so a later admin edit stays.
// It is a no-op when the program is absent (a fresh database created after multi-program).
func ConfigureLegacyProgram(ctx context.Context, db *sql.DB, issuer, jwksURI, clientID, audience, termsVersion string) error {
	return InTx(ctx, db, func(tx *sql.Tx) error {
		p, err := ProgramByID(ctx, tx, SeedProgramID)
		if err == ErrNotFound {
			return nil
		}
		if err != nil {
			return err
		}
		set := func(cur *string, env string) {
			if *cur == "" && env != "" {
				*cur = env
			}
		}
		set(&p.OIDCIssuer, issuer)
		set(&p.OIDCJWKSURI, jwksURI)
		set(&p.OIDCClientID, clientID)
		set(&p.OIDCAudience, audience)
		set(&p.TermsVersion, termsVersion)
		return UpdateProgram(ctx, tx, p)
	})
}

// Values migration 006 gives the seed program. A program that still has all three is pristine.
const (
	seedSlug = "solytics"
	seedName = "Solytics"
	seedHost = "affiliate.solytics.de"
)

// AdminHost returns the lowercased hostname (no port) of publicBaseURL, as the program registry matches hosts without port, or "" when it is empty or unparsable.
func AdminHost(publicBaseURL string) string {
	u, err := url.Parse(publicBaseURL)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}

// ConfigureAdminProgram renames the seed admin program from env: each non-empty slug, name and
// host replaces the migration's value. It changes nothing when all args are empty, when the program
// is absent, or when it no longer has the migration's slug, name and hosts (an admin edited it, or an
// earlier start renamed it); then it logs one INFO line, unless env already matches. An error naming
// the slug or host means another program already holds it.
func ConfigureAdminProgram(ctx context.Context, db *sql.DB, slug, name, host string) error {
	if slug == "" && name == "" && host == "" {
		return nil
	}
	return InTx(ctx, db, func(tx *sql.Tx) error {
		p, err := ProgramByID(ctx, tx, SeedProgramID)
		if err == ErrNotFound {
			return nil
		}
		if err != nil {
			return err
		}
		if p.Slug != seedSlug || p.Name != seedName || len(p.Hosts) != 1 || p.Hosts[0] != seedHost {
			var differs []string
			if slug != "" && slug != p.Slug {
				differs = append(differs, "slug")
			}
			if name != "" && name != p.Name {
				differs = append(differs, "name")
			}
			if host != "" && (len(p.Hosts) != 1 || p.Hosts[0] != host) {
				differs = append(differs, "host")
			}
			if len(differs) > 0 {
				slog.Info("admin program env values ignored: the program was edited", "fields", strings.Join(differs, ","))
			}
			return nil
		}
		if host != "" {
			host = strings.ToLower(host)
			others, err := Programs(ctx, tx)
			if err != nil {
				return err
			}
			for _, o := range others {
				if o.ID == p.ID {
					continue
				}
				for _, h := range o.Hosts {
					if h == host {
						return fmt.Errorf("admin program host %q is already taken by another program", host)
					}
				}
			}
		}
		if slug != "" {
			p.Slug = slug
		}
		if name != "" {
			p.Name = name
		}
		if host != "" {
			p.Hosts = []string{host}
		}
		if err := UpdateProgram(ctx, tx, p); err != nil {
			if IsUnique(err) {
				return fmt.Errorf("admin program slug %q is already taken by another program", slug)
			}
			return err
		}
		return nil
	})
}
