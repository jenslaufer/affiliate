package httpapi

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"time"

	"github.com/jenslaufer/affiliate/backend/internal/api"
	"github.com/jenslaufer/affiliate/backend/internal/commission"
	"github.com/jenslaufer/affiliate/backend/internal/money"
	"github.com/jenslaufer/affiliate/backend/internal/store"
)

// Defaults for new products.
const defaultDays = 30

var (
	countryRE  = regexp.MustCompile(`^[A-Z]{2}$`)
	currencyRE = regexp.MustCompile(`^[a-z]{3}$`)
)

// anyEmpty reports whether one of the required strings is empty. The generated
// server does not enforce `required`.

// maxCookieDays keeps every cookie inside the click retention (store.ClickRetention, 13 months).
const maxCookieDays = 365

func anyEmpty(ss ...string) bool {
	for _, s := range ss {
		if s == "" {
			return true
		}
	}
	return false
}

// errNotFound carries a detail so that tests can tell it from the mux's own 404.
func errNotFound() error { return Problem(http.StatusNotFound, "not_found", "no such resource") }

func errInvalid(detail string) error {
	return Problem(http.StatusBadRequest, "invalid_request", detail)
}

// orNotFound turns store.ErrNotFound into a 404 problem and passes other errors on.
func orNotFound(err error) error {
	if errors.Is(err, store.ErrNotFound) {
		return errNotFound()
	}
	return err
}

// ---------------------------------------------------------------- issuers

func toIssuer(i store.IssuerRecord) api.Issuer {
	return api.Issuer{Id: i.ID, LegalName: i.LegalName, AddressLine1: i.AddressLine1, AddressLine2: i.AddressLine2,
		PostalCode: i.PostalCode, City: i.City, Country: i.Country, VatId: i.VATID, TaxNumber: i.TaxNumber,
		CreditNotePrefix: i.CreditNotePrefix}
}

func fromIssuerInput(in api.IssuerInput) store.IssuerRecord {
	return store.IssuerRecord{LegalName: in.LegalName, AddressLine1: in.AddressLine1, AddressLine2: in.AddressLine2,
		PostalCode: in.PostalCode, City: in.City, Country: in.Country, VATID: in.VatId, TaxNumber: in.TaxNumber,
		CreditNotePrefix: in.CreditNotePrefix}
}

func validIssuer(in api.IssuerInput) (store.IssuerRecord, error) {
	i := fromIssuerInput(in)
	if anyEmpty(i.LegalName, i.AddressLine1, i.PostalCode, i.City, i.CreditNotePrefix) || !countryRE.MatchString(i.Country) {
		return i, errInvalid("legal_name, address_line1, postal_code, city and credit_note_prefix are required; country is ISO 3166-1 alpha-2")
	}
	return i, nil
}

func (s *Server) ListIssuers(ctx context.Context, _ api.ListIssuersRequestObject) (api.ListIssuersResponseObject, error) {
	issuers, err := store.Issuers(ctx, s.deps.DB)
	if err != nil {
		return nil, err
	}
	out := make(api.ListIssuers200JSONResponse, len(issuers))
	for i, is := range issuers {
		out[i] = toIssuer(is)
	}
	return out, nil
}

func (s *Server) CreateIssuer(ctx context.Context, req api.CreateIssuerRequestObject) (api.CreateIssuerResponseObject, error) {
	i, err := validIssuer(*req.Body)
	if err != nil {
		return nil, err
	}
	if err := store.InsertIssuer(ctx, s.deps.DB, &i, s.deps.Now()); err != nil {
		return nil, err
	}
	return api.CreateIssuer201JSONResponse(toIssuer(i)), nil
}

func (s *Server) UpdateIssuer(ctx context.Context, req api.UpdateIssuerRequestObject) (api.UpdateIssuerResponseObject, error) {
	i, err := validIssuer(*req.Body)
	if err != nil {
		return nil, err
	}
	i.ID = req.Id
	if err := store.UpdateIssuer(ctx, s.deps.DB, i); err != nil {
		return nil, orNotFound(err)
	}
	return api.UpdateIssuer200JSONResponse(toIssuer(i)), nil
}

// ---------------------------------------------------------------- products

func toProduct(p store.Product) api.Product {
	return api.Product{Id: p.ID, Slug: p.Slug, Name: p.Name, IssuerId: p.IssuerID, StripeAccount: p.StripeAccount,
		AppKey: p.AppKey, PriceIds: orEmpty(p.PriceIDs), StripeCouponId: p.StripeCouponID, CookieDays: p.CookieDays,
		HoldDays: p.HoldDays, AllowedOrigins: orEmpty(p.AllowedOrigins), LandingUrl: p.LandingURL, Active: p.Active,
		PartnerHeadline: p.PartnerHeadline, PartnerPitch: pitchOrNil(p.PartnerPitch), LogoUrl: p.LogoURL, BrandColor: p.BrandColor}
}

func orEmpty(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// productFromInput validates in and applies the defaults. It checks the references
// that the database cannot report as a clean error: the Stripe account and the issuer.
func (s *Server) productFromInput(ctx context.Context, in api.ProductInput) (store.Product, error) {
	p := store.Product{Slug: in.Slug, Name: in.Name, IssuerID: in.IssuerId, StripeAccount: in.StripeAccount,
		AppKey: in.AppKey, PriceIDs: in.PriceIds, StripeCouponID: in.StripeCouponId, CookieDays: defaultDays,
		HoldDays: defaultDays, AllowedOrigins: in.AllowedOrigins, LandingURL: in.LandingUrl, Active: in.Active}
	if in.CookieDays != nil {
		p.CookieDays = *in.CookieDays
	}
	if in.HoldDays != nil {
		p.HoldDays = *in.HoldDays
	}
	if anyEmpty(p.Slug, p.Name, p.AppKey, p.LandingURL) {
		return p, errInvalid("slug, name, app_key and landing_url are required")
	}
	if p.CookieDays < 1 || p.CookieDays > maxCookieDays || p.HoldDays < 0 {
		return p, errInvalid("cookie_days must be 1..365 and hold_days >= 0")
	}
	if err := applyBranding(&p, in); err != nil {
		return p, err
	}
	if _, ok := s.deps.StripeAccounts[p.StripeAccount]; !ok {
		return p, Problem(http.StatusUnprocessableEntity, "unknown_stripe_account", "")
	}
	if _, err := store.Issuer(ctx, s.deps.DB, p.IssuerID); errors.Is(err, store.ErrNotFound) {
		return p, Problem(http.StatusUnprocessableEntity, "unknown_issuer", "")
	} else if err != nil {
		return p, err
	}
	return p, nil
}

// uniqueProblem maps a violated product UNIQUE constraint to its 409, or returns nil.
func uniqueProblem(err error) error {
	switch {
	case store.IsAppKeyTaken(err):
		return Problem(http.StatusConflict, "app_key_taken", "another active product of the Stripe account has this app_key")
	case store.IsUnique(err):
		return Problem(http.StatusConflict, "slug_taken", "")
	}
	return nil
}

func (s *Server) ListProducts(ctx context.Context, req api.ListProductsRequestObject) (api.ListProductsResponseObject, error) {
	programID, err := s.selectedProgramID(ctx, req.Params.Program)
	if err != nil {
		return nil, err
	}
	products, err := store.Products(ctx, s.deps.DB, programID, false)
	if err != nil {
		return nil, err
	}
	out := make(api.ListProducts200JSONResponse, len(products))
	for i, p := range products {
		out[i] = toProduct(p)
	}
	return out, nil
}

func (s *Server) CreateProduct(ctx context.Context, req api.CreateProductRequestObject) (api.CreateProductResponseObject, error) {
	p, err := s.productFromInput(ctx, *req.Body)
	if err != nil {
		return nil, err
	}
	if p.ProgramID, err = s.productProgramID(ctx, req.Params.Program); err != nil {
		return nil, err
	}
	if err := store.InsertProduct(ctx, s.deps.DB, &p, s.deps.Now()); err != nil {
		if perr := uniqueProblem(err); perr != nil {
			return nil, perr
		}
		return nil, err
	}
	return api.CreateProduct201JSONResponse(toProduct(p)), nil
}

func (s *Server) UpdateProduct(ctx context.Context, req api.UpdateProductRequestObject) (api.UpdateProductResponseObject, error) {
	if _, err := store.ProductByID(ctx, s.deps.DB, req.Id); err != nil {
		return nil, orNotFound(err)
	}
	p, err := s.productFromInput(ctx, *req.Body)
	if err != nil {
		return nil, err
	}
	p.ID = req.Id
	if err := store.UpdateProduct(ctx, s.deps.DB, p); err != nil {
		if perr := uniqueProblem(err); perr != nil {
			return nil, perr
		}
		return nil, orNotFound(err)
	}
	return api.UpdateProduct200JSONResponse(toProduct(p)), nil
}

// ---------------------------------------------------------------- rules

func toRule(r store.RuleRecord) api.CommissionRule {
	out := api.CommissionRule{Id: r.ID, Kind: api.RuleKind(r.Kind), Recurring: r.Recurring, CapMonths: r.CapMonths,
		ValidFrom: r.ValidFrom}
	if r.Kind == commission.KindPercent {
		bp := r.ValueBP
		out.ValueBp = &bp
	} else {
		out.ValueAmount = &api.Money{Amount: r.Value.Amount, Currency: r.Value.Currency}
	}
	return out
}

// ruleFromInput validates in: valid_from is required, the rest as in validRule.
func ruleFromInput(in api.RuleInput) (commission.DatedRule, error) {
	if in.ValidFrom.IsZero() {
		return commission.DatedRule{}, errInvalid("valid_from is required")
	}
	r, err := validRule(in.Kind, in.Recurring, in.CapMonths, in.ValueBp, in.ValueAmount)
	return commission.DatedRule{Rule: r, ValidFrom: in.ValidFrom.UTC().Truncate(time.Second)}, err
}

// validRule builds a rule: a percent rule needs value_bp in 1..10000, a fixed rule
// a positive value_amount in a lowercase currency; cap_months, when set, is >= 1.
func validRule(kind api.RuleKind, recurring bool, capMonths, valueBp *int, valueAmount *api.Money) (commission.Rule, error) {
	r := commission.Rule{Kind: string(kind), Recurring: recurring, CapMonths: capMonths}
	switch kind {
	case api.Percent:
		if valueBp == nil || *valueBp < 1 || *valueBp > 10000 {
			return r, errInvalid("value_bp must be 1..10000 for a percent rule")
		}
		r.ValueBP = *valueBp
	case api.Fixed:
		if valueAmount == nil || valueAmount.Amount <= 0 || !currencyRE.MatchString(valueAmount.Currency) {
			return r, errInvalid("value_amount must be positive with a lowercase currency for a fixed rule")
		}
		r.Value = money.Money{Amount: valueAmount.Amount, Currency: valueAmount.Currency}
	default:
		return r, errInvalid("unknown kind")
	}
	if capMonths != nil && *capMonths < 1 {
		return r, errInvalid("cap_months must be >= 1")
	}
	return r, nil
}

func (s *Server) productExists(ctx context.Context, id string) error {
	_, err := store.ProductByID(ctx, s.deps.DB, id)
	return orNotFound(err)
}

func (s *Server) ListRules(ctx context.Context, req api.ListRulesRequestObject) (api.ListRulesResponseObject, error) {
	if err := s.productExists(ctx, req.Id); err != nil {
		return nil, err
	}
	rules, err := store.ListRules(ctx, s.deps.DB, req.Id)
	if err != nil {
		return nil, err
	}
	out := make(api.ListRules200JSONResponse, len(rules))
	for i, r := range rules {
		out[i] = toRule(r)
	}
	return out, nil
}

func (s *Server) CreateRule(ctx context.Context, req api.CreateRuleRequestObject) (api.CreateRuleResponseObject, error) {
	if err := s.productExists(ctx, req.Id); err != nil {
		return nil, err
	}
	r, err := ruleFromInput(*req.Body)
	if err != nil {
		return nil, err
	}
	rec, err := store.InsertRule(ctx, s.deps.DB, req.Id, r, s.deps.Now())
	if store.IsUnique(err) {
		return nil, Problem(http.StatusConflict, "rule_exists", "a rule with this valid_from exists; rules are append-only")
	} else if err != nil {
		return nil, err
	}
	return api.CreateRule201JSONResponse(toRule(rec)), nil
}
