package webhook

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/jenslaufer/affiliate/backend/internal/money"
	"github.com/jenslaufer/affiliate/backend/internal/store"
	"github.com/jenslaufer/affiliate/backend/internal/stripex"
)

// Refunds and disputes reverse the commission booked for a charge. Both rules compare the
// target the payload's state implies with what the ledger already holds and book the
// difference, so replays and reconcile runs book nothing twice.

// disputeWithdrawn are the dispute statuses in which the disputed money is gone, also while
// a lost dispute is appealed. Inquiries (warning_*) move no money; won and warning_closed give it back.
var disputeWithdrawn = map[string]bool{"needs_response": true, "under_review": true, "lost": true,
	"appeal_needs_response": true, "appeal_under_review": true}

// prepareDispute fetches the dispute's current state from Stripe when its charge carries our
// commission. Dispute events can arrive out of order, so the payload's status may be stale.
func (p *Processor) prepareDispute(ctx context.Context, account string, ev Event) (func(*sql.Tx) error, error) {
	var d dispute
	if err := json.Unmarshal(ev.Object, &d); err != nil {
		return nil, fmt.Errorf("parse dispute: %w", err)
	}
	es, err := store.EntriesByCharge(ctx, p.DB, account, d.Charge)
	if err != nil || commissionOf(es) == nil {
		return nil, err
	}
	raw, err := p.Stripe.FetchObject(ctx, account, "dispute", d.ID)
	if err != nil {
		return nil, fmt.Errorf("fetch dispute %s: %w", d.ID, err)
	}
	var cur dispute
	if err := json.Unmarshal(raw, &cur); err != nil {
		return nil, fmt.Errorf("parse dispute %s: %w", d.ID, err)
	}
	return func(tx *sql.Tx) error { return p.applyDispute(ctx, tx, account, ev.ID, cur) }, nil
}

// applyChargeRefunded reverses the refunded share of the charge's commission:
// commission × amount_refunded / amount, minus the refund reversals already booked.
// Refunds take precedence over disputes: when a dispute processed earlier already reversed
// that share, the dispute gives it back, so the charge never nets below zero and a later
// won dispute re-credits only what the refund left.
func (p *Processor) applyChargeRefunded(ctx context.Context, tx *sql.Tx, account, eventID string, ch charge) error {
	es, err := store.EntriesByCharge(ctx, tx, account, ch.ID)
	k := commissionOf(es)
	if err != nil || k == nil || ch.Amount <= 0 {
		return err
	}
	target := -money.Ratio(k.Amount.Amount, ch.AmountRefunded, ch.Amount)
	var booked int64
	for _, e := range es {
		if e.Kind == store.KindReversal && e.DisputeID == "" {
			booked += e.Amount.Amount
		}
	}
	// amount_refunded only grows: a positive delta comes from a stale event and is ignored.
	delta := target - booked
	if delta >= 0 {
		return nil
	}
	if err := p.counterEntry(ctx, tx, *k, delta, eventID, "", "refund "+ch.ID); err != nil {
		return err
	}
	return p.yieldDisputes(ctx, tx, eventID, *k, es, delta)
}

// yieldDisputes gives back from the disputes' reversals what a new refund reversal of delta
// pushed the charge below zero, so refunds and disputes together never exceed the commission.
func (p *Processor) yieldDisputes(ctx context.Context, tx *sql.Tx, eventID string, k store.Entry, es []store.Entry, delta int64) error {
	net := delta
	own := map[string]int64{}
	var ids []string
	for _, e := range es {
		net += e.Amount.Amount
		if e.DisputeID != "" {
			if _, ok := own[e.DisputeID]; !ok {
				ids = append(ids, e.DisputeID)
			}
			own[e.DisputeID] += e.Amount.Amount
		}
	}
	for _, id := range ids {
		if net >= 0 {
			break
		}
		if give := min(-net, -own[id]); give > 0 {
			if err := p.counterEntry(ctx, tx, k, give, eventID, id, "dispute "+id+" yields to refund "+k.ChargeID); err != nil {
				return err
			}
			net += give
		}
	}
	return nil
}

// applyDispute books what dispute d should have reversed, given its current status, minus what it
// already reversed. While the money is withdrawn, d reverses the commission that refunds
// and other disputes left, never more than the commission; otherwise it reverses nothing,
// so a won dispute re-credits its reversal.
func (p *Processor) applyDispute(ctx context.Context, tx *sql.Tx, account, eventID string, d dispute) error {
	es, err := store.EntriesByCharge(ctx, tx, account, d.Charge)
	k := commissionOf(es)
	if err != nil || k == nil {
		return err
	}
	var others, own int64
	for _, e := range es {
		switch {
		case e.ID == k.ID:
		case e.DisputeID == d.ID:
			own += e.Amount.Amount
		default:
			others += e.Amount.Amount
		}
	}
	var target int64
	if disputeWithdrawn[d.Status] {
		target = min(max(-(k.Amount.Amount+others), -k.Amount.Amount), 0)
	}
	if delta := target - own; delta != 0 {
		return p.counterEntry(ctx, tx, *k, delta, eventID, d.ID, "dispute "+d.ID)
	}
	return nil
}

// applyChargeState reverses what refunds and disputes took from the charge before its
// commission was booked: their events may have been processed first and found no commission.
// The rules are state-based, so later events for the same refund or dispute book nothing twice.
func (p *Processor) applyChargeState(ctx context.Context, tx *sql.Tx, account, eventID string, d stripex.InvoiceDetails) error {
	if d.ChargeID == "" {
		return nil
	}
	if d.AmountRefunded > 0 {
		ch := charge{ID: d.ChargeID, Amount: d.ChargeAmount, AmountRefunded: d.AmountRefunded}
		if err := p.applyChargeRefunded(ctx, tx, account, eventID, ch); err != nil {
			return err
		}
	}
	for _, dp := range d.Disputes {
		if err := p.applyDispute(ctx, tx, account, eventID, dispute{ID: dp.ID, Charge: d.ChargeID, Status: dp.Status}); err != nil {
			return err
		}
	}
	return nil
}

// commissionOf returns the commission entry among es, or nil: the charge is not ours.
func commissionOf(es []store.Entry) *store.Entry {
	for i := range es {
		if es[i].Kind == store.KindCommission {
			return &es[i]
		}
	}
	return nil
}

// counterEntry books amount against commission k: a reversal when negative, an
// adjustment when positive. It is payable at once and outside any payout.
func (p *Processor) counterEntry(ctx context.Context, tx *sql.Tx, k store.Entry, amount int64, eventID, disputeID, note string) error {
	kind := store.KindReversal
	if amount > 0 {
		kind = store.KindAdjustment
	}
	now := p.Now()
	e := store.Entry{PartnerID: k.PartnerID, ProductID: k.ProductID, IssuerID: k.IssuerID, ReferralID: k.ReferralID,
		Kind: kind, Amount: money.Money{Amount: amount, Currency: k.Amount.Currency}, InvoiceID: k.InvoiceID,
		ChargeID: k.ChargeID, PaymentIntentID: k.PaymentIntentID, DisputeID: disputeID, StripeEventID: eventID,
		Note: note, EarnedAt: now, HoldUntil: now, CreatedAt: now, Blocked: k.Blocked}
	if err := store.InsertEntry(ctx, tx, &e); err != nil {
		return err
	}
	slog.Info("commission "+kind+" booked", "entry", e.ID, "partner", e.PartnerID, "charge", e.ChargeID,
		"dispute", disputeID, "amount", amount)
	return nil
}
