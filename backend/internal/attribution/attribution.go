// Package attribution decides which partner a paying customer belongs to. Pure: no DB, no HTTP.
package attribution

import (
	"regexp"
	"time"
)

// Miss reasons, identical to attribution_misses.reason and the OpenAPI AttributionMissReason.
const (
	MissPartnerNotActive     = "partner_not_active"
	MissUnknownRef           = "unknown_ref"
	MissClickPartnerMismatch = "click_partner_mismatch"
	MissClickExpired         = "click_expired"
	MissUnknownCode          = "unknown_code"
	// MissCurrencyMismatch is recorded for a bound customer whose fixed rule has another currency.
	MissCurrencyMismatch = "currency_mismatch"
)

// Binding sources, identical to referrals.source.
const (
	SourceCode = "code"
	SourceLink = "link"
)

const statusActive = "active"

// Partner is the part of a partner that attribution reads.
type Partner struct{ ID, Status string }

// Click is the part of a click that attribution reads.
type Click struct {
	ID, PartnerID, ProductID string
	TS                       time.Time
}

// Input holds the signals of a customer's first paid invoice for a product.
type Input struct {
	NamedRef       string   // metadata "aff_partner", trimmed and lowercased: the ref the seller put on a manual invoice; "" if absent
	NamedPartner   *Partner // partner found by NamedRef; nil if unknown
	CodePartner    *Partner // owner of a partner_codes promotion code on the invoice; nil if none
	UnknownCode    bool     // a promotion code with partner metadata in Stripe but not in partner_codes
	AffRef         string   // raw metadata "aff_ref"; "" if absent
	RefPartner     *Partner // partner found by the ref part; nil if unknown/malformed
	Click          *Click   // click found by the click part; nil if unknown
	ProductID      string
	CookieDays     int
	InvoiceCreated time.Time
}

// Decision is the outcome. Miss is "" when bound or when there was no signal.
type Decision struct{ PartnerID, Source, ClickID, Miss string }

// affRefRE is "<ref>.<click_id>": ASCII ref and click ID, one dot.
var affRefRE = regexp.MustCompile(`^([a-z0-9][a-z0-9-]{0,63})\.([a-z0-9]{1,64})$`)

// ParseAffRef splits the aff_ref cookie value into partner ref and click ID.
func ParseAffRef(s string) (ref, clickID string, ok bool) {
	m := affRefRE.FindStringSubmatch(s)
	if m == nil {
		return "", "", false
	}
	return m[1], m[2], true
}

// Decide binds to an active named partner first, then an active code partner, else a valid
// link. A named partner binds as a code: the customer named the partner's ref. When nothing
// binds, Miss is the first failed signal's reason, in that order.
func Decide(in Input) Decision {
	var miss string
	switch {
	case in.NamedPartner != nil && in.NamedPartner.Status == statusActive:
		return Decision{PartnerID: in.NamedPartner.ID, Source: SourceCode}
	case in.NamedPartner != nil:
		miss = MissPartnerNotActive
	case in.NamedRef != "":
		miss = MissUnknownRef
	}
	switch {
	case in.CodePartner != nil && in.CodePartner.Status == statusActive:
		return Decision{PartnerID: in.CodePartner.ID, Source: SourceCode}
	case miss != "":
	case in.CodePartner != nil:
		miss = MissPartnerNotActive
	case in.UnknownCode:
		miss = MissUnknownCode
	}
	if in.AffRef != "" {
		d := decideLink(in)
		if d.Miss == "" {
			return d
		}
		if miss == "" {
			miss = d.Miss
		}
	}
	return Decision{Miss: miss}
}

func decideLink(in Input) Decision {
	switch {
	case in.RefPartner == nil:
		return Decision{Miss: MissUnknownRef}
	case in.RefPartner.Status != statusActive:
		return Decision{Miss: MissPartnerNotActive}
	case in.Click == nil:
		return Decision{Miss: MissUnknownRef}
	case in.Click.PartnerID != in.RefPartner.ID || in.Click.ProductID != in.ProductID:
		return Decision{Miss: MissClickPartnerMismatch}
	case in.Click.TS.Add(time.Duration(in.CookieDays) * 24 * time.Hour).Before(in.InvoiceCreated):
		return Decision{Miss: MissClickExpired}
	}
	return Decision{PartnerID: in.RefPartner.ID, Source: SourceLink, ClickID: in.Click.ID}
}
