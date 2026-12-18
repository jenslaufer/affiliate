package webhook_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/jenslaufer/affiliate/backend/internal/commission"
	"github.com/jenslaufer/affiliate/backend/internal/store"
	"github.com/jenslaufer/affiliate/backend/internal/stripex"
	"github.com/jenslaufer/affiliate/backend/internal/testutil"
)

// TestInvoiceCrossProgramRefIsMiss (issue #9, AC4): a paid invoice for program B's product that
// carries program A's partner ref books no commission and records an attribution miss. The ref
// does not resolve inside B's program, so the link is unknown.
func TestInvoiceCrossProgramRefIsMiss(t *testing.T) {
	ts := testutil.NewServer(t)
	ctx := context.Background()

	// Program B with its own product on the shared Stripe account 'acme'.
	bAuth := testutil.NewAuthIssuer(t, "https://auth-b.test")
	bProgram := ts.AddProgram("otherapp", "b.test", bAuth)
	bProd := seedProductInProgram(t, ts.DB, bProgram, "acme", "otherappapp")
	capMonths := 12
	if _, err := store.InsertRule(ctx, ts.DB, bProd, commission.DatedRule{
		Rule:      commission.Rule{Kind: commission.KindPercent, ValueBP: 3000, Recurring: true, CapMonths: &capMonths},
		ValidFrom: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)}, time.Now()); err != nil {
		t.Fatal(err)
	}

	// An active partner in program A (solytics) with ref 'anna' and a click on A's data.
	anna, err := store.EnsurePartner(ctx, ts.DB, store.SeedProgramID, "sub-anna", "anna@example.com", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Apply(ctx, ts.DB, anna.ID, "anna", testutil.TermsVersion, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := store.Transition(ctx, ts.DB, anna.ID, store.StatusApplied, store.StatusActive, ""); err != nil {
		t.Fatal(err)
	}
	clickID, err := store.InsertClick(ctx, ts.DB, anna.ID, bProd, "visitor-1", "", "", t0.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}

	// Pay an invoice for B's product carrying A's ref.
	ts.Stripe.SetInvoice("in_x", stripex.InvoiceDetails{ChargeID: "ch_x", PaymentIntentID: "pi_x"})
	body := testutil.StripeEvent(t, "invoice_paid_subscription", func(obj map[string]any) {
		obj["id"] = "in_x"
		obj["created"] = t0.Add(-100 * time.Second).Unix()
		obj["status_transitions"].(map[string]any)["paid_at"] = t0.Unix()
		obj["parent"].(map[string]any)["subscription_details"].(map[string]any)["metadata"] =
			map[string]any{"app": "otherappapp", "aff_ref": "anna." + clickID}
	})
	wantStatus(t, testutil.PostWebhook(ts, "acme", testutil.WebhookSecret, body), http.StatusOK, "")

	// No commission crossed into program B; the ref is recorded as an unknown-ref miss.
	if es := entries(t, ts.DB); len(es) != 0 {
		t.Fatalf("ledger entries = %d, want 0 (no cross-program commission)", len(es))
	}
	if got := misses(t, ts.DB); len(got) != 1 || got[0] != "unknown_ref" {
		t.Fatalf("misses = %v, want [unknown_ref]", got)
	}
}

// TestInvoiceCrossProgramCodeIsMiss: a promotion code whose partner belongs to another program
// than the invoiced product books no commission; it is an unknown-code miss.
func TestInvoiceCrossProgramCodeIsMiss(t *testing.T) {
	f := setup(t)
	bProgram := f.ts.AddProgram("otherapp", "b.test", testutil.NewAuthIssuer(t, "https://auth-b.test"))
	f.exec(t, `UPDATE partners SET program_id = ? WHERE id = ?`, bProgram, f.aliceID)
	f.pay(t, inv{id: "in_1", paidAt: t0, det: code("promo_1")})
	if n := len(entries(t, f.ts.DB)); n != 0 {
		t.Fatalf("%d entries, want 0 (no cross-program commission)", n)
	}
	if got := misses(t, f.ts.DB); len(got) != 1 || got[0] != "unknown_code" {
		t.Fatalf("misses %v, want [unknown_code]", got)
	}
}
