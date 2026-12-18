// Package payout groups matured ledger entries into payouts (credit notes, "Gutschriften")
// and exports them for the manual bank transfer.
package payout

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/jenslaufer/affiliate/backend/internal/money"
	"github.com/jenslaufer/affiliate/backend/internal/store"
)

var (
	// ErrInvalidPeriod means the period is not YYYY-MM or starts after now.
	ErrInvalidPeriod = errors.New("invalid payout period")
	// ErrAlreadyPaid means the payout was marked paid before.
	ErrAlreadyPaid = errors.New("payout already paid")
)

// Skip reasons, checked in this order.
const (
	ReasonNotPositive    = "not_positive"
	ReasonBelowMinimum   = "below_minimum"
	ReasonMissingPayout  = "missing_payout_details"
	ReasonMissingBilling = "missing_billing_details"
	ReasonMissingTaxRate = "missing_tax_rate"
	ReasonAlreadyPaidOut = "already_paid_out_for_period"
)

// Issuer is the snapshot of the issuing entity. JSON names follow the API's IssuerInput.
type Issuer struct {
	LegalName        string `json:"legal_name"`
	AddressLine1     string `json:"address_line1"`
	AddressLine2     string `json:"address_line2,omitempty"`
	PostalCode       string `json:"postal_code"`
	City             string `json:"city"`
	Country          string `json:"country"`
	VATID            string `json:"vat_id,omitempty"`
	TaxNumber        string `json:"tax_number,omitempty"`
	CreditNotePrefix string `json:"credit_note_prefix"`
}

// Billing is the snapshot of the partner's billing details. JSON names follow the API's BillingDetails.
type Billing struct {
	LegalName     string `json:"legal_name"`
	AddressLine1  string `json:"address_line1"`
	AddressLine2  string `json:"address_line2,omitempty"`
	PostalCode    string `json:"postal_code"`
	City          string `json:"city"`
	Country       string `json:"country"`
	VATID         string `json:"vat_id,omitempty"`
	TaxNumber     string `json:"tax_number,omitempty"`
	SmallBusiness bool   `json:"small_business"`
}

// Bank is the snapshot of the partner's payout details plus the partner's public ref.
type Bank struct {
	PartnerRef    string `json:"partner_ref"`
	AccountHolder string `json:"account_holder"`
	IBAN          string `json:"iban"`
	BIC           string `json:"bic,omitempty"`
}

// Payout is one credit note: the matured entries of a partner, issuer and currency in a period.
// Amounts are minor units of Currency.
type Payout struct {
	ID, PartnerID, IssuerID, Currency, Period, CreditNoteNumber, TaxNote string
	Net, VATAmount, Gross                                                int64
	VATRateBP, EntriesCount                                              int
	Issuer                                                               Issuer
	Billing                                                              Billing
	Bank                                                                 Bank
	CreatedAt                                                            time.Time
	PaidAt                                                               *time.Time
}

// Skip is a balance the run did not pay out, and why.
type Skip struct {
	PartnerID, IssuerID, Currency string
	Amount                        int64
	Reason                        string
}

// Result lists the payouts a run created (or, in a dry run, would create) and the skipped balances.
type Result struct {
	Created []Payout
	Skipped []Skip
}

var periodRE = regexp.MustCompile(`^\d{4}-(0[1-9]|1[0-2])$`)

// ValidPeriod reports whether period has the form YYYY-MM.
func ValidPeriod(period string) bool { return periodRE.MatchString(period) }

// group is the unpaid, unblocked, matured balance of one partner, issuer and currency.
type group struct {
	partnerID, issuerID, currency string
	sum                           int64
	count                         int
}

// Run pays out one program's period (YYYY-MM, UTC) in one transaction. Per partner, issuer and
// currency it sums the unblocked, not yet paid out entries with hold_until <= min(period end,
// now). A balance that passes every check becomes a payout with the issuer's next credit-note
// number; the others are skipped with a reason and carry over. A dry run writes nothing and
// leaves ID and number empty. An empty programID pays out every program (not used in production).
func Run(ctx context.Context, db *sql.DB, programID, period string, minimum int64, dryRun bool, now time.Time) (Result, error) {
	if !ValidPeriod(period) {
		return Result{}, ErrInvalidPeriod
	}
	start, err := time.Parse("2006-01", period)
	if err != nil || start.After(now) {
		return Result{}, ErrInvalidPeriod
	}
	cutoff := start.AddDate(0, 1, 0)
	if now.Before(cutoff) {
		cutoff = now
	}
	res := Result{Created: []Payout{}, Skipped: []Skip{}}
	err = store.InTx(ctx, db, func(tx *sql.Tx) error {
		groups, err := matured(ctx, tx, programID, store.FormatTime(cutoff))
		if err != nil {
			return err
		}
		for _, g := range groups {
			p, reason, err := build(ctx, tx, g, period, minimum, now)
			if err != nil {
				return err
			}
			if reason != "" {
				res.Skipped = append(res.Skipped, Skip{PartnerID: g.partnerID, IssuerID: g.issuerID, Currency: g.currency,
					Amount: g.sum, Reason: reason})
				continue
			}
			if !dryRun {
				if err := create(ctx, tx, &p, g, store.FormatTime(cutoff)); err != nil {
					return err
				}
			}
			res.Created = append(res.Created, p)
		}
		return nil
	})
	return res, err
}

func matured(ctx context.Context, q store.Q, programID, cutoff string) ([]group, error) {
	rows, err := q.QueryContext(ctx, `SELECT le.partner_id, le.issuer_id, le.currency, SUM(le.amount), COUNT(*)
		FROM ledger_entries le JOIN partners pt ON pt.id = le.partner_id
		WHERE (? = '' OR pt.program_id = ?) AND le.payout_id IS NULL AND le.blocked = 0 AND le.hold_until <= ?
		GROUP BY le.partner_id, le.issuer_id, le.currency ORDER BY le.partner_id, le.issuer_id, le.currency`,
		programID, programID, cutoff)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []group
	for rows.Next() {
		var g group
		if err := rows.Scan(&g.partnerID, &g.issuerID, &g.currency, &g.sum, &g.count); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// build checks a balance and returns its would-be payout, or the skip reason.
func build(ctx context.Context, q store.Q, g group, period string, minimum int64, now time.Time) (Payout, string, error) {
	if g.sum <= 0 {
		return Payout{}, ReasonNotPositive, nil
	}
	if g.sum < minimum {
		return Payout{}, ReasonBelowMinimum, nil
	}
	pt, err := store.PartnerByID(ctx, q, g.partnerID)
	if err != nil {
		return Payout{}, "", err
	}
	switch {
	case pt.AccountHolder == "" || pt.IBAN == "":
		return Payout{}, ReasonMissingPayout, nil
	case pt.LegalName == "" || pt.AddressLine1 == "" || pt.PostalCode == "" || pt.City == "" || pt.Country == "":
		return Payout{}, ReasonMissingBilling, nil
	case pt.VATRateBP == nil:
		return Payout{}, ReasonMissingTaxRate, nil
	}
	var n int
	if err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM payouts WHERE partner_id = ? AND issuer_id = ? AND currency = ?
		AND period = ?`, g.partnerID, g.issuerID, g.currency, period).Scan(&n); err != nil {
		return Payout{}, "", err
	}
	if n > 0 {
		return Payout{}, ReasonAlreadyPaidOut, nil
	}
	iss, err := store.Issuer(ctx, q, g.issuerID)
	if err != nil {
		return Payout{}, "", err
	}
	vat := money.Percent(g.sum, *pt.VATRateBP)
	return Payout{PartnerID: g.partnerID, IssuerID: g.issuerID, Currency: g.currency, Period: period, TaxNote: pt.TaxNote,
		Net: g.sum, VATRateBP: *pt.VATRateBP, VATAmount: vat, Gross: g.sum + vat, EntriesCount: g.count, CreatedAt: now,
		Issuer: Issuer{LegalName: iss.LegalName, AddressLine1: iss.AddressLine1, AddressLine2: deref(iss.AddressLine2),
			PostalCode: iss.PostalCode, City: iss.City, Country: iss.Country, VATID: deref(iss.VATID),
			TaxNumber: deref(iss.TaxNumber), CreditNotePrefix: iss.CreditNotePrefix},
		Billing: Billing{LegalName: pt.LegalName, AddressLine1: pt.AddressLine1, AddressLine2: pt.AddressLine2,
			PostalCode: pt.PostalCode, City: pt.City, Country: pt.Country, VATID: pt.VATID, TaxNumber: pt.TaxNumber,
			SmallBusiness: pt.SmallBusiness},
		Bank: Bank{PartnerRef: pt.Ref, AccountHolder: pt.AccountHolder, IBAN: pt.IBAN, BIC: pt.BIC},
	}, "", nil
}

// create numbers and stores p and links the entries of its group.
func create(ctx context.Context, tx *sql.Tx, p *Payout, g group, cutoff string) error {
	var counter int
	if err := tx.QueryRowContext(ctx, `UPDATE issuers SET credit_note_counter = credit_note_counter + 1 WHERE id = ?
		RETURNING credit_note_counter`, p.IssuerID).Scan(&counter); err != nil {
		return err
	}
	p.ID = store.NewID()
	p.CreditNoteNumber = p.Issuer.CreditNotePrefix + fmt.Sprintf("%05d", counter)
	iss, err1 := json.Marshal(p.Issuer)
	bill, err2 := json.Marshal(p.Billing)
	bank, err3 := json.Marshal(p.Bank)
	if err := errors.Join(err1, err2, err3); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO payouts (id, partner_id, issuer_id, currency, period, credit_note_number,
		net, vat_rate_bp, vat_amount, gross, tax_note, issuer_snapshot, billing_snapshot, payout_snapshot, entries_count,
		created_at) VALUES (?,?,?,?,?,?,?,?,?,?,NULLIF(?, ''),?,?,?,?,?)`,
		p.ID, p.PartnerID, p.IssuerID, p.Currency, p.Period, p.CreditNoteNumber, p.Net, p.VATRateBP, p.VATAmount, p.Gross,
		p.TaxNote, string(iss), string(bill), string(bank), p.EntriesCount, store.FormatTime(p.CreatedAt)); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `UPDATE ledger_entries SET payout_id = ? WHERE partner_id = ? AND issuer_id = ?
		AND currency = ? AND payout_id IS NULL AND blocked = 0 AND hold_until <= ?`,
		p.ID, g.partnerID, g.issuerID, g.currency, cutoff)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != int64(g.count) {
		return fmt.Errorf("payout %s linked %d entries, want %d", p.ID, n, g.count)
	}
	return nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

const cols = `id, partner_id, issuer_id, currency, period, credit_note_number, net, vat_rate_bp, vat_amount, gross,
	COALESCE(tax_note, ''), issuer_snapshot, billing_snapshot, payout_snapshot, entries_count, created_at, paid_at`

func scan(sc interface{ Scan(...any) error }) (Payout, error) {
	var p Payout
	var iss, bill, bank, created string
	var paid sql.NullString
	if err := sc.Scan(&p.ID, &p.PartnerID, &p.IssuerID, &p.Currency, &p.Period, &p.CreditNoteNumber, &p.Net, &p.VATRateBP,
		&p.VATAmount, &p.Gross, &p.TaxNote, &iss, &bill, &bank, &p.EntriesCount, &created, &paid); err != nil {
		return p, err
	}
	if err := errors.Join(json.Unmarshal([]byte(iss), &p.Issuer), json.Unmarshal([]byte(bill), &p.Billing),
		json.Unmarshal([]byte(bank), &p.Bank)); err != nil {
		return p, err
	}
	var err error
	if p.CreatedAt, err = store.ParseTime(created); err != nil {
		return p, err
	}
	if paid.Valid {
		t, err := store.ParseTime(paid.String)
		if err != nil {
			return p, err
		}
		p.PaidAt = &t
	}
	return p, nil
}

// Get returns the payout with id, or store.ErrNotFound.
func Get(ctx context.Context, q store.Q, id string) (Payout, error) {
	p, err := scan(q.QueryRowContext(ctx, `SELECT `+cols+` FROM payouts WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return p, store.ErrNotFound
	}
	return p, err
}

// Filter narrows List. Empty fields match all; UnpaidOnly drops payouts marked paid.
// ProgramID limits to payouts of partners in that program (the admin program switcher).
type Filter struct {
	PartnerID, IssuerID, Period, ProgramID string
	UnpaidOnly                             bool
}

// List returns up to limit payouts (-1: all), newest first, with ID below before when set.
func List(ctx context.Context, q store.Q, f Filter, before string, limit int) ([]Payout, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+cols+` FROM payouts WHERE (? = '' OR partner_id = ?)
		AND (? = '' OR issuer_id = ?) AND (? = '' OR period = ?) AND (? = 0 OR paid_at IS NULL) AND (? = '' OR id < ?)
		AND (? = '' OR EXISTS (SELECT 1 FROM partners pt WHERE pt.id = payouts.partner_id AND pt.program_id = ?))
		ORDER BY id DESC LIMIT ?`,
		f.PartnerID, f.PartnerID, f.IssuerID, f.IssuerID, f.Period, f.Period, f.UnpaidOnly, before, before,
		f.ProgramID, f.ProgramID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Payout
	for rows.Next() {
		p, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// MarkPaid sets paid_at of payout id to now and returns the payout. ErrAlreadyPaid when it
// was paid before, store.ErrNotFound when missing. Its entries then derive status paid.
func MarkPaid(ctx context.Context, q store.Q, id string, now time.Time) (Payout, error) {
	res, err := q.ExecContext(ctx, `UPDATE payouts SET paid_at = ? WHERE id = ? AND paid_at IS NULL`, store.FormatTime(now), id)
	if err != nil {
		return Payout{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		if _, err := Get(ctx, q, id); err != nil {
			return Payout{}, err
		}
		return Payout{}, ErrAlreadyPaid
	}
	return Get(ctx, q, id)
}
