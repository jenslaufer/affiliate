package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/jenslaufer/affiliate/backend/internal/commission"
	"github.com/jenslaufer/affiliate/backend/internal/money"
)

// Partner statuses.
const (
	StatusNone      = "none"
	StatusApplied   = "applied"
	StatusActive    = "active"
	StatusSuspended = "suspended"
	StatusRejected  = "rejected"
)

// ErrInvalidStatus is returned when a partner is not in the status a transition needs.
var ErrInvalidStatus = errors.New("invalid partner status")

// ErrNotBlocked means the referral to unblock is not blocked.
var ErrNotBlocked = errors.New("referral is not blocked")

// Partner is an affiliate. It belongs to one program. Optional text columns are "" when NULL.
type Partner struct {
	ID, ProgramID, Sub, Email, Ref, Status, SuspendMode string
	TermsVersion, ApplicationNote                       string
	TermsAcceptedAt                                     *time.Time
	// Payout details.
	AccountHolder, IBAN, BIC string
	// Billing details.
	LegalName, AddressLine1, AddressLine2, PostalCode, City, Country, VATID, TaxNumber string
	SmallBusiness                                                                      bool
	// Set by the admin.
	VATRateBP *int
	TaxNote   string
	CreatedAt time.Time
}

// PartnerRateRecord is a per-partner override of the commission rule of one product.
type PartnerRateRecord struct {
	ProductID string
	commission.Rule
}

const partnerCols = `id, program_id, sub, email, COALESCE(ref,''), status, COALESCE(suspend_mode,''),
	COALESCE(terms_version,''), terms_accepted_at, COALESCE(application_note,''), COALESCE(account_holder,''),
	COALESCE(iban,''), COALESCE(bic,''), COALESCE(legal_name,''), COALESCE(address_line1,''),
	COALESCE(address_line2,''), COALESCE(postal_code,''), COALESCE(city,''), COALESCE(country,''),
	COALESCE(vat_id,''), COALESCE(tax_number,''), small_business, vat_rate_bp, COALESCE(tax_note,''), created_at`

func scanPartner(sc interface{ Scan(...any) error }) (Partner, error) {
	var p Partner
	var accepted, created sql.NullString
	var vat sql.NullInt64
	err := sc.Scan(&p.ID, &p.ProgramID, &p.Sub, &p.Email, &p.Ref, &p.Status, &p.SuspendMode, &p.TermsVersion, &accepted,
		&p.ApplicationNote, &p.AccountHolder, &p.IBAN, &p.BIC, &p.LegalName, &p.AddressLine1, &p.AddressLine2,
		&p.PostalCode, &p.City, &p.Country, &p.VATID, &p.TaxNumber, &p.SmallBusiness, &vat, &p.TaxNote, &created)
	if err != nil {
		return p, err
	}
	if vat.Valid {
		v := int(vat.Int64)
		p.VATRateBP = &v
	}
	if accepted.Valid {
		t, err := ParseTime(accepted.String)
		if err != nil {
			return p, err
		}
		p.TermsAcceptedAt = &t
	}
	p.CreatedAt, err = ParseTime(created.String)
	return p, err
}

func queryPartner(ctx context.Context, q Q, where string, args ...any) (Partner, error) {
	p, err := scanPartner(q.QueryRowContext(ctx, `SELECT `+partnerCols+` FROM partners WHERE `+where, args...))
	return p, notFound(err)
}

// PartnerByID returns the partner with id, or ErrNotFound. IDs are globally unique, so this
// is not program-scoped; callers that serve a host must check ProgramID themselves.
func PartnerByID(ctx context.Context, q Q, id string) (Partner, error) {
	return queryPartner(ctx, q, `id = ?`, id)
}

// PartnerBySub returns the program's partner for a Launch Kit subject, or ErrNotFound.
func PartnerBySub(ctx context.Context, q Q, programID, sub string) (Partner, error) {
	return queryPartner(ctx, q, `program_id = ? AND sub = ?`, programID, sub)
}

// PartnerByRef returns the program's partner with the public ref, or ErrNotFound. A ref of
// another program's partner is not found, so a cross-program link resolves to nothing.
func PartnerByRef(ctx context.Context, q Q, programID, ref string) (Partner, error) {
	return queryPartner(ctx, q, `program_id = ? AND ref = ?`, programID, ref)
}

// EnsurePartner returns the program's partner for sub, creating it with status none on the
// first call. It copies a changed email from the token. Concurrent first calls create one row.
// The same person in two programs gets two partner records (unique on program_id, sub).
func EnsurePartner(ctx context.Context, q Q, programID, sub, email string, now time.Time) (Partner, error) {
	if _, err := q.ExecContext(ctx, `INSERT INTO partners (id, program_id, sub, email, created_at) VALUES (?,?,?,?,?)
		ON CONFLICT(program_id, sub) DO NOTHING`, NewID(), programID, sub, email, FormatTime(now)); err != nil {
		return Partner{}, err
	}
	if _, err := q.ExecContext(ctx, `UPDATE partners SET email = ? WHERE program_id = ? AND sub = ? AND email <> ?`,
		email, programID, sub, email); err != nil {
		return Partner{}, err
	}
	return PartnerBySub(ctx, q, programID, sub)
}

// ListPartners returns up to limit partners, newest (highest ID) first, with ID below
// before when set, filtered by status when set. A non-empty programID limits to that program.
func ListPartners(ctx context.Context, q Q, programID, status, before string, limit int) ([]Partner, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+partnerCols+` FROM partners
		WHERE (? = '' OR program_id = ?) AND (? = '' OR status = ?) AND (? = '' OR id < ?) ORDER BY id DESC LIMIT ?`,
		programID, programID, status, status, before, before, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Partner
	for rows.Next() {
		p, err := scanPartner(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// Apply moves a partner from none to applied. ErrInvalidStatus when it is not none;
// IsUnique(err) means the ref is taken.
func Apply(ctx context.Context, q Q, id, ref, termsVersion, note string, now time.Time) error {
	res, err := q.ExecContext(ctx, `UPDATE partners SET status = 'applied', ref = ?, terms_version = ?,
		terms_accepted_at = ?, application_note = NULLIF(?, '') WHERE id = ? AND status = 'none'`,
		ref, termsVersion, FormatTime(now), note, id)
	return affectOrStatus(res, err)
}

// Transition moves a partner from one status to another and sets suspend_mode ("" clears it).
// ErrInvalidStatus when the partner is not in status from.
func Transition(ctx context.Context, q Q, id, from, to, suspendMode string) error {
	res, err := q.ExecContext(ctx, `UPDATE partners SET status = ?, suspend_mode = NULLIF(?, '') WHERE id = ? AND status = ?`,
		to, suspendMode, id, from)
	return affectOrStatus(res, err)
}

func affectOrStatus(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrInvalidStatus
	}
	return nil
}

// SetPayoutDetails stores the payout data of a partner. ErrNotFound when missing.
func SetPayoutDetails(ctx context.Context, q Q, id, holder, iban, bic string) error {
	res, err := q.ExecContext(ctx, `UPDATE partners SET account_holder = ?, iban = ?, bic = NULLIF(?, '') WHERE id = ?`,
		holder, iban, bic, id)
	return mustAffect(res, err)
}

// SetBillingDetails stores the billing data of a partner. ErrNotFound when missing.
func SetBillingDetails(ctx context.Context, q Q, p Partner) error {
	res, err := q.ExecContext(ctx, `UPDATE partners SET legal_name = ?, address_line1 = ?, address_line2 = NULLIF(?, ''),
		postal_code = ?, city = ?, country = ?, vat_id = NULLIF(?, ''), tax_number = NULLIF(?, ''), small_business = ?
		WHERE id = ?`, p.LegalName, p.AddressLine1, p.AddressLine2, p.PostalCode, p.City, p.Country, p.VATID,
		p.TaxNumber, p.SmallBusiness, p.ID)
	return mustAffect(res, err)
}

// SetTax stores the VAT rate and note the admin set. ErrNotFound when missing.
func SetTax(ctx context.Context, q Q, id string, vatRateBP int, note string) error {
	res, err := q.ExecContext(ctx, `UPDATE partners SET vat_rate_bp = ?, tax_note = NULLIF(?, '') WHERE id = ?`,
		vatRateBP, note, id)
	return mustAffect(res, err)
}

// PartnerRates returns the rate overrides of a partner, ordered by product.
func PartnerRates(ctx context.Context, q Q, partnerID string) ([]PartnerRateRecord, error) {
	rows, err := q.QueryContext(ctx, `SELECT product_id, kind, value_bp, value_amount, value_currency, recurring, cap_months
		FROM partner_rates WHERE partner_id = ? ORDER BY product_id`, partnerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PartnerRateRecord
	for rows.Next() {
		var r PartnerRateRecord
		var bp, amount, capMonths sql.NullInt64
		var cur sql.NullString
		if err := rows.Scan(&r.ProductID, &r.Kind, &bp, &amount, &cur, &r.Recurring, &capMonths); err != nil {
			return nil, err
		}
		r.ValueBP = int(bp.Int64)
		r.Value = money.Money{Amount: amount.Int64, Currency: cur.String}
		if capMonths.Valid {
			c := int(capMonths.Int64)
			r.CapMonths = &c
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// PartnerRate returns the override of a partner for a product, or nil when there is none.
func PartnerRate(ctx context.Context, q Q, partnerID, productID string) (*commission.Rule, error) {
	rates, err := PartnerRates(ctx, q, partnerID)
	if err != nil {
		return nil, err
	}
	for _, r := range rates {
		if r.ProductID == productID {
			return &r.Rule, nil
		}
	}
	return nil, nil
}

// SetPartnerRate stores or replaces the override of a partner for a product.
func SetPartnerRate(ctx context.Context, q Q, partnerID, productID string, r commission.Rule) error {
	var bp, amount any
	var cur *string
	if r.Kind == commission.KindPercent {
		bp = r.ValueBP
	} else {
		amount, cur = r.Value.Amount, &r.Value.Currency
	}
	_, err := q.ExecContext(ctx, `INSERT INTO partner_rates (partner_id, product_id, kind, value_bp, value_amount,
		value_currency, recurring, cap_months) VALUES (?,?,?,?,?,?,?,?)
		ON CONFLICT(partner_id, product_id) DO UPDATE SET kind = excluded.kind, value_bp = excluded.value_bp,
		value_amount = excluded.value_amount, value_currency = excluded.value_currency,
		recurring = excluded.recurring, cap_months = excluded.cap_months`,
		partnerID, productID, r.Kind, bp, amount, cur, r.Recurring, r.CapMonths)
	return err
}

// DeletePartnerRate removes the override of a partner for a product. A missing override is not an error.
func DeletePartnerRate(ctx context.Context, q Q, partnerID, productID string) error {
	_, err := q.ExecContext(ctx, `DELETE FROM partner_rates WHERE partner_id = ? AND product_id = ?`, partnerID, productID)
	return err
}
