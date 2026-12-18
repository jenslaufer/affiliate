package httpapi

import (
	"context"
	"net/http"
	"regexp"
	"strings"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/jenslaufer/affiliate/backend/internal/api"
	"github.com/jenslaufer/affiliate/backend/internal/auth"
	"github.com/jenslaufer/affiliate/backend/internal/iban"
	"github.com/jenslaufer/affiliate/backend/internal/program"
	"github.com/jenslaufer/affiliate/backend/internal/store"
)

// bicRE matches a BIC of 8 or 11 characters (ISO 9362), uppercase.
var bicRE = regexp.MustCompile(`^[A-Z]{6}[A-Z0-9]{2}([A-Z0-9]{3})?$`)

// refRE has no dots: `.` separates ref and click in the aff_ref cookie.
var refRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{2,31}$`)

// strPtr returns nil for "" so that optional fields stay absent.
func strPtr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// storedDetails reports whether the payout and billing details are complete,
// by the same fields the payout run requires (payout.go, missing_payout_details
// and missing_billing_details).
func storedDetails(p store.Partner) (hasPayout, hasBilling bool) {
	return p.AccountHolder != "" && p.IBAN != "",
		p.LegalName != "" && p.AddressLine1 != "" && p.PostalCode != "" && p.City != "" && p.Country != ""
}

func toPartner(p store.Partner) api.Partner {
	hasPayout, hasBilling := storedDetails(p)
	out := api.Partner{Id: p.ID, Email: openapi_types.Email(p.Email), Status: api.PartnerStatus(p.Status),
		Ref: strPtr(p.Ref), TermsVersion: strPtr(p.TermsVersion), CreatedAt: p.CreatedAt,
		HasPayoutDetails: hasPayout, HasBillingDetails: hasBilling}
	if p.SuspendMode != "" {
		m := api.SuspendMode(p.SuspendMode)
		out.SuspendMode = &m
	}
	return out
}

// hostProgram returns the program of the request host, set by the middleware.
func (s *Server) hostProgram(ctx context.Context) (store.Program, error) {
	pr, ok := program.From(ctx)
	if !ok {
		return store.Program{}, errNotFound()
	}
	return pr, nil
}

// selectedProgramID maps the admin program-switcher slug to a program id, or "" (all programs)
// when the slug is absent or empty. An unknown slug is 404.
func (s *Server) selectedProgramID(ctx context.Context, slug *string) (string, error) {
	if slug == nil || *slug == "" {
		return "", nil
	}
	p, err := store.ProgramBySlug(ctx, s.deps.DB, *slug)
	if err != nil {
		return "", orNotFound(err)
	}
	return p.ID, nil
}

// productProgramID is the program a new product belongs to: the given slug's program, else the
// request host's program.
func (s *Server) productProgramID(ctx context.Context, slug *string) (string, error) {
	if id, err := s.selectedProgramID(ctx, slug); err != nil || id != "" {
		return id, err
	}
	prog, err := s.hostProgram(ctx)
	if err != nil {
		return "", err
	}
	return prog.ID, nil
}

// myPartner returns the host program's partner of the caller, creating it on the first call.
func (s *Server) myPartner(ctx context.Context) (store.Partner, error) {
	pr, ok := auth.From(ctx)
	if !ok {
		return store.Partner{}, Problem(http.StatusUnauthorized, "unauthorized", "")
	}
	prog, err := s.hostProgram(ctx)
	if err != nil {
		return store.Partner{}, err
	}
	return store.EnsurePartner(ctx, s.deps.DB, prog.ID, pr.Sub, pr.Email, s.deps.Now())
}

func (s *Server) GetMe(ctx context.Context, _ api.GetMeRequestObject) (api.GetMeResponseObject, error) {
	prog, err := s.hostProgram(ctx)
	if err != nil {
		return nil, err
	}
	p, err := s.myPartner(ctx)
	if err != nil {
		return nil, err
	}
	pr, _ := auth.From(ctx)
	return api.GetMe200JSONResponse{CurrentTermsVersion: prog.TermsVersion, IsAdmin: pr.IsAdmin(), Partner: toPartner(p)}, nil
}

func (s *Server) SubmitApplication(ctx context.Context, req api.SubmitApplicationRequestObject) (api.SubmitApplicationResponseObject, error) {
	in := req.Body
	if in == nil {
		return nil, errInvalid("body required")
	}
	if !refRE.MatchString(in.Ref) {
		return nil, Problem(http.StatusUnprocessableEntity, "invalid_ref", "ref must match "+refRE.String())
	}
	prog, err := s.hostProgram(ctx)
	if err != nil {
		return nil, err
	}
	if in.TermsVersion != prog.TermsVersion {
		return nil, Problem(http.StatusUnprocessableEntity, "terms_outdated", "")
	}
	p, err := s.myPartner(ctx)
	if err != nil {
		return nil, err
	}
	note := ""
	if in.Note != nil {
		note = *in.Note
	}
	switch err := store.Apply(ctx, s.deps.DB, p.ID, in.Ref, in.TermsVersion, note, s.deps.Now()); {
	case store.IsUnique(err):
		return nil, Problem(http.StatusConflict, "ref_taken", "")
	case err == store.ErrInvalidStatus:
		return nil, Problem(http.StatusConflict, "invalid_status", "only a partner with status none can apply")
	case err != nil:
		return nil, err
	}
	if p, err = store.PartnerByID(ctx, s.deps.DB, p.ID); err != nil {
		return nil, err
	}
	return api.SubmitApplication200JSONResponse(toPartner(p)), nil
}

func (s *Server) UpdatePayoutDetails(ctx context.Context, req api.UpdatePayoutDetailsRequestObject) (api.UpdatePayoutDetailsResponseObject, error) {
	in := req.Body
	if in == nil || in.AccountHolder == "" {
		return nil, errInvalid("account_holder is required")
	}
	if !iban.Valid(in.Iban) {
		return nil, Problem(http.StatusUnprocessableEntity, "invalid_iban", "")
	}
	// A leading formula character would run in a spreadsheet that opens the payout CSV.
	if strings.ContainsAny(in.AccountHolder[:1], "=+-@\t\r") {
		return nil, Problem(http.StatusUnprocessableEntity, "invalid_account_holder", "")
	}
	bic := strings.ToUpper(strings.TrimSpace(deref(in.Bic)))
	if bic != "" && !bicRE.MatchString(bic) {
		return nil, Problem(http.StatusUnprocessableEntity, "invalid_bic", "")
	}
	p, err := s.myPartner(ctx)
	if err != nil {
		return nil, err
	}
	if err := store.SetPayoutDetails(ctx, s.deps.DB, p.ID, in.AccountHolder, iban.Normalize(in.Iban), bic); err != nil {
		return nil, err
	}
	if p, err = store.PartnerByID(ctx, s.deps.DB, p.ID); err != nil {
		return nil, err
	}
	return api.UpdatePayoutDetails200JSONResponse(toPartner(p)), nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func (s *Server) UpdateBillingDetails(ctx context.Context, req api.UpdateBillingDetailsRequestObject) (api.UpdateBillingDetailsResponseObject, error) {
	in := req.Body
	if in == nil || anyEmpty(in.LegalName, in.AddressLine1, in.PostalCode, in.City) || !countryRE.MatchString(in.Country) {
		return nil, errInvalid("legal_name, address_line1, postal_code and city are required; country is ISO 3166-1 alpha-2")
	}
	p, err := s.myPartner(ctx)
	if err != nil {
		return nil, err
	}
	p.LegalName, p.AddressLine1, p.AddressLine2 = in.LegalName, in.AddressLine1, deref(in.AddressLine2)
	p.PostalCode, p.City, p.Country = in.PostalCode, in.City, in.Country
	p.VATID, p.TaxNumber, p.SmallBusiness = deref(in.VatId), deref(in.TaxNumber), in.SmallBusiness
	if err := store.SetBillingDetails(ctx, s.deps.DB, p); err != nil {
		return nil, err
	}
	return api.UpdateBillingDetails200JSONResponse(toPartner(p)), nil
}
