package httpapi

import (
	"context"
	"database/sql"
	"errors"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/jenslaufer/affiliate/backend/internal/api"
	"github.com/jenslaufer/affiliate/backend/internal/commission"
	"github.com/jenslaufer/affiliate/backend/internal/store"
)

func toPartnerRate(r store.PartnerRateRecord) api.PartnerRate {
	out := api.PartnerRate{ProductId: r.ProductID, Kind: api.RuleKind(r.Kind), Recurring: r.Recurring, CapMonths: r.CapMonths}
	if r.Kind == commission.KindPercent {
		bp := r.ValueBP
		out.ValueBp = &bp
	} else {
		out.ValueAmount = &api.Money{Amount: r.Value.Amount, Currency: r.Value.Currency}
	}
	return out
}

// adminPartner loads the rates and codes of p and maps it.
func (s *Server) adminPartner(ctx context.Context, p store.Partner) (api.AdminPartner, error) {
	rates, err := store.PartnerRates(ctx, s.deps.DB, p.ID)
	if err != nil {
		return api.AdminPartner{}, err
	}
	codes, err := store.PartnerCodes(ctx, s.deps.DB, p.ID)
	if err != nil {
		return api.AdminPartner{}, err
	}
	hasPayout, hasBilling := storedDetails(p)
	out := api.AdminPartner{Id: p.ID, Email: openapi_types.Email(p.Email), Status: api.PartnerStatus(p.Status),
		Ref: strPtr(p.Ref), TermsVersion: strPtr(p.TermsVersion), CreatedAt: p.CreatedAt, HasPayoutDetails: hasPayout, HasBillingDetails: hasBilling, VatRateBp: p.VATRateBP,
		TaxNote: strPtr(p.TaxNote), Codes: []api.PartnerCode{}, Rates: make([]api.PartnerRate, len(rates))}
	for i, r := range rates {
		out.Rates[i] = toPartnerRate(r)
	}
	for _, c := range codes {
		out.Codes = append(out.Codes, toPartnerCode(c))
	}
	if p.SuspendMode != "" {
		m := api.SuspendMode(p.SuspendMode)
		out.SuspendMode = &m
	}
	if p.IBAN != "" {
		out.PayoutDetails = &api.PayoutDetails{AccountHolder: p.AccountHolder, Iban: p.IBAN, Bic: strPtr(p.BIC)}
	}
	if p.LegalName != "" {
		out.BillingDetails = &api.BillingDetails{LegalName: p.LegalName, AddressLine1: p.AddressLine1,
			AddressLine2: strPtr(p.AddressLine2), PostalCode: p.PostalCode, City: p.City, Country: p.Country,
			VatId: strPtr(p.VATID), TaxNumber: strPtr(p.TaxNumber), SmallBusiness: p.SmallBusiness}
	}
	return out, nil
}

// loadAdminPartner returns the mapped partner with id, or a 404 problem.
func (s *Server) loadAdminPartner(ctx context.Context, id string) (api.AdminPartner, error) {
	p, err := store.PartnerByID(ctx, s.deps.DB, id)
	if err != nil {
		return api.AdminPartner{}, orNotFound(err)
	}
	return s.adminPartner(ctx, p)
}

func (s *Server) ListPartners(ctx context.Context, req api.ListPartnersRequestObject) (api.ListPartnersResponseObject, error) {
	limit, err := pageLimit(req.Params.Limit)
	if err != nil {
		return nil, err
	}
	before, err := decodeCursor(req.Params.Cursor)
	if err != nil {
		return nil, err
	}
	status := ""
	if req.Params.Status != nil {
		status = string(*req.Params.Status)
	}
	programID, err := s.selectedProgramID(ctx, req.Params.Program)
	if err != nil {
		return nil, err
	}
	ps, err := store.ListPartners(ctx, s.deps.DB, programID, status, before, limit+1)
	if err != nil {
		return nil, err
	}
	page := api.AdminPartnerPage{Items: []api.AdminPartner{}}
	if len(ps) > limit {
		ps = ps[:limit]
		page.NextCursor = new(encodeCursor(ps[limit-1].ID))
	}
	for _, p := range ps {
		ap, err := s.adminPartner(ctx, p)
		if err != nil {
			return nil, err
		}
		page.Items = append(page.Items, ap)
	}
	return api.ListPartners200JSONResponse(page), nil
}

func (s *Server) GetPartner(ctx context.Context, req api.GetPartnerRequestObject) (api.GetPartnerResponseObject, error) {
	p, err := s.loadAdminPartner(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	return api.GetPartner200JSONResponse(p), nil
}

// transition moves partner id from one status to another and returns the updated partner.
// The partner's codes follow: active exactly while the partner is. Stripe is updated first;
// when it fails, the partner and its codes stay unchanged in the DB.
func (s *Server) transition(ctx context.Context, id, from, to, mode string) (api.AdminPartner, error) {
	p, err := store.PartnerByID(ctx, s.deps.DB, id)
	if err != nil {
		return api.AdminPartner{}, orNotFound(err)
	}
	if p.Status != from {
		return api.AdminPartner{}, errInvalidStatus(from)
	}
	active := to == store.StatusActive
	if err := s.setStripeCodesActive(ctx, id, active); err != nil {
		return api.AdminPartner{}, err
	}
	err = store.InTx(ctx, s.deps.DB, func(tx *sql.Tx) error {
		if err := store.Transition(ctx, tx, id, from, to, mode); err != nil {
			return err
		}
		return store.SetPartnerCodesActive(ctx, tx, id, active)
	})
	if errors.Is(err, store.ErrInvalidStatus) {
		return api.AdminPartner{}, errInvalidStatus(from)
	} else if err != nil {
		return api.AdminPartner{}, err
	}
	return s.loadAdminPartner(ctx, id)
}

func errInvalidStatus(from string) error {
	return Problem(http.StatusConflict, "invalid_status", "partner is not "+from)
}

func (s *Server) ApprovePartner(ctx context.Context, req api.ApprovePartnerRequestObject) (api.ApprovePartnerResponseObject, error) {
	p, err := s.transition(ctx, req.Id, store.StatusApplied, store.StatusActive, "")
	if err != nil {
		return nil, err
	}
	return api.ApprovePartner200JSONResponse(p), nil
}

func (s *Server) RejectPartner(ctx context.Context, req api.RejectPartnerRequestObject) (api.RejectPartnerResponseObject, error) {
	p, err := s.transition(ctx, req.Id, store.StatusApplied, store.StatusRejected, "")
	if err != nil {
		return nil, err
	}
	return api.RejectPartner200JSONResponse(p), nil
}

func (s *Server) SuspendPartner(ctx context.Context, req api.SuspendPartnerRequestObject) (api.SuspendPartnerResponseObject, error) {
	if req.Body == nil || !req.Body.Mode.Valid() {
		return nil, errInvalid("mode must be new_only or all")
	}
	p, err := s.transition(ctx, req.Id, store.StatusActive, store.StatusSuspended, string(req.Body.Mode))
	if err != nil {
		return nil, err
	}
	return api.SuspendPartner200JSONResponse(p), nil
}

func (s *Server) ReactivatePartner(ctx context.Context, req api.ReactivatePartnerRequestObject) (api.ReactivatePartnerResponseObject, error) {
	p, err := s.transition(ctx, req.Id, store.StatusSuspended, store.StatusActive, "")
	if err != nil {
		return nil, err
	}
	return api.ReactivatePartner200JSONResponse(p), nil
}

func (s *Server) SetPartnerTax(ctx context.Context, req api.SetPartnerTaxRequestObject) (api.SetPartnerTaxResponseObject, error) {
	if req.Body == nil || req.Body.VatRateBp < 0 || req.Body.VatRateBp > 10000 {
		return nil, errInvalid("vat_rate_bp must be 0..10000")
	}
	if err := store.SetTax(ctx, s.deps.DB, req.Id, req.Body.VatRateBp, deref(req.Body.TaxNote)); err != nil {
		return nil, orNotFound(err)
	}
	p, err := s.loadAdminPartner(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	return api.SetPartnerTax200JSONResponse(p), nil
}

func (s *Server) SetPartnerRate(ctx context.Context, req api.SetPartnerRateRequestObject) (api.SetPartnerRateResponseObject, error) {
	if req.Body == nil {
		return nil, errInvalid("body required")
	}
	in := req.Body
	r, err := validRule(in.Kind, in.Recurring, in.CapMonths, in.ValueBp, in.ValueAmount)
	if err != nil {
		return nil, err
	}
	if _, _, err := s.pairInProgram(ctx, req.Id, req.ProductId); err != nil {
		return nil, err
	}
	if err := store.SetPartnerRate(ctx, s.deps.DB, req.Id, req.ProductId, r); err != nil {
		return nil, err
	}
	p, err := s.loadAdminPartner(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	return api.SetPartnerRate200JSONResponse(p), nil
}

func (s *Server) DeletePartnerRate(ctx context.Context, req api.DeletePartnerRateRequestObject) (api.DeletePartnerRateResponseObject, error) {
	if _, err := store.PartnerByID(ctx, s.deps.DB, req.Id); err != nil {
		return nil, orNotFound(err)
	}
	if err := store.DeletePartnerRate(ctx, s.deps.DB, req.Id, req.ProductId); err != nil {
		return nil, err
	}
	p, err := s.loadAdminPartner(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	return api.DeletePartnerRate200JSONResponse(p), nil
}
