package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jenslaufer/affiliate/backend/internal/commission"
	"github.com/jenslaufer/affiliate/backend/internal/money"
)

// IsUnique reports whether err is a violated UNIQUE constraint.
func IsUnique(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}

// IsAppKeyTaken reports whether err is a second active product with the same Stripe account and app key.
func IsAppKeyTaken(err error) bool {
	return IsUnique(err) && strings.Contains(err.Error(), "products.app_key")
}

// IssuerRecord is a legal entity that issues credit notes.
type IssuerRecord struct {
	ID, LegalName, AddressLine1, PostalCode, City, Country, CreditNotePrefix string
	AddressLine2, VATID, TaxNumber                                           *string
}

// Product is a sellable product of one Stripe account. It belongs to one program.
type Product struct {
	ID, ProgramID, Slug, Name, IssuerID, StripeAccount, AppKey, LandingURL string
	PriceIDs, AllowedOrigins                                               []string
	StripeCouponID                                                         *string
	CookieDays, HoldDays                                                   int
	Active                                                                 bool
	// Partner page branding; nil or empty means none.
	PartnerHeadline, LogoURL, BrandColor *string
	PartnerPitch                         []string
}

// RuleRecord is a stored commission rule.
type RuleRecord struct {
	ID string
	commission.DatedRule
}

const issuerCols = `id, legal_name, address_line1, address_line2, postal_code, city, country, vat_id, tax_number, credit_note_prefix`

func scanIssuer(sc interface{ Scan(...any) error }) (IssuerRecord, error) {
	var i IssuerRecord
	err := sc.Scan(&i.ID, &i.LegalName, &i.AddressLine1, &i.AddressLine2, &i.PostalCode, &i.City, &i.Country,
		&i.VATID, &i.TaxNumber, &i.CreditNotePrefix)
	return i, err
}

// Issuer returns the issuer with id, or ErrNotFound.
func Issuer(ctx context.Context, q Q, id string) (IssuerRecord, error) {
	i, err := scanIssuer(q.QueryRowContext(ctx, `SELECT `+issuerCols+` FROM issuers WHERE id = ?`, id))
	return i, notFound(err)
}

// Issuers returns all issuers in creation order.
func Issuers(ctx context.Context, q Q) ([]IssuerRecord, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+issuerCols+` FROM issuers ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []IssuerRecord
	for rows.Next() {
		i, err := scanIssuer(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, rows.Err()
}

// InsertIssuer stores i under a new ID, which it sets on i.
func InsertIssuer(ctx context.Context, q Q, i *IssuerRecord, now time.Time) error {
	i.ID = NewID()
	_, err := q.ExecContext(ctx, `INSERT INTO issuers (`+issuerCols+`, created_at) VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
		i.ID, i.LegalName, i.AddressLine1, i.AddressLine2, i.PostalCode, i.City, i.Country, i.VATID, i.TaxNumber,
		i.CreditNotePrefix, FormatTime(now))
	return err
}

// UpdateIssuer replaces the data of issuer i.ID. The credit-note counter stays. ErrNotFound when missing.
func UpdateIssuer(ctx context.Context, q Q, i IssuerRecord) error {
	res, err := q.ExecContext(ctx, `UPDATE issuers SET legal_name=?, address_line1=?, address_line2=?, postal_code=?,
		city=?, country=?, vat_id=?, tax_number=?, credit_note_prefix=? WHERE id=?`,
		i.LegalName, i.AddressLine1, i.AddressLine2, i.PostalCode, i.City, i.Country, i.VATID, i.TaxNumber,
		i.CreditNotePrefix, i.ID)
	return mustAffect(res, err)
}

const productCols = `p.id, p.program_id, p.slug, p.name, p.issuer_id, p.stripe_account, p.app_key, p.price_ids,
	p.stripe_coupon_id, p.cookie_days, p.hold_days, p.allowed_origins, p.landing_url, p.active, p.partner_headline,
	p.partner_pitch, p.logo_url, p.brand_color`

func scanProduct(sc interface{ Scan(...any) error }) (Product, error) {
	var p Product
	var prices, origins, pitch string
	err := sc.Scan(&p.ID, &p.ProgramID, &p.Slug, &p.Name, &p.IssuerID, &p.StripeAccount, &p.AppKey, &prices, &p.StripeCouponID,
		&p.CookieDays, &p.HoldDays, &origins, &p.LandingURL, &p.Active, &p.PartnerHeadline, &pitch, &p.LogoURL, &p.BrandColor)
	if err != nil {
		return p, err
	}
	for _, f := range []struct {
		raw string
		dst *[]string
	}{{prices, &p.PriceIDs}, {origins, &p.AllowedOrigins}, {pitch, &p.PartnerPitch}} {
		if err := json.Unmarshal([]byte(f.raw), f.dst); err != nil {
			return p, err
		}
	}
	return p, nil
}

func queryProduct(ctx context.Context, q Q, where string, args ...any) (Product, error) {
	p, err := scanProduct(q.QueryRowContext(ctx, `SELECT `+productCols+` FROM products p WHERE `+where+` ORDER BY p.id LIMIT 1`, args...))
	return p, notFound(err)
}

// ProductByID returns the product with id, or ErrNotFound.
func ProductByID(ctx context.Context, q Q, id string) (Product, error) {
	return queryProduct(ctx, q, `p.id = ?`, id)
}

// ProductBySlug returns the product with slug, or ErrNotFound. A non-empty programID scopes the
// lookup to that program, so a product of another program is not found (host isolation).
func ProductBySlug(ctx context.Context, q Q, programID, slug string) (Product, error) {
	if programID == "" {
		return queryProduct(ctx, q, `p.slug = ?`, slug)
	}
	return queryProduct(ctx, q, `p.program_id = ? AND p.slug = ?`, programID, slug)
}

// ProductByAppKey returns the active product of a Stripe account whose app_key matches, or ErrNotFound.
func ProductByAppKey(ctx context.Context, q Q, account, appKey string) (Product, error) {
	return queryProduct(ctx, q, `p.active = 1 AND p.stripe_account = ? AND p.app_key = ?`, account, appKey)
}

// ProductByPriceID returns the active product of a Stripe account that lists priceID, or ErrNotFound.
func ProductByPriceID(ctx context.Context, q Q, account, priceID string) (Product, error) {
	return queryProduct(ctx, q, `p.active = 1 AND p.stripe_account = ?
		AND EXISTS (SELECT 1 FROM json_each(p.price_ids) j WHERE j.value = ?)`, account, priceID)
}

// Products returns all products in creation order; activeOnly drops inactive ones. A non-empty
// programID returns only that program's products.
func Products(ctx context.Context, q Q, programID string, activeOnly bool) ([]Product, error) {
	var conds []string
	var args []any
	if programID != "" {
		conds = append(conds, `p.program_id = ?`)
		args = append(args, programID)
	}
	if activeOnly {
		conds = append(conds, `p.active = 1`)
	}
	where := ""
	if len(conds) > 0 {
		where = ` WHERE ` + strings.Join(conds, ` AND `)
	}
	rows, err := q.QueryContext(ctx, `SELECT `+productCols+` FROM products p`+where+` ORDER BY p.id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Product
	for rows.Next() {
		p, err := scanProduct(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func jsonList(s []string) string {
	if s == nil {
		s = []string{}
	}
	b, _ := json.Marshal(s)
	return string(b)
}

// InsertProduct stores p under a new ID, which it sets on p. IsAppKeyTaken(err) means another
// active product has the app key; any other IsUnique(err) means the slug is taken.
func InsertProduct(ctx context.Context, q Q, p *Product, now time.Time) error {
	p.ID = NewID()
	_, err := q.ExecContext(ctx, `INSERT INTO products (id, program_id, slug, name, issuer_id, stripe_account, app_key,
		price_ids, stripe_coupon_id, cookie_days, hold_days, allowed_origins, landing_url, active, partner_headline,
		partner_pitch, logo_url, brand_color, created_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		p.ID, p.ProgramID, p.Slug, p.Name, p.IssuerID, p.StripeAccount, p.AppKey, jsonList(p.PriceIDs), p.StripeCouponID,
		p.CookieDays, p.HoldDays, jsonList(p.AllowedOrigins), p.LandingURL, p.Active, p.PartnerHeadline,
		jsonList(p.PartnerPitch), p.LogoURL, p.BrandColor, FormatTime(now))
	return err
}

// UpdateProduct replaces the data of product p.ID. ErrNotFound when missing; unique errors as in InsertProduct.
func UpdateProduct(ctx context.Context, q Q, p Product) error {
	res, err := q.ExecContext(ctx, `UPDATE products SET slug=?, name=?, issuer_id=?, stripe_account=?, app_key=?,
		price_ids=?, stripe_coupon_id=?, cookie_days=?, hold_days=?, allowed_origins=?, landing_url=?, active=?,
		partner_headline=?, partner_pitch=?, logo_url=?, brand_color=? WHERE id=?`,
		p.Slug, p.Name, p.IssuerID, p.StripeAccount, p.AppKey, jsonList(p.PriceIDs), p.StripeCouponID,
		p.CookieDays, p.HoldDays, jsonList(p.AllowedOrigins), p.LandingURL, p.Active, p.PartnerHeadline,
		jsonList(p.PartnerPitch), p.LogoURL, p.BrandColor, p.ID)
	return mustAffect(res, err)
}

// ListRules returns the rules of a product, newest valid_from first.
func ListRules(ctx context.Context, q Q, productID string) ([]RuleRecord, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, kind, value_bp, value_amount, value_currency, recurring, cap_months, valid_from
		FROM commission_rules WHERE product_id = ? ORDER BY valid_from DESC`, productID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []RuleRecord
	for rows.Next() {
		var r RuleRecord
		var bp, amount, capMonths sql.NullInt64
		var cur sql.NullString
		var validFrom string
		if err := rows.Scan(&r.ID, &r.Kind, &bp, &amount, &cur, &r.Recurring, &capMonths, &validFrom); err != nil {
			return nil, err
		}
		r.ValueBP = int(bp.Int64)
		r.Value = money.Money{Amount: amount.Int64, Currency: cur.String}
		if capMonths.Valid {
			c := int(capMonths.Int64)
			r.CapMonths = &c
		}
		if r.ValidFrom, err = ParseTime(validFrom); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// RulesForProduct returns the rules of a product, newest valid_from first.
func RulesForProduct(ctx context.Context, q Q, productID string) ([]commission.DatedRule, error) {
	recs, err := ListRules(ctx, q, productID)
	if err != nil {
		return nil, err
	}
	out := make([]commission.DatedRule, len(recs))
	for i, r := range recs {
		out[i] = r.DatedRule
	}
	return out, nil
}

// InsertRule appends a rule to a product. IsUnique(err) means the product has a rule with that valid_from.
func InsertRule(ctx context.Context, q Q, productID string, r commission.DatedRule, now time.Time) (RuleRecord, error) {
	rec := RuleRecord{ID: NewID(), DatedRule: r}
	var bp, amount any
	var cur *string
	if r.Kind == commission.KindPercent {
		bp = r.ValueBP
	} else {
		amount, cur = r.Value.Amount, &r.Value.Currency
	}
	_, err := q.ExecContext(ctx, `INSERT INTO commission_rules (id, product_id, kind, value_bp, value_amount, value_currency,
		recurring, cap_months, valid_from, created_at) VALUES (?,?,?,?,?,?,?,?,?,?)`,
		rec.ID, productID, r.Kind, bp, amount, cur, r.Recurring, r.CapMonths, FormatTime(r.ValidFrom), FormatTime(now))
	return rec, err
}

func notFound(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

func mustAffect(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
