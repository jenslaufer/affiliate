package webhook_test

import (
	"testing"

	"github.com/jenslaufer/affiliate/backend/internal/testutil"
)

// named returns a mutate that puts app and aff_partner into the invoice's own metadata,
// as on an invoice the seller creates by hand in Stripe.
func named(ref string) func(map[string]any) {
	return func(obj map[string]any) {
		obj["metadata"] = map[string]any{"app": "demoapp", "aff_partner": ref}
	}
}

// TestNamedPartnerInvoiceBooksCommission: a manual invoice naming the partner's ref binds
// the customer to that partner without a click or code, and books the commission.
func TestNamedPartnerInvoiceBooksCommission(t *testing.T) {
	f := setup(t)
	f.pay(t, inv{id: "in_1", paidAt: t0, mutate: named("alice")})
	refs := referrals(t, f.ts.DB)
	if len(refs) != 1 || refs[0].PartnerID != f.aliceID || refs[0].Source != "code" || refs[0].ClickID != "" {
		t.Fatalf("referrals %+v, want one code referral of alice", refs)
	}
	if es := entries(t, f.ts.DB); len(es) != 1 || es[0].PartnerID != f.aliceID || es[0].Kind != "commission" {
		t.Fatalf("entries %+v, want one commission for alice", es)
	}
	if n := len(misses(t, f.ts.DB)); n != 0 {
		t.Fatalf("%d misses, want 0", n)
	}
}

// TestNamedPartnerRefIsNormalized: the seller types aff_partner by hand in Stripe, so case
// and surrounding spaces must not cost the partner the commission.
func TestNamedPartnerRefIsNormalized(t *testing.T) {
	f := setup(t)
	f.pay(t, inv{id: "in_1", paidAt: t0, mutate: named(" Alice\t")})
	if refs := referrals(t, f.ts.DB); len(refs) != 1 || refs[0].PartnerID != f.aliceID {
		t.Fatalf("referrals %+v, want one referral of alice", refs)
	}
	if n := len(misses(t, f.ts.DB)); n != 0 {
		t.Fatalf("%d misses, want 0", n)
	}
}

func TestNamedUnknownPartnerIsMiss(t *testing.T) {
	f := setup(t)
	f.pay(t, inv{id: "in_1", paidAt: t0, mutate: named("nobody")})
	if n := len(entries(t, f.ts.DB)); n != 0 {
		t.Fatalf("%d entries, want 0", n)
	}
	if got := misses(t, f.ts.DB); len(got) != 1 || got[0] != "unknown_ref" {
		t.Fatalf("misses %v, want [unknown_ref]", got)
	}
}

// A partner of another program named on the invoice earns nothing.
func TestNamedCrossProgramPartnerIsMiss(t *testing.T) {
	f := setup(t)
	bProgram := f.ts.AddProgram("otherapp", "b.test", testutil.NewAuthIssuer(t, "https://auth-b.test"))
	f.exec(t, `UPDATE partners SET program_id = ? WHERE id = ?`, bProgram, f.aliceID)
	f.pay(t, inv{id: "in_1", paidAt: t0, mutate: named("alice")})
	if n := len(entries(t, f.ts.DB)); n != 0 {
		t.Fatalf("%d entries, want 0 (no cross-program commission)", n)
	}
	if got := misses(t, f.ts.DB); len(got) != 1 || got[0] != "unknown_ref" {
		t.Fatalf("misses %v, want [unknown_ref]", got)
	}
}
