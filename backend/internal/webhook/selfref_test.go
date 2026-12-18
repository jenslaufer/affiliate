package webhook_test

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/jenslaufer/affiliate/backend/internal/stripex"
)

func customerEmail(email string) func(map[string]any) {
	return func(obj map[string]any) { obj["customer_email"] = email }
}

func blockedReasons(t *testing.T, f *fx) []string {
	t.Helper()
	rows, err := f.ts.DB.Query(`SELECT COALESCE(blocked_reason,'') FROM referrals ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var r string
		if err := rows.Scan(&r); err != nil {
			t.Fatal(err)
		}
		out = append(out, r)
	}
	return out
}

func fingerprintCalls(f *fx) (n int) {
	for _, c := range f.ts.Stripe.CallLog() {
		if strings.HasPrefix(c, "CardFingerprintsForEmail") {
			n++
		}
	}
	return n
}

func TestSelfReferralBlocked(t *testing.T) {
	f := setup(t)
	f.pay(t, inv{id: "in_1", paidAt: t0, det: code("promo_1"), mutate: customerEmail(" Alice@Example.com ")})

	if got := blockedReasons(t, f); len(got) != 1 || got[0] != "self_referral" {
		t.Fatalf("blocked_reason %v", got)
	}
	es := entries(t, f.ts.DB)
	if len(es) != 1 || !es[0].Blocked {
		t.Fatalf("entries %+v, want one blocked", es)
	}
	if n := fingerprintCalls(f); n != 0 {
		t.Fatalf("%d fingerprint calls, want 0 when the email already matches", n)
	}
}

func TestSelfReferralByFingerprint(t *testing.T) {
	f := setup(t)
	f.ts.Stripe.Fingerprints = map[string][]string{"alice@example.com": {"fp_partner"}}
	f.pay(t, inv{id: "in_1", paidAt: t0, det: stripex.InvoiceDetails{PromotionCodeIDs: []string{"promo_1"}, CardFingerprint: "fp_partner"}})

	if got := blockedReasons(t, f); len(got) != 1 || got[0] != "self_referral" {
		t.Fatalf("blocked_reason %v", got)
	}
	if es := entries(t, f.ts.DB); len(es) != 1 || !es[0].Blocked {
		t.Fatalf("entries %+v, want one blocked", es)
	}
}

func TestOtherFingerprintNotBlocked(t *testing.T) {
	f := setup(t)
	f.ts.Stripe.Fingerprints = map[string][]string{"alice@example.com": {"fp_partner"}}
	f.pay(t, inv{id: "in_1", paidAt: t0, det: stripex.InvoiceDetails{PromotionCodeIDs: []string{"promo_1"}, CardFingerprint: "fp_other"}})

	if got := blockedReasons(t, f); len(got) != 1 || got[0] != "" {
		t.Fatalf("blocked_reason %v", got)
	}
	if es := entries(t, f.ts.DB); len(es) != 1 || es[0].Blocked {
		t.Fatalf("entries %+v, want one unblocked", es)
	}
}

func TestSepaSkipsFingerprintLookup(t *testing.T) {
	f := setup(t)
	f.pay(t, inv{id: "in_1", paidAt: t0, det: code("promo_1")})
	if n := fingerprintCalls(f); n != 0 {
		t.Fatalf("%d fingerprint calls, want 0 without a card fingerprint", n)
	}
}

func TestFingerprintLookupOnlyAtBinding(t *testing.T) {
	f := setup(t)
	d := stripex.InvoiceDetails{PromotionCodeIDs: []string{"promo_1"}, CardFingerprint: "fp_x"}
	f.pay(t, inv{id: "in_1", paidAt: t0, det: d})
	f.pay(t, inv{id: "in_2", paidAt: t0.AddDate(0, 1, 0), det: d})
	if n := fingerprintCalls(f); n != 1 {
		t.Fatalf("%d fingerprint calls, want 1", n)
	}
	if len(entries(t, f.ts.DB)) != 2 {
		t.Fatal("want two entries")
	}
}

func TestUnattributedPaymentSkipsFingerprintLookup(t *testing.T) {
	f := setup(t)
	f.pay(t, inv{id: "in_1", paidAt: t0, det: stripex.InvoiceDetails{CardFingerprint: "fp_x"}})
	if n := fingerprintCalls(f); n != 0 {
		t.Fatalf("%d fingerprint calls, want 0 without a partner", n)
	}
}

func TestUnblockReleasesPastEntries(t *testing.T) {
	f := setup(t)
	self := customerEmail("alice@example.com")
	f.pay(t, inv{id: "in_1", paidAt: t0, det: code("promo_1"), mutate: self})
	f.pay(t, inv{id: "in_2", paidAt: t0.AddDate(0, 1, 0), mutate: self})
	for _, e := range entries(t, f.ts.DB) {
		if !e.Blocked {
			t.Fatalf("entry %+v not blocked", e)
		}
	}
	var id string
	if err := f.ts.DB.QueryRow(`SELECT id FROM referrals`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	tok := f.ts.Auth.Token("admin-1", "admin@example.com", "admin")
	resp := f.ts.Do("POST", "/v1/admin/referrals/"+id+"/unblock", tok, nil)
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	var ref map[string]any
	if resp.StatusCode != http.StatusOK || json.Unmarshal(body, &ref) != nil || ref["id"] != id || ref["blocked_reason"] != nil {
		t.Fatalf("unblock: %d %s", resp.StatusCode, body)
	}
	for _, e := range entries(t, f.ts.DB) {
		if e.Blocked {
			t.Fatalf("entry %+v still blocked", e)
		}
	}
	if got := blockedReasons(t, f); got[0] != "" {
		t.Fatalf("blocked_reason %v", got)
	}
	f.pay(t, inv{id: "in_3", paidAt: t0.AddDate(0, 2, 0), mutate: self})
	es := entries(t, f.ts.DB)
	if len(es) != 3 || es[2].Blocked {
		t.Fatalf("entries %+v, want third unblocked", es)
	}
}
