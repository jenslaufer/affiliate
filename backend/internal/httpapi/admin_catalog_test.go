package httpapi_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/jenslaufer/affiliate/backend/internal/testutil"
)

type obj = map[string]any

func decode[T any](t *testing.T, resp *http.Response) T {
	t.Helper()
	var v T
	if err := json.NewDecoder(resp.Body).Decode(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

func wantStatus(t *testing.T, resp *http.Response, status int, code string) {
	t.Helper()
	if resp.StatusCode != status {
		t.Fatalf("status = %d, want %d: %v", resp.StatusCode, status, decode[obj](t, resp))
	}
	if code != "" {
		if got := decode[obj](t, resp)["code"]; got != code {
			t.Fatalf("code = %v, want %s", got, code)
		}
	}
}

func adminToken(ts *testutil.TS) string {
	return ts.Auth.Token("admin-1", "admin@example.com", "admin")
}

func newIssuer(prefix string) obj {
	return obj{"legal_name": "Acme GmbH", "address_line1": "Main St 1", "postal_code": "10115",
		"city": "Berlin", "country": "DE", "credit_note_prefix": prefix}
}

func createIssuer(t *testing.T, ts *testutil.TS, prefix string) string {
	t.Helper()
	resp := ts.Do("POST", "/v1/admin/issuers", adminToken(ts), newIssuer(prefix))
	wantStatus(t, resp, 201, "")
	return decode[obj](t, resp)["id"].(string)
}

func productBody(issuerID, slug string) obj {
	return obj{"slug": slug, "name": "Product " + slug, "issuer_id": issuerID, "stripe_account": "acme",
		"app_key": slug, "price_ids": []string{"price_1"}, "allowed_origins": []string{"https://example.com"},
		"landing_url": "https://example.com", "active": true}
}

func createProduct(t *testing.T, ts *testutil.TS, body obj) obj {
	t.Helper()
	resp := ts.Do("POST", "/v1/admin/products", adminToken(ts), body)
	wantStatus(t, resp, 201, "")
	return decode[obj](t, resp)
}

func TestCreateProductDefaults(t *testing.T) {
	ts := testutil.NewServer(t)
	p := createProduct(t, ts, productBody(createIssuer(t, ts, "A-"), "app"))
	if p["cookie_days"] != float64(30) || p["hold_days"] != float64(30) {
		t.Fatalf("defaults: %v", p)
	}
	if p["id"] == nil || p["stripe_account"] != "acme" {
		t.Fatalf("product: %v", p)
	}
}

func TestCreateProductOmittedListsAreEmpty(t *testing.T) {
	ts := testutil.NewServer(t)
	b := productBody(createIssuer(t, ts, "A-"), "app")
	delete(b, "price_ids")
	delete(b, "allowed_origins")
	p := createProduct(t, ts, b)
	for _, k := range []string{"price_ids", "allowed_origins"} {
		if l, ok := p[k].([]any); !ok || len(l) != 0 {
			t.Fatalf("%s = %#v, want []", k, p[k])
		}
	}
}

func TestCreateProductExplicitDays(t *testing.T) {
	ts := testutil.NewServer(t)
	b := productBody(createIssuer(t, ts, "A-"), "app")
	b["cookie_days"], b["hold_days"] = 7, 0
	p := createProduct(t, ts, b)
	if p["cookie_days"] != float64(7) || p["hold_days"] != float64(0) {
		t.Fatalf("days: %v", p)
	}
}

// The click retention (13 months) must outlive every cookie, or a valid cookie points at a pruned click.
func TestCreateProductCookieDaysCap(t *testing.T) {
	ts := testutil.NewServer(t)
	iss := createIssuer(t, ts, "A-")
	b := productBody(iss, "app")
	b["cookie_days"] = 366
	wantStatus(t, ts.Do("POST", "/v1/admin/products", adminToken(ts), b), 400, "invalid_request")
	b["cookie_days"] = 365
	createProduct(t, ts, b)
}

func TestCreateProductUnknownStripeAccount(t *testing.T) {
	ts := testutil.NewServer(t)
	b := productBody(createIssuer(t, ts, "A-"), "app")
	b["stripe_account"] = "nope"
	wantStatus(t, ts.Do("POST", "/v1/admin/products", adminToken(ts), b), 422, "unknown_stripe_account")
}

func TestCreateProductUnknownIssuer(t *testing.T) {
	ts := testutil.NewServer(t)
	b := productBody("0198d3a0-0000-7000-8000-000000000000", "app")
	wantStatus(t, ts.Do("POST", "/v1/admin/products", adminToken(ts), b), 422, "unknown_issuer")
}

func TestCreateProductDuplicateSlug(t *testing.T) {
	ts := testutil.NewServer(t)
	iss := createIssuer(t, ts, "A-")
	createProduct(t, ts, productBody(iss, "app"))
	b := productBody(iss, "app")
	b["app_key"] = "app-2"
	wantStatus(t, ts.Do("POST", "/v1/admin/products", adminToken(ts), b), 409, "slug_taken")
}

// One active product per (stripe_account, app_key): the webhook resolves invoices by it.
// An inactive product frees its key for a replacement.
func TestProductAppKeyTaken(t *testing.T) {
	ts := testutil.NewServer(t)
	iss := createIssuer(t, ts, "A-")
	old := createProduct(t, ts, productBody(iss, "app"))
	b := productBody(iss, "app-v2")
	b["app_key"] = "app"
	wantStatus(t, ts.Do("POST", "/v1/admin/products", adminToken(ts), b), 409, "app_key_taken")

	b["active"] = false
	inactive := createProduct(t, ts, b)
	b["active"] = true
	wantStatus(t, ts.Do("PUT", "/v1/admin/products/"+inactive["id"].(string), adminToken(ts), b), 409, "app_key_taken")

	o := productBody(iss, "app")
	o["active"] = false
	wantStatus(t, ts.Do("PUT", "/v1/admin/products/"+old["id"].(string), adminToken(ts), o), 200, "")
	wantStatus(t, ts.Do("PUT", "/v1/admin/products/"+inactive["id"].(string), adminToken(ts), b), 200, "")
}

func TestUpdateProduct(t *testing.T) {
	ts := testutil.NewServer(t)
	iss := createIssuer(t, ts, "A-")
	p := createProduct(t, ts, productBody(iss, "app"))
	createProduct(t, ts, productBody(iss, "other"))
	id := p["id"].(string)

	b := productBody(iss, "app")
	b["name"], b["cookie_days"], b["active"] = "Renamed", 10, false
	resp := ts.Do("PUT", "/v1/admin/products/"+id, adminToken(ts), b)
	wantStatus(t, resp, 200, "")
	got := decode[obj](t, resp)
	if got["name"] != "Renamed" || got["cookie_days"] != float64(10) || got["hold_days"] != float64(30) || got["active"] != false {
		t.Fatalf("updated: %v", got)
	}
	b["slug"] = "other"
	wantStatus(t, ts.Do("PUT", "/v1/admin/products/"+id, adminToken(ts), b), 409, "slug_taken")
	b["slug"], b["stripe_account"] = "app", "nope"
	wantStatus(t, ts.Do("PUT", "/v1/admin/products/"+id, adminToken(ts), b), 422, "unknown_stripe_account")
	wantStatus(t, ts.Do("PUT", "/v1/admin/products/0198d3a0-0000-7000-8000-000000000000", adminToken(ts), productBody(iss, "x")), 404, "not_found")
	wantStatus(t, ts.Do("PUT", "/v1/admin/products/not-a-uuid", adminToken(ts), productBody(iss, "x")), 404, "not_found")
}

func TestListProducts(t *testing.T) {
	ts := testutil.NewServer(t)
	iss := createIssuer(t, ts, "A-")
	createProduct(t, ts, productBody(iss, "a"))
	createProduct(t, ts, productBody(iss, "b"))
	resp := ts.Do("GET", "/v1/admin/products", adminToken(ts), nil)
	wantStatus(t, resp, 200, "")
	if got := decode[[]obj](t, resp); len(got) != 2 {
		t.Fatalf("products: %v", got)
	}
}

func ruleBody(kind, validFrom string) obj {
	b := obj{"kind": kind, "recurring": true, "valid_from": validFrom}
	if kind == "percent" {
		b["value_bp"] = 3000
	} else {
		b["value_amount"] = obj{"amount": 500, "currency": "eur"}
	}
	return b
}

func TestRulesAppendOnly(t *testing.T) {
	ts := testutil.NewServer(t)
	pid := createProduct(t, ts, productBody(createIssuer(t, ts, "A-"), "app"))["id"].(string)
	path := "/v1/admin/products/" + pid + "/rules"
	wantStatus(t, ts.Do("POST", path, adminToken(ts), ruleBody("percent", "2026-01-01T00:00:00Z")), 201, "")
	b := ruleBody("fixed", "2026-06-01T00:00:00Z")
	b["cap_months"] = 12
	resp := ts.Do("POST", path, adminToken(ts), b)
	wantStatus(t, resp, 201, "")
	if created := decode[obj](t, resp); created["id"] == "" || created["cap_months"] != float64(12) {
		t.Fatalf("created: %v", created)
	}
	resp = ts.Do("GET", path, adminToken(ts), nil)
	wantStatus(t, resp, 200, "")
	rules := decode[[]obj](t, resp)
	if len(rules) != 2 || rules[0]["valid_from"] != "2026-06-01T00:00:00Z" || rules[0]["kind"] != "fixed" ||
		rules[1]["valid_from"] != "2026-01-01T00:00:00Z" || rules[1]["value_bp"] != float64(3000) {
		t.Fatalf("rules: %v", rules)
	}
	// Same valid_from again: rules are never replaced.
	wantStatus(t, ts.Do("POST", path, adminToken(ts), ruleBody("percent", "2026-06-01T00:00:00Z")), 409, "rule_exists")
}

func TestRulesUnknownProduct(t *testing.T) {
	ts := testutil.NewServer(t)
	for _, id := range []string{"0198d3a0-0000-7000-8000-000000000000", "nope"} {
		path := "/v1/admin/products/" + id + "/rules"
		wantStatus(t, ts.Do("GET", path, adminToken(ts), nil), 404, "not_found")
		wantStatus(t, ts.Do("POST", path, adminToken(ts), ruleBody("percent", "2026-01-01T00:00:00Z")), 404, "not_found")
	}
}

func TestRuleValidation(t *testing.T) {
	ts := testutil.NewServer(t)
	pid := createProduct(t, ts, productBody(createIssuer(t, ts, "A-"), "app"))["id"].(string)
	path := "/v1/admin/products/" + pid + "/rules"
	cases := map[string]obj{
		"percent without value_bp": {"kind": "percent", "recurring": true, "valid_from": "2026-01-01T00:00:00Z"},
		"value_bp above 10000":     {"kind": "percent", "value_bp": 10001, "recurring": true, "valid_from": "2026-01-01T00:00:00Z"},
		"value_bp zero":            {"kind": "percent", "value_bp": 0, "recurring": true, "valid_from": "2026-01-01T00:00:00Z"},
		"fixed without amount":     {"kind": "fixed", "recurring": true, "valid_from": "2026-01-01T00:00:00Z"},
		"fixed zero amount":        {"kind": "fixed", "value_amount": obj{"amount": 0, "currency": "eur"}, "recurring": true, "valid_from": "2026-01-01T00:00:00Z"},
		"fixed upper currency":     {"kind": "fixed", "value_amount": obj{"amount": 5, "currency": "EUR"}, "recurring": true, "valid_from": "2026-01-01T00:00:00Z"},
		"cap_months zero":          {"kind": "percent", "value_bp": 100, "cap_months": 0, "recurring": true, "valid_from": "2026-01-01T00:00:00Z"},
		"missing valid_from":       {"kind": "percent", "value_bp": 100, "recurring": true},
		"unknown kind":             {"kind": "weird", "recurring": true, "valid_from": "2026-01-01T00:00:00Z"},
	}
	for name, b := range cases {
		t.Run(name, func(t *testing.T) { wantStatus(t, ts.Do("POST", path, adminToken(ts), b), 400, "invalid_request") })
	}
	if got := decode[[]obj](t, ts.Do("GET", path, adminToken(ts), nil)); len(got) != 0 {
		t.Fatalf("invalid rules were stored: %v", got)
	}
}

func TestIssuerCRUD(t *testing.T) {
	ts := testutil.NewServer(t)
	id := createIssuer(t, ts, "A-")
	b := newIssuer("B-")
	b["vat_id"] = "DE123456789"
	resp := ts.Do("PUT", "/v1/admin/issuers/"+id, adminToken(ts), b)
	wantStatus(t, resp, 200, "")
	if got := decode[obj](t, resp); got["credit_note_prefix"] != "B-" || got["vat_id"] != "DE123456789" || got["id"] != id {
		t.Fatalf("updated: %v", got)
	}
	createIssuer(t, ts, "C-")
	resp = ts.Do("GET", "/v1/admin/issuers", adminToken(ts), nil)
	wantStatus(t, resp, 200, "")
	list := decode[[]obj](t, resp)
	if len(list) != 2 || list[0]["id"] != id || list[0]["credit_note_prefix"] != "B-" {
		t.Fatalf("list: %v", list)
	}
	wantStatus(t, ts.Do("PUT", "/v1/admin/issuers/0198d3a0-0000-7000-8000-000000000000", adminToken(ts), newIssuer("X-")), 404, "not_found")
	wantStatus(t, ts.Do("PUT", "/v1/admin/issuers/not-a-uuid", adminToken(ts), newIssuer("X-")), 404, "not_found")
}

func TestAdminCatalogRequiresAdmin(t *testing.T) {
	ts := testutil.NewServer(t)
	wantStatus(t, ts.Do("GET", "/v1/admin/issuers", "", nil), 401, "")
	wantStatus(t, ts.Do("GET", "/v1/admin/products", ts.Auth.Token("u", "u@example.com", "user"), nil), 403, "")
}

func TestPublicProductsOnlyActive(t *testing.T) {
	ts := testutil.NewServer(t)
	iss := createIssuer(t, ts, "A-")
	createProduct(t, ts, productBody(iss, "live"))
	b := productBody(iss, "retired")
	b["active"] = false
	createProduct(t, ts, b)
	resp := ts.Do("GET", "/v1/products/public", "", nil)
	wantStatus(t, resp, 200, "")
	got := decode[[]obj](t, resp)
	if len(got) != 1 || got[0]["slug"] != "live" || got[0]["landing_url"] != "https://example.com" || got[0]["cookie_days"] != float64(30) {
		t.Fatalf("public: %v", got)
	}
}
