package webhook_test

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jenslaufer/affiliate/backend/internal/commission"
	"github.com/jenslaufer/affiliate/backend/internal/money"
	"github.com/jenslaufer/affiliate/backend/internal/store"
	"github.com/jenslaufer/affiliate/backend/internal/stripex"
	"github.com/jenslaufer/affiliate/backend/internal/testutil"
)

// t0 is the paid_at of the first invoice in every test.
var t0 = time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)

// fx is a server with product demoapp (30 %, recurring, cap 12, hold 60 days),
// the active partner alice and its code promo_1.
type fx struct {
	ts                        *testutil.TS
	prodID, issuerID, aliceID string
}

func setup(t *testing.T, opts ...testutil.Option) *fx {
	t.Helper()
	ts := testutil.NewServer(t, opts...)
	f := &fx{ts: ts, prodID: seedProduct(t, ts.DB, "acme", "demoapp")}
	f.exec(t, `UPDATE products SET hold_days = 60 WHERE id = ?`, f.prodID)
	if err := ts.DB.QueryRow(`SELECT issuer_id FROM products WHERE id = ?`, f.prodID).Scan(&f.issuerID); err != nil {
		t.Fatal(err)
	}
	capMonths := 12
	f.rule(t, commission.Rule{Kind: commission.KindPercent, ValueBP: 3000, Recurring: true, CapMonths: &capMonths},
		time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC))
	f.aliceID = f.partner(t, "alice", "promo_1")
	return f
}

func (f *fx) exec(t *testing.T, q string, args ...any) {
	t.Helper()
	if _, err := f.ts.DB.Exec(q, args...); err != nil {
		t.Fatal(err)
	}
}

func (f *fx) rule(t *testing.T, r commission.Rule, validFrom time.Time) {
	t.Helper()
	if _, err := store.InsertRule(context.Background(), f.ts.DB, f.prodID, commission.DatedRule{Rule: r, ValidFrom: validFrom}, time.Now()); err != nil {
		t.Fatal(err)
	}
}

// partner creates an active partner with ref and a code with Stripe promotion code ID promo.
func (f *fx) partner(t *testing.T, ref, promo string) string {
	t.Helper()
	ctx, db := context.Background(), f.ts.DB
	p, err := store.EnsurePartner(ctx, db, store.SeedProgramID, "sub-"+ref, ref+"@example.com", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Apply(ctx, db, p.ID, ref, testutil.TermsVersion, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := store.Transition(ctx, db, p.ID, store.StatusApplied, store.StatusActive, ""); err != nil {
		t.Fatal(err)
	}
	c := store.PartnerCode{PartnerID: p.ID, ProductID: f.prodID, Code: "CODE-" + ref, PromotionCodeID: promo}
	if err := store.InsertPartnerCode(ctx, db, &c); err != nil {
		t.Fatal(err)
	}
	return p.ID
}

func (f *fx) suspend(t *testing.T, partnerID, mode string) {
	t.Helper()
	if err := store.Transition(context.Background(), f.ts.DB, partnerID, store.StatusActive, store.StatusSuspended, mode); err != nil {
		t.Fatal(err)
	}
}

// click stores a click of partnerID on the product at ts and returns its ID.
func (f *fx) click(t *testing.T, partnerID string, ts time.Time) string {
	t.Helper()
	id, err := store.InsertClick(context.Background(), f.ts.DB, partnerID, f.prodID, "visitor-1", "", "", ts)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// inv describes an invoice.paid event of customer cus_TestDemo0001.
type inv struct {
	id      string
	paidAt  time.Time
	det     stripex.InvoiceDetails // ChargeID and PaymentIntentID default to ch_<id>, pi_<id>
	affRef  string                 // goes into parent.subscription_details.metadata
	fixture string                 // default invoice_paid_subscription
	mutate  func(map[string]any)
}

// pay registers the invoice details with the fake Stripe and posts the event; it expects 200.
func (f *fx) pay(t *testing.T, i inv) {
	t.Helper()
	if i.det.ChargeID == "" {
		i.det.ChargeID = "ch_" + i.id
	}
	if i.det.PaymentIntentID == "" {
		i.det.PaymentIntentID = "pi_" + i.id
	}
	if i.fixture == "" {
		i.fixture = "invoice_paid_subscription"
	}
	f.ts.Stripe.SetInvoice(i.id, i.det)
	body := testutil.StripeEvent(t, i.fixture, func(obj map[string]any) {
		obj["id"] = i.id
		obj["created"] = i.paidAt.Add(-100 * time.Second).Unix()
		obj["status_transitions"].(map[string]any)["paid_at"] = i.paidAt.Unix()
		if i.affRef != "" {
			obj["parent"].(map[string]any)["subscription_details"].(map[string]any)["metadata"] =
				map[string]any{"app": "demoapp", "aff_ref": i.affRef}
		}
		if i.mutate != nil {
			i.mutate(obj)
		}
	})
	wantStatus(t, testutil.PostWebhook(f.ts, "acme", testutil.WebhookSecret, body), http.StatusOK, "")
}

func code(promo string) stripex.InvoiceDetails {
	return stripex.InvoiceDetails{PromotionCodeIDs: []string{promo}}
}

type entryRow struct {
	PartnerID, ProductID, IssuerID, ReferralID, Kind, Currency, InvoiceID, ChargeID, PaymentIntentID string
	EarnedAt, HoldUntil                                                                              string
	Amount, Base                                                                                     int64
	Blocked                                                                                          bool
}

func entries(t *testing.T, db *sql.DB) []entryRow {
	t.Helper()
	rows, err := db.Query(`SELECT partner_id, product_id, issuer_id, referral_id, kind, currency, invoice_id, charge_id,
		payment_intent_id, earned_at, hold_until, amount, base_amount, blocked FROM ledger_entries ORDER BY earned_at`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []entryRow
	for rows.Next() {
		var e entryRow
		if err := rows.Scan(&e.PartnerID, &e.ProductID, &e.IssuerID, &e.ReferralID, &e.Kind, &e.Currency, &e.InvoiceID,
			&e.ChargeID, &e.PaymentIntentID, &e.EarnedAt, &e.HoldUntil, &e.Amount, &e.Base, &e.Blocked); err != nil {
			t.Fatal(err)
		}
		out = append(out, e)
	}
	return out
}

type referralRow struct {
	ID, PartnerID, Source, ClickID, BoundAt, BindingInvoiceID, Customer string
}

func referrals(t *testing.T, db *sql.DB) []referralRow {
	t.Helper()
	rows, err := db.Query(`SELECT id, COALESCE(partner_id, ''), COALESCE(source, ''), COALESCE(click_id, ''), bound_at,
		COALESCE(binding_invoice_id, ''), stripe_customer FROM referrals ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []referralRow
	for rows.Next() {
		var r referralRow
		if err := rows.Scan(&r.ID, &r.PartnerID, &r.Source, &r.ClickID, &r.BoundAt, &r.BindingInvoiceID, &r.Customer); err != nil {
			t.Fatal(err)
		}
		out = append(out, r)
	}
	return out
}

func misses(t *testing.T, db *sql.DB) []string {
	t.Helper()
	rows, err := db.Query(`SELECT reason FROM attribution_misses ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var r string
		if err := rows.Scan(&r); err != nil {
			t.Fatal(err)
		}
		out = append(out, r)
	}
	return out
}

// wantAmounts asserts the commission amounts in earned_at order, all for partnerID.
func wantAmounts(t *testing.T, db *sql.DB, partnerID string, want ...int64) {
	t.Helper()
	es := entries(t, db)
	if len(es) != len(want) {
		t.Fatalf("%d entries %+v, want %d", len(es), es, len(want))
	}
	for i, e := range es {
		if e.Amount != want[i] || e.PartnerID != partnerID {
			t.Fatalf("entry %d: %+v, want amount %d for %s", i, e, want[i], partnerID)
		}
	}
}

func TestCodeInvoiceBooksCommission(t *testing.T) {
	f := setup(t)
	f.pay(t, inv{id: "in_1", paidAt: t0, det: stripex.InvoiceDetails{PromotionCodeIDs: []string{"promo_1"}, ChargeID: "ch_1", PaymentIntentID: "pi_1"}})

	refs := referrals(t, f.ts.DB)
	if len(refs) != 1 || refs[0].PartnerID != f.aliceID || refs[0].Source != "code" ||
		refs[0].BoundAt != store.FormatTime(t0) || refs[0].BindingInvoiceID != "in_1" || refs[0].Customer != "cus_TestDemo0001" {
		t.Fatalf("referrals %+v", refs)
	}
	es := entries(t, f.ts.DB)
	want := entryRow{PartnerID: f.aliceID, ProductID: f.prodID, IssuerID: f.issuerID, ReferralID: refs[0].ID,
		Kind: "commission", Currency: "eur", InvoiceID: "in_1", ChargeID: "ch_1", PaymentIntentID: "pi_1",
		EarnedAt: store.FormatTime(t0), HoldUntil: store.FormatTime(t0.AddDate(0, 0, 60)), Amount: 1659, Base: 5530}
	if len(es) != 1 || es[0] != want {
		t.Fatalf("entries %+v, want [%+v]", es, want)
	}
	if n := len(misses(t, f.ts.DB)); n != 0 {
		t.Fatalf("%d misses, want 0", n)
	}
}

func TestLinkInvoiceBooksCommission(t *testing.T) {
	f := setup(t)
	click := f.click(t, f.aliceID, t0.Add(-72*time.Hour))
	f.pay(t, inv{id: "in_1", paidAt: t0, affRef: "alice." + click})

	refs := referrals(t, f.ts.DB)
	if len(refs) != 1 || refs[0].PartnerID != f.aliceID || refs[0].Source != "link" || refs[0].ClickID != click {
		t.Fatalf("referrals %+v", refs)
	}
	wantAmounts(t, f.ts.DB, f.aliceID, 1659)
}

func TestRecurringInvoicesUntilCap(t *testing.T) {
	f := setup(t)
	f.pay(t, inv{id: "in_m0", paidAt: t0, det: code("promo_1")})
	for m := 1; m <= 12; m++ {
		f.pay(t, inv{id: fmt.Sprintf("in_m%d", m), paidAt: t0.AddDate(0, m, 0)})
	}
	if n := len(entries(t, f.ts.DB)); n != 12 {
		t.Fatalf("%d entries, want 12", n)
	}
	if n := count(t, f.ts.DB, "processed_events"); n != 13 {
		t.Fatalf("processed_events: %d, want 13", n)
	}
}

func TestSecondInvoiceReusesBinding(t *testing.T) {
	f := setup(t)
	f.pay(t, inv{id: "in_1", paidAt: t0, det: code("promo_1")})
	f.pay(t, inv{id: "in_2", paidAt: t0.AddDate(0, 1, 0)})
	wantAmounts(t, f.ts.DB, f.aliceID, 1659, 1659)
	if n := count(t, f.ts.DB, "referrals"); n != 1 {
		t.Fatalf("referrals: %d, want 1", n)
	}
}

func TestSameInvoiceTwoEventsBooksOnce(t *testing.T) {
	f := setup(t)
	f.pay(t, inv{id: "in_1", paidAt: t0, det: code("promo_1")})
	f.pay(t, inv{id: "in_1", paidAt: t0, det: code("promo_1")})
	wantAmounts(t, f.ts.DB, f.aliceID, 1659)
}

func TestBoundCustomerNotMoved(t *testing.T) {
	f := setup(t)
	f.partner(t, "other", "promo_2")
	f.pay(t, inv{id: "in_1", paidAt: t0, det: code("promo_1")})
	f.pay(t, inv{id: "in_2", paidAt: t0.AddDate(0, 1, 0), det: code("promo_2")})
	wantAmounts(t, f.ts.DB, f.aliceID, 1659, 1659)
}

func TestZeroInvoiceDoesNotBind(t *testing.T) {
	f := setup(t)
	f.pay(t, inv{id: "in_0", paidAt: t0, det: code("promo_1"), fixture: "invoice_paid_zero"})
	if n := count(t, f.ts.DB, "referrals") + count(t, f.ts.DB, "attribution_misses"); n != 0 {
		t.Fatalf("%d referral/miss rows after a zero invoice, want 0", n)
	}
	paid := t0.AddDate(0, 0, 14)
	f.pay(t, inv{id: "in_1", paidAt: paid, det: code("promo_1")})
	refs := referrals(t, f.ts.DB)
	if len(refs) != 1 || refs[0].BoundAt != store.FormatTime(paid) || refs[0].BindingInvoiceID != "in_1" {
		t.Fatalf("referrals %+v, want bound at %s", refs, store.FormatTime(paid))
	}
	wantAmounts(t, f.ts.DB, f.aliceID, 1659)
}

func TestUnattributedFirstPaymentNeverBinds(t *testing.T) {
	f := setup(t)
	f.pay(t, inv{id: "in_1", paidAt: t0})
	refs := referrals(t, f.ts.DB)
	if len(refs) != 1 || refs[0].PartnerID != "" || refs[0].Source != "" {
		t.Fatalf("referrals %+v, want one unattributed", refs)
	}
	f.pay(t, inv{id: "in_2", paidAt: t0.AddDate(0, 1, 0), det: code("promo_1")})
	if n := len(entries(t, f.ts.DB)); n != 0 {
		t.Fatalf("%d entries, want 0", n)
	}
	if n := count(t, f.ts.DB, "referrals"); n != 1 {
		t.Fatalf("referrals: %d, want 1", n)
	}
	if n := len(misses(t, f.ts.DB)); n != 0 {
		t.Fatalf("%d misses, want 0", n)
	}
}

func TestOrdinaryPromotionCodeIsNoSignal(t *testing.T) {
	f := setup(t)
	f.pay(t, inv{id: "in_1", paidAt: t0, det: code("promo_newsletter")})
	if n := len(misses(t, f.ts.DB)) + len(entries(t, f.ts.DB)); n != 0 {
		t.Fatalf("%d miss/entry rows, want 0", n)
	}
}

// A promotion code tagged with partner metadata in Stripe but not in partner_codes is a
// failed signal: unknown_code, and the customer stays unattributed.
func TestUnknownPartnerCodeIsMiss(t *testing.T) {
	f := setup(t)
	f.pay(t, inv{id: "in_1", paidAt: t0, det: stripex.InvoiceDetails{PromotionCodeIDs: []string{"promo_legacy"},
		PartnerPromoIDs: []string{"promo_legacy"}}})
	if got := misses(t, f.ts.DB); len(got) != 1 || got[0] != "unknown_code" {
		t.Fatalf("misses %v, want [unknown_code]", got)
	}
	if n := len(entries(t, f.ts.DB)); n != 0 {
		t.Fatalf("%d entries, want 0", n)
	}
}

func TestMissRecorded(t *testing.T) {
	f := setup(t)
	b := f.partner(t, "suspendedb", "promo_2")
	f.suspend(t, b, "all")
	for range 2 { // the same invoice under two event IDs
		f.pay(t, inv{id: "in_1", paidAt: t0, det: code("promo_2")})
	}
	if got := misses(t, f.ts.DB); len(got) != 1 || got[0] != "partner_not_active" {
		t.Fatalf("misses %v, want [partner_not_active]", got)
	}
	var invoiceID, currency string
	var amount int64
	if err := f.ts.DB.QueryRow(`SELECT invoice_id, amount, currency FROM attribution_misses`).Scan(&invoiceID, &amount, &currency); err != nil {
		t.Fatal(err)
	}
	if invoiceID != "in_1" || amount != 5530 || currency != "eur" {
		t.Fatalf("miss %s %d %s", invoiceID, amount, currency)
	}
	if n := len(entries(t, f.ts.DB)); n != 0 {
		t.Fatalf("%d entries, want 0", n)
	}
}

func TestLinkMissRecorded(t *testing.T) {
	f := setup(t)
	click := f.click(t, f.aliceID, t0.Add(-31*24*time.Hour))
	f.pay(t, inv{id: "in_1", paidAt: t0, affRef: "alice." + click})
	if got := misses(t, f.ts.DB); len(got) != 1 || got[0] != "click_expired" {
		t.Fatalf("misses %v, want [click_expired]", got)
	}
}

func TestSuspendAllStopsCommission(t *testing.T) {
	for mode, want := range map[string][]int64{"all": {1659}, "new_only": {1659, 1659}} {
		t.Run(mode, func(t *testing.T) {
			f := setup(t)
			f.pay(t, inv{id: "in_1", paidAt: t0, det: code("promo_1")})
			f.suspend(t, f.aliceID, mode)
			f.pay(t, inv{id: "in_2", paidAt: t0.AddDate(0, 1, 0)})
			wantAmounts(t, f.ts.DB, f.aliceID, want...)
		})
	}
}

func TestPartnerRateOverride(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	if err := store.SetPartnerRate(ctx, f.ts.DB, f.aliceID, f.prodID, commission.Rule{Kind: commission.KindPercent, ValueBP: 3500, Recurring: true}); err != nil {
		t.Fatal(err)
	}
	f.pay(t, inv{id: "in_1", paidAt: t0, det: code("promo_1")})
	if err := store.SetPartnerRate(ctx, f.ts.DB, f.aliceID, f.prodID, commission.Rule{Kind: commission.KindPercent, ValueBP: 5000, Recurring: true}); err != nil {
		t.Fatal(err)
	}
	f.pay(t, inv{id: "in_2", paidAt: t0.AddDate(0, 1, 0)})
	wantAmounts(t, f.ts.DB, f.aliceID, 1936, 1936)
}

func TestRuleSnapshot(t *testing.T) {
	f := setup(t)
	f.pay(t, inv{id: "in_1", paidAt: t0, det: code("promo_1")})
	f.rule(t, commission.Rule{Kind: commission.KindPercent, ValueBP: 5000, Recurring: true}, t0.AddDate(0, 0, 1))
	f.pay(t, inv{id: "in_2", paidAt: t0.AddDate(0, 1, 0)})
	wantAmounts(t, f.ts.DB, f.aliceID, 1659, 1659)
}

func TestPaymentModeInvoice(t *testing.T) {
	f := setup(t)
	click := f.click(t, f.aliceID, t0.Add(-72*time.Hour))
	f.pay(t, inv{id: "in_1", paidAt: t0, fixture: "invoice_paid_payment_mode", mutate: func(obj map[string]any) {
		obj["metadata"] = map[string]any{"app": "demoapp", "aff_ref": "alice." + click}
	}})
	if refs := referrals(t, f.ts.DB); len(refs) != 1 || refs[0].Source != "link" {
		t.Fatalf("referrals %+v", refs)
	}
	wantAmounts(t, f.ts.DB, f.aliceID, 1659)
}

func TestFixedRuleCurrencyMismatchIsMiss(t *testing.T) {
	f := setup(t)
	f.rule(t, commission.Rule{Kind: commission.KindFixed, Value: money.Money{Amount: 1000, Currency: "eur"}, Recurring: true},
		time.Date(2025, 6, 1, 0, 0, 0, 0, time.UTC))
	f.pay(t, inv{id: "in_1", paidAt: t0, det: code("promo_1"), mutate: func(obj map[string]any) { obj["currency"] = "usd" }})
	if got := misses(t, f.ts.DB); len(got) != 1 || got[0] != "currency_mismatch" {
		t.Fatalf("misses %v, want [currency_mismatch]", got)
	}
	if n := len(entries(t, f.ts.DB)); n != 0 {
		t.Fatalf("%d entries, want 0", n)
	}
	if refs := referrals(t, f.ts.DB); len(refs) != 1 || refs[0].PartnerID != f.aliceID {
		t.Fatalf("referrals %+v, want bound to alice", refs)
	}
}

// TestCommissionWithoutChargeWarns: a commission no refund or dispute can ever match
// (the invoice had no charge) is booked, but logged as a warning with the invoice ID.
func TestCommissionWithoutChargeWarns(t *testing.T) {
	f := setup(t)
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })

	f.ts.Stripe.SetInvoice("in_1", code("promo_1")) // no ChargeID
	body := testutil.StripeEvent(t, "invoice_paid_subscription", func(obj map[string]any) { obj["id"] = "in_1" })
	wantStatus(t, testutil.PostWebhook(f.ts, "acme", testutil.WebhookSecret, body), http.StatusOK, "")

	if es := wantLedger(t, f, "commission", 1659); es[0].ChargeID != "" {
		t.Fatalf("commission %+v, want no charge", es[0])
	}
	log := buf.String()
	if !strings.Contains(log, "level=WARN") || !strings.Contains(log, "invoice=in_1") || !strings.Contains(log, "without charge") {
		t.Fatalf("log %q, want a warning about invoice in_1 without charge", log)
	}
}
