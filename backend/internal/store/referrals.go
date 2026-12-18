package store

import (
	"context"
	"database/sql"
	"time"

	"github.com/jenslaufer/affiliate/backend/internal/commission"
	"github.com/jenslaufer/affiliate/backend/internal/money"
)

// Referral binds a Stripe customer of a product to a partner, with the rule in force at
// binding. PartnerID "" means the first payment had no attribution: the customer is never
// bound. Rule nil means no rule applied at binding, so nothing is booked.
type Referral struct {
	ID, PartnerID, ProductID, Account, Customer, Source, ClickID, BindingInvoiceID string
	BoundAt                                                                        time.Time
	Rule                                                                           *commission.Rule
	Blocked                                                                        bool
	BlockedReason                                                                  string
}

// ReferralFor returns the referral of a customer for a product on account, or nil when there is none.
func ReferralFor(ctx context.Context, q Q, account, customer, productID string) (*Referral, error) {
	var r Referral
	var boundAt string
	var kind, cur sql.NullString
	var bp, amount, recurring, capMonths sql.NullInt64
	err := q.QueryRowContext(ctx, `SELECT id, COALESCE(partner_id,''), product_id, stripe_account, stripe_customer,
		COALESCE(source,''), COALESCE(click_id,''), bound_at, COALESCE(binding_invoice_id,''), rule_kind, rule_value_bp,
		rule_value_amount, rule_value_currency, rule_recurring, rule_cap_months, blocked, COALESCE(blocked_reason,'')
		FROM referrals WHERE stripe_account = ? AND stripe_customer = ? AND product_id = ?`, account, customer, productID).
		Scan(&r.ID, &r.PartnerID, &r.ProductID, &r.Account, &r.Customer, &r.Source, &r.ClickID, &boundAt,
			&r.BindingInvoiceID, &kind, &bp, &amount, &cur, &recurring, &capMonths, &r.Blocked, &r.BlockedReason)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if r.BoundAt, err = ParseTime(boundAt); err != nil {
		return nil, err
	}
	if kind.Valid {
		r.Rule = &commission.Rule{Kind: kind.String, ValueBP: int(bp.Int64),
			Value: money.Money{Amount: amount.Int64, Currency: cur.String}, Recurring: recurring.Int64 == 1}
		if capMonths.Valid {
			c := int(capMonths.Int64)
			r.Rule.CapMonths = &c
		}
	}
	return &r, nil
}

// InsertReferral stores r under a new ID, which it sets on r. IsUnique(err) means the
// customer already has a referral for the product.
func InsertReferral(ctx context.Context, q Q, r *Referral) error {
	r.ID = NewID()
	var kind, bp, amount, cur, recurring, capMonths any
	if rule := r.Rule; rule != nil {
		kind, recurring, capMonths = rule.Kind, rule.Recurring, rule.CapMonths
		if rule.Kind == commission.KindPercent {
			bp = rule.ValueBP
		} else {
			amount, cur = rule.Value.Amount, rule.Value.Currency
		}
	}
	_, err := q.ExecContext(ctx, `INSERT INTO referrals (id, partner_id, product_id, stripe_account, stripe_customer,
		source, click_id, bound_at, binding_invoice_id, rule_kind, rule_value_bp, rule_value_amount, rule_value_currency,
		rule_recurring, rule_cap_months, blocked, blocked_reason) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		r.ID, nullIfEmpty(r.PartnerID), r.ProductID, r.Account, r.Customer, nullIfEmpty(r.Source), nullIfEmpty(r.ClickID),
		FormatTime(r.BoundAt), nullIfEmpty(r.BindingInvoiceID), kind, bp, amount, cur, recurring, capMonths,
		r.Blocked, nullIfEmpty(r.BlockedReason))
	return err
}

// ReferralRecord is a referral as the admin lists it.
type ReferralRecord struct {
	ID, PartnerID, ProductID, Account, Customer, Source, BlockedReason string
	BoundAt                                                            time.Time
}

const referralCols = `id, partner_id, product_id, stripe_account, stripe_customer, COALESCE(source,''), bound_at,
	COALESCE(blocked_reason,'')`

type rowScanner interface{ Scan(...any) error }

func scanReferralRecord(r rowScanner) (ReferralRecord, error) {
	var x ReferralRecord
	var boundAt string
	if err := r.Scan(&x.ID, &x.PartnerID, &x.ProductID, &x.Account, &x.Customer, &x.Source, &boundAt, &x.BlockedReason); err != nil {
		return x, err
	}
	var err error
	x.BoundAt, err = ParseTime(boundAt)
	return x, err
}

// ListReferrals returns up to limit attributed referrals, newest (highest ID) first, with
// ID below before when set. blocked nil lists all, otherwise only blocked or unblocked ones.
func ListReferrals(ctx context.Context, q Q, blocked *bool, before string, limit int) ([]ReferralRecord, error) {
	filter := -1
	if blocked != nil && *blocked {
		filter = 1
	} else if blocked != nil {
		filter = 0
	}
	rows, err := q.QueryContext(ctx, `SELECT `+referralCols+` FROM referrals
		WHERE partner_id IS NOT NULL AND (? = -1 OR blocked = ?) AND (? = '' OR id < ?) ORDER BY id DESC LIMIT ?`,
		filter, filter, before, before, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ReferralRecord
	for rows.Next() {
		x, err := scanReferralRecord(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// ReferralRecordByID returns the attributed referral with id, or ErrNotFound.
func ReferralRecordByID(ctx context.Context, q Q, id string) (ReferralRecord, error) {
	x, err := scanReferralRecord(q.QueryRowContext(ctx, `SELECT `+referralCols+` FROM referrals
		WHERE id = ? AND partner_id IS NOT NULL`, id))
	if err == sql.ErrNoRows {
		return x, ErrNotFound
	}
	return x, err
}

// UnblockReferral clears the block of a referral and releases its ledger entries. It
// returns ErrNotBlocked when the referral is not blocked and ErrNotFound when it does not exist.
func UnblockReferral(ctx context.Context, q Q, id string) error {
	res, err := q.ExecContext(ctx, `UPDATE referrals SET blocked = 0, blocked_reason = NULL WHERE id = ? AND blocked = 1`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		if _, err := ReferralRecordByID(ctx, q, id); err != nil {
			return err
		}
		return ErrNotBlocked
	}
	_, err = q.ExecContext(ctx, `UPDATE ledger_entries SET blocked = 0 WHERE referral_id = ?`, id)
	return err
}
