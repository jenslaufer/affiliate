package httpapi_test

import (
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/jenslaufer/affiliate/backend/internal/store"
	"github.com/jenslaufer/affiliate/backend/internal/testutil"
)

// hostOf returns a header map that makes TS.DoH send the given Host (resolving the program).
func hostOf(h string) map[string]string { return map[string]string{"Host": h} }

// twoPrograms starts a server with the default program (slug 'solytics', the DefaultHost) and a
// second program 'otherapp' on host b.test with its own Launch Kit issuer. It returns the server
// and the second program's auth fixture.
func twoPrograms(t *testing.T) (*testutil.TS, *testutil.AuthFixture) {
	t.Helper()
	ts := testutil.NewServer(t)
	bAuth := testutil.NewAuthIssuer(t, "https://auth-b.test")
	ts.AddProgram("otherapp", "b.test", bAuth)
	return ts, bAuth
}

// createProductIn creates a product in the named program (admin program switcher).
func createProductIn(t *testing.T, ts *testutil.TS, program, slug string) string {
	t.Helper()
	b := productBody(createIssuer(t, ts, slug+"-"), slug)
	resp := ts.Do("POST", "/v1/admin/products?program="+program, adminToken(ts), b)
	wantStatus(t, resp, 201, "")
	return decode[obj](t, resp)["id"].(string)
}

// activePartnerOn signs a partner up and activates it in the program of host, using auth af.
func activePartnerOn(t *testing.T, ts *testutil.TS, host string, af *testutil.AuthFixture, sub, ref string) string {
	t.Helper()
	tok := af.Token(sub, sub+"@example.com", "user")
	resp := ts.DoH("GET", "/v1/me", tok, hostOf(host), nil)
	wantStatus(t, resp, 200, "")
	id := decode[obj](t, resp)["partner"].(obj)["id"].(string)
	wantStatus(t, ts.DoH("POST", "/v1/me/application", tok, hostOf(host),
		obj{"ref": ref, "terms_version": testutil.TermsVersion}), 200, "")
	wantStatus(t, ts.Do("POST", "/v1/admin/partners/"+id+"/approve", adminToken(ts), nil), 200, "")
	return id
}

// TestGetProgramContract: GET /v1/program returns the host program's public settings. The spec
// validator in DoH checks the response shape against ProgramInfo.
func TestGetProgramContract(t *testing.T) {
	ts, _ := twoPrograms(t)
	a := decode[obj](t, ts.DoH("GET", "/v1/program", "", hostOf(testutil.DefaultHost), nil))
	if a["slug"] != "solytics" || a["terms_version"] != testutil.TermsVersion {
		t.Fatalf("A program: %v", a)
	}
	oidc := a["oidc"].(obj)
	if oidc["issuer"] != ts.Auth.Issuer || oidc["client_id"] != "affiliate-web" || oidc["audience"] != testutil.Audience {
		t.Fatalf("A oidc: %v", oidc)
	}
	if a["branding"].(obj)["font"] != "system" {
		t.Fatalf("A branding: %v", a["branding"])
	}
	b := decode[obj](t, ts.DoH("GET", "/v1/program", "", hostOf("b.test"), nil))
	if b["slug"] != "otherapp" {
		t.Fatalf("B program: %v", b)
	}
	// An unknown host is 404.
	wantStatus(t, ts.DoH("GET", "/v1/program", "", hostOf("nobody.test"), nil), 404, "not_found")
}

// TestPublicProductsIsolation: each host lists only its program's products.
func TestPublicProductsIsolation(t *testing.T) {
	ts, _ := twoPrograms(t)
	createProductIn(t, ts, "solytics", "alpha")
	createProductIn(t, ts, "otherapp", "beta")

	a := decode[[]obj](t, ts.DoH("GET", "/v1/products/public", "", hostOf(testutil.DefaultHost), nil))
	if len(a) != 1 || a[0]["slug"] != "alpha" {
		t.Fatalf("host A products: %v", a)
	}
	b := decode[[]obj](t, ts.DoH("GET", "/v1/products/public", "", hostOf("b.test"), nil))
	if len(b) != 1 || b[0]["slug"] != "beta" {
		t.Fatalf("host B products: %v", b)
	}
	// B's product is not visible on A's partner page, and vice versa.
	wantStatus(t, ts.DoH("GET", "/v1/products/public/beta", "", hostOf(testutil.DefaultHost), nil), 404, "not_found")
	wantStatus(t, ts.DoH("GET", "/v1/products/public/alpha", "", hostOf("b.test"), nil), 404, "not_found")
}

// TestMeIsolation (AC1): a partner of program A sees only A's links; nothing from B.
func TestMeIsolation(t *testing.T) {
	ts, bAuth := twoPrograms(t)
	createProductIn(t, ts, "solytics", "alpha")
	createProductIn(t, ts, "otherapp", "beta")
	activePartnerOn(t, ts, testutil.DefaultHost, ts.Auth, "ua", "anna")
	activePartnerOn(t, ts, "b.test", bAuth, "ub", "bert")

	aTok := ts.Auth.Token("ua", "ua@example.com", "user")
	links := decode[[]obj](t, ts.DoH("GET", "/v1/me/links", aTok, hostOf(testutil.DefaultHost), nil))
	if len(links) != 1 || links[0]["product"].(obj)["slug"] != "alpha" {
		t.Fatalf("A partner links: %v", links)
	}

	bTok := bAuth.Token("ub", "ub@example.com", "user")
	blinks := decode[[]obj](t, ts.DoH("GET", "/v1/me/links", bTok, hostOf("b.test"), nil))
	if len(blinks) != 1 || blinks[0]["product"].(obj)["slug"] != "beta" {
		t.Fatalf("B partner links: %v", blinks)
	}
}

// TestTokenWrongHost401 (AC2): a valid A token on host B returns 401 and no data.
func TestTokenWrongHost401(t *testing.T) {
	ts, _ := twoPrograms(t)
	activePartnerOn(t, ts, testutil.DefaultHost, ts.Auth, "ua", "anna")
	aTok := ts.Auth.Token("ua", "ua@example.com", "user")
	for _, path := range []string{"/v1/me", "/v1/me/links", "/v1/me/ledger"} {
		wantStatus(t, ts.DoH("GET", path, aTok, hostOf("b.test"), nil), 401, "unauthorized")
	}
}

// TestSameEmailTwoPrograms (AC3): the same email signing up in both programs gets two partner
// records with separate terms acceptance.
func TestSameEmailTwoPrograms(t *testing.T) {
	ts, bAuth := twoPrograms(t)
	email := "same@example.com"
	aTok := ts.Auth.Token("ua", email, "user")
	bTok := bAuth.Token("ub", email, "user")
	wantStatus(t, ts.DoH("GET", "/v1/me", aTok, hostOf(testutil.DefaultHost), nil), 200, "")
	wantStatus(t, ts.DoH("POST", "/v1/me/application", aTok, hostOf(testutil.DefaultHost),
		obj{"ref": "anna", "terms_version": testutil.TermsVersion}), 200, "")
	wantStatus(t, ts.DoH("GET", "/v1/me", bTok, hostOf("b.test"), nil), 200, "")
	wantStatus(t, ts.DoH("POST", "/v1/me/application", bTok, hostOf("b.test"),
		obj{"ref": "anna", "terms_version": testutil.TermsVersion}), 200, "")

	var n int
	if err := ts.DB.QueryRow(`SELECT COUNT(*) FROM partners WHERE email = ?`, email).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("partner records for one email across two programs = %d, want 2", n)
	}
	rows, err := ts.DB.Query(`SELECT program_id, ref, terms_accepted_at FROM partners WHERE email = ? ORDER BY program_id`, email)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	progs := map[string]bool{}
	for rows.Next() {
		var prog, ref, accepted string
		if err := rows.Scan(&prog, &ref, &accepted); err != nil {
			t.Fatal(err)
		}
		if ref != "anna" || accepted == "" {
			t.Fatalf("program %s: ref=%q accepted=%q, want both set", prog, ref, accepted)
		}
		progs[prog] = true
	}
	if len(progs) != 2 {
		t.Fatalf("distinct programs = %d, want 2", len(progs))
	}
}

// TestClicksIsolation: the click endpoint accepts only the host program's product and ref.
func TestClicksIsolation(t *testing.T) {
	ts, bAuth := twoPrograms(t)
	createProductIn(t, ts, "solytics", "alpha")
	createProductIn(t, ts, "otherapp", "beta")
	activePartnerOn(t, ts, testutil.DefaultHost, ts.Auth, "ua", "anna")
	activePartnerOn(t, ts, "b.test", bAuth, "ub", "bert")

	hdr := func(host string) map[string]string {
		return map[string]string{"Host": host, "Origin": "https://example.com"}
	}
	click := func(host, product, ref string) int {
		return ts.DoH("POST", "/v1/clicks", "", hdr(host),
			obj{"product": product, "ref": ref, "visitor_id": "v1"}).StatusCode
	}
	// A click within program A works.
	if code := click(testutil.DefaultHost, "alpha", "anna"); code != 201 {
		t.Fatalf("A click: %d, want 201", code)
	}
	// B's product is unknown on host A; A's ref is unknown for a B product on host B.
	if code := click(testutil.DefaultHost, "beta", "anna"); code != 404 {
		t.Fatalf("A host, B product: %d, want 404", code)
	}
	if code := click("b.test", "beta", "anna"); code != 404 {
		t.Fatalf("B host, A ref: %d, want 404", code)
	}
}

// payablePartnerOn is activePartnerOn plus complete payout, billing and tax data.
func payablePartnerOn(t *testing.T, ts *testutil.TS, host string, af *testutil.AuthFixture, sub, ref string) string {
	t.Helper()
	id := activePartnerOn(t, ts, host, af, sub, ref)
	tok := af.Token(sub, sub+"@example.com", "user")
	wantStatus(t, ts.DoH("PUT", "/v1/me/payout-details", tok, hostOf(host),
		obj{"account_holder": "Holder " + ref, "iban": "DE89370400440532013000", "bic": "COBADEFFXXX"}), 200, "")
	wantStatus(t, ts.DoH("PUT", "/v1/me/billing-details", tok, hostOf(host), obj{"legal_name": "Legal " + ref,
		"address_line1": "Str 1", "postal_code": "20095", "city": "Hamburg", "country": "DE", "small_business": false}), 200, "")
	if _, err := ts.DB.Exec(`UPDATE partners SET vat_rate_bp = 1900, tax_note = 'tax' WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	return id
}

// TestPayoutRunPerProgram: a run pays out only the named program's partners.
func TestPayoutRunPerProgram(t *testing.T) {
	ts, bAuth := twoPrograms(t)
	pa := createProductIn(t, ts, "solytics", "alpha")
	pb := createProductIn(t, ts, "otherapp", "beta")
	a := payablePartnerOn(t, ts, testutil.DefaultHost, ts.Auth, "ua", "anna")
	b := payablePartnerOn(t, ts, "b.test", bAuth, "ub", "bert")
	// A matured entry for each partner.
	seedEntry(t, ts, a, pa, 16590, "eur", day(1), day(10), "")
	seedEntry(t, ts, b, pb, 16590, "eur", day(1), day(10), "")
	ts.Clock.Set(time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC))

	run := func(program string) obj {
		resp := ts.Do("POST", "/v1/admin/payout-runs", adminToken(ts),
			obj{"period": "2026-11", "dry_run": false, "program": program})
		wantStatus(t, resp, 200, "")
		return decode[obj](t, resp)
	}
	ra := run("solytics")
	if c := ra["created"].([]any); len(c) != 1 || c[0].(obj)["partner_id"] != a {
		t.Fatalf("solytics run created %v, want only partner %s", c, a)
	}
	rb := run("otherapp")
	if c := rb["created"].([]any); len(c) != 1 || c[0].(obj)["partner_id"] != b {
		t.Fatalf("otherapp run created %v, want only partner %s", c, b)
	}
}

// TestAdminOnlyFromAdminProgram: role admin counts only in a token of the admin program
// (solytics). A program-B tenant admin gets 401 on every admin route and is_admin=false on
// /v1/me; the solytics admin still manages every program from any host.
func TestAdminOnlyFromAdminProgram(t *testing.T) {
	ts, bAuth := twoPrograms(t)
	bAdmin := bAuth.Token("b-admin", "badmin@example.com", "admin")
	for _, r := range []struct{ method, path string }{
		{"GET", "/v1/admin/partners"},
		{"GET", "/v1/admin/programs"},
		{"PUT", "/v1/admin/programs/" + store.SeedProgramID},
	} {
		wantStatus(t, ts.DoH(r.method, r.path, bAdmin, hostOf("b.test"), obj{}), 401, "unauthorized")
	}
	me := decode[obj](t, ts.DoH("GET", "/v1/me", bAdmin, hostOf("b.test"), nil))
	if me["is_admin"] != false {
		t.Fatalf("B tenant admin on /v1/me: is_admin = %v, want false", me["is_admin"])
	}
	wantStatus(t, ts.DoH("GET", "/v1/admin/programs", adminToken(ts), hostOf("b.test"), nil), 200, "")
	me = decode[obj](t, ts.DoH("GET", "/v1/me", adminToken(ts), hostOf(testutil.DefaultHost), nil))
	if me["is_admin"] != true {
		t.Fatalf("solytics admin on /v1/me: is_admin = %v, want true", me["is_admin"])
	}
}

// TestCrossProgramPairing409: codes, rate overrides and adjustments pair a partner with a
// product only within one program; otherwise 409 program_mismatch.
func TestCrossProgramPairing409(t *testing.T) {
	ts, bAuth := twoPrograms(t)
	b := productBody(createIssuer(t, ts, "A-"), "alpha")
	b["stripe_coupon_id"] = "coupon_1"
	alpha := createProduct(t, ts, b)["id"].(string)
	bert := activePartnerOn(t, ts, "b.test", bAuth, "ub", "bert")

	wantStatus(t, ts.Do("POST", "/v1/admin/partners/"+bert+"/codes", adminToken(ts),
		obj{"product_id": alpha, "code": "BERT"}), 409, "program_mismatch")
	wantStatus(t, ts.Do("PUT", "/v1/admin/partners/"+bert+"/rates/"+alpha, adminToken(ts),
		obj{"kind": "percent", "value_bp": 4000, "recurring": false}), 409, "program_mismatch")
	wantStatus(t, ts.Do("POST", "/v1/admin/adjustments", adminToken(ts),
		obj{"partner_id": bert, "product_id": alpha, "amount": obj{"amount": 500, "currency": "eur"}, "note": "x"}), 409, "program_mismatch")
}

// TestServiceClientAdmin: a Launch Kit service token (client_credentials) of a client listed in
// ADMIN_CLIENT_IDS works on admin routes on any host, never on partner routes, and only when the
// admin program's tenant issued it.
func TestServiceClientAdmin(t *testing.T) {
	ts, bAuth := twoPrograms(t)
	svc := func(a *testutil.AuthFixture, client string) string {
		return a.Sign(jwt.MapClaims{"sub": client, "aud": client, "type": "client_credentials", "iss": a.Issuer,
			"tid": "affiliate", "exp": time.Now().Add(time.Hour).Unix()})
	}
	ok := svc(ts.Auth, testutil.AdminClientID)
	wantStatus(t, ts.Do("GET", "/v1/admin/programs", ok, nil), 200, "")
	wantStatus(t, ts.DoH("GET", "/v1/admin/programs", ok, hostOf("b.test"), nil), 200, "")
	wantStatus(t, ts.Do("GET", "/v1/me", ok, nil), 403, "forbidden")
	wantStatus(t, ts.Do("GET", "/v1/admin/programs", svc(ts.Auth, "unlisted"), nil), 401, "unauthorized")
	wantStatus(t, ts.DoH("GET", "/v1/admin/programs", svc(bAuth, testutil.AdminClientID), hostOf("b.test"), nil), 401, "unauthorized")
}
