package httpapi_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/jenslaufer/affiliate/backend/internal/store"
	"github.com/jenslaufer/affiliate/backend/internal/testutil"
)

// seedReferral inserts a referral of a fresh partner; partner "" makes it unattributed.
func seedReferral(t *testing.T, ts *testutil.TS, customer, partnerID string, blocked bool) string {
	t.Helper()
	prod := seedProductID(t, ts)
	r := store.Referral{PartnerID: partnerID, ProductID: prod, Account: "acme", Customer: customer, Source: "code",
		BoundAt: time.Now().UTC(), Blocked: blocked}
	if blocked {
		r.BlockedReason = "self_referral"
	}
	if err := store.InsertReferral(t.Context(), ts.DB, &r); err != nil {
		t.Fatal(err)
	}
	return r.ID
}

func seedProductID(t *testing.T, ts *testutil.TS) string {
	t.Helper()
	var id string
	if err := ts.DB.QueryRow(`SELECT id FROM products LIMIT 1`).Scan(&id); err == nil {
		return id
	}
	iss := store.IssuerRecord{LegalName: "Acme GmbH", AddressLine1: "Weg 1", PostalCode: "10115", City: "Berlin",
		Country: "DE", CreditNotePrefix: "GS-"}
	if err := store.InsertIssuer(t.Context(), ts.DB, &iss, time.Now()); err != nil {
		t.Fatal(err)
	}
	p := store.Product{ProgramID: ts.ProgramID, Slug: "prod-ref", Name: "p", IssuerID: iss.ID, StripeAccount: "acme", AppKey: "p", CookieDays: 30,
		HoldDays: 30, LandingURL: "https://p.test", Active: true}
	if err := store.InsertProduct(t.Context(), ts.DB, &p, time.Now()); err != nil {
		t.Fatal(err)
	}
	return p.ID
}

func TestListReferralsBlockedFilter(t *testing.T) {
	ts := testutil.NewServer(t)
	p := applied(t, ts, "u1", "anna-codes")
	a := seedReferral(t, ts, "cus_1", p, true)
	b := seedReferral(t, ts, "cus_2", p, false)
	seedReferral(t, ts, "cus_3", "", false) // unattributed: never listed

	ids := func(q string) []string {
		resp := ts.Do("GET", "/v1/admin/referrals"+q, adminToken(ts), nil)
		wantStatus(t, resp, 200, "")
		var out []string
		for _, it := range decode[obj](t, resp)["items"].([]any) {
			out = append(out, it.(obj)["id"].(string))
		}
		return out
	}
	if got := ids(""); len(got) != 2 || got[0] != b || got[1] != a {
		t.Fatalf("all: %v, want [%s %s]", got, b, a)
	}
	if got := ids("?blocked=true"); len(got) != 1 || got[0] != a {
		t.Fatalf("blocked=true: %v", got)
	}
	if got := ids("?blocked=false"); len(got) != 1 || got[0] != b {
		t.Fatalf("blocked=false: %v", got)
	}
	resp := ts.Do("GET", "/v1/admin/referrals?limit=1", adminToken(ts), nil)
	page := decode[obj](t, resp)
	if len(page["items"].([]any)) != 1 || page["next_cursor"] == nil {
		t.Fatalf("page %v", page)
	}
	wantStatus(t, ts.Do("GET", "/v1/admin/referrals?limit=0", adminToken(ts), nil), 400, "invalid_request")
	item := decode[obj](t, ts.Do("GET", "/v1/admin/referrals?blocked=true", adminToken(ts), nil))["items"].([]any)[0].(obj)
	if item["blocked_reason"] != "self_referral" || item["partner_id"] != p || item["stripe_customer"] != "cus_1" {
		t.Fatalf("item %v", item)
	}
}

func TestUnblockReferralErrors(t *testing.T) {
	ts := testutil.NewServer(t)
	p := applied(t, ts, "u1", "anna-codes")
	free := seedReferral(t, ts, "cus_1", p, false)
	blocked := seedReferral(t, ts, "cus_2", p, true)
	post := func(id string) *http.Response {
		return ts.Do("POST", "/v1/admin/referrals/"+id+"/unblock", adminToken(ts), nil)
	}

	wantStatus(t, post("nope"), 404, "not_found")
	wantStatus(t, post("0198aaaa-0000-7000-8000-000000000000"), 404, "not_found")
	wantStatus(t, post(free), 409, "not_blocked")
	wantStatus(t, post(blocked), 200, "")
	wantStatus(t, post(blocked), 409, "not_blocked")
}
