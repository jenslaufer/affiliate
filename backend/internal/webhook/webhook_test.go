package webhook_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stripe/stripe-go/v87"

	"github.com/jenslaufer/affiliate/backend/internal/store"
	"github.com/jenslaufer/affiliate/backend/internal/stripex"
	"github.com/jenslaufer/affiliate/backend/internal/testutil"
	"github.com/jenslaufer/affiliate/backend/internal/webhook"
)

// seedProduct stores an active product in the 'solytics' program with app key and price IDs.
func seedProduct(t *testing.T, db *sql.DB, account, appKey string, priceIDs ...string) string {
	return seedProductInProgram(t, db, store.SeedProgramID, account, appKey, priceIDs...)
}

// seedProductInProgram stores an active product in a given program.
func seedProductInProgram(t *testing.T, db *sql.DB, programID, account, appKey string, priceIDs ...string) string {
	t.Helper()
	ctx, now := context.Background(), time.Now()
	iss := store.IssuerRecord{LegalName: "Solytics GmbH", AddressLine1: "Weg 1", PostalCode: "10115", City: "Berlin",
		Country: "DE", CreditNotePrefix: "GS-"}
	if err := store.InsertIssuer(ctx, db, &iss, now); err != nil {
		t.Fatal(err)
	}
	p := store.Product{ProgramID: programID, Slug: appKey + "-" + account, Name: appKey, IssuerID: iss.ID,
		StripeAccount: account, AppKey: appKey, PriceIDs: priceIDs, CookieDays: 30, HoldDays: 30,
		LandingURL: "https://" + appKey + ".test", Active: true}
	if err := store.InsertProduct(ctx, db, &p, now); err != nil {
		t.Fatal(err)
	}
	return p.ID
}

func count(t *testing.T, db *sql.DB, table string) int {
	t.Helper()
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// assertNoBookings fails when any ledger, referral or attribution row exists.
func assertNoBookings(t *testing.T, db *sql.DB) {
	t.Helper()
	for _, table := range []string{"ledger_entries", "referrals", "attribution_misses"} {
		if n := count(t, db, table); n != 0 {
			t.Errorf("%s: %d rows, want 0", table, n)
		}
	}
}

func wantStatus(t *testing.T, resp *http.Response, status int, code string) {
	t.Helper()
	if resp.StatusCode != status {
		t.Fatalf("status %d, want %d", resp.StatusCode, status)
	}
	if code == "" {
		return
	}
	var p struct{ Code string }
	if err := json.NewDecoder(resp.Body).Decode(&p); err != nil {
		t.Fatal(err)
	}
	if p.Code != code {
		t.Fatalf("code %q, want %q", p.Code, code)
	}
}

// object returns data.object of a fixture event.
func object(t *testing.T, fixture string, mutate func(map[string]any)) json.RawMessage {
	t.Helper()
	var ev struct {
		Data struct{ Object json.RawMessage }
	}
	if err := json.Unmarshal(testutil.StripeEvent(t, fixture, mutate), &ev); err != nil {
		t.Fatal(err)
	}
	return ev.Data.Object
}

func TestBadSignature(t *testing.T) {
	ts := testutil.NewServer(t)
	body := testutil.StripeEvent(t, "invoice_paid_subscription", nil)
	wantStatus(t, testutil.PostWebhook(ts, "acme", "whsec_wrong", body), http.StatusBadRequest, "invalid_signature")
	if n := count(t, ts.DB, "processed_events"); n != 0 {
		t.Fatalf("processed_events: %d rows, want 0", n)
	}
}

func TestMissingSignature(t *testing.T) {
	ts := testutil.NewServer(t)
	body := testutil.StripeEvent(t, "invoice_paid_subscription", nil)
	resp := ts.DoH(http.MethodPost, "/v1/webhooks/stripe/acme", "", nil, body)
	wantStatus(t, resp, http.StatusBadRequest, "invalid_signature")
}

func TestUnknownAccount(t *testing.T) {
	ts := testutil.NewServer(t)
	body := testutil.StripeEvent(t, "invoice_paid_subscription", nil)
	wantStatus(t, testutil.PostWebhook(ts, "nope", testutil.WebhookSecret, body), http.StatusNotFound, "unknown_account")
}

func TestAPIVersionMismatch(t *testing.T) {
	ts := testutil.NewServer(t)
	for _, v := range []string{"2024-06-20", "2026-10-29.endive"} {
		var ev map[string]any
		_ = json.Unmarshal(testutil.StripeEvent(t, "invoice_paid_subscription", nil), &ev)
		ev["api_version"] = v
		body, _ := json.Marshal(ev)
		wantStatus(t, testutil.PostWebhook(ts, "acme", testutil.WebhookSecret, body), http.StatusBadRequest, "api_version_mismatch")
	}
	if n := count(t, ts.DB, "processed_events"); n != 0 {
		t.Fatalf("processed_events: %d rows, want 0", n)
	}
}

func TestBodyOverOneMegabyte(t *testing.T) {
	ts := testutil.NewServer(t)
	body := testutil.StripeEvent(t, "invoice_paid_subscription", func(obj map[string]any) {
		obj["description"] = strings.Repeat("x", 1<<20)
	})
	wantStatus(t, testutil.PostWebhook(ts, "acme", testutil.WebhookSecret, body), http.StatusBadRequest, "invalid_payload")
}

func TestDuplicateEventProcessedOnce(t *testing.T) {
	ts := testutil.NewServer(t)
	seedProduct(t, ts.DB, "acme", "demoapp")
	ts.Stripe.SetInvoice("in_1SubDemoapp000000000", stripex.InvoiceDetails{})
	body := testutil.StripeEvent(t, "invoice_paid_subscription", nil)
	for range 2 {
		wantStatus(t, testutil.PostWebhook(ts, "acme", testutil.WebhookSecret, body), http.StatusOK, "")
	}
	if n := count(t, ts.DB, "processed_events"); n != 1 {
		t.Fatalf("processed_events: %d rows, want 1", n)
	}
	var account, typ, at string
	if err := ts.DB.QueryRow(`SELECT account, type, processed_at FROM processed_events`).Scan(&account, &typ, &at); err != nil {
		t.Fatal(err)
	}
	if account != "acme" || typ != "invoice.paid" || at != store.FormatTime(ts.Clock.Now()) {
		t.Fatalf("row: %s %s %s", account, typ, at)
	}
}

func TestUnknownProductIgnored(t *testing.T) {
	ts := testutil.NewServer(t)
	seedProduct(t, ts.DB, "acme", "demoapp")
	body := testutil.StripeEvent(t, "invoice_paid_payment_mode", func(obj map[string]any) {
		obj["metadata"] = map[string]any{"app": "fingrab"}
	})
	wantStatus(t, testutil.PostWebhook(ts, "acme", testutil.WebhookSecret, body), http.StatusOK, "")
	if n := count(t, ts.DB, "processed_events"); n != 1 {
		t.Fatalf("processed_events: %d rows, want 1", n)
	}
	assertNoBookings(t, ts.DB)
}

func TestCheckoutSessionCompletedNoop(t *testing.T) {
	ts := testutil.NewServer(t)
	seedProduct(t, ts.DB, "acme", "demoapp")
	body := testutil.StripeEvent(t, "checkout_session_completed", nil)
	wantStatus(t, testutil.PostWebhook(ts, "acme", testutil.WebhookSecret, body), http.StatusOK, "")
	if n := count(t, ts.DB, "processed_events"); n != 1 {
		t.Fatalf("processed_events: %d rows, want 1", n)
	}
	assertNoBookings(t, ts.DB)
}

func TestInvoicePaidIgnoresProductOfOtherAccount(t *testing.T) {
	ts := testutil.NewServer(t)
	seedProduct(t, ts.DB, "solytics", "demoapp", "price_1DemoappMonthly")
	body := testutil.StripeEvent(t, "invoice_paid_subscription", nil)
	wantStatus(t, testutil.PostWebhook(ts, "acme", testutil.WebhookSecret, body), http.StatusOK, "")
	assertNoBookings(t, ts.DB)

	p := &webhook.Processor{DB: ts.DB, Now: time.Now}
	got, err := p.ResolveInvoiceProduct(t.Context(), "acme", object(t, "invoice_paid_subscription", nil))
	if err != nil || got != "" {
		t.Fatalf("resolved %q, %v; want none", got, err)
	}
}

func TestProcessingErrorReturns500AndRollsBack(t *testing.T) {
	ts := testutil.NewServer(t)
	seedProduct(t, ts.DB, "acme", "demoapp")
	ts.Stripe.SetErr(errors.New("stripe down"))
	body := testutil.StripeEvent(t, "invoice_paid_payment_mode", func(obj map[string]any) {
		obj["metadata"] = map[string]any{"app": "demoapp", "aff_ref": "PARTNER1"}
	})
	wantStatus(t, testutil.PostWebhook(ts, "acme", testutil.WebhookSecret, body), http.StatusInternalServerError, "internal")
	if n := count(t, ts.DB, "processed_events"); n != 0 {
		t.Fatalf("processed_events: %d rows, want 0 so the retry works", n)
	}
}

func TestMalformedInvoiceReturns500AndRollsBack(t *testing.T) {
	ts := testutil.NewServer(t)
	body := testutil.StripeEvent(t, "invoice_paid_payment_mode", func(obj map[string]any) { obj["amount_paid"] = "lots" })
	wantStatus(t, testutil.PostWebhook(ts, "acme", testutil.WebhookSecret, body), http.StatusInternalServerError, "internal")
	if n := count(t, ts.DB, "processed_events"); n != 0 {
		t.Fatalf("processed_events: %d rows, want 0 so the retry works", n)
	}
}

func TestProductFromSubscriptionMetadata(t *testing.T) {
	db := testutil.NewDB(t)
	want := seedProduct(t, db, "acme", "demoapp")
	seedProduct(t, db, "acme", "fingrab", "price_1DemoappMonthly")
	assertResolves(t, db, "invoice_paid_subscription", nil, want)
}

func TestProductFromInvoiceMetadata(t *testing.T) {
	db := testutil.NewDB(t)
	want := seedProduct(t, db, "acme", "demoapp")
	seedProduct(t, db, "acme", "fingrab", "price_1DemoappOnce")
	assertResolves(t, db, "invoice_paid_payment_mode", nil, want)
}

func TestInvoiceMetadataWinsOverSubscriptionMetadata(t *testing.T) {
	db := testutil.NewDB(t)
	want := seedProduct(t, db, "acme", "fingrab")
	seedProduct(t, db, "acme", "demoapp")
	assertResolves(t, db, "invoice_paid_subscription", func(obj map[string]any) {
		obj["metadata"] = map[string]any{"app": "fingrab"}
	}, want)
}

func TestProductFromPriceID(t *testing.T) {
	db := testutil.NewDB(t)
	want := seedProduct(t, db, "acme", "demoapp", "price_1DemoappMonthly")
	assertResolves(t, db, "invoice_paid_subscription", func(obj map[string]any) {
		obj["parent"].(map[string]any)["subscription_details"].(map[string]any)["metadata"] = map[string]any{}
	}, want)
}

func TestInactiveProductNotResolved(t *testing.T) {
	db := testutil.NewDB(t)
	id := seedProduct(t, db, "acme", "demoapp", "price_1DemoappMonthly")
	if _, err := db.Exec(`UPDATE products SET active = 0 WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	assertResolves(t, db, "invoice_paid_subscription", nil, "")
}

func TestReplacementProductResolved(t *testing.T) {
	db := testutil.NewDB(t)
	old := seedProduct(t, db, "acme", "demoapp", "price_1DemoappMonthly")
	if _, err := db.Exec(`UPDATE products SET active = 0, slug = 'old' WHERE id = ?`, old); err != nil {
		t.Fatal(err)
	}
	repl := seedProduct(t, db, "acme", "demoapp", "price_1DemoappMonthly")
	assertResolves(t, db, "invoice_paid_subscription", nil, repl)
	assertResolves(t, db, "invoice_paid_payment_mode", nil, repl)
}

func assertResolves(t *testing.T, db *sql.DB, fixture string, mutate func(map[string]any), want string) {
	t.Helper()
	p := &webhook.Processor{DB: db, Now: time.Now}
	got, err := p.ResolveInvoiceProduct(t.Context(), "acme", object(t, fixture, mutate))
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("resolved %q, want %q", got, want)
	}
}

// TestFixturesMatchStripeShapes guards the hand-written fixtures against the pinned API version.
func TestFixturesMatchStripeShapes(t *testing.T) {
	for _, f := range []string{"invoice_paid_subscription", "invoice_paid_payment_mode"} {
		var inv stripe.Invoice
		if err := json.Unmarshal(object(t, f, nil), &inv); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		if inv.AmountPaid != 6581 || inv.TotalExcludingTax != 5530 || inv.Currency != "eur" || inv.CustomerEmail == "" ||
			inv.StatusTransitions.PaidAt == 0 || len(inv.Lines.Data) != 1 || inv.Lines.Data[0].Pricing.PriceDetails.Price.ID == "" {
			t.Fatalf("%s: unexpected shape %+v", f, inv)
		}
		if f == "invoice_paid_subscription" && inv.Parent.SubscriptionDetails.Metadata["app"] != "demoapp" {
			t.Fatalf("%s: no app in parent.subscription_details.metadata", f)
		}
		if f == "invoice_paid_payment_mode" && inv.Metadata["app"] != "demoapp" {
			t.Fatalf("%s: no app in metadata", f)
		}
	}
}
