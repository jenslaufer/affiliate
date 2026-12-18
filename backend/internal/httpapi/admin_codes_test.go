package httpapi_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/jenslaufer/affiliate/backend/internal/store"
	"github.com/jenslaufer/affiliate/backend/internal/testutil"
)

// activePartner creates an approved partner.
func activePartner(t *testing.T, ts *testutil.TS, sub, ref string) string {
	t.Helper()
	id := applied(t, ts, sub, ref)
	adminPost(t, ts, id, "approve", nil, 200, "")
	return id
}

// couponProduct creates a product on account acme with the coupon (none when "").
func couponProduct(t *testing.T, ts *testutil.TS, slug, coupon string) string {
	t.Helper()
	b := productBody(createIssuer(t, ts, slug+"-"), slug)
	if coupon != "" {
		b["stripe_coupon_id"] = coupon
	}
	return createProduct(t, ts, b)["id"].(string)
}

func postCode(t *testing.T, ts *testutil.TS, partnerID string, body any, status int, code string) obj {
	t.Helper()
	resp := ts.Do("POST", "/v1/admin/partners/"+partnerID+"/codes", adminToken(ts), body)
	wantStatus(t, resp, status, code)
	if status != 201 {
		return nil
	}
	return decode[obj](t, resp)
}

func partnerCodes(t *testing.T, ts *testutil.TS, id string) []any {
	t.Helper()
	resp := ts.Do("GET", "/v1/admin/partners/"+id, adminToken(ts), nil)
	wantStatus(t, resp, 200, "")
	return decode[obj](t, resp)["codes"].([]any)
}

func wantCall(t *testing.T, ts *testutil.TS, call string) {
	t.Helper()
	if calls := ts.Stripe.CallLog(); !slices.Contains(calls, call) {
		t.Fatalf("stripe calls %q, want %q", calls, call)
	}
}

func wantCodesActive(t *testing.T, ts *testutil.TS, id string, active bool) {
	t.Helper()
	codes := partnerCodes(t, ts, id)
	if len(codes) == 0 {
		t.Fatal("partner has no codes")
	}
	for _, c := range codes {
		if c.(obj)["active"] != active {
			t.Fatalf("codes = %v, want active %t", codes, active)
		}
	}
}

func TestCreatePartnerCode(t *testing.T) {
	ts := testutil.NewServer(t)
	id := activePartner(t, ts, "u1", "alice")
	pid := couponProduct(t, ts, "app", "co_1")

	c := postCode(t, ts, id, obj{"product_id": pid, "code": " alice30 "}, 201, "")
	if c["code"] != "ALICE30" || c["product_id"] != pid || c["active"] != true {
		t.Fatalf("code = %v", c)
	}
	wantCall(t, ts, "CreatePromotionCode(acme, co_1, ALICE30, alice)")
	codes := partnerCodes(t, ts, id)
	if len(codes) != 1 || codes[0].(obj)["id"] != c["id"] || codes[0].(obj)["code"] != "ALICE30" {
		t.Fatalf("partner codes = %v", codes)
	}
	var promo string
	if err := ts.DB.QueryRow(`SELECT stripe_promotion_code_id FROM partner_codes WHERE id = ?`, c["id"]).Scan(&promo); err != nil || promo != "promo_1" {
		t.Fatalf("promo id = %q, %v", promo, err)
	}

	other := activePartner(t, ts, "u2", "other-partner")
	postCode(t, ts, other, obj{"product_id": pid, "code": "Alice30"}, 409, "code_taken")
	if n := len(ts.Stripe.CallLog()); n != 1 {
		t.Fatalf("taken code reached Stripe: %d calls", n)
	}
}

func TestCreateCodeValidation(t *testing.T) {
	ts := testutil.NewServer(t)
	id := activePartner(t, ts, "u1", "alice")
	pid := couponProduct(t, ts, "app", "co_1")

	postCode(t, ts, id, obj{"product_id": pid}, 400, "invalid_request")
	postCode(t, ts, id, obj{"product_id": pid, "code": "no spaces"}, 400, "invalid_request")
	postCode(t, ts, id, obj{"code": "ABC"}, 400, "invalid_request")
	postCode(t, ts, id, obj{"product_id": "0198aaaa-0000-7000-8000-000000000000", "code": "ABC"}, 404, "not_found")
	postCode(t, ts, "0198aaaa-0000-7000-8000-000000000000", obj{"product_id": pid, "code": "ABC"}, 404, "not_found")
}

func TestCreateCodeNoCoupon(t *testing.T) {
	ts := testutil.NewServer(t)
	id := activePartner(t, ts, "u1", "alice")
	pid := couponProduct(t, ts, "app", "")
	postCode(t, ts, id, obj{"product_id": pid, "code": "ALICE30"}, 409, "product_has_no_coupon")
}

func TestCreateCodeInactivePartner(t *testing.T) {
	ts := testutil.NewServer(t)
	id := applied(t, ts, "u1", "alice")
	pid := couponProduct(t, ts, "app", "co_1")
	postCode(t, ts, id, obj{"product_id": pid, "code": "ALICE30"}, 409, "partner_not_active")
}

func TestCreateCodeStripeFailure(t *testing.T) {
	ts := testutil.NewServer(t)
	id := activePartner(t, ts, "u1", "alice")
	pid := couponProduct(t, ts, "app", "co_1")
	ts.Stripe.SetErr(errors.New("stripe down"))
	postCode(t, ts, id, obj{"product_id": pid, "code": "ALICE30"}, 502, "stripe_unavailable")
	ts.Stripe.SetErr(nil)
	if codes := partnerCodes(t, ts, id); len(codes) != 0 {
		t.Fatalf("codes after failure = %v", codes)
	}
}

// partnerWithCode returns an active partner that owns one code on a coupon product.
func partnerWithCode(t *testing.T, ts *testutil.TS) string {
	t.Helper()
	id := activePartner(t, ts, "u1", "alice")
	postCode(t, ts, id, obj{"product_id": couponProduct(t, ts, "app", "co_1"), "code": "ALICE30"}, 201, "")
	return id
}

func TestSuspendDeactivatesCodes(t *testing.T) {
	ts := testutil.NewServer(t)
	id := partnerWithCode(t, ts)
	adminPost(t, ts, id, "suspend", obj{"mode": "new_only"}, 200, "")
	wantCall(t, ts, "SetPromotionCodeActive(acme, promo_1, false)")
	wantCodesActive(t, ts, id, false)
}

func TestReactivateActivatesCodes(t *testing.T) {
	ts := testutil.NewServer(t)
	id := partnerWithCode(t, ts)
	adminPost(t, ts, id, "suspend", obj{"mode": "all"}, 200, "")
	adminPost(t, ts, id, "reactivate", nil, 200, "")
	wantCall(t, ts, "SetPromotionCodeActive(acme, promo_1, true)")
	wantCodesActive(t, ts, id, true)
}

func TestRejectDeactivatesCodes(t *testing.T) {
	ts := testutil.NewServer(t)
	id := applied(t, ts, "u1", "alice")
	pid := couponProduct(t, ts, "app", "co_1")
	// The API creates codes only for active partners; an applied one can only get a code by hand.
	if _, err := ts.DB.Exec(`INSERT INTO partner_codes (id, partner_id, product_id, code, stripe_promotion_code_id)
		VALUES (?, ?, ?, 'HAND1', 'promo_hand')`, store.NewID(), id, pid); err != nil {
		t.Fatal(err)
	}
	adminPost(t, ts, id, "reject", nil, 200, "")
	wantCall(t, ts, "SetPromotionCodeActive(acme, promo_hand, false)")
	wantCodesActive(t, ts, id, false)
}

func TestStripeFailureLeavesStateUnchanged(t *testing.T) {
	ts := testutil.NewServer(t)
	id := partnerWithCode(t, ts)
	ts.Stripe.SetErr(errors.New("stripe down"))
	adminPost(t, ts, id, "suspend", obj{"mode": "all"}, 502, "stripe_unavailable")
	ts.Stripe.SetErr(nil)
	resp := ts.Do("GET", "/v1/admin/partners/"+id, adminToken(ts), nil)
	if p := decode[obj](t, resp); p["status"] != "active" || p["suspend_mode"] != nil {
		t.Fatalf("partner after failed suspend = %v", p)
	}
	wantCodesActive(t, ts, id, true)
}

func TestTransitionWithoutCodesSkipsStripe(t *testing.T) {
	ts := testutil.NewServer(t)
	id := activePartner(t, ts, "u1", "alice")
	adminPost(t, ts, id, "suspend", obj{"mode": "all"}, 200, "")
	if calls := ts.Stripe.CallLog(); len(calls) != 0 {
		t.Fatalf("stripe calls = %q", calls)
	}
}

func TestCreateCodeTakenInStripe(t *testing.T) {
	ts := testutil.NewServer(t)
	id := activePartner(t, ts, "u1", "alice")
	pid := couponProduct(t, ts, "app", "co_1")
	ts.Stripe.Taken = []string{"ALICE30"} // e.g. on another product of the same account
	postCode(t, ts, id, obj{"product_id": pid, "code": "alice30"}, 409, "code_taken")
	if codes := partnerCodes(t, ts, id); len(codes) != 0 {
		t.Fatalf("codes after conflict = %v", codes)
	}
}
