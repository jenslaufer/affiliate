package httpapi_test

import (
	"net/http"
	"sync"
	"testing"

	"github.com/jenslaufer/affiliate/backend/internal/testutil"
)

func userToken(ts *testutil.TS, sub string) string {
	return ts.Auth.Token(sub, sub+"@example.com", "user")
}

func getMe(t *testing.T, ts *testutil.TS, token string) obj {
	t.Helper()
	resp := ts.Do("GET", "/v1/me", token, nil)
	wantStatus(t, resp, 200, "")
	return decode[obj](t, resp)
}

func apply(ts *testutil.TS, token, ref, terms string) obj {
	return obj{"ref": ref, "terms_version": terms}
}

func TestGetMeCreatesPartnerOnce(t *testing.T) {
	ts := testutil.NewServer(t)
	a := getMe(t, ts, ts.Auth.Token("sub-1", "old@example.com", "user"))
	b := getMe(t, ts, ts.Auth.Token("sub-1", "new@example.com", "user"))
	pa, pb := a["partner"].(obj), b["partner"].(obj)
	if pa["id"] != pb["id"] || pa["status"] != "none" {
		t.Fatalf("partners differ or status wrong: %v %v", pa, pb)
	}
	if pb["email"] != "new@example.com" {
		t.Fatalf("email = %v, want the token's", pb["email"])
	}
	if a["current_terms_version"] != testutil.TermsVersion || a["is_admin"] != false {
		t.Fatalf("me = %v", a)
	}
	if adm := getMe(t, ts, adminToken(ts)); adm["is_admin"] != true {
		t.Fatalf("admin me = %v", adm)
	}
}

func TestGetMeConcurrentFirstCalls(t *testing.T) {
	ts := testutil.NewServer(t)
	tok := userToken(ts, "sub-c")
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			resp := ts.Do("GET", "/v1/me", tok, nil)
			if resp.StatusCode != 200 {
				t.Errorf("status %d", resp.StatusCode)
			}
		}()
	}
	wg.Wait()
	var n int
	if err := ts.DB.QueryRow(`SELECT COUNT(*) FROM partners WHERE sub = 'sub-c'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("rows = %d, err %v", n, err)
	}
}

func TestApplication(t *testing.T) {
	ts := testutil.NewServer(t)
	tok, other := userToken(ts, "u1"), userToken(ts, "u2")

	resp := ts.Do("POST", "/v1/me/application", tok, obj{"ref": "anna-codes", "terms_version": testutil.TermsVersion, "note": "hi"})
	wantStatus(t, resp, 200, "")
	p := decode[obj](t, resp)
	if p["status"] != "applied" || p["ref"] != "anna-codes" || p["terms_version"] != testutil.TermsVersion {
		t.Fatalf("partner = %v", p)
	}

	wantStatus(t, ts.Do("POST", "/v1/me/application", tok, apply(ts, tok, "other-ref", testutil.TermsVersion)), 409, "invalid_status")
	wantStatus(t, ts.Do("POST", "/v1/me/application", other, apply(ts, other, "anna-codes", testutil.TermsVersion)), 409, "ref_taken")
	for _, ref := range []string{"Ref.With.Dot", "ab", "-abc", "UPPER", "a_b_c", ""} {
		wantStatus(t, ts.Do("POST", "/v1/me/application", other, apply(ts, other, ref, testutil.TermsVersion)), 422, "invalid_ref")
	}
	wantStatus(t, ts.Do("POST", "/v1/me/application", other, apply(ts, other, "bob-codes", "1999-01")), 422, "terms_outdated")
	// A failed application leaves the partner untouched.
	if me := getMe(t, ts, other)["partner"].(obj); me["status"] != "none" {
		t.Fatalf("status = %v", me["status"])
	}
	wantStatus(t, ts.Do("POST", "/v1/me/application", other, apply(ts, other, "bob-codes", testutil.TermsVersion)), 200, "")
}

func TestPayoutDetails(t *testing.T) {
	ts := testutil.NewServer(t)
	tok := userToken(ts, "u1")
	resp := ts.Do("PUT", "/v1/me/payout-details", tok, obj{"account_holder": "Anna", "iban": "de89 3704 0044 0532 0130 00", "bic": "COBADEFFXXX"})
	wantStatus(t, resp, 200, "")
	var iban string
	if err := ts.DB.QueryRow(`SELECT iban FROM partners WHERE sub = 'u1'`).Scan(&iban); err != nil || iban != "DE89370400440532013000" {
		t.Fatalf("stored iban = %q, err %v", iban, err)
	}
}

func TestPayoutDetailsInvalidIBAN(t *testing.T) {
	ts := testutil.NewServer(t)
	tok := userToken(ts, "u1")
	wantStatus(t, ts.Do("PUT", "/v1/me/payout-details", tok, obj{"account_holder": "Anna", "iban": "DE89370400440532013001"}), 422, "invalid_iban")
	wantStatus(t, ts.Do("PUT", "/v1/me/payout-details", tok, obj{"account_holder": "", "iban": "DE89370400440532013000"}), 400, "invalid_request")
}

func TestBillingDetails(t *testing.T) {
	ts := testutil.NewServer(t)
	tok := userToken(ts, "u1")
	good := obj{"legal_name": "Anna Codes", "address_line1": "Main St 1", "postal_code": "10115", "city": "Berlin",
		"country": "DE", "small_business": true, "vat_id": "DE123456789"}
	wantStatus(t, ts.Do("PUT", "/v1/me/billing-details", tok, good), 200, "")
	bad := obj{"legal_name": "Anna Codes", "address_line1": "Main St 1", "postal_code": "10115", "city": "Berlin",
		"country": "Germany", "small_business": false}
	wantStatus(t, ts.Do("PUT", "/v1/me/billing-details", tok, bad), 400, "invalid_request")
	var sb int
	var vat string
	if err := ts.DB.QueryRow(`SELECT small_business, vat_id FROM partners WHERE sub = 'u1'`).Scan(&sb, &vat); err != nil || sb != 1 || vat != "DE123456789" {
		t.Fatalf("stored = %d %q, err %v", sb, vat, err)
	}
}

func storedBank(t *testing.T, ts *testutil.TS, sub string) (holder, bic string) {
	t.Helper()
	var b *string
	if err := ts.DB.QueryRow(`SELECT account_holder, bic FROM partners WHERE sub = ?`, sub).Scan(&holder, &b); err != nil {
		t.Fatal(err)
	}
	if b != nil {
		bic = *b
	}
	return holder, bic
}

func TestPayoutDetailsRejectsFormulaHolder(t *testing.T) {
	ts := testutil.NewServer(t)
	tok := userToken(ts, "u1")
	good := obj{"account_holder": "Anna", "iban": "DE89370400440532013000", "bic": "COBADEFFXXX"}
	wantStatus(t, ts.Do("PUT", "/v1/me/payout-details", tok, good), 200, "")
	for _, h := range []string{"=HYPERLINK(1)", "+1", "-1", "@SUM(1)", "\tAnna", "\rAnna"} {
		body := obj{"account_holder": h, "iban": "DE89370400440532013000"}
		wantStatus(t, ts.Do("PUT", "/v1/me/payout-details", tok, body), 422, "invalid_account_holder")
	}
	if holder, bic := storedBank(t, ts, "u1"); holder != "Anna" || bic != "COBADEFFXXX" {
		t.Fatalf("stored %q %q", holder, bic)
	}
}

func TestPayoutDetailsBIC(t *testing.T) {
	ts := testutil.NewServer(t)
	tok := userToken(ts, "u1")
	put := func(bic any) *http.Response {
		b := obj{"account_holder": "Anna", "iban": "DE89370400440532013000"}
		if bic != nil {
			b["bic"] = bic
		}
		return ts.Do("PUT", "/v1/me/payout-details", tok, b)
	}
	wantStatus(t, put(" cobadeffxxx "), 200, "")
	if _, bic := storedBank(t, ts, "u1"); bic != "COBADEFFXXX" {
		t.Fatalf("normalized bic %q", bic)
	}
	for _, bad := range []string{"COBA", "COBADEFFXX", "COBADEFFXXXX", "1OBADEFF", "COBA-EFF"} {
		wantStatus(t, put(bad), 422, "invalid_bic")
	}
	if _, bic := storedBank(t, ts, "u1"); bic != "COBADEFFXXX" {
		t.Fatalf("bic changed on rejection: %q", bic)
	}
	wantStatus(t, put("COBADEFF"), 200, "")
	wantStatus(t, put(nil), 200, "")
	if _, bic := storedBank(t, ts, "u1"); bic != "" {
		t.Fatalf("bic not cleared: %q", bic)
	}
}

func TestMeReportsStoredDetails(t *testing.T) {
	ts := testutil.NewServer(t)
	tok := userToken(ts, "u1")
	flags := func(p obj) [2]any { return [2]any{p["has_payout_details"], p["has_billing_details"]} }
	if got := flags(getMe(t, ts, tok)["partner"].(obj)); got != [2]any{false, false} {
		t.Fatalf("before: %v", got)
	}
	resp := ts.Do("PUT", "/v1/me/payout-details", tok, obj{"account_holder": "Anna", "iban": "DE89370400440532013000"})
	wantStatus(t, resp, 200, "")
	if got := flags(decode[obj](t, resp)); got != [2]any{true, false} {
		t.Fatalf("PUT payout response: %v", got)
	}
	if got := flags(getMe(t, ts, tok)["partner"].(obj)); got != [2]any{true, false} {
		t.Fatalf("after payout: %v", got)
	}
	good := obj{"legal_name": "Anna Codes", "address_line1": "Main St 1", "postal_code": "10115", "city": "Berlin", "country": "DE", "small_business": true}
	wantStatus(t, ts.Do("PUT", "/v1/me/billing-details", tok, good), 200, "")
	me := getMe(t, ts, tok)["partner"].(obj)
	if got := flags(me); got != [2]any{true, true} {
		t.Fatalf("after billing: %v", got)
	}
	for _, secret := range []string{"iban", "account_holder", "vat_id", "tax_number"} {
		if _, ok := me[secret]; ok {
			t.Fatalf("partner leaks %s", secret)
		}
	}
}
