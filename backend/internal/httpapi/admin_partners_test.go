package httpapi_test

import (
	"fmt"
	"testing"

	"github.com/jenslaufer/affiliate/backend/internal/testutil"
)

// applied creates a partner that has applied.
func applied(t *testing.T, ts *testutil.TS, sub, ref string) string {
	t.Helper()
	tok := userToken(ts, sub)
	id := getMe(t, ts, tok)["partner"].(obj)["id"].(string)
	wantStatus(t, ts.Do("POST", "/v1/me/application", tok, obj{"ref": ref, "terms_version": testutil.TermsVersion}), 200, "")
	return id
}

func adminPost(t *testing.T, ts *testutil.TS, id, action string, body any, status int, code string) obj {
	t.Helper()
	resp := ts.Do("POST", "/v1/admin/partners/"+id+"/"+action, adminToken(ts), body)
	wantStatus(t, resp, status, code)
	if status != 200 {
		return nil
	}
	return decode[obj](t, resp)
}

func TestAdminTransitions(t *testing.T) {
	ts := testutil.NewServer(t)
	id := applied(t, ts, "u1", "anna-codes")

	adminPost(t, ts, id, "suspend", obj{"mode": "all"}, 409, "invalid_status") // not active yet
	adminPost(t, ts, id, "reactivate", nil, 409, "invalid_status")
	if p := adminPost(t, ts, id, "approve", nil, 200, ""); p["status"] != "active" {
		t.Fatalf("approve: %v", p)
	}
	adminPost(t, ts, id, "approve", nil, 409, "invalid_status")
	adminPost(t, ts, id, "reject", nil, 409, "invalid_status")
	adminPost(t, ts, id, "suspend", obj{}, 400, "invalid_request")
	adminPost(t, ts, id, "suspend", obj{"mode": "bogus"}, 400, "invalid_request")
	if p := adminPost(t, ts, id, "suspend", obj{"mode": "all"}, 200, ""); p["status"] != "suspended" || p["suspend_mode"] != "all" {
		t.Fatalf("suspend: %v", p)
	}
	adminPost(t, ts, id, "suspend", obj{"mode": "new_only"}, 409, "invalid_status")
	if p := adminPost(t, ts, id, "reactivate", nil, 200, ""); p["status"] != "active" || p["suspend_mode"] != nil {
		t.Fatalf("reactivate: %v", p)
	}

	rid := applied(t, ts, "u2", "bob-codes")
	if p := adminPost(t, ts, rid, "reject", nil, 200, ""); p["status"] != "rejected" {
		t.Fatalf("reject: %v", p)
	}
	adminPost(t, ts, rid, "approve", nil, 409, "invalid_status")

	adminPost(t, ts, "0198aaaa-0000-7000-8000-000000000000", "approve", nil, 404, "not_found")
	adminPost(t, ts, "nope", "approve", nil, 404, "not_found")
}

func TestListPartners(t *testing.T) {
	ts := testutil.NewServer(t)
	var ids []string
	for i := range 5 {
		ids = append(ids, applied(t, ts, fmt.Sprintf("u%d", i), fmt.Sprintf("ref-%d", i)))
	}
	adminPost(t, ts, ids[0], "approve", nil, 200, "")

	var got []string
	path := "/v1/admin/partners?limit=2"
	for pages := 0; ; pages++ {
		if pages > 5 {
			t.Fatal("too many pages")
		}
		resp := ts.Do("GET", path, adminToken(ts), nil)
		wantStatus(t, resp, 200, "")
		page := decode[obj](t, resp)
		for _, it := range page["items"].([]any) {
			got = append(got, it.(obj)["id"].(string))
		}
		next, ok := page["next_cursor"].(string)
		if !ok {
			if len(page["items"].([]any)) > 2 {
				t.Fatal("page too big")
			}
			break
		}
		path = "/v1/admin/partners?limit=2&cursor=" + next
	}
	want := []string{ids[4], ids[3], ids[2], ids[1], ids[0]}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("got %v, want newest first %v", got, want)
	}

	resp := ts.Do("GET", "/v1/admin/partners?status=active", adminToken(ts), nil)
	items := decode[obj](t, resp)["items"].([]any)
	if len(items) != 1 || items[0].(obj)["id"] != ids[0] {
		t.Fatalf("active filter: %v", items)
	}
	wantStatus(t, ts.Do("GET", "/v1/admin/partners?limit=201", adminToken(ts), nil), 400, "invalid_request")
	wantStatus(t, ts.Do("GET", "/v1/admin/partners?limit=0", adminToken(ts), nil), 400, "invalid_request")
	wantStatus(t, ts.Do("GET", "/v1/admin/partners?cursor=***", adminToken(ts), nil), 400, "invalid_request")
}

func TestGetPartner(t *testing.T) {
	ts := testutil.NewServer(t)
	id := applied(t, ts, "u1", "anna-codes")
	tok := userToken(ts, "u1")
	wantStatus(t, ts.Do("PUT", "/v1/me/payout-details", tok, obj{"account_holder": "Anna", "iban": "DE89370400440532013000"}), 200, "")
	resp := ts.Do("GET", "/v1/admin/partners/"+id, adminToken(ts), nil)
	wantStatus(t, resp, 200, "")
	p := decode[obj](t, resp)
	if p["payout_details"].(obj)["iban"] != "DE89370400440532013000" || p["rates"] == nil || p["codes"] == nil {
		t.Fatalf("partner = %v", p)
	}
	wantStatus(t, ts.Do("GET", "/v1/admin/partners/0198aaaa-0000-7000-8000-000000000000", adminToken(ts), nil), 404, "not_found")
}

func TestSetPartnerRate(t *testing.T) {
	ts := testutil.NewServer(t)
	id := applied(t, ts, "u1", "anna-codes")
	pid := createProduct(t, ts, productBody(createIssuer(t, ts, "A-"), "acme-app"))["id"].(string)
	path := "/v1/admin/partners/" + id + "/rates/" + pid
	rate := obj{"kind": "percent", "value_bp": 4000, "recurring": true, "cap_months": 12}

	resp := ts.Do("PUT", path, adminToken(ts), rate)
	wantStatus(t, resp, 200, "")
	rates := decode[obj](t, resp)["rates"].([]any)
	if len(rates) != 1 || rates[0].(obj)["product_id"] != pid || rates[0].(obj)["value_bp"] != float64(4000) {
		t.Fatalf("rates = %v", rates)
	}
	// PUT replaces.
	fixed := obj{"kind": "fixed", "value_amount": obj{"amount": 500, "currency": "eur"}, "recurring": false}
	resp = ts.Do("PUT", path, adminToken(ts), fixed)
	wantStatus(t, resp, 200, "")
	rates = decode[obj](t, resp)["rates"].([]any)
	if len(rates) != 1 || rates[0].(obj)["kind"] != "fixed" || rates[0].(obj)["value_bp"] != nil {
		t.Fatalf("rates = %v", rates)
	}
	got := decode[obj](t, ts.Do("GET", "/v1/admin/partners/"+id, adminToken(ts), nil))["rates"].([]any)
	if len(got) != 1 {
		t.Fatalf("getPartner rates = %v", got)
	}

	for name, bad := range map[string]obj{
		"bp zero":    {"kind": "percent", "value_bp": 0, "recurring": true},
		"bp too big": {"kind": "percent", "value_bp": 10001, "recurring": true},
		"no bp":      {"kind": "percent", "recurring": true},
		"amount 0":   {"kind": "fixed", "value_amount": obj{"amount": 0, "currency": "eur"}, "recurring": true},
		"upper cur":  {"kind": "fixed", "value_amount": obj{"amount": 5, "currency": "EUR"}, "recurring": true},
		"cap 0":      {"kind": "percent", "value_bp": 100, "recurring": true, "cap_months": 0},
	} {
		t.Run(name, func(t *testing.T) { wantStatus(t, ts.Do("PUT", path, adminToken(ts), bad), 400, "invalid_request") })
	}
	wantStatus(t, ts.Do("PUT", "/v1/admin/partners/"+id+"/rates/0198aaaa-0000-7000-8000-000000000000", adminToken(ts), rate), 404, "not_found")
	wantStatus(t, ts.Do("PUT", "/v1/admin/partners/0198aaaa-0000-7000-8000-000000000000/rates/"+pid, adminToken(ts), rate), 404, "not_found")

	resp = ts.Do("DELETE", path, adminToken(ts), nil)
	wantStatus(t, resp, 200, "")
	if rates := decode[obj](t, resp)["rates"].([]any); len(rates) != 0 {
		t.Fatalf("rates after delete = %v", rates)
	}
	wantStatus(t, ts.Do("DELETE", "/v1/admin/partners/0198aaaa-0000-7000-8000-000000000000/rates/"+pid, adminToken(ts), nil), 404, "not_found")
}

func TestSetPartnerTax(t *testing.T) {
	ts := testutil.NewServer(t)
	id := applied(t, ts, "u1", "anna-codes")
	path := "/v1/admin/partners/" + id + "/tax"
	resp := ts.Do("PUT", path, adminToken(ts), obj{"vat_rate_bp": 1900, "tax_note": "reverse charge"})
	wantStatus(t, resp, 200, "")
	p := decode[obj](t, resp)
	if p["vat_rate_bp"] != float64(1900) || p["tax_note"] != "reverse charge" {
		t.Fatalf("partner = %v", p)
	}
	wantStatus(t, ts.Do("PUT", path, adminToken(ts), obj{"vat_rate_bp": -1}), 400, "invalid_request")
	wantStatus(t, ts.Do("PUT", path, adminToken(ts), obj{"vat_rate_bp": 10001}), 400, "invalid_request")
	wantStatus(t, ts.Do("PUT", "/v1/admin/partners/0198aaaa-0000-7000-8000-000000000000/tax", adminToken(ts), obj{"vat_rate_bp": 0}), 404, "not_found")
}

func TestAdminPartnerReportsStoredDetails(t *testing.T) {
	ts := testutil.NewServer(t)
	id := applied(t, ts, "u1", "anna-codes")
	tok := userToken(ts, "u1")
	flags := func() [2]any {
		p := decode[obj](t, ts.Do("GET", "/v1/admin/partners/"+id, adminToken(ts), nil))
		return [2]any{p["has_payout_details"], p["has_billing_details"]}
	}
	if got := flags(); got != [2]any{false, false} {
		t.Fatalf("before: %v", got)
	}
	wantStatus(t, ts.Do("PUT", "/v1/me/payout-details", tok, obj{"account_holder": "Anna", "iban": "DE89370400440532013000"}), 200, "")
	if got := flags(); got != [2]any{true, false} {
		t.Fatalf("after payout: %v", got)
	}
	good := obj{"legal_name": "Anna Codes", "address_line1": "Main St 1", "postal_code": "10115", "city": "Berlin", "country": "DE", "small_business": true}
	wantStatus(t, ts.Do("PUT", "/v1/me/billing-details", tok, good), 200, "")
	if got := flags(); got != [2]any{true, true} {
		t.Fatalf("after billing: %v", got)
	}
}
