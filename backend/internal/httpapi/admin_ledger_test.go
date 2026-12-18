package httpapi_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/jenslaufer/affiliate/backend/internal/money"
	"github.com/jenslaufer/affiliate/backend/internal/store"
	"github.com/jenslaufer/affiliate/backend/internal/testutil"
)

func ledgerIDs(t *testing.T, ts *testutil.TS, q string) []string {
	t.Helper()
	resp := ts.Do("GET", "/v1/admin/ledger"+q, adminToken(ts), nil)
	wantStatus(t, resp, 200, "")
	var out []string
	for _, it := range decode[obj](t, resp)["items"].([]any) {
		out = append(out, it.(obj)["id"].(string))
	}
	return out
}

func TestAdminLedgerFilter(t *testing.T) {
	ts := testutil.NewServer(t)
	a := activePartner(t, ts, "u1", "anna-a")
	b := activePartner(t, ts, "u2", "bert-b")
	p1 := couponProduct(t, ts, "app1", "")
	p2 := couponProduct(t, ts, "app2", "")
	e1 := seedEntry(t, ts, a, p1, 1, "eur", day(1), day(2), "")
	e2 := seedEntry(t, ts, a, p2, 1, "eur", day(1), day(2), "")
	e3 := seedEntry(t, ts, b, p1, 1, "eur", day(1), day(2), "")

	eq := func(got []string, want ...string) {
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
	eq(ledgerIDs(t, ts, ""), e3, e2, e1)
	eq(ledgerIDs(t, ts, "?partner="+a), e2, e1)
	eq(ledgerIDs(t, ts, "?product="+p1), e3, e1)
	eq(ledgerIDs(t, ts, "?partner="+a+"&product="+p1), e1)
	eq(ledgerIDs(t, ts, "?partner=nope"))
	if got := ledgerIDs(t, ts, "?limit=2"); len(got) != 2 {
		t.Fatalf("limit: %v", got)
	}
	wantStatus(t, ts.Do("GET", "/v1/admin/ledger", userToken(ts, "u1"), nil), 403, "forbidden")
}

func TestAdjustment(t *testing.T) {
	ts := testutil.NewServer(t)
	a := activePartner(t, ts, "u1", "anna-a")
	p := couponProduct(t, ts, "app", "")
	post := func(body any) *http.Response {
		return ts.Do("POST", "/v1/admin/adjustments", adminToken(ts), body)
	}
	body := func(mod func(obj)) obj {
		b := obj{"partner_id": a, "product_id": p, "amount": obj{"amount": -500, "currency": "eur"}, "note": "chargeback fee"}
		if mod != nil {
			mod(b)
		}
		return b
	}

	resp := post(body(nil))
	wantStatus(t, resp, 201, "")
	e := decode[obj](t, resp)
	if e["kind"] != "adjustment" || e["status"] != "payable" || e["partner_id"] != a || e["product_id"] != p ||
		e["note"] != "chargeback fee" || e["amount"].(obj)["amount"] != -500.0 || e["earned_at"] != e["hold_until"] ||
		e["earned_at"] != "2026-11-23T10:00:00Z" {
		t.Fatalf("entry %v", e)
	}
	var issuer, product string
	var ref *string
	if err := ts.DB.QueryRow(`SELECT issuer_id, product_id, referral_id FROM ledger_entries WHERE id = ?`, e["id"]).Scan(&issuer, &product, &ref); err != nil || ref != nil || issuer == "" {
		t.Fatalf("row: %v %v %v", issuer, ref, err)
	}
	// The adjustment counts in the partner's totals.
	s := decode[obj](t, ts.Do("GET", "/v1/me/stats", userToken(ts, "u1"), nil))
	if total(t, s, "eur")["payable"] != -500.0 {
		t.Fatalf("stats %v", s)
	}

	for name, mod := range map[string]func(obj){
		"no note":      func(b obj) { delete(b, "note") },
		"blank note":   func(b obj) { b["note"] = "  " },
		"zero":         func(b obj) { b["amount"] = obj{"amount": 0, "currency": "eur"} },
		"bad currency": func(b obj) { b["amount"] = obj{"amount": 5, "currency": "EUR"} },
	} {
		if r := post(body(mod)); r.StatusCode != 400 {
			t.Fatalf("%s: status %d", name, r.StatusCode)
		}
	}
	wantStatus(t, post(body(func(b obj) { b["partner_id"] = "0198aaaa-0000-7000-8000-000000000000" })), 404, "not_found")
	wantStatus(t, post(body(func(b obj) { b["product_id"] = "nope" })), 404, "not_found")
	wantStatus(t, ts.Do("POST", "/v1/admin/adjustments", adminToken(ts), nil), 400, "invalid_request")
}

func TestAttributionMissesList(t *testing.T) {
	ts := testutil.NewServer(t)
	p := seedProductID(t, ts)
	for i, inv := range []string{"in_1", "in_2", "in_3"} {
		m := store.Miss{ProductID: p, InvoiceID: inv, Reason: "unknown_ref", Amount: money.Money{Amount: int64(100 * (i + 1)), Currency: "eur"}}
		if err := store.InsertMiss(t.Context(), ts.DB, m, ts.Clock.Now()); err != nil {
			t.Fatal(err)
		}
	}
	resp := ts.Do("GET", "/v1/admin/attribution-misses?limit=2", adminToken(ts), nil)
	wantStatus(t, resp, 200, "")
	page := decode[obj](t, resp)
	items := page["items"].([]any)
	first := items[0].(obj)
	if len(items) != 2 || first["invoice_id"] != "in_3" || first["reason"] != "unknown_ref" || first["product_id"] != p ||
		first["amount"].(obj)["amount"] != 300.0 || first["created_at"] != "2026-11-23T10:00:00Z" {
		t.Fatalf("page %v", page)
	}
	resp = ts.Do("GET", "/v1/admin/attribution-misses?limit=2&cursor="+page["next_cursor"].(string), adminToken(ts), nil)
	wantStatus(t, resp, 200, "")
	rest := decode[obj](t, resp)
	if it := rest["items"].([]any); len(it) != 1 || it[0].(obj)["invoice_id"] != "in_1" || rest["next_cursor"] != nil {
		t.Fatalf("rest %v", rest)
	}
}

func TestOverview(t *testing.T) {
	ts := testutil.NewServer(t)
	a := activePartner(t, ts, "u1", "anna-a")
	b := activePartner(t, ts, "u2", "bert-b")
	applied(t, ts, "u3", "carl-c")
	p1 := couponProduct(t, ts, "app1", "")
	p2 := couponProduct(t, ts, "app2", "")
	future := ts.Clock.Now().Add(24 * time.Hour)
	seedEntry(t, ts, a, p1, 100, "eur", day(1), day(2), "")
	seedEntry(t, ts, a, p1, 30, "eur", day(1), future, "")
	seedEntry(t, ts, b, p2, 70, "usd", day(1), day(2), "paid")
	// b owes 500: payable balance -500. a's paid-out debt does not count.
	seedEntry(t, ts, b, p1, -500, "eur", day(1), day(2), "")
	seedEntry(t, ts, a, p1, -999, "eur", day(1), day(2), "paid")
	// pending negatives do not count either (hold not over).
	seedEntry(t, ts, a, p1, -5000, "eur", day(1), future, "")

	seedReferral(t, ts, "cus_1", a, true)
	seedReferral(t, ts, "cus_2", a, false)
	for i, inv := range []string{"in_1", "in_2"} {
		store.InsertMiss(t.Context(), ts.DB, store.Miss{ProductID: p1, InvoiceID: inv, Reason: "unknown_code",
			Amount: money.Money{Amount: int64(i + 1), Currency: "eur"}}, ts.Clock.Now())
	}

	resp := ts.Do("GET", "/v1/admin/overview", adminToken(ts), nil)
	wantStatus(t, resp, 200, "")
	o := decode[obj](t, resp)
	if o["pending_applications"] != 1.0 || o["attribution_misses"] != 2.0 || o["blocked_referrals"] != 1.0 {
		t.Fatalf("counts %v", o)
	}
	nb := o["negative_balances"].([]any)
	if len(nb) != 1 || nb[0].(obj)["partner_id"] != b || nb[0].(obj)["ref"] != "bert-b" ||
		nb[0].(obj)["balance"].(obj)["amount"] != -500.0 || nb[0].(obj)["balance"].(obj)["currency"] != "eur" {
		t.Fatalf("negative balances %v", nb)
	}
	prods := map[string]obj{}
	for _, it := range o["products"].([]any) {
		prods[it.(obj)["product"].(obj)["id"].(string)] = it.(obj)
	}
	t1 := prods[p1]["totals"].([]any)
	if len(t1) != 1 {
		t.Fatalf("p1 totals %v", t1)
	}
	e := t1[0].(obj)
	// payable 100-500 = -400, pending 30-5000 = -4970, paid -999
	if e["payable"] != -400.0 || e["pending"] != -4970.0 || e["paid"] != -999.0 {
		t.Fatalf("p1 eur %v", e)
	}
	if t2 := prods[p2]["totals"].([]any); len(t2) != 1 || t2[0].(obj)["paid"] != 70.0 || t2[0].(obj)["currency"] != "usd" {
		t.Fatalf("p2 totals %v", t2)
	}
}

func TestOverviewEmpty(t *testing.T) {
	ts := testutil.NewServer(t)
	o := decode[obj](t, ts.Do("GET", "/v1/admin/overview", adminToken(ts), nil))
	if o["products"] == nil || o["negative_balances"] == nil || len(o["negative_balances"].([]any)) != 0 {
		t.Fatalf("empty: %v", o)
	}
}
