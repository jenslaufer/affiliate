package store

import (
	"context"
	"time"

	"github.com/jenslaufer/affiliate/backend/internal/money"
)

// Ledger entry kinds.
const (
	KindCommission = "commission"
	KindReversal   = "reversal"
	KindAdjustment = "adjustment"
)

// Entry is an append-only ledger row. Empty ID strings are stored as NULL.
type Entry struct {
	ID, PartnerID, ProductID, IssuerID, ReferralID, Kind string
	Amount                                               money.Money // signed
	BaseAmount                                           *int64
	InvoiceID, ChargeID, PaymentIntentID, DisputeID      string
	StripeEventID, Note                                  string
	EarnedAt, HoldUntil, CreatedAt                       time.Time
	Blocked                                              bool
}

// InsertEntry stores e under a new ID, which it sets on e. IsUnique(err) means the
// invoice already has a commission.
func InsertEntry(ctx context.Context, q Q, e *Entry) error {
	e.ID = NewID()
	_, err := q.ExecContext(ctx, `INSERT INTO ledger_entries (id, partner_id, product_id, issuer_id, referral_id, kind,
		amount, currency, base_amount, invoice_id, charge_id, payment_intent_id, dispute_id, stripe_event_id,
		earned_at, hold_until, blocked, note, created_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		e.ID, e.PartnerID, e.ProductID, e.IssuerID, nullIfEmpty(e.ReferralID), e.Kind, e.Amount.Amount, e.Amount.Currency,
		e.BaseAmount, nullIfEmpty(e.InvoiceID), nullIfEmpty(e.ChargeID), nullIfEmpty(e.PaymentIntentID),
		nullIfEmpty(e.DisputeID), nullIfEmpty(e.StripeEventID), FormatTime(e.EarnedAt), FormatTime(e.HoldUntil),
		e.Blocked, nullIfEmpty(e.Note), FormatTime(e.CreatedAt))
	return err
}

// CommissionBooked reports whether the invoice already has a commission entry.
func CommissionBooked(ctx context.Context, q Q, invoiceID string) (bool, error) {
	var n int
	err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM ledger_entries WHERE invoice_id = ? AND kind = 'commission'`,
		invoiceID).Scan(&n)
	return n > 0, err
}

// Miss is a paid invoice whose attribution signal could not be booked.
type Miss struct {
	ProductID, InvoiceID, Reason string
	Amount                       money.Money
}

// InsertMiss records m once per invoice; a second miss for the same invoice is ignored.
func InsertMiss(ctx context.Context, q Q, m Miss, now time.Time) error {
	_, err := q.ExecContext(ctx, `INSERT INTO attribution_misses (id, product_id, invoice_id, reason, amount, currency,
		created_at) VALUES (?,?,?,?,?,?,?) ON CONFLICT(invoice_id) DO NOTHING`,
		NewID(), m.ProductID, m.InvoiceID, m.Reason, m.Amount.Amount, m.Amount.Currency, FormatTime(now))
	return err
}

// EntriesByCharge returns the entries of a Stripe charge in insertion order, without
// times, base amount and note. Only entries whose referral was bound on the given Stripe
// account count: a signed event of one account must not touch another account's commissions.
// The referral keeps the account of the charge even if the product later moves to another one.
func EntriesByCharge(ctx context.Context, q Q, account, chargeID string) ([]Entry, error) {
	rows, err := q.QueryContext(ctx, `SELECT l.id, l.partner_id, l.product_id, l.issuer_id, COALESCE(l.referral_id, ''),
		l.kind, l.amount, l.currency, COALESCE(l.invoice_id, ''), COALESCE(l.payment_intent_id, ''),
		COALESCE(l.dispute_id, ''), l.blocked
		FROM ledger_entries l JOIN referrals r ON r.id = l.referral_id
		WHERE l.charge_id = ? AND r.stripe_account = ? ORDER BY l.rowid`, chargeID, account)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Entry
	for rows.Next() {
		e := Entry{ChargeID: chargeID}
		if err := rows.Scan(&e.ID, &e.PartnerID, &e.ProductID, &e.IssuerID, &e.ReferralID, &e.Kind, &e.Amount.Amount,
			&e.Amount.Currency, &e.InvoiceID, &e.PaymentIntentID, &e.DisputeID, &e.Blocked); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
