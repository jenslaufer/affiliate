package httpapi_test

import (
	"io"
	"strings"
	"testing"
	"time"

	"github.com/jenslaufer/affiliate/backend/internal/testutil"
)

// payablePartner creates an active partner with complete payout, billing and tax data.
func payablePartner(t *testing.T, ts *testutil.TS, sub, ref string) string {
	t.Helper()
	id := activePartner(t, ts, sub, ref)
	tok := userToken(ts, sub)
	wantStatus(t, ts.Do("PUT", "/v1/me/payout-details", tok,
		obj{"account_holder": "Holder " + ref, "iban": "DE89370400440532013000", "bic": "COBADEFFXXX"}), 200, "")
	wantStatus(t, ts.Do("PUT", "/v1/me/billing-details", tok, obj{"legal_name": "Legal " + ref, "address_line1": "Str 1",
		"postal_code": "20095", "city": "Hamburg", "country": "DE", "small_business": false}), 200, "")
	if _, err := ts.DB.Exec(`UPDATE partners SET vat_rate_bp = 1900, tax_note = 'tax' WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	return id
}

func runPayouts(t *testing.T, ts *testutil.TS, period string, dry bool) obj {
	t.Helper()
	resp := ts.Do("POST", "/v1/admin/payout-runs", adminToken(ts), obj{"period": period, "dry_run": dry, "program": "solytics"})
	wantStatus(t, resp, 200, "")
	return decode[obj](t, resp)
}

// payoutFixture books a matured 16590 eur entry for a payable partner and runs November.
// The clock stands in December. It returns the partner and the created payout.
func payoutFixture(t *testing.T, ts *testutil.TS, sub, ref string) (string, obj) {
	t.Helper()
	partner := payablePartner(t, ts, sub, ref)
	product := couponProduct(t, ts, "app-"+ref, "")
	seedEntry(t, ts, partner, product, 16590, "eur", day(1), day(10), "")
	ts.Clock.Set(time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC))
	created := runPayouts(t, ts, "2026-11", false)["created"].([]any)
	if len(created) != 1 {
		t.Fatalf("created %v", created)
	}
	return partner, created[0].(obj)
}

func TestPayoutRunEndpoint(t *testing.T) {
	ts := testutil.NewServer(t)
	partner := payablePartner(t, ts, "u1", "anna-a")
	product := couponProduct(t, ts, "app", "")
	seedEntry(t, ts, partner, product, 16590, "eur", day(1), day(10), "")
	small := payablePartner(t, ts, "u2", "bert-b")
	seedEntry(t, ts, small, product, 100, "eur", day(1), day(10), "")
	ts.Clock.Set(time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC))

	dry := runPayouts(t, ts, "2026-11", true)
	if c := dry["created"].([]any); len(c) != 1 || c[0].(obj)["credit_note_number"] != "" {
		t.Fatalf("dry %v", dry)
	}
	res := runPayouts(t, ts, "2026-11", false)
	p := res["created"].([]any)[0].(obj)
	if res["period"] != "2026-11" || p["credit_note_number"] != "app-00001" || p["partner_id"] != partner ||
		p["gross"].(obj)["amount"] != 19742.0 || p["vat_amount"].(obj)["amount"] != 3152.0 || p["tax_note"] != "tax" ||
		p["entries_count"] != 1.0 || p["created_at"] != "2026-12-02T09:00:00Z" {
		t.Fatalf("payout %v", p)
	}
	s := res["skipped"].([]any)
	if len(s) != 1 || s[0].(obj)["reason"] != "below_minimum" || s[0].(obj)["partner_id"] != small ||
		s[0].(obj)["amount"].(obj)["amount"] != 100.0 {
		t.Fatalf("skipped %v", s)
	}

	for _, body := range []any{nil, obj{"dry_run": false}, obj{"period": "2026-13", "dry_run": false},
		obj{"period": "2027-01", "dry_run": false}} {
		wantStatus(t, ts.Do("POST", "/v1/admin/payout-runs", adminToken(ts), body), 400, "invalid_request")
	}
	wantStatus(t, ts.Do("POST", "/v1/admin/payout-runs", userToken(ts, "u1"), obj{"period": "2026-11", "dry_run": true}),
		403, "forbidden")
}

func TestListPayouts(t *testing.T) {
	ts := testutil.NewServer(t)
	_, p1 := payoutFixture(t, ts, "u1", "anna-a")
	_, p2 := payoutFixture(t, ts, "u2", "bert-b")

	list := func(q string) []string {
		t.Helper()
		resp := ts.Do("GET", "/v1/admin/payouts"+q, adminToken(ts), nil)
		wantStatus(t, resp, 200, "")
		var ids []string
		for _, it := range decode[obj](t, resp)["items"].([]any) {
			ids = append(ids, it.(obj)["id"].(string))
		}
		return ids
	}
	if got := list(""); len(got) != 2 || got[0] != p2["id"] || got[1] != p1["id"] {
		t.Fatalf("all %v", got)
	}
	if got := list("?issuer=" + p1["issuer_id"].(string)); len(got) != 1 || got[0] != p1["id"] {
		t.Fatalf("issuer %v", got)
	}
	if got := list("?period=2026-10"); len(got) != 0 {
		t.Fatalf("other period %v", got)
	}
	resp := ts.Do("GET", "/v1/admin/payouts?limit=1", adminToken(ts), nil)
	page := decode[obj](t, resp)
	if got := list("?limit=1&cursor=" + page["next_cursor"].(string)); len(got) != 1 || got[0] != p1["id"] {
		t.Fatalf("page 2 %v", got)
	}
}

func TestExportPayoutsCsv(t *testing.T) {
	ts := testutil.NewServer(t)
	_, p := payoutFixture(t, ts, "u1", "anna-a")
	resp := ts.Do("GET", "/v1/admin/payouts.csv?period=2026-11&issuer="+p["issuer_id"].(string), adminToken(ts), nil)
	wantStatus(t, resp, 200, "")
	body, _ := io.ReadAll(resp.Body)
	want := "credit_note_number,partner_ref,account_holder,iban,bic,amount,currency,reference\r\n" +
		"app-anna-a-00001,anna-a,Holder anna-a,DE89370400440532013000,COBADEFFXXX,197.42,eur,Gutschrift app-anna-a-00001\r\n"
	if string(body) != want || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/csv") {
		t.Fatalf("csv %q (%s)", body, resp.Header.Get("Content-Type"))
	}
	resp = ts.Do("GET", "/v1/admin/payouts.csv?period=2026-10", adminToken(ts), nil)
	body, _ = io.ReadAll(resp.Body)
	if !strings.HasPrefix(string(body), "credit_note_number,") || strings.Count(string(body), "\n") != 1 {
		t.Fatalf("empty csv %q", body)
	}
	for _, path := range []string{"/v1/admin/payouts.csv?period=2026-1", "/v1/admin/payouts?period=2026-13",
		"/v1/admin/payouts.csv?period=nov"} {
		wantStatus(t, ts.Do("GET", path, adminToken(ts), nil), 400, "invalid_request")
	}
}

// The CSV is the bank batch: a paid payout must not be listed again.
func TestExportPayoutsCsvLeavesOutPaid(t *testing.T) {
	ts := testutil.NewServer(t)
	_, paid := payoutFixture(t, ts, "u1", "anna-a")
	_, open := payoutFixture(t, ts, "u2", "bert-b")
	wantStatus(t, ts.Do("POST", "/v1/admin/payouts/"+paid["id"].(string)+"/paid", adminToken(ts), nil), 200, "")
	resp := ts.Do("GET", "/v1/admin/payouts.csv?period=2026-11", adminToken(ts), nil)
	wantStatus(t, resp, 200, "")
	body, _ := io.ReadAll(resp.Body)
	if strings.Contains(string(body), paid["credit_note_number"].(string)) ||
		!strings.Contains(string(body), open["credit_note_number"].(string)) || strings.Count(string(body), "\n") != 2 {
		t.Fatalf("csv %q", body)
	}
}

func TestPayoutSnapshotImmutable(t *testing.T) {
	ts := testutil.NewServer(t)
	_, p := payoutFixture(t, ts, "u1", "anna-a")
	tok := userToken(ts, "u1")
	wantStatus(t, ts.Do("PUT", "/v1/me/payout-details", tok, obj{"account_holder": "New", "iban": "DE02120300000000202051"}), 200, "")
	wantStatus(t, ts.Do("PUT", "/v1/me/billing-details", tok, obj{"legal_name": "New Name", "address_line1": "New Str 9",
		"postal_code": "80331", "city": "Munich", "country": "DE", "small_business": true}), 200, "")
	if _, err := ts.DB.Exec(`UPDATE issuers SET legal_name = 'Renamed', city = 'Bonn'`); err != nil {
		t.Fatal(err)
	}

	resp := ts.Do("GET", "/v1/me/payouts/"+p["id"].(string), tok, nil)
	wantStatus(t, resp, 200, "")
	got := decode[obj](t, resp)
	bank, bill, iss := got["partner_payout"].(obj), got["partner_billing"].(obj), got["issuer"].(obj)
	if bank["iban"] != "DE89370400440532013000" || bank["account_holder"] != "Holder anna-a" || bank["bic"] != "COBADEFFXXX" ||
		bill["legal_name"] != "Legal anna-a" || bill["address_line1"] != "Str 1" || bill["city"] != "Hamburg" ||
		bill["small_business"] != false || iss["legal_name"] != "Acme GmbH" || iss["city"] != "Berlin" ||
		iss["credit_note_prefix"] != "app-anna-a-" {
		t.Fatalf("snapshot changed: %v", got)
	}

	resp = ts.Do("GET", "/v1/me/payouts", tok, nil)
	wantStatus(t, resp, 200, "")
	items := decode[obj](t, resp)["items"].([]any)
	if len(items) != 1 || items[0].(obj)["partner_payout"].(obj)["iban"] != "DE89370400440532013000" {
		t.Fatalf("my payouts %v", items)
	}
}

func TestMarkPaid(t *testing.T) {
	ts := testutil.NewServer(t)
	_, p := payoutFixture(t, ts, "u1", "anna-a")
	id := p["id"].(string)
	resp := ts.Do("POST", "/v1/admin/payouts/"+id+"/paid", adminToken(ts), nil)
	wantStatus(t, resp, 200, "")
	if got := decode[obj](t, resp); got["paid_at"] != "2026-12-02T09:00:00Z" {
		t.Fatalf("paid %v", got)
	}
	ledger := decode[obj](t, ts.Do("GET", "/v1/me/ledger", userToken(ts, "u1"), nil))["items"].([]any)
	if len(ledger) != 1 || ledger[0].(obj)["status"] != "paid" || ledger[0].(obj)["payout_id"] != id {
		t.Fatalf("ledger %v", ledger)
	}
	wantStatus(t, ts.Do("POST", "/v1/admin/payouts/"+id+"/paid", adminToken(ts), nil), 409, "already_paid")
	wantStatus(t, ts.Do("POST", "/v1/admin/payouts/0198aaaa-0000-7000-8000-000000000000/paid", adminToken(ts), nil),
		404, "not_found")
}

func TestMyPayoutOtherPartner404(t *testing.T) {
	ts := testutil.NewServer(t)
	_, p := payoutFixture(t, ts, "u1", "anna-a")
	other := userToken(ts, "u2")
	wantStatus(t, ts.Do("GET", "/v1/me/payouts/"+p["id"].(string), other, nil), 404, "not_found")
	resp := ts.Do("GET", "/v1/me/payouts", other, nil)
	wantStatus(t, resp, 200, "")
	if items := decode[obj](t, resp)["items"].([]any); len(items) != 0 {
		t.Fatalf("other partner sees %v", items)
	}
}
