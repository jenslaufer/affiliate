// Package commission holds the pure commission rules: amount, eligibility,
// rule selection and ledger status. No DB, no HTTP.
package commission

import (
	"errors"
	"fmt"
	"time"

	"github.com/jenslaufer/affiliate/backend/internal/money"
)

// ErrCurrencyMismatch means a fixed rule's currency differs from the base's.
var ErrCurrencyMismatch = errors.New("commission: currency mismatch")

// Rule kinds, identical to the DB and the OpenAPI CommissionRule.kind.
const (
	KindPercent = "percent"
	KindFixed   = "fixed"
)

// Ledger entry statuses.
const (
	StatusBlocked  = "blocked"
	StatusPaid     = "paid"
	StatusInPayout = "in_payout"
	StatusPayable  = "payable"
	StatusPending  = "pending"
)

// Rule is a commission rule. CapMonths nil means no cap.
type Rule struct {
	Kind      string
	ValueBP   int
	Value     money.Money
	Recurring bool
	CapMonths *int
}

// DatedRule is a Rule that applies from ValidFrom on.
type DatedRule struct {
	Rule
	ValidFrom time.Time
}

// EntryState is the ledger state that determines an entry's status.
type EntryState struct {
	Blocked      bool
	PayoutID     *string
	PayoutPaidAt *time.Time
	HoldUntil    time.Time
}

// Eligible reports whether a payment earns commission. One-off rules pay only
// on the binding invoice. Recurring rules pay until the cap end, which is
// exclusive: boundAt plus CapMonths.
func Eligible(r Rule, boundAt, paidAt time.Time, isBindingInvoice bool) bool {
	if !r.Recurring {
		return isBindingInvoice
	}
	if r.CapMonths == nil {
		return true
	}
	return paidAt.Before(boundAt.AddDate(0, *r.CapMonths, 0))
}

// Amount returns the commission on base.
func Amount(r Rule, base money.Money) (money.Money, error) {
	switch r.Kind {
	case KindPercent:
		return money.Money{Amount: money.Percent(base.Amount, r.ValueBP), Currency: base.Currency}, nil
	case KindFixed:
		if r.Value.Currency != base.Currency {
			return money.Money{}, ErrCurrencyMismatch
		}
		return r.Value, nil
	}
	return money.Money{}, fmt.Errorf("commission: unknown rule kind %q", r.Kind)
}

// Status derives an entry's status. Precedence: blocked > paid > in_payout >
// payable > pending.
func Status(e EntryState, now time.Time) string {
	switch {
	case e.Blocked:
		return StatusBlocked
	case e.PayoutID != nil && e.PayoutPaidAt != nil:
		return StatusPaid
	case e.PayoutID != nil:
		return StatusInPayout
	case !now.Before(e.HoldUntil):
		return StatusPayable
	}
	return StatusPending
}

// Pick returns the override if set, else the rule with the newest ValidFrom
// not after at. ok is false when none applies.
func Pick(override *Rule, rules []DatedRule, at time.Time) (Rule, bool) {
	if override != nil {
		return *override, true
	}
	var best *DatedRule
	for i := range rules {
		r := &rules[i]
		if r.ValidFrom.After(at) {
			continue
		}
		if best == nil || r.ValidFrom.After(best.ValidFrom) {
			best = r
		}
	}
	if best == nil {
		return Rule{}, false
	}
	return best.Rule, true
}
