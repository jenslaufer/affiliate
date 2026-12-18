package webhook_test

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jenslaufer/affiliate/backend/internal/commission"
	"github.com/jenslaufer/affiliate/backend/internal/config"
	"github.com/jenslaufer/affiliate/backend/internal/store"
	"github.com/jenslaufer/affiliate/backend/internal/stripex"
	"github.com/jenslaufer/affiliate/backend/internal/testutil"
)

// Every test books commission +1659 on ch_1 (amount 6581) for alice.

type ledgerRow struct {
	PartnerID, ProductID, IssuerID, ReferralID, Kind, Currency, ChargeID, DisputeID, PayoutID string
	EarnedAt, HoldUntil                                                                       string
	Amount                                                                                    int64
	Blocked                                                                                   bool
}

// ledger returns all entries in insertion order.
func ledger(t *testing.T, db *sql.DB) []ledgerRow {
	t.Helper()
	rows, err := db.Query(`SELECT partner_id, product_id, issuer_id, COALESCE(referral_id, ''), kind, currency,
		COALESCE(charge_id, ''), COALESCE(dispute_id, ''), COALESCE(payout_id, ''), earned_at, hold_until, amount, blocked
		FROM ledger_entries ORDER BY rowid`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []ledgerRow
	for rows.Next() {
		var e ledgerRow
		if err := rows.Scan(&e.PartnerID, &e.ProductID, &e.IssuerID, &e.ReferralID, &e.Kind, &e.Currency, &e.ChargeID,
			&e.DisputeID, &e.PayoutID, &e.EarnedAt, &e.HoldUntil, &e.Amount, &e.Blocked); err != nil {
			t.Fatal(err)
		}
		out = append(out, e)
	}
	return out
}

// wantLedger asserts the kinds and amounts of all entries in insertion order.
func wantLedger(t *testing.T, f *fx, want ...any) []ledgerRow {
	t.Helper()
	es := ledger(t, f.ts.DB)
	if len(es)*2 != len(want) {
		t.Fatalf("ledger %+v, want %v", es, want)
	}
	for i, e := range es {
		if e.Kind != want[2*i] || e.Amount != int64(want[2*i+1].(int)) {
			t.Fatalf("entry %d: %+v, want %v %v", i, e, want[2*i], want[2*i+1])
		}
	}
	return es
}

// commissionOn books the +1659 commission of invoice in_<n> on charge ch_<n>.
func (f *fx) commissionOn(t *testing.T, n string, mutate func(map[string]any)) {
	t.Helper()
	f.pay(t, inv{id: "in_" + n, paidAt: t0, det: stripex.InvoiceDetails{PromotionCodeIDs: []string{"promo_1"}, ChargeID: "ch_" + n}, mutate: mutate})
}

func (f *fx) post(t *testing.T, fixture string, mutate func(map[string]any)) {
	t.Helper()
	wantStatus(t, testutil.PostWebhook(f.ts, "acme", testutil.WebhookSecret, testutil.StripeEvent(t, fixture, mutate)), http.StatusOK, "")
}

// refund posts charge.refunded for chargeID (amount 6581) with the cumulative amountRefunded.
func (f *fx) refund(t *testing.T, chargeID string, amountRefunded int64) {
	t.Helper()
	f.post(t, "charge_refunded", func(obj map[string]any) {
		obj["id"], obj["amount_refunded"], obj["refunded"] = chargeID, amountRefunded, amountRefunded == 6581
	})
}

// dispute posts a charge.dispute.<event> event (created, updated, closed) of dispute id on
// chargeID with status, and makes status the dispute's current state in the fake Stripe.
func (f *fx) dispute(t *testing.T, event, id, chargeID, status string) {
	t.Helper()
	f.disputeState(t, id, chargeID, status)
	f.staleDispute(t, event, id, chargeID, status)
}

// staleDispute posts a dispute event with status without changing the dispute's current state.
func (f *fx) staleDispute(t *testing.T, event, id, chargeID, status string) {
	t.Helper()
	f.post(t, "charge_dispute_"+event, func(obj map[string]any) {
		obj["id"], obj["charge"], obj["status"] = id, chargeID, status
	})
}

// disputeState sets the current state the fake Stripe returns for dispute id.
func (f *fx) disputeState(t *testing.T, id, chargeID, status string) {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"id": id, "object": "dispute", "charge": chargeID, "status": status, "amount": 6581})
	if err != nil {
		t.Fatal(err)
	}
	f.ts.Stripe.SetObject(id, raw)
}

func disputeFetches(f *fx) (n int) {
	for _, c := range f.ts.Stripe.CallLog() {
		if strings.HasPrefix(c, "FetchObject(acme, dispute, ") {
			n++
		}
	}
	return n
}

func TestFullRefund(t *testing.T) {
	f := setup(t)
	f.commissionOn(t, "1", nil)
	f.refund(t, "ch_1", 6581)

	es := wantLedger(t, f, "commission", 1659, "reversal", -1659)
	now := store.FormatTime(f.ts.Clock.Now())
	c, r := es[0], es[1]
	want := ledgerRow{PartnerID: c.PartnerID, ProductID: c.ProductID, IssuerID: c.IssuerID, ReferralID: c.ReferralID,
		Kind: "reversal", Currency: "eur", ChargeID: "ch_1", EarnedAt: now, HoldUntil: now, Amount: -1659}
	if r != want {
		t.Fatalf("reversal %+v, want %+v", r, want)
	}
}

func TestPartialRefundsCumulative(t *testing.T) {
	f := setup(t)
	f.commissionOn(t, "1", nil)
	f.refund(t, "ch_1", 3290)
	wantLedger(t, f, "commission", 1659, "reversal", -829)
	f.refund(t, "ch_1", 6581)
	wantLedger(t, f, "commission", 1659, "reversal", -829, "reversal", -830)
	f.refund(t, "ch_1", 3290) // the first event again, under a new event id
	wantLedger(t, f, "commission", 1659, "reversal", -829, "reversal", -830)
}

func TestRefundUnknownChargeIgnored(t *testing.T) {
	f := setup(t)
	f.refund(t, "ch_other", 6581)
	wantLedger(t, f)
}

func TestDisputeLost(t *testing.T) {
	f := setup(t)
	f.commissionOn(t, "1", nil)
	f.dispute(t, "created", "dp_1", "ch_1", "needs_response")
	es := wantLedger(t, f, "commission", 1659, "reversal", -1659)
	if es[1].DisputeID != "dp_1" || es[1].ChargeID != "ch_1" {
		t.Fatalf("reversal %+v, want dispute dp_1 on ch_1", es[1])
	}
	f.dispute(t, "closed", "dp_1", "ch_1", "lost")
	wantLedger(t, f, "commission", 1659, "reversal", -1659)
}

func TestDisputeWon(t *testing.T) {
	f := setup(t)
	f.commissionOn(t, "1", nil)
	f.dispute(t, "created", "dp_1", "ch_1", "needs_response")
	f.dispute(t, "closed", "dp_1", "ch_1", "won")
	es := wantLedger(t, f, "commission", 1659, "reversal", -1659, "adjustment", 1659)
	if es[2].DisputeID != "dp_1" {
		t.Fatalf("adjustment %+v, want dispute dp_1", es[2])
	}
}

func TestInquiryNoReversal(t *testing.T) {
	f := setup(t)
	f.commissionOn(t, "1", nil)
	f.dispute(t, "created", "dp_1", "ch_1", "warning_needs_response")
	wantLedger(t, f, "commission", 1659)
	f.dispute(t, "updated", "dp_1", "ch_1", "needs_response")
	wantLedger(t, f, "commission", 1659, "reversal", -1659)

	f.commissionOn(t, "2", nil)
	f.dispute(t, "created", "dp_2", "ch_2", "warning_needs_response")
	f.dispute(t, "closed", "dp_2", "ch_2", "warning_closed")
	wantLedger(t, f, "commission", 1659, "reversal", -1659, "commission", 1659)
}

func TestDisputeEventsOutOfOrder(t *testing.T) {
	f := setup(t)
	f.commissionOn(t, "1", nil)
	f.dispute(t, "closed", "dp_1", "ch_1", "won")
	f.staleDispute(t, "created", "dp_1", "ch_1", "needs_response")
	wantLedger(t, f, "commission", 1659)
}

func TestDisputeStateFetched(t *testing.T) {
	f := setup(t)
	f.commissionOn(t, "1", nil)
	f.disputeState(t, "dp_1", "ch_1", "under_review")
	f.staleDispute(t, "created", "dp_1", "ch_1", "warning_needs_response")
	wantLedger(t, f, "commission", 1659, "reversal", -1659)
}

func TestDisputeUnknownChargeNotFetched(t *testing.T) {
	f := setup(t)
	f.dispute(t, "created", "dp_1", "ch_other", "needs_response")
	wantLedger(t, f)
	if n := disputeFetches(f); n != 0 {
		t.Fatalf("%d dispute fetches, want 0 for a charge without commission", n)
	}
}

func TestDisputeStripeErrorRetries(t *testing.T) {
	f := setup(t)
	f.commissionOn(t, "1", nil)
	f.disputeState(t, "dp_1", "ch_1", "needs_response")
	f.ts.Stripe.SetErr(errors.New("stripe down"))
	body := testutil.StripeEvent(t, "charge_dispute_created", func(obj map[string]any) { obj["id"], obj["charge"] = "dp_1", "ch_1" })
	wantStatus(t, testutil.PostWebhook(f.ts, "acme", testutil.WebhookSecret, body), http.StatusInternalServerError, "internal")
	wantLedger(t, f, "commission", 1659)
	if n := count(t, f.ts.DB, "processed_events WHERE type = 'charge.dispute.created'"); n != 0 {
		t.Fatalf("processed_events: %d dispute rows, want 0 so the retry works", n)
	}
}

func TestLostDisputeAppealKeepsReversal(t *testing.T) {
	f := setup(t)
	f.commissionOn(t, "1", nil)
	f.dispute(t, "created", "dp_1", "ch_1", "needs_response")
	f.dispute(t, "closed", "dp_1", "ch_1", "lost")
	f.dispute(t, "updated", "dp_1", "ch_1", "appeal_needs_response")
	f.dispute(t, "updated", "dp_1", "ch_1", "appeal_under_review")
	wantLedger(t, f, "commission", 1659, "reversal", -1659)
}

func TestRefundThenDispute(t *testing.T) {
	f := setup(t)
	f.commissionOn(t, "1", nil)
	f.refund(t, "ch_1", 3290)
	f.dispute(t, "created", "dp_1", "ch_1", "needs_response")
	wantLedger(t, f, "commission", 1659, "reversal", -829, "reversal", -830)
}

func TestRefundAfterPayout(t *testing.T) {
	f := setup(t)
	f.commissionOn(t, "1", nil)
	paid := store.FormatTime(f.ts.Clock.Now())
	f.exec(t, `INSERT INTO payouts (id, partner_id, issuer_id, currency, period, credit_note_number, net, vat_rate_bp,
		vat_amount, gross, issuer_snapshot, billing_snapshot, payout_snapshot, entries_count, created_at, paid_at)
		VALUES ('po_1', ?, ?, 'eur', '2026-11', 'GS-1', 1659, 0, 0, 1659, '{}', '{}', '{}', 1, ?, ?)`,
		f.aliceID, f.issuerID, paid, paid)
	f.exec(t, `UPDATE ledger_entries SET payout_id = 'po_1'`)
	f.ts.Clock.Advance(24 * time.Hour)
	f.refund(t, "ch_1", 6581)

	es := wantLedger(t, f, "commission", 1659, "reversal", -1659)
	r := es[1]
	holdUntil, err := store.ParseTime(r.HoldUntil)
	if err != nil {
		t.Fatal(err)
	}
	if r.PayoutID != "" {
		t.Fatalf("reversal in payout %s, want none", r.PayoutID)
	}
	if s := commission.Status(commission.EntryState{HoldUntil: holdUntil}, f.ts.Clock.Now()); s != commission.StatusPayable {
		t.Fatalf("reversal status %s, want payable", s)
	}
}

func TestBlockedCommissionReversalStaysBlocked(t *testing.T) {
	f := setup(t)
	f.commissionOn(t, "1", customerEmail("alice@example.com"))
	f.refund(t, "ch_1", 3290)
	f.dispute(t, "created", "dp_1", "ch_1", "needs_response")
	es := wantLedger(t, f, "commission", 1659, "reversal", -829, "reversal", -830)
	for _, e := range es {
		if !e.Blocked {
			t.Fatalf("entry %+v, want blocked", e)
		}
	}
}

// payCharge books invoice in_1 on ch_1 with the charge state Stripe reports at invoice.paid time.
func (f *fx) payCharge(t *testing.T, refunded int64, disputes ...stripex.Dispute) {
	t.Helper()
	f.pay(t, inv{id: "in_1", paidAt: t0, det: stripex.InvoiceDetails{PromotionCodeIDs: []string{"promo_1"}, ChargeID: "ch_1",
		ChargeAmount: 6581, AmountRefunded: refunded, Disputes: disputes}})
}

func TestRefundBeforeCommissionIsBooked(t *testing.T) {
	f := setup(t)
	f.refund(t, "ch_1", 6581)
	wantLedger(t, f)
	f.payCharge(t, 6581)
	es := wantLedger(t, f, "commission", 1659, "reversal", -1659)
	if es[1].ChargeID != "ch_1" || es[1].DisputeID != "" {
		t.Fatalf("reversal %+v, want refund on ch_1", es[1])
	}
	f.refund(t, "ch_1", 6581) // a later redelivery under a new event id
	wantLedger(t, f, "commission", 1659, "reversal", -1659)
}

func TestPartialRefundBeforeCommissionIsBooked(t *testing.T) {
	f := setup(t)
	f.refund(t, "ch_1", 3290)
	f.payCharge(t, 3290)
	wantLedger(t, f, "commission", 1659, "reversal", -829)
	f.refund(t, "ch_1", 6581)
	wantLedger(t, f, "commission", 1659, "reversal", -829, "reversal", -830)
}

func TestLostDisputeBeforeCommissionIsBooked(t *testing.T) {
	f := setup(t)
	f.dispute(t, "created", "dp_1", "ch_1", "needs_response")
	f.dispute(t, "closed", "dp_1", "ch_1", "lost")
	wantLedger(t, f)
	f.payCharge(t, 0, stripex.Dispute{ID: "dp_1", Status: "lost"})
	es := wantLedger(t, f, "commission", 1659, "reversal", -1659)
	if es[1].DisputeID != "dp_1" {
		t.Fatalf("reversal %+v, want dispute dp_1", es[1])
	}
	f.dispute(t, "updated", "dp_1", "ch_1", "appeal_under_review")
	wantLedger(t, f, "commission", 1659, "reversal", -1659)
	f.dispute(t, "closed", "dp_1", "ch_1", "won")
	wantLedger(t, f, "commission", 1659, "reversal", -1659, "adjustment", 1659)
}

func TestWonDisputeBeforeCommissionReversesNothing(t *testing.T) {
	f := setup(t)
	f.payCharge(t, 0, stripex.Dispute{ID: "dp_1", Status: "won"})
	wantLedger(t, f, "commission", 1659)
}

func TestRefundAndDisputeBeforeCommissionIsBooked(t *testing.T) {
	f := setup(t)
	f.payCharge(t, 3290, stripex.Dispute{ID: "dp_1", Status: "needs_response"})
	wantLedger(t, f, "commission", 1659, "reversal", -829, "reversal", -830)
}

// A lost dispute processed before a partial refund already reversed everything: the refund
// takes its share from the dispute's reversal, so the charge never nets below zero.
func TestDisputeThenPartialRefundNeverOverReverses(t *testing.T) {
	f := setup(t)
	f.commissionOn(t, "1", nil)
	f.dispute(t, "closed", "dp_1", "ch_1", "lost")
	f.refund(t, "ch_1", 3290)
	es := wantLedger(t, f, "commission", 1659, "reversal", -1659, "reversal", -829, "adjustment", 829)
	if es[3].DisputeID != "dp_1" {
		t.Fatalf("adjustment %+v, want dispute dp_1", es[3])
	}
	f.refund(t, "ch_1", 3290) // redelivery books nothing
	wantLedger(t, f, "commission", 1659, "reversal", -1659, "reversal", -829, "adjustment", 829)
}

// Both orders of refund and dispute converge: a won dispute leaves the commission minus the refunded share.
func TestRefundAndDisputeOrdersConverge(t *testing.T) {
	for name, steps := range map[string][]string{"refund first": {"refund", "lost"}, "dispute first": {"lost", "refund"}} {
		t.Run(name, func(t *testing.T) {
			f := setup(t)
			f.commissionOn(t, "1", nil)
			for _, s := range steps {
				if s == "refund" {
					f.refund(t, "ch_1", 3290)
				} else {
					f.dispute(t, "closed", "dp_1", "ch_1", "lost")
				}
			}
			if n := net(t, f); n != 0 {
				t.Fatalf("net after refund and lost dispute %d, want 0", n)
			}
			f.dispute(t, "updated", "dp_1", "ch_1", "won")
			if n := net(t, f); n != 1659-829 {
				t.Fatalf("net after won dispute %d, want %d", n, 1659-829)
			}
			f.refund(t, "ch_1", 6581)
			if n := net(t, f); n != 0 {
				t.Fatalf("net after full refund %d, want 0", n)
			}
		})
	}
}

func TestFullRefundAfterLostDisputeNetsZero(t *testing.T) {
	f := setup(t)
	f.commissionOn(t, "1", nil)
	f.dispute(t, "closed", "dp_1", "ch_1", "lost")
	f.refund(t, "ch_1", 3290)
	f.refund(t, "ch_1", 6581)
	if n := net(t, f); n != 0 {
		t.Fatalf("net %d, want 0", n)
	}
	f.dispute(t, "updated", "dp_1", "ch_1", "won")
	if n := net(t, f); n != 0 {
		t.Fatalf("net after won dispute %d, want 0", n)
	}
}

func net(t *testing.T, f *fx) (n int64) {
	t.Helper()
	for _, e := range ledger(t, f.ts.DB) {
		n += e.Amount
	}
	return n
}

// withAccount configures a second Stripe account whose events share the test signing secret.
func withAccount(name string) testutil.Option {
	return func(ts *testutil.TS) {
		ts.Deps.StripeAccounts[name] = config.StripeAccount{Name: name, WebhookSecret: testutil.WebhookSecret}
	}
}

// A signed event from one Stripe account must not reverse a commission booked on another:
// each account's owner holds its signing secret, and charge IDs are visible to partners.
func TestRefundFromOtherAccountIgnored(t *testing.T) {
	f := setup(t, withAccount("other"))
	f.commissionOn(t, "1", nil)
	body := testutil.StripeEvent(t, "charge_refunded", func(obj map[string]any) {
		obj["id"], obj["amount_refunded"], obj["refunded"] = "ch_1", 6581, true
	})
	wantStatus(t, testutil.PostWebhook(f.ts, "other", testutil.WebhookSecret, body), http.StatusOK, "")
	wantLedger(t, f, "commission", 1659)
}

func TestDisputeFromOtherAccountIgnored(t *testing.T) {
	f := setup(t, withAccount("other"))
	f.commissionOn(t, "1", nil)
	f.disputeState(t, "dp_1", "ch_1", "lost")
	body := testutil.StripeEvent(t, "charge_dispute_closed", func(obj map[string]any) {
		obj["id"], obj["charge"], obj["status"] = "dp_1", "ch_1", "lost"
	})
	wantStatus(t, testutil.PostWebhook(f.ts, "other", testutil.WebhookSecret, body), http.StatusOK, "")
	wantLedger(t, f, "commission", 1659)
}

// A product moved to another Stripe account still reverses its old charges: the charge
// belongs to the account its referral was bound on.
func TestRefundAfterProductMovedAccount(t *testing.T) {
	f := setup(t, withAccount("other"))
	f.commissionOn(t, "1", nil)
	f.exec(t, `UPDATE products SET stripe_account = 'other' WHERE id = ?`, f.prodID)
	f.refund(t, "ch_1", 6581)
	wantLedger(t, f, "commission", 1659, "reversal", -1659)
}
