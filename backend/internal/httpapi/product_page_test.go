package httpapi_test

import (
	"strings"
	"testing"

	"github.com/jenslaufer/affiliate/backend/internal/testutil"
)

func brandedBody(issuerID, slug string) obj {
	b := productBody(issuerID, slug)
	b["partner_headline"] = "Verdiene mit Demoapp"
	b["partner_pitch"] = []string{"Schnell", "Fair"}
	b["logo_url"] = "https://cdn.example.com/logo.svg"
	b["brand_color"] = "#1A2b3C"
	return b
}

func TestProductBrandingRoundTrip(t *testing.T) {
	ts := testutil.NewServer(t)
	p := createProduct(t, ts, brandedBody(createIssuer(t, ts, "A-"), "bp"))
	if p["partner_headline"] != "Verdiene mit Demoapp" || p["logo_url"] != "https://cdn.example.com/logo.svg" ||
		p["brand_color"] != "#1A2b3C" || len(p["partner_pitch"].([]any)) != 2 {
		t.Fatalf("created: %v", p)
	}
	// PUT replaces: omitted branding fields are cleared, an empty headline counts as none.
	b := productBody(p["issuer_id"].(string), "bp")
	b["partner_headline"] = ""
	resp := ts.Do("PUT", "/v1/admin/products/"+p["id"].(string), adminToken(ts), b)
	wantStatus(t, resp, 200, "")
	got := decode[obj](t, resp)
	for _, k := range []string{"partner_headline", "logo_url", "brand_color"} {
		if _, ok := got[k]; ok {
			t.Errorf("%s still set: %v", k, got)
		}
	}
}

func TestProductBrandingValidation(t *testing.T) {
	ts := testutil.NewServer(t)
	iss := createIssuer(t, ts, "A-")
	cases := map[string]func(obj){
		"color without hash": func(b obj) { b["brand_color"] = "1a2b3c" },
		"short color":        func(b obj) { b["brand_color"] = "#fff" },
		"color not hex":      func(b obj) { b["brand_color"] = "#12345g" },
		"http logo":          func(b obj) { b["logo_url"] = "http://cdn.example.com/logo.svg" },
		"logo without host":  func(b obj) { b["logo_url"] = "https:///logo.svg" },
		"logo not a url":     func(b obj) { b["logo_url"] = "logo.svg" },
		"six pitch points":   func(b obj) { b["partner_pitch"] = []string{"a", "b", "c", "d", "e", "f"} },
		"empty pitch point":  func(b obj) { b["partner_pitch"] = []string{"a", " "} },
		"long pitch point":   func(b obj) { b["partner_pitch"] = []string{strings.Repeat("ä", 161)} },
		"long headline":      func(b obj) { b["partner_headline"] = strings.Repeat("ö", 121) },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			b := brandedBody(iss, "bp")
			mutate(b)
			wantStatus(t, ts.Do("POST", "/v1/admin/products", adminToken(ts), b), 400, "invalid_request")
		})
	}
	// The limits count characters, not bytes.
	b := brandedBody(iss, "bp")
	b["partner_headline"] = strings.Repeat("ö", 120)
	b["partner_pitch"] = []string{"1", "2", "3", "4", strings.Repeat("ä", 160)}
	createProduct(t, ts, b)
}

func TestPublicProductPage(t *testing.T) {
	ts := testutil.NewServer(t)
	iss := createIssuer(t, ts, "A-")
	pid := createProduct(t, ts, brandedBody(iss, "bp"))["id"].(string)
	rules := "/v1/admin/products/" + pid + "/rules"
	pct := ruleBody("percent", "2026-01-01T00:00:00Z")
	pct["cap_months"] = 12
	wantStatus(t, ts.Do("POST", rules, adminToken(ts), pct), 201, "")
	// A future rule is not the current offer yet (the clock is 2026-11-23).
	wantStatus(t, ts.Do("POST", rules, adminToken(ts), ruleBody("fixed", "2027-01-01T00:00:00Z")), 201, "")

	resp := ts.Do("GET", "/v1/products/public/bp", "", nil)
	wantStatus(t, resp, 200, "")
	got := decode[obj](t, resp)
	c, _ := got["commission"].(map[string]any)
	if got["partner_headline"] != "Verdiene mit Demoapp" || got["brand_color"] != "#1A2b3C" ||
		got["cookie_days"] != float64(30) || got["hold_days"] != float64(30) || c == nil ||
		c["kind"] != "percent" || c["value_bp"] != float64(3000) || c["recurring"] != true || c["cap_months"] != float64(12) {
		t.Fatalf("public product: %v", got)
	}

	// Once the fixed rule is in force it is the offer.
	ts.Clock.Set(ts.Clock.Now().AddDate(1, 0, 0))
	got = decode[obj](t, ts.Do("GET", "/v1/products/public/bp", "", nil))
	c = got["commission"].(map[string]any)
	if amt := c["value_amount"].(map[string]any); c["kind"] != "fixed" || amt["amount"] != float64(500) || amt["currency"] != "eur" {
		t.Fatalf("fixed offer: %v", got)
	}
}

func TestPublicProductPageWithoutRule(t *testing.T) {
	ts := testutil.NewServer(t)
	createProduct(t, ts, productBody(createIssuer(t, ts, "A-"), "bare"))
	resp := ts.Do("GET", "/v1/products/public/bare", "", nil)
	wantStatus(t, resp, 200, "")
	got := decode[obj](t, resp)
	for _, k := range []string{"commission", "partner_headline", "partner_pitch", "logo_url", "brand_color"} {
		if _, ok := got[k]; ok {
			t.Errorf("%s set without data: %v", k, got)
		}
	}
}

func TestPublicProductPageHidesInactiveAndUnknown(t *testing.T) {
	ts := testutil.NewServer(t)
	b := productBody(createIssuer(t, ts, "A-"), "retired")
	b["active"] = false
	createProduct(t, ts, b)
	wantStatus(t, ts.Do("GET", "/v1/products/public/retired", "", nil), 404, "not_found")
	wantStatus(t, ts.Do("GET", "/v1/products/public/nope", "", nil), 404, "not_found")
}
