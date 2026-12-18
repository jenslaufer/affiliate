package webhook_test

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jenslaufer/affiliate/backend/internal/stripex"
	"github.com/jenslaufer/affiliate/backend/internal/webhook"
)

func (f *fx) processor() *webhook.Processor {
	return &webhook.Processor{DB: f.ts.DB, Stripe: f.ts.Stripe, Now: f.ts.Clock.Now}
}

// gap registers three events with the fake Stripe, as an outage would have dropped them:
// invoice in_1 paid, a partial refund of ch_1, and a lost dispute dp_1 on ch_1. The fake lists
// them newest first, so Reconcile has to sort.
func (f *fx) gap(t *testing.T) {
	t.Helper()
	inv := object(t, "invoice_paid_subscription", func(obj map[string]any) {
		obj["id"] = "in_1"
		obj["status_transitions"].(map[string]any)["paid_at"] = t0.Unix()
	})
	charge := object(t, "charge_refunded", func(obj map[string]any) {
		obj["id"], obj["amount_refunded"], obj["refunded"] = "ch_1", 3000, false
	})
	f.ts.Stripe.SetInvoice("in_1", stripex.InvoiceDetails{PromotionCodeIDs: []string{"promo_1"}, ChargeID: "ch_1", PaymentIntentID: "pi_1"})
	f.ts.Stripe.SetObject("in_1", inv)
	f.ts.Stripe.SetObject("ch_1", charge)
	f.disputeState(t, "dp_1", "ch_1", "lost")
	f.ts.Stripe.Events = map[string][]stripex.EventRef{"acme": {
		{ID: "evt_3", Type: "charge.dispute.closed", ObjectType: "dispute", ObjectID: "dp_1", Created: t0.Add(2 * time.Hour)},
		{ID: "evt_2", Type: "charge.refunded", ObjectType: "charge", ObjectID: "ch_1", Created: t0.Add(time.Hour)},
		{ID: "evt_1", Type: "invoice.paid", ObjectType: "invoice", ObjectID: "in_1", Created: t0},
		{ID: "evt_x", Type: "customer.created", ObjectType: "customer", ObjectID: "cus_1", Created: t0},
	}}
}

// idless blanks the per-database IDs so ledgers of two fixtures compare.
func idless(es []ledgerRow) []ledgerRow {
	for i := range es {
		es[i].PartnerID, es[i].ProductID, es[i].IssuerID, es[i].ReferralID = "", "", "", ""
	}
	return es
}

func fetches(f *fx) (n int) {
	for _, c := range f.ts.Stripe.CallLog() {
		if strings.HasPrefix(c, "FetchObject(") {
			n++
		}
	}
	return n
}

func TestReconcileFillsGap(t *testing.T) {
	// Reference: the same business events arrive as webhooks.
	ref := setup(t)
	ref.pay(t, inv{id: "in_1", paidAt: t0, det: stripex.InvoiceDetails{PromotionCodeIDs: []string{"promo_1"}, ChargeID: "ch_1"}})
	ref.refund(t, "ch_1", 3000)
	ref.dispute(t, "closed", "dp_1", "ch_1", "lost")

	f := setup(t)
	f.gap(t)
	res, err := webhook.Reconcile(context.Background(), f.processor(), "acme", t0)
	if err != nil {
		t.Fatal(err)
	}
	if want := (webhook.ReconcileResult{Seen: 3, Processed: 3}); res != want {
		t.Fatalf("result %+v, want %+v", res, want)
	}
	if got, want := idless(ledger(t, f.ts.DB)), idless(ledger(t, ref.ts.DB)); len(want) < 2 || !reflect.DeepEqual(got, want) {
		t.Fatalf("ledger %+v, want %+v", got, want)
	}
}

func TestReconcileAfterWebhooksIsNoop(t *testing.T) {
	f := setup(t)
	f.gap(t)
	ctx, p := context.Background(), f.processor()
	for _, e := range []struct{ id, typ, obj string }{{"evt_1", "invoice.paid", "in_1"}, {"evt_2", "charge.refunded", "ch_1"}, {"evt_3", "charge.dispute.closed", "dp_1"}} {
		if err := p.Process(ctx, "acme", webhook.Event{ID: e.id, Type: e.typ, Object: f.ts.Stripe.Objects[e.obj]}); err != nil {
			t.Fatal(err)
		}
	}
	before, fetched := ledger(t, f.ts.DB), fetches(f)
	res, err := webhook.Reconcile(ctx, p, "acme", t0)
	if err != nil {
		t.Fatal(err)
	}
	if want := (webhook.ReconcileResult{Seen: 3, Skipped: 3}); res != want {
		t.Fatalf("result %+v, want %+v", res, want)
	}
	if !reflect.DeepEqual(ledger(t, f.ts.DB), before) {
		t.Fatal("ledger changed")
	}
	if n := fetches(f) - fetched; n != 0 {
		t.Fatalf("%d FetchObject calls for processed events, want 0", n)
	}
	if res, err = webhook.Reconcile(ctx, p, "acme", t0); err != nil || res.Processed != 0 {
		t.Fatalf("rerun %+v, %v", res, err)
	}
}

func TestReconcileRejectsOlderThan30Days(t *testing.T) {
	f := setup(t)
	_, err := webhook.Reconcile(context.Background(), f.processor(), "acme", f.ts.Clock.Now().Add(-31*24*time.Hour))
	if err == nil || !strings.Contains(err.Error(), "30-day") {
		t.Fatalf("error %v, want mention of 30-day retention", err)
	}
	if calls := f.ts.Stripe.CallLog(); len(calls) != 0 {
		t.Fatalf("Stripe called: %v", calls)
	}
	if _, err := webhook.Reconcile(context.Background(), f.processor(), "acme", f.ts.Clock.Now().Add(-30*24*time.Hour)); err != nil {
		t.Fatalf("exactly 30 days: %v", err)
	}
}

func TestReconcileRejectsFuture(t *testing.T) {
	f := setup(t)
	if _, err := webhook.Reconcile(context.Background(), f.processor(), "acme", f.ts.Clock.Now().Add(time.Hour)); err == nil {
		t.Fatal("want error for a since in the future")
	}
}

func TestReconcileStopsOnErrorNamingEvent(t *testing.T) {
	f := setup(t)
	f.gap(t)
	delete(f.ts.Stripe.Objects, "ch_1") // evt_2 cannot be fetched
	res, err := webhook.Reconcile(context.Background(), f.processor(), "acme", t0)
	if err == nil || !strings.Contains(err.Error(), "evt_2") {
		t.Fatalf("error %v, want it to name evt_2", err)
	}
	if res.Processed != 1 {
		t.Fatalf("result %+v, want evt_1 applied before the stop", res)
	}
	if got := len(ledger(t, f.ts.DB)); got != 1 {
		t.Fatalf("%d ledger entries, want 1", got)
	}
}
