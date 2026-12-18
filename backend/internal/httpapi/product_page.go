package httpapi

import (
	"context"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/jenslaufer/affiliate/backend/internal/api"
	"github.com/jenslaufer/affiliate/backend/internal/commission"
	"github.com/jenslaufer/affiliate/backend/internal/store"
)

// Limits of the partner page branding, as stated in api/openapi.yaml (ProductInput).
const (
	maxHeadline   = 120
	maxPitch      = 5
	maxPitchPoint = 160
)

var brandColorRE = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)

// blankToNil trims s and turns an empty result into nil: the admin form sends "" for a cleared field.
func blankToNil(s *string) *string {
	if s == nil || strings.TrimSpace(*s) == "" {
		return nil
	}
	t := strings.TrimSpace(*s)
	return &t
}

// applyBranding validates the partner page fields of in and sets them on p.
// The generated server enforces neither maxLength, maxItems nor pattern.
func applyBranding(p *store.Product, in api.ProductInput) error {
	p.PartnerHeadline, p.LogoURL, p.BrandColor = blankToNil(in.PartnerHeadline), blankToNil(in.LogoUrl), blankToNil(in.BrandColor)
	p.PartnerPitch = nil
	if h := p.PartnerHeadline; h != nil && utf8.RuneCountInString(*h) > maxHeadline {
		return errInvalid("partner_headline has at most 120 characters")
	}
	if in.PartnerPitch != nil {
		if len(*in.PartnerPitch) > maxPitch {
			return errInvalid("partner_pitch has at most 5 points")
		}
		for _, point := range *in.PartnerPitch {
			point = strings.TrimSpace(point)
			if point == "" || utf8.RuneCountInString(point) > maxPitchPoint {
				return errInvalid("each partner_pitch point has 1 to 160 characters")
			}
			p.PartnerPitch = append(p.PartnerPitch, point)
		}
	}
	if l := p.LogoURL; l != nil {
		if u, err := url.Parse(*l); err != nil || u.Scheme != "https" || u.Host == "" {
			return errInvalid("logo_url must be an https URL")
		}
	}
	if c := p.BrandColor; c != nil && !brandColorRE.MatchString(*c) {
		return errInvalid("brand_color must be #RRGGBB")
	}
	return nil
}

func pitchOrNil(pitch []string) *[]string {
	if len(pitch) == 0 {
		return nil
	}
	return &pitch
}

// publicProduct is p as its partner page shows it: branding, attribution and holding
// periods, and the rule in force now. No rule means no commission.
func (s *Server) publicProduct(ctx context.Context, p store.Product) (api.PublicProduct, error) {
	out := api.PublicProduct{Slug: p.Slug, Name: p.Name, LandingUrl: p.LandingURL, PartnerHeadline: p.PartnerHeadline,
		PartnerPitch: pitchOrNil(p.PartnerPitch), LogoUrl: p.LogoURL, BrandColor: p.BrandColor,
		CookieDays: &p.CookieDays, HoldDays: &p.HoldDays}
	rules, err := store.RulesForProduct(ctx, s.deps.DB, p.ID)
	if err != nil {
		return out, err
	}
	if r, ok := commission.Pick(nil, rules, s.deps.Now()); ok {
		c := toRule(store.RuleRecord{DatedRule: commission.DatedRule{Rule: r}})
		out.Commission = &api.PublicCommission{Kind: c.Kind, ValueBp: c.ValueBp, ValueAmount: c.ValueAmount,
			Recurring: c.Recurring, CapMonths: c.CapMonths}
	}
	return out, nil
}

func (s *Server) ListPublicProducts(ctx context.Context, _ api.ListPublicProductsRequestObject) (api.ListPublicProductsResponseObject, error) {
	prog, err := s.hostProgram(ctx)
	if err != nil {
		return nil, err
	}
	products, err := store.Products(ctx, s.deps.DB, prog.ID, true)
	if err != nil {
		return nil, err
	}
	out := make(api.ListPublicProducts200JSONResponse, len(products))
	for i, p := range products {
		if out[i], err = s.publicProduct(ctx, p); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *Server) GetPublicProduct(ctx context.Context, req api.GetPublicProductRequestObject) (api.GetPublicProductResponseObject, error) {
	prog, err := s.hostProgram(ctx)
	if err != nil {
		return nil, err
	}
	p, err := store.ProductBySlug(ctx, s.deps.DB, prog.ID, req.Slug)
	if err != nil {
		return nil, orNotFound(err)
	}
	if !p.Active {
		return nil, errNotFound()
	}
	out, err := s.publicProduct(ctx, p)
	if err != nil {
		return nil, err
	}
	return api.GetPublicProduct200JSONResponse(out), nil
}
