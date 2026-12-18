package httpapi_test

import (
	"slices"
	"testing"
	"time"

	"github.com/jenslaufer/affiliate/backend/internal/money"
	"github.com/jenslaufer/affiliate/backend/internal/store"
	"github.com/jenslaufer/affiliate/backend/internal/testutil"
)

func day(d int) time.Time { return time.Date(2026, 11, d, 0, 0, 0, 0, time.UTC) }

// seedEntry books a commission entry for the partner on the product. payout is "", "open" or "paid".
func seedEntry(t *testing.T, ts *testutil.TS, partner, product string, amount int64, cur string, earned, hold time.Time, payout string) string {
	t.Helper()
	var issuer string
	if err := ts.DB.QueryRow(`SELECT issuer_id FROM products WHERE id = ?`, product).Scan(&issuer); err != nil {
		t.Fatal(err)
	}
	e := store.Entry{PartnerID: partner, ProductID: product, IssuerID: issuer, Kind: store.KindCommission,
		Amount: money.Money{Amount: amount, Currency: cur}, EarnedAt: earned, HoldUntil: hold, CreatedAt: earned}
	if err := store.InsertEntry(t.Context(), ts.DB, &e); err != nil {
		t.Fatal(err)
	}
	if payout != "" {
		pid := store.NewID()
		var paid *string
		if payout == "paid" {
			s := store.FormatTime(earned)
			paid = &s
		}
		if _, err := ts.DB.Exec(`INSERT INTO payouts (id, partner_id, issuer_id, currency, period, credit_note_number, net,
			vat_rate_bp, vat_amount, gross, issuer_snapshot, billing_snapshot, payout_snapshot, entries_count, created_at, paid_at)
			VALUES (?,?,?,?,?,?,1,0,0,1,'{}','{}','{}',1,?,?)`, pid, partner, issuer, cur, pid, pid,
			store.FormatTime(earned), paid); err != nil {
			t.Fatal(err)
		}
		if _, err := ts.DB.Exec(`UPDATE ledger_entries SET payout_id = ? WHERE id = ?`, pid, e.ID); err != nil {
			t.Fatal(err)
		}
	}
	return e.ID
}

func seedClick(t *testing.T, ts *testutil.TS, partner, product string, at time.Time) {
	t.Helper()
	if _, err := ts.DB.Exec(`INSERT INTO clicks (id, partner_id, product_id, visitor_id, ts) VALUES (?,?,?,'v',?)`,
		store.NewID(), partner, product, store.FormatTime(at)); err != nil {
		t.Fatal(err)
	}
}

func seedCustomer(t *testing.T, ts *testutil.TS, partner, product, customer string, at time.Time, blocked bool) {
	t.Helper()
	r := store.Referral{PartnerID: partner, ProductID: product, Account: "acme", Customer: customer, Source: "link",
		BoundAt: at, Blocked: blocked}
	if blocked {
		r.BlockedReason = "self_referral"
	}
	if err := store.InsertReferral(t.Context(), ts.DB, &r); err != nil {
		t.Fatal(err)
	}
}

func TestMyLinks(t *testing.T) {
	ts := testutil.NewServer(t)
	id := activePartner(t, ts, "u1", "alice")
	pid := couponProduct(t, ts, "app", "co_1")
	postCode(t, ts, id, obj{"product_id": pid, "code": "ALICE30"}, 201, "")
	other := activePartner(t, ts, "u2", "someone")
	postCode(t, ts, other, obj{"product_id": pid, "code": "SOMEONE10"}, 201, "")
	// An inactive product is not listed; a landing URL with a query gets "&via=".
	b := productBody(createIssuer(t, ts, "B-"), "q")
	b["landing_url"] = "https://q.test/?utm=1"
	createProduct(t, ts, b)
	b = productBody(createIssuer(t, ts, "C-"), "off")
	b["active"] = false
	createProduct(t, ts, b)

	resp := ts.Do("GET", "/v1/me/links", userToken(ts, "u1"), nil)
	wantStatus(t, resp, 200, "")
	links := decode[[]obj](t, resp)
	if len(links) != 2 {
		t.Fatalf("links: %v", links)
	}
	byURL := map[string]obj{}
	for _, l := range links {
		byURL[l["url"].(string)] = l
	}
	l := byURL["https://example.com?via=alice"]
	if l == nil || len(l["codes"].([]any)) != 1 || l["codes"].([]any)[0] != "ALICE30" {
		t.Fatalf("links: %v", links)
	}
	if q := byURL["https://q.test/?utm=1&via=alice"]; q == nil || len(q["codes"].([]any)) != 0 {
		t.Fatalf("links: %v", links)
	}

	applied(t, ts, "u3", "pending-one")
	wantStatus(t, ts.Do("GET", "/v1/me/links", userToken(ts, "u3"), nil), 403, "partner_not_active")
}

func total(t *testing.T, stats obj, cur string) obj {
	t.Helper()
	for _, c := range stats["commission"].([]any) {
		if c.(obj)["currency"] == cur {
			return c.(obj)
		}
	}
	return obj{}
}

func TestMyStats(t *testing.T) {
	ts := testutil.NewServer(t) // clock: 2026-11-23 10:00
	id := activePartner(t, ts, "u1", "alice")
	other := activePartner(t, ts, "u2", "someone")
	pid := couponProduct(t, ts, "app", "")
	for _, d := range []int{1, 10, 20} {
		seedClick(t, ts, id, pid, day(d))
	}
	seedClick(t, ts, other, pid, day(10))
	seedCustomer(t, ts, id, pid, "cus_1", day(2), false)
	seedCustomer(t, ts, id, pid, "cus_2", day(12), false)
	seedCustomer(t, ts, id, pid, "cus_3", day(12), true)  // blocked: not counted
	seedCustomer(t, ts, "", pid, "cus_4", day(12), false) // unattributed: not counted

	seedEntry(t, ts, id, pid, 100, "eur", day(20), day(20).AddDate(0, 1, 0), "") // pending
	seedEntry(t, ts, id, pid, 200, "eur", day(1), day(10), "")                   // payable
	seedEntry(t, ts, id, pid, 400, "eur", day(12), day(12), "paid")
	seedEntry(t, ts, id, pid, 800, "eur", day(15), day(15), "open") // in_payout
	blocked := seedEntry(t, ts, id, pid, 50, "eur", day(5), day(5), "")
	ts.DB.Exec(`UPDATE ledger_entries SET blocked = 1 WHERE id = ?`, blocked)
	seedEntry(t, ts, id, pid, 7, "usd", day(20), day(20).AddDate(0, 1, 0), "")
	seedEntry(t, ts, other, pid, 999, "eur", day(5), day(5), "")

	get := func(q string) obj {
		resp := ts.Do("GET", "/v1/me/stats"+q, userToken(ts, "u1"), nil)
		wantStatus(t, resp, 200, "")
		return decode[obj](t, resp)
	}
	s := get("")
	if s["clicks"] != float64(3) || s["customers"] != float64(2) {
		t.Fatalf("stats %v", s)
	}
	eur := total(t, s, "eur")
	want := obj{"currency": "eur", "pending": 100.0, "payable": 200.0, "in_payout": 800.0, "paid": 400.0, "blocked": 50.0}
	for k, v := range want {
		if eur[k] != v {
			t.Fatalf("eur %v, want %v", eur, want)
		}
	}
	if usd := total(t, s, "usd"); usd["pending"] != 7.0 || len(s["commission"].([]any)) != 2 {
		t.Fatalf("stats %v", s)
	}

	// from is inclusive.
	s = get("?from=2026-11-05T00:00:00Z")
	if s["clicks"] != float64(2) || s["customers"] != float64(1) {
		t.Fatalf("from: %v", s)
	}
	if e := total(t, s, "eur"); e["payable"] != 0.0 || e["paid"] != 400.0 || e["blocked"] != 50.0 {
		t.Fatalf("from: %v", s)
	}
	// to is exclusive: the entry earned and the customer bound on 12 Nov are out.
	s = get("?to=2026-11-12T00:00:00Z")
	if s["clicks"] != float64(2) || s["customers"] != float64(1) {
		t.Fatalf("to: %v", s)
	}
	if e := total(t, s, "eur"); e["paid"] != 0.0 || e["payable"] != 200.0 || e["blocked"] != 50.0 {
		t.Fatalf("to: %v", s)
	}
	// product filter by slug
	if s = get("?product=app"); s["clicks"] != float64(3) {
		t.Fatalf("product: %v", s)
	}
	wantStatus(t, ts.Do("GET", "/v1/me/stats?product=nope", userToken(ts, "u1"), nil), 404, "not_found")
	wantStatus(t, ts.Do("GET", "/v1/me/stats?from=2026-11-12T00:00:00Z&to=2026-11-01T00:00:00Z", userToken(ts, "u1"), nil), 400, "invalid_request")
	wantStatus(t, ts.Do("GET", "/v1/me/stats?from=garbage", userToken(ts, "u1"), nil), 400, "")
}

func TestMyLedgerPagination(t *testing.T) {
	ts := testutil.NewServer(t)
	id := activePartner(t, ts, "u1", "alice")
	other := activePartner(t, ts, "u2", "someone")
	pid := couponProduct(t, ts, "app", "")
	for i := 0; i < 120; i++ {
		seedEntry(t, ts, id, pid, int64(i+1), "eur", day(1), day(2), "")
	}
	for i := 0; i < 5; i++ {
		seedEntry(t, ts, other, pid, 1, "eur", day(1), day(2), "")
	}

	var ids []string
	cursor, pages := "", 0
	for {
		q := "?limit=50"
		if cursor != "" {
			q += "&cursor=" + cursor
		}
		resp := ts.Do("GET", "/v1/me/ledger"+q, userToken(ts, "u1"), nil)
		wantStatus(t, resp, 200, "")
		page := decode[obj](t, resp)
		pages++
		for _, it := range page["items"].([]any) {
			e := it.(obj)
			if e["partner_id"] != id || e["status"] != "payable" {
				t.Fatalf("entry %v", e)
			}
			ids = append(ids, e["id"].(string))
		}
		next, ok := page["next_cursor"].(string)
		if !ok {
			break
		}
		cursor = next
	}
	if pages != 3 || len(ids) != 120 {
		t.Fatalf("pages %d, entries %d", pages, len(ids))
	}
	if !slices.IsSortedFunc(ids, func(a, b string) int { return -compareStr(a, b) }) {
		t.Fatal("not newest first")
	}
	if len(slices.Compact(slices.Clone(ids))) != 120 {
		t.Fatal("duplicates")
	}
	wantStatus(t, ts.Do("GET", "/v1/me/ledger?limit=201", userToken(ts, "u1"), nil), 400, "invalid_request")
	wantStatus(t, ts.Do("GET", "/v1/me/ledger?cursor=!!", userToken(ts, "u1"), nil), 400, "invalid_request")
}

func compareStr(a, b string) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

func TestMyLedgerEntryShape(t *testing.T) {
	ts := testutil.NewServer(t)
	id := activePartner(t, ts, "u1", "alice")
	pid := couponProduct(t, ts, "app", "")
	e := seedEntry(t, ts, id, pid, 300, "eur", day(1), day(2), "paid")
	ts.DB.Exec(`UPDATE ledger_entries SET base_amount = 1000, invoice_id = 'in_1', note = 'n' WHERE id = ?`, e)
	resp := ts.Do("GET", "/v1/me/ledger", userToken(ts, "u1"), nil)
	wantStatus(t, resp, 200, "")
	it := decode[obj](t, resp)["items"].([]any)[0].(obj)
	if it["status"] != "paid" || it["invoice_id"] != "in_1" || it["note"] != "n" || it["kind"] != "commission" ||
		it["base"].(obj)["amount"] != 1000.0 || it["payout_id"] == nil || it["amount"].(obj)["currency"] != "eur" {
		t.Fatalf("entry %v", it)
	}
}
