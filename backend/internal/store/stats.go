package store

import (
	"context"
	"strings"
	"time"

	"github.com/jenslaufer/affiliate/backend/internal/money"
)

// StatusSQL derives the ledger status of a row of LedgerFrom. It mirrors commission.Status
// (blocked > paid > in_payout > payable > pending) and takes one bound parameter: now as
// FormatTime text. Times are fixed-layout text, so the string comparison is chronological.
// Pass now as the first argument of any query that uses it before its WHERE clause.
const StatusSQL = `CASE
	WHEN le.blocked = 1 THEN 'blocked'
	WHEN le.payout_id IS NOT NULL AND po.paid_at IS NOT NULL THEN 'paid'
	WHEN le.payout_id IS NOT NULL THEN 'in_payout'
	WHEN le.hold_until <= ? THEN 'payable'
	ELSE 'pending' END`

// LedgerFrom is the FROM clause that StatusSQL needs: ledger entries le and their payout po.
const LedgerFrom = `ledger_entries le LEFT JOIN payouts po ON po.id = le.payout_id`

// Totals are the sums per entry status for one currency, in minor units.
type Totals struct {
	Currency                                  string
	Pending, Payable, InPayout, Paid, Blocked int64
}

// TotalsFilter narrows StatusTotals. Empty IDs match all; From is inclusive and To
// exclusive, both on earned_at.
type TotalsFilter struct {
	PartnerID, ProductID string
	From, To             *time.Time
}

// StatusTotals sums the entries per currency and derived status at now, ordered by currency.
func StatusTotals(ctx context.Context, q Q, f TotalsFilter, now time.Time) ([]Totals, error) {
	where, args := []string{"1=1"}, []any{FormatTime(now)}
	if f.PartnerID != "" {
		where, args = append(where, "le.partner_id = ?"), append(args, f.PartnerID)
	}
	if f.ProductID != "" {
		where, args = append(where, "le.product_id = ?"), append(args, f.ProductID)
	}
	if f.From != nil {
		where, args = append(where, "le.earned_at >= ?"), append(args, FormatTime(*f.From))
	}
	if f.To != nil {
		where, args = append(where, "le.earned_at < ?"), append(args, FormatTime(*f.To))
	}
	rows, err := q.QueryContext(ctx, `SELECT currency, status, SUM(amount) FROM (
		SELECT le.currency, `+StatusSQL+` AS status, le.amount FROM `+LedgerFrom+` WHERE `+strings.Join(where, " AND ")+`)
		GROUP BY currency, status ORDER BY currency`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Totals
	for rows.Next() {
		var cur, status string
		var sum int64
		if err := rows.Scan(&cur, &status, &sum); err != nil {
			return nil, err
		}
		if len(out) == 0 || out[len(out)-1].Currency != cur {
			out = append(out, Totals{Currency: cur})
		}
		t := &out[len(out)-1]
		switch status {
		case "pending":
			t.Pending = sum
		case "payable":
			t.Payable = sum
		case "in_payout":
			t.InPayout = sum
		case "paid":
			t.Paid = sum
		case "blocked":
			t.Blocked = sum
		}
	}
	return out, rows.Err()
}

// EntryRecord is a ledger entry as listed, with its derived status.
type EntryRecord struct {
	Entry
	Status   string
	PayoutID string
}

const entryCols = `le.id, le.partner_id, le.product_id, le.kind, le.amount, le.currency, le.base_amount,
	COALESCE(le.invoice_id, ''), COALESCE(le.charge_id, ''), COALESCE(le.dispute_id, ''), le.earned_at, le.hold_until,
	COALESCE(le.payout_id, ''), COALESCE(le.note, ''), ` + StatusSQL

type entryScanner interface{ Scan(...any) error }

func scanEntryRecord(sc entryScanner) (EntryRecord, error) {
	var e EntryRecord
	var earned, hold string
	var base *int64
	if err := sc.Scan(&e.ID, &e.PartnerID, &e.ProductID, &e.Kind, &e.Amount.Amount, &e.Amount.Currency, &base,
		&e.InvoiceID, &e.ChargeID, &e.DisputeID, &earned, &hold, &e.PayoutID, &e.Note, &e.Status); err != nil {
		return e, err
	}
	e.BaseAmount = base
	var err error
	if e.EarnedAt, err = ParseTime(earned); err != nil {
		return e, err
	}
	e.HoldUntil, err = ParseTime(hold)
	return e, err
}

// EntryByID returns one entry with its status at now, or ErrNotFound.
func EntryByID(ctx context.Context, q Q, id string, now time.Time) (EntryRecord, error) {
	e, err := scanEntryRecord(q.QueryRowContext(ctx, `SELECT `+entryCols+` FROM `+LedgerFrom+` WHERE le.id = ?`,
		FormatTime(now), id))
	return e, notFound(err)
}

// ListEntries returns up to limit entries, newest (highest ID) first, with ID below before
// when set. Empty partner or product match all.
func ListEntries(ctx context.Context, q Q, partnerID, productID, before string, limit int, now time.Time) ([]EntryRecord, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+entryCols+` FROM `+LedgerFrom+`
		WHERE (? = '' OR le.partner_id = ?) AND (? = '' OR le.product_id = ?) AND (? = '' OR le.id < ?)
		ORDER BY le.id DESC LIMIT ?`,
		FormatTime(now), partnerID, partnerID, productID, productID, before, before, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []EntryRecord
	for rows.Next() {
		e, err := scanEntryRecord(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// MissRecord is a stored attribution miss.
type MissRecord struct {
	ID string
	Miss
	CreatedAt time.Time
}

// ListMisses returns up to limit misses, newest first, with ID below before when set.
func ListMisses(ctx context.Context, q Q, before string, limit int) ([]MissRecord, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, product_id, invoice_id, reason, amount, currency, created_at
		FROM attribution_misses WHERE (? = '' OR id < ?) ORDER BY id DESC LIMIT ?`, before, before, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MissRecord
	for rows.Next() {
		var m MissRecord
		var created string
		if err := rows.Scan(&m.ID, &m.ProductID, &m.InvoiceID, &m.Reason, &m.Amount.Amount, &m.Amount.Currency, &created); err != nil {
			return nil, err
		}
		if m.CreatedAt, err = ParseTime(created); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// Balance is what the issuer owes (positive) or is owed by (negative) a partner in one currency.
type Balance struct {
	PartnerID, Ref string
	Amount         money.Money
}

// NegativeBalances lists partner and currency pairs whose payable entries that are not in a
// payout sum below zero at now.
func NegativeBalances(ctx context.Context, q Q, now time.Time) ([]Balance, error) {
	rows, err := q.QueryContext(ctx, `SELECT partner_id, COALESCE(ref, ''), currency, SUM(amount) AS balance FROM (
		SELECT le.partner_id, le.currency, le.amount, `+StatusSQL+` AS entry_status FROM `+LedgerFrom+`)
		JOIN partners ON partners.id = partner_id
		WHERE entry_status = 'payable' GROUP BY partner_id, currency HAVING balance < 0 ORDER BY partner_id, currency`,
		FormatTime(now))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Balance
	for rows.Next() {
		var b Balance
		if err := rows.Scan(&b.PartnerID, &b.Ref, &b.Amount.Currency, &b.Amount.Amount); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// Counts are the open items of the admin overview.
type Counts struct{ PendingApplications, Misses, BlockedReferrals int }

// OverviewCounts counts applications to review, attribution misses and blocked referrals.
func OverviewCounts(ctx context.Context, q Q) (Counts, error) {
	var c Counts
	err := q.QueryRowContext(ctx, `SELECT
		(SELECT COUNT(*) FROM partners WHERE status = 'applied'),
		(SELECT COUNT(*) FROM attribution_misses),
		(SELECT COUNT(*) FROM referrals WHERE blocked = 1 AND partner_id IS NOT NULL)`).
		Scan(&c.PendingApplications, &c.Misses, &c.BlockedReferrals)
	return c, err
}

// PartnerStats are the click and customer counts of a partner in a time range. Empty
// productID matches all products; From is inclusive and To exclusive.
type PartnerStats struct{ Clicks, Customers int64 }

// PartnerActivity counts a partner's clicks (by ts) and bound, unblocked customers (by bound_at).
func PartnerActivity(ctx context.Context, q Q, partnerID, productID string, from, to *time.Time) (PartnerStats, error) {
	lo, hi := "", "9999"
	if from != nil {
		lo = FormatTime(*from)
	}
	if to != nil {
		hi = FormatTime(*to)
	}
	var s PartnerStats
	err := q.QueryRowContext(ctx, `SELECT
		(SELECT COUNT(*) FROM clicks WHERE partner_id = ? AND (? = '' OR product_id = ?) AND ts >= ? AND ts < ?),
		(SELECT COUNT(*) FROM referrals WHERE partner_id = ? AND blocked = 0 AND (? = '' OR product_id = ?)
			AND bound_at >= ? AND bound_at < ?)`,
		partnerID, productID, productID, lo, hi, partnerID, productID, productID, lo, hi).Scan(&s.Clicks, &s.Customers)
	return s, err
}
