package payout_test

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/jenslaufer/affiliate/backend/internal/money"
	"github.com/jenslaufer/affiliate/backend/internal/payout"
	"github.com/jenslaufer/affiliate/backend/internal/store"
	"github.com/jenslaufer/affiliate/backend/internal/testutil"
)

const minimum = 5000

// dec is a time in December 2026, after every November hold in these tests.
var dec = time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)

func nov(d int) time.Time { return time.Date(2026, 11, d, 0, 0, 0, 0, time.UTC) }

type fixture struct {
	t   *testing.T
	db  *sql.DB
	ctx context.Context
}

func newFixture(t *testing.T) *fixture {
	return &fixture{t: t, db: testutil.NewDB(t), ctx: t.Context()}
}

// issuer creates an issuer and a product of it; it returns both IDs.
func (f *fixture) issuer(prefix string) (issuerID, productID string) {
	f.t.Helper()
	i := store.IssuerRecord{LegalName: "Issuer " + prefix, AddressLine1: "Weg 1", PostalCode: "10115", City: "Berlin",
		Country: "DE", CreditNotePrefix: prefix}
	if err := store.InsertIssuer(f.ctx, f.db, &i, nov(1)); err != nil {
		f.t.Fatal(err)
	}
	p := store.Product{ProgramID: store.SeedProgramID, Slug: "p-" + prefix, Name: "p", IssuerID: i.ID, StripeAccount: "acme",
		AppKey: prefix, CookieDays: 30, HoldDays: 30, LandingURL: "https://p.test", Active: true}
	if err := store.InsertProduct(f.ctx, f.db, &p, nov(1)); err != nil {
		f.t.Fatal(err)
	}
	return i.ID, p.ID
}

// partner creates a partner with complete payout, billing and tax data (vat 1900 bp).
func (f *fixture) partner(sub string) string {
	f.t.Helper()
	p, err := store.EnsurePartner(f.ctx, f.db, store.SeedProgramID, sub, sub+"@example.com", nov(1))
	if err != nil {
		f.t.Fatal(err)
	}
	if err := store.Apply(f.ctx, f.db, p.ID, sub, "v1", "", nov(1)); err != nil {
		f.t.Fatal(err)
	}
	if err := store.SetPayoutDetails(f.ctx, f.db, p.ID, "Holder "+sub, "DE89370400440532013000", "COBADEFFXXX"); err != nil {
		f.t.Fatal(err)
	}
	p.LegalName, p.AddressLine1, p.PostalCode, p.City, p.Country = "Legal "+sub, "Str 1", "20095", "Hamburg", "DE"
	if err := store.SetBillingDetails(f.ctx, f.db, p); err != nil {
		f.t.Fatal(err)
	}
	if err := store.SetTax(f.ctx, f.db, p.ID, 1900, "note "+sub); err != nil {
		f.t.Fatal(err)
	}
	return p.ID
}

func (f *fixture) exec(q string, args ...any) {
	f.t.Helper()
	if _, err := f.db.Exec(q, args...); err != nil {
		f.t.Fatal(err)
	}
}

// entry books a commission of amount for the partner on the product, maturing at hold.
func (f *fixture) entry(partner, issuer, product string, amount int64, cur string, hold time.Time) string {
	f.t.Helper()
	e := store.Entry{PartnerID: partner, ProductID: product, IssuerID: issuer, Kind: store.KindCommission,
		Amount: money.Money{Amount: amount, Currency: cur}, EarnedAt: nov(1), HoldUntil: hold, CreatedAt: nov(1)}
	if err := store.InsertEntry(f.ctx, f.db, &e); err != nil {
		f.t.Fatal(err)
	}
	return e.ID
}

func (f *fixture) run(period string, dry bool, now time.Time) payout.Result {
	f.t.Helper()
	r, err := payout.Run(f.ctx, f.db, store.SeedProgramID, period, minimum, dry, now)
	if err != nil {
		f.t.Fatal(err)
	}
	return r
}

func (f *fixture) payoutOf(entryID string) string {
	f.t.Helper()
	var id sql.NullString
	if err := f.db.QueryRow(`SELECT payout_id FROM ledger_entries WHERE id = ?`, entryID).Scan(&id); err != nil {
		f.t.Fatal(err)
	}
	return id.String
}

func (f *fixture) count(q string, args ...any) int {
	f.t.Helper()
	var n int
	if err := f.db.QueryRow(q, args...).Scan(&n); err != nil {
		f.t.Fatal(err)
	}
	return n
}

func numbers(r payout.Result) []string {
	var out []string
	for _, p := range r.Created {
		out = append(out, p.CreditNoteNumber)
	}
	return out
}

func reasons(r payout.Result) []string {
	var out []string
	for _, s := range r.Skipped {
		out = append(out, s.Reason)
	}
	return out
}

func eq(t *testing.T, got, want []string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}

func TestRunGroupsByPartnerIssuerCurrency(t *testing.T) {
	f := newFixture(t)
	x := f.partner("xavier")
	a, pa := f.issuer("A-")
	b, pb := f.issuer("B-")
	ea1 := f.entry(x, a, pa, 3000, "eur", nov(10))
	ea2 := f.entry(x, a, pa, 3000, "eur", nov(11))
	eb := f.entry(x, b, pb, 6000, "eur", nov(10))
	eu := f.entry(x, a, pa, 7000, "usd", nov(10))

	r := f.run("2026-11", false, dec)
	if len(r.Created) != 3 || len(r.Skipped) != 0 {
		t.Fatalf("result %+v", r)
	}
	byNumber := map[string]payout.Payout{}
	for _, p := range r.Created {
		byNumber[p.CreditNoteNumber] = p
	}
	pA, pU, pB := byNumber["A-00001"], byNumber["A-00002"], byNumber["B-00001"]
	if pA.IssuerID != a || pA.Currency != "eur" || pA.Net != 6000 || pA.EntriesCount != 2 || pA.PartnerID != x ||
		pA.Period != "2026-11" || pA.ID == "" {
		t.Fatalf("A eur %+v", pA)
	}
	if pU.IssuerID != a || pU.Currency != "usd" || pU.Net != 7000 {
		t.Fatalf("A usd %+v", pU)
	}
	if pB.IssuerID != b || pB.Net != 6000 || pB.EntriesCount != 1 {
		t.Fatalf("B %+v", pB)
	}
	if f.payoutOf(ea1) != pA.ID || f.payoutOf(ea2) != pA.ID || f.payoutOf(eb) != pB.ID || f.payoutOf(eu) != pU.ID {
		t.Fatal("entries not linked to their payouts")
	}
	if n := f.count(`SELECT credit_note_counter FROM issuers WHERE id = ?`, a); n != 2 {
		t.Fatalf("issuer A counter %d", n)
	}
	// Snapshots of issuer, billing and bank data.
	if pA.Issuer.LegalName != "Issuer A-" || pA.Issuer.CreditNotePrefix != "A-" || pA.Billing.LegalName != "Legal xavier" ||
		pA.Bank.IBAN != "DE89370400440532013000" || pA.Bank.PartnerRef != "xavier" || pA.TaxNote != "note xavier" {
		t.Fatalf("snapshots %+v", pA)
	}
	got, err := payout.Get(f.ctx, f.db, pA.ID)
	if err != nil || got.CreditNoteNumber != "A-00001" || got.Billing.City != "Hamburg" || got.Bank.AccountHolder != "Holder xavier" ||
		got.Issuer.City != "Berlin" || !got.CreatedAt.Equal(dec) || got.PaidAt != nil {
		t.Fatalf("get %+v %v", got, err)
	}
}

func TestRunOnlyMatured(t *testing.T) {
	f := newFixture(t)
	x := f.partner("xavier")
	a, pa := f.issuer("A-")
	atEnd := f.entry(x, a, pa, 3000, "eur", time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))
	in := f.entry(x, a, pa, 3000, "eur", nov(15))
	after := f.entry(x, a, pa, 9000, "eur", time.Date(2026, 12, 1, 0, 0, 1, 0, time.UTC))

	r := f.run("2026-11", false, dec)
	if len(r.Created) != 1 || r.Created[0].Net != 6000 {
		t.Fatalf("result %+v", r)
	}
	if f.payoutOf(atEnd) == "" || f.payoutOf(in) == "" || f.payoutOf(after) != "" {
		t.Fatal("wrong entries linked")
	}

	// Run early: an entry that matures after now is excluded even within the period.
	f2 := newFixture(t)
	y := f2.partner("yvonne")
	b, pb := f2.issuer("B-")
	ripe := f2.entry(y, b, pb, 6000, "eur", nov(10))
	unripe := f2.entry(y, b, pb, 6000, "eur", nov(25))
	r = f2.run("2026-11", false, nov(20))
	if len(r.Created) != 1 || r.Created[0].Net != 6000 || f2.payoutOf(ripe) == "" || f2.payoutOf(unripe) != "" {
		t.Fatalf("early run %+v", r)
	}
}

func TestPayoutPeriodBoundaryUTC(t *testing.T) {
	f := newFixture(t)
	x := f.partner("xavier")
	a, pa := f.issuer("A-")
	cet := time.FixedZone("CET", 3600)
	e1 := f.entry(x, a, pa, 3000, "eur", time.Date(2026, 11, 30, 23, 30, 0, 0, cet))
	e2 := f.entry(x, a, pa, 3000, "eur", time.Date(2026, 12, 1, 0, 30, 0, 0, cet))
	e3 := f.entry(x, a, pa, 3000, "eur", time.Date(2026, 12, 1, 1, 30, 0, 0, cet))

	f.run("2026-11", false, dec)
	if f.payoutOf(e1) == "" || f.payoutOf(e2) == "" || f.payoutOf(e3) != "" {
		t.Fatalf("linked: %q %q %q", f.payoutOf(e1), f.payoutOf(e2), f.payoutOf(e3))
	}
}

func TestRunSkipsReasons(t *testing.T) {
	cases := []struct {
		name, reason string
		amount       int64
		setup        func(f *fixture, partner string)
	}{
		{"negative", "not_positive", -100, nil},
		{"zero", "not_positive", 0, nil},
		{"below minimum", "below_minimum", 4999, nil},
		{"no iban", "missing_payout_details", 5000, func(f *fixture, p string) {
			f.exec(`UPDATE partners SET iban = NULL WHERE id = ?`, p)
		}},
		{"no legal name", "missing_billing_details", 5000, func(f *fixture, p string) {
			f.exec(`UPDATE partners SET legal_name = NULL WHERE id = ?`, p)
		}},
		{"no tax rate", "missing_tax_rate", 5000, func(f *fixture, p string) {
			f.exec(`UPDATE partners SET vat_rate_bp = NULL WHERE id = ?`, p)
		}},
		// Order: not_positive and below_minimum come before missing data.
		{"minimum before data", "below_minimum", 100, func(f *fixture, p string) {
			f.exec(`UPDATE partners SET iban = NULL, legal_name = NULL, vat_rate_bp = NULL WHERE id = ?`, p)
		}},
		{"payout before billing", "missing_payout_details", 5000, func(f *fixture, p string) {
			f.exec(`UPDATE partners SET iban = NULL, legal_name = NULL, vat_rate_bp = NULL WHERE id = ?`, p)
		}},
		{"paid out", "already_paid_out_for_period", 5000, func(f *fixture, p string) {
			var issuer string
			if err := f.db.QueryRow(`SELECT id FROM issuers`).Scan(&issuer); err != nil {
				f.t.Fatal(err)
			}
			f.exec(`INSERT INTO payouts (id, partner_id, issuer_id, currency, period, credit_note_number, net, vat_rate_bp,
				vat_amount, gross, issuer_snapshot, billing_snapshot, payout_snapshot, entries_count, created_at)
				VALUES (?,?,?,'eur','2026-11','X-1',1,0,0,1,'{}','{}','{}',1,?)`, store.NewID(), p, issuer, store.FormatTime(nov(1)))
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t)
			x := f.partner("xavier")
			a, pa := f.issuer("A-")
			e := f.entry(x, a, pa, c.amount, "eur", nov(10))
			if c.setup != nil {
				c.setup(f, x)
			}
			r := f.run("2026-11", false, dec)
			if len(r.Created) != 0 || len(r.Skipped) != 1 {
				t.Fatalf("result %+v", r)
			}
			s := r.Skipped[0]
			if s.Reason != c.reason || s.PartnerID != x || s.IssuerID != a || s.Currency != "eur" || s.Amount != c.amount {
				t.Fatalf("skip %+v", s)
			}
			if f.payoutOf(e) != "" {
				t.Fatal("skipped entry linked")
			}
			if n := f.count(`SELECT credit_note_counter FROM issuers WHERE id = ?`, a); n != 0 {
				t.Fatalf("counter %d", n)
			}
		})
	}
}

func TestNegativeCarry(t *testing.T) {
	f := newFixture(t)
	x := f.partner("xavier")
	a, pa := f.issuer("A-")
	neg := f.entry(x, a, pa, -2000, "eur", nov(10))
	pos := f.entry(x, a, pa, 5000, "eur", nov(11))

	r := f.run("2026-11", false, dec)
	eq(t, reasons(r), []string{"below_minimum"})
	if r.Skipped[0].Amount != 3000 || f.payoutOf(neg) != "" || f.payoutOf(pos) != "" {
		t.Fatalf("skip %+v", r.Skipped[0])
	}

	f.entry(x, a, pa, 4000, "eur", time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC))
	r = f.run("2026-12", false, time.Date(2027, 1, 5, 0, 0, 0, 0, time.UTC))
	if len(r.Created) != 1 || r.Created[0].Net != 7000 || r.Created[0].EntriesCount != 3 || r.Created[0].Period != "2026-12" {
		t.Fatalf("december %+v", r)
	}
}

func TestVAT(t *testing.T) {
	for _, c := range []struct {
		rate            int
		vat, gross, net int64
	}{
		{1900, 3152, 19742, 16590},
		{0, 0, 16590, 16590},
	} {
		f := newFixture(t)
		x := f.partner("xavier")
		f.exec(`UPDATE partners SET vat_rate_bp = ? WHERE id = ?`, c.rate, x)
		a, pa := f.issuer("A-")
		f.entry(x, a, pa, c.net, "eur", nov(10))
		r := f.run("2026-11", false, dec)
		if len(r.Created) != 1 {
			t.Fatalf("result %+v", r)
		}
		p := r.Created[0]
		if p.Net != c.net || p.VATRateBP != c.rate || p.VATAmount != c.vat || p.Gross != c.gross {
			t.Fatalf("rate %d: %+v", c.rate, p)
		}
		got, err := payout.Get(f.ctx, f.db, p.ID)
		if err != nil || got.VATAmount != c.vat || got.Gross != c.gross || got.VATRateBP != c.rate {
			t.Fatalf("stored %+v %v", got, err)
		}
	}
}

func TestRunTwiceIdempotent(t *testing.T) {
	f := newFixture(t)
	x := f.partner("xavier")
	a, pa := f.issuer("A-")
	f.entry(x, a, pa, 6000, "eur", nov(10))
	if r := f.run("2026-11", false, dec); len(r.Created) != 1 {
		t.Fatalf("first %+v", r)
	}
	if r := f.run("2026-11", false, dec); len(r.Created) != 0 || len(r.Skipped) != 0 {
		t.Fatalf("second %+v", r)
	}

	// A late entry of the same period cannot join the existing payout; it carries over.
	late := f.entry(x, a, pa, 6000, "eur", nov(20))
	r := f.run("2026-11", false, dec)
	eq(t, reasons(r), []string{"already_paid_out_for_period"})
	if len(r.Created) != 0 || f.payoutOf(late) != "" {
		t.Fatalf("late %+v", r)
	}
	r = f.run("2026-12", false, time.Date(2027, 1, 5, 0, 0, 0, 0, time.UTC))
	eq(t, numbers(r), []string{"A-00002"})
	if f.payoutOf(late) != r.Created[0].ID {
		t.Fatal("late entry not carried into december")
	}
}

func TestDryRunWritesNothing(t *testing.T) {
	f := newFixture(t)
	x := f.partner("xavier")
	a, pa := f.issuer("A-")
	e := f.entry(x, a, pa, 6000, "eur", nov(10))
	f.entry(x, a, pa, 100, "usd", nov(10))

	r := f.run("2026-11", true, dec)
	if len(r.Created) != 1 || len(r.Skipped) != 1 {
		t.Fatalf("result %+v", r)
	}
	p := r.Created[0]
	if p.CreditNoteNumber != "" || p.ID != "" || p.Net != 6000 || p.Gross != 7140 || p.Issuer.LegalName != "Issuer A-" {
		t.Fatalf("would-be payout %+v", p)
	}
	if f.count(`SELECT COUNT(*) FROM payouts`) != 0 || f.payoutOf(e) != "" ||
		f.count(`SELECT credit_note_counter FROM issuers WHERE id = ?`, a) != 0 {
		t.Fatal("dry run wrote")
	}
}

func TestBlockedEntriesExcluded(t *testing.T) {
	f := newFixture(t)
	x := f.partner("xavier")
	a, pa := f.issuer("A-")
	ok := f.entry(x, a, pa, 6000, "eur", nov(10))
	blocked := f.entry(x, a, pa, 9000, "eur", nov(10))
	f.exec(`UPDATE ledger_entries SET blocked = 1 WHERE id = ?`, blocked)

	r := f.run("2026-11", false, dec)
	if len(r.Created) != 1 || r.Created[0].Net != 6000 || r.Created[0].EntriesCount != 1 {
		t.Fatalf("result %+v", r)
	}
	if f.payoutOf(ok) == "" || f.payoutOf(blocked) != "" {
		t.Fatal("blocked entry linked")
	}
}

func TestRunRejectsPeriod(t *testing.T) {
	f := newFixture(t)
	for _, p := range []string{"", "2026-13", "2026-1", "26-11", "2026-11-01", "2026-12"} {
		if _, err := payout.Run(f.ctx, f.db, store.SeedProgramID, p, minimum, false, nov(20)); !errors.Is(err, payout.ErrInvalidPeriod) {
			t.Errorf("period %q: %v", p, err)
		}
	}
	// The current month is allowed.
	if _, err := payout.Run(f.ctx, f.db, store.SeedProgramID, "2026-11", minimum, false, nov(20)); err != nil {
		t.Fatal(err)
	}
}

func TestMarkPaid(t *testing.T) {
	f := newFixture(t)
	x := f.partner("xavier")
	a, pa := f.issuer("A-")
	f.entry(x, a, pa, 6000, "eur", nov(10))
	id := f.run("2026-11", false, dec).Created[0].ID

	p, err := payout.MarkPaid(f.ctx, f.db, id, dec.Add(time.Hour))
	if err != nil || p.PaidAt == nil || !p.PaidAt.Equal(dec.Add(time.Hour)) {
		t.Fatalf("mark %+v %v", p, err)
	}
	if _, err := payout.MarkPaid(f.ctx, f.db, id, dec); !errors.Is(err, payout.ErrAlreadyPaid) {
		t.Fatalf("second: %v", err)
	}
	if _, err := payout.MarkPaid(f.ctx, f.db, store.NewID(), dec); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
}

func TestCSV(t *testing.T) {
	p := payout.Payout{CreditNoteNumber: "A-00001", Currency: "eur", Gross: 16590,
		Bank: payout.Bank{PartnerRef: "anna-a", AccountHolder: "Anna, A.", IBAN: "DE89370400440532013000", BIC: "COBADEFFXXX"}}
	q := payout.Payout{CreditNoteNumber: "A-00002", Currency: "eur", Gross: 5005,
		Bank: payout.Bank{PartnerRef: "bert-b", AccountHolder: `Bert "B"`, IBAN: "DE02120300000000202051"}}
	var buf bytes.Buffer
	if err := payout.CSV(&buf, []payout.Payout{p, q}); err != nil {
		t.Fatal(err)
	}
	want := "credit_note_number,partner_ref,account_holder,iban,bic,amount,currency,reference\r\n" +
		"A-00001,anna-a,\"Anna, A.\",DE89370400440532013000,COBADEFFXXX,165.90,eur,Gutschrift A-00001\r\n" +
		"A-00002,bert-b,\"Bert \"\"B\"\"\",DE02120300000000202051,,50.05,eur,Gutschrift A-00002\r\n"
	if buf.String() != want {
		t.Fatalf("csv:\n%q\nwant\n%q", buf.String(), want)
	}
}

func TestFormatAmount(t *testing.T) {
	for _, c := range []struct {
		amount int64
		cur    string
		want   string
	}{
		{16590, "eur", "165.90"}, {5, "eur", "0.05"}, {100, "usd", "1.00"}, {0, "eur", "0.00"},
		{-150, "eur", "-1.50"}, {1500, "jpy", "1500"}, {12345, "kwd", "12.345"},
	} {
		if got := payout.FormatAmount(c.amount, c.cur); got != c.want {
			t.Errorf("%d %s: %q, want %q", c.amount, c.cur, got, c.want)
		}
	}
}
