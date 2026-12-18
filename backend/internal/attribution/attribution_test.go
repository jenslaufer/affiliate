package attribution_test

import (
	"strings"
	"testing"
	"time"

	"github.com/jenslaufer/affiliate/backend/internal/attribution"
)

var invoiceCreated = time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)

func active(id string) *attribution.Partner { return &attribution.Partner{ID: id, Status: "active"} }

// validLink is an input with a fresh link to partner B and no code.
func validLink() attribution.Input {
	return attribution.Input{
		AffRef:         "partner-b.click1",
		RefPartner:     active("B"),
		Click:          &attribution.Click{ID: "click1", PartnerID: "B", ProductID: "prod", TS: invoiceCreated.Add(-72 * time.Hour)},
		ProductID:      "prod",
		CookieDays:     30,
		InvoiceCreated: invoiceCreated,
	}
}

func want(t *testing.T, got, w attribution.Decision) {
	t.Helper()
	if got != w {
		t.Fatalf("decision %+v, want %+v", got, w)
	}
}

func TestCodeBeatsLink(t *testing.T) {
	in := validLink()
	in.CodePartner = active("A")
	want(t, attribution.Decide(in), attribution.Decision{PartnerID: "A", Source: "code"})
}

func TestInactiveCodeFallsBackToLink(t *testing.T) {
	in := validLink()
	in.CodePartner = &attribution.Partner{ID: "A", Status: "suspended"}
	want(t, attribution.Decide(in), attribution.Decision{PartnerID: "B", Source: "link", ClickID: "click1"})
}

func TestInactiveCodeWinsMissOverLinkMiss(t *testing.T) {
	in := validLink()
	in.CodePartner = &attribution.Partner{ID: "A", Status: "suspended"}
	in.RefPartner = nil
	want(t, attribution.Decide(in), attribution.Decision{Miss: attribution.MissPartnerNotActive})
}

func TestLinkWindow(t *testing.T) {
	in := validLink()
	in.Click.TS = invoiceCreated.Add(-30*24*time.Hour + time.Second)
	want(t, attribution.Decide(in), attribution.Decision{PartnerID: "B", Source: "link", ClickID: "click1"})
	in.Click.TS = invoiceCreated.Add(-30*24*time.Hour - time.Second)
	want(t, attribution.Decide(in), attribution.Decision{Miss: attribution.MissClickExpired})
}

func TestClickOfOtherPartner(t *testing.T) {
	in := validLink()
	in.Click.PartnerID = "C"
	want(t, attribution.Decide(in), attribution.Decision{Miss: attribution.MissClickPartnerMismatch})
}

func TestClickOfOtherProduct(t *testing.T) {
	in := validLink()
	in.Click.ProductID = "other"
	want(t, attribution.Decide(in), attribution.Decision{Miss: attribution.MissClickPartnerMismatch})
}

func TestInactiveRefPartner(t *testing.T) {
	in := validLink()
	in.RefPartner.Status = "suspended"
	want(t, attribution.Decide(in), attribution.Decision{Miss: attribution.MissPartnerNotActive})
}

func TestUnknownClick(t *testing.T) {
	in := validLink()
	in.Click = nil
	want(t, attribution.Decide(in), attribution.Decision{Miss: attribution.MissUnknownRef})
}

func TestNoSignal(t *testing.T) {
	want(t, attribution.Decide(attribution.Input{ProductID: "prod", CookieDays: 30, InvoiceCreated: invoiceCreated}), attribution.Decision{})
}

func TestParseAffRef(t *testing.T) {
	ref, click, ok := attribution.ParseAffRef("alice.abcdefgh2345")
	if !ok || ref != "alice" || click != "abcdefgh2345" {
		t.Fatalf("got %q %q %v", ref, click, ok)
	}
}

func TestDecideMalformedRef(t *testing.T) {
	for _, s := range []string{"x", "a.b.c", ".abc", strings.Repeat("a", 600), "ü.ü"} {
		if _, _, ok := attribution.ParseAffRef(s); ok {
			t.Errorf("ParseAffRef(%q) ok, want malformed", s)
		}
		in := attribution.Input{AffRef: s, ProductID: "prod", CookieDays: 30, InvoiceCreated: invoiceCreated}
		if got := attribution.Decide(in); got != (attribution.Decision{Miss: attribution.MissUnknownRef}) {
			t.Errorf("Decide(%q) = %+v, want miss unknown_ref", s, got)
		}
	}
}

func TestUnknownCode(t *testing.T) {
	in := attribution.Input{ProductID: "prod", CookieDays: 30, InvoiceCreated: invoiceCreated, UnknownCode: true}
	want(t, attribution.Decide(in), attribution.Decision{Miss: attribution.MissUnknownCode})
}

func TestUnknownCodeFallsBackToLink(t *testing.T) {
	in := validLink()
	in.UnknownCode = true
	want(t, attribution.Decide(in), attribution.Decision{PartnerID: "B", Source: "link", ClickID: "click1"})
	in.RefPartner = nil
	want(t, attribution.Decide(in), attribution.Decision{Miss: attribution.MissUnknownCode})
}

// A partner named on the invoice (metadata aff_partner, set by the seller on a manual
// invoice) binds without a click and beats a code and a link.
func TestNamedPartnerBeatsCodeAndLink(t *testing.T) {
	in := validLink()
	in.CodePartner = active("A")
	in.NamedRef, in.NamedPartner = "named", active("N")
	want(t, attribution.Decide(in), attribution.Decision{PartnerID: "N", Source: "code"})
}

func TestNamedPartnerAloneBinds(t *testing.T) {
	in := attribution.Input{NamedRef: "named", NamedPartner: active("N"), ProductID: "prod", InvoiceCreated: invoiceCreated}
	want(t, attribution.Decide(in), attribution.Decision{PartnerID: "N", Source: "code"})
}

func TestUnknownNamedPartnerIsMiss(t *testing.T) {
	in := attribution.Input{NamedRef: "nobody", ProductID: "prod", InvoiceCreated: invoiceCreated}
	want(t, attribution.Decide(in), attribution.Decision{Miss: "unknown_ref"})
}

func TestInactiveNamedPartnerFallsBackToLinkButKeepsMiss(t *testing.T) {
	in := validLink()
	in.NamedRef, in.NamedPartner = "named", &attribution.Partner{ID: "N", Status: "suspended"}
	want(t, attribution.Decide(in), attribution.Decision{PartnerID: "B", Source: "link", ClickID: "click1"})
	in.Click = nil
	want(t, attribution.Decide(in), attribution.Decision{Miss: "partner_not_active"})
}
