package httpapi

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"slices"

	"github.com/jenslaufer/affiliate/backend/internal/api"
	"github.com/jenslaufer/affiliate/backend/internal/payout"
	"github.com/jenslaufer/affiliate/backend/internal/store"
)

// toPayout renders a payout from its snapshots only, never from live partner or issuer rows.
func toPayout(p payout.Payout) api.Payout {
	m := func(amount int64) api.Money { return api.Money{Amount: amount, Currency: p.Currency} }
	i, b, k := p.Issuer, p.Billing, p.Bank
	return api.Payout{Id: p.ID, PartnerId: p.PartnerID, IssuerId: p.IssuerID, Period: p.Period,
		CreditNoteNumber: p.CreditNoteNumber, Net: m(p.Net), VatRateBp: p.VATRateBP, VatAmount: m(p.VATAmount),
		Gross: m(p.Gross), TaxNote: strPtr(p.TaxNote), EntriesCount: p.EntriesCount, CreatedAt: p.CreatedAt, PaidAt: p.PaidAt,
		Issuer: api.IssuerInput{LegalName: i.LegalName, AddressLine1: i.AddressLine1, AddressLine2: strPtr(i.AddressLine2),
			PostalCode: i.PostalCode, City: i.City, Country: i.Country, VatId: strPtr(i.VATID), TaxNumber: strPtr(i.TaxNumber),
			CreditNotePrefix: i.CreditNotePrefix},
		PartnerBilling: api.BillingDetails{LegalName: b.LegalName, AddressLine1: b.AddressLine1,
			AddressLine2: strPtr(b.AddressLine2), PostalCode: b.PostalCode, City: b.City, Country: b.Country,
			VatId: strPtr(b.VATID), TaxNumber: strPtr(b.TaxNumber), SmallBusiness: b.SmallBusiness},
		PartnerPayout: api.PayoutDetails{AccountHolder: k.AccountHolder, Iban: k.IBAN, Bic: strPtr(k.BIC)},
	}
}

func (s *Server) CreatePayoutRun(ctx context.Context, req api.CreatePayoutRunRequestObject) (api.CreatePayoutRunResponseObject, error) {
	if req.Body == nil {
		return nil, errInvalid("body is required")
	}
	if req.Body.Program == "" {
		return nil, errInvalid("program is required")
	}
	prog, err := store.ProgramBySlug(ctx, s.deps.DB, req.Body.Program)
	if err != nil {
		return nil, orNotFound(err)
	}
	res, err := payout.Run(ctx, s.deps.DB, prog.ID, req.Body.Period, s.deps.PayoutMinimum, req.Body.DryRun, s.deps.Now())
	if errors.Is(err, payout.ErrInvalidPeriod) {
		return nil, errInvalid("period must be YYYY-MM and not in the future")
	}
	if err != nil {
		return nil, err
	}
	out := api.PayoutRunResult{Period: req.Body.Period, Created: []api.Payout{}, Skipped: []api.SkippedPayout{}}
	for _, p := range res.Created {
		out.Created = append(out.Created, toPayout(p))
	}
	for _, sk := range res.Skipped {
		out.Skipped = append(out.Skipped, api.SkippedPayout{PartnerId: sk.PartnerID, IssuerId: sk.IssuerID,
			Currency: sk.Currency, Amount: api.Money{Amount: sk.Amount, Currency: sk.Currency}, Reason: sk.Reason})
	}
	return api.CreatePayoutRun200JSONResponse(out), nil
}

// payoutPage lists a page of payouts matching f, newest first.
func (s *Server) payoutPage(ctx context.Context, f payout.Filter, cursor *string, limitParam *int) (api.PayoutPage, error) {
	limit, err := pageLimit(limitParam)
	if err != nil {
		return api.PayoutPage{}, err
	}
	before, err := decodeCursor(cursor)
	if err != nil {
		return api.PayoutPage{}, err
	}
	ps, err := payout.List(ctx, s.deps.DB, f, before, limit+1)
	if err != nil {
		return api.PayoutPage{}, err
	}
	page := api.PayoutPage{Items: []api.Payout{}}
	if len(ps) > limit {
		ps = ps[:limit]
		page.NextCursor = new(encodeCursor(ps[limit-1].ID))
	}
	for _, p := range ps {
		page.Items = append(page.Items, toPayout(p))
	}
	return page, nil
}

// adminFilter builds the filter of the admin list and export; a malformed period is 400.
func adminFilter(period, issuer *string) (payout.Filter, error) {
	f := payout.Filter{IssuerID: deref(issuer), Period: deref(period)}
	if period != nil && !payout.ValidPeriod(f.Period) {
		return f, errInvalid("period must be YYYY-MM")
	}
	return f, nil
}

func (s *Server) ListPayouts(ctx context.Context, req api.ListPayoutsRequestObject) (api.ListPayoutsResponseObject, error) {
	f, err := adminFilter(req.Params.Period, req.Params.Issuer)
	if err != nil {
		return nil, err
	}
	if f.ProgramID, err = s.selectedProgramID(ctx, req.Params.Program); err != nil {
		return nil, err
	}
	page, err := s.payoutPage(ctx, f, req.Params.Cursor, req.Params.Limit)
	if err != nil {
		return nil, err
	}
	return api.ListPayouts200JSONResponse(page), nil
}

// ExportPayoutsCsv is the bank batch: the matching unpaid payouts in creation order.
// Paid payouts are left out so that a re-export cannot pay them twice.
func (s *Server) ExportPayoutsCsv(ctx context.Context, req api.ExportPayoutsCsvRequestObject) (api.ExportPayoutsCsvResponseObject, error) {
	f, err := adminFilter(req.Params.Period, req.Params.Issuer)
	if err != nil {
		return nil, err
	}
	if f.ProgramID, err = s.selectedProgramID(ctx, req.Params.Program); err != nil {
		return nil, err
	}
	f.UnpaidOnly = true
	ps, err := payout.List(ctx, s.deps.DB, f, "", -1)
	if err != nil {
		return nil, err
	}
	slices.Reverse(ps)
	var buf bytes.Buffer
	if err := payout.CSV(&buf, ps); err != nil {
		return nil, err
	}
	return api.ExportPayoutsCsv200TextcsvResponse{Body: &buf, ContentLength: int64(buf.Len())}, nil
}

func (s *Server) MarkPayoutPaid(ctx context.Context, req api.MarkPayoutPaidRequestObject) (api.MarkPayoutPaidResponseObject, error) {
	p, err := payout.MarkPaid(ctx, s.deps.DB, req.Id, s.deps.Now())
	if errors.Is(err, payout.ErrAlreadyPaid) {
		return nil, Problem(http.StatusConflict, "already_paid", "")
	}
	if err != nil {
		return nil, orNotFound(err)
	}
	return api.MarkPayoutPaid200JSONResponse(toPayout(p)), nil
}

func (s *Server) ListMyPayouts(ctx context.Context, req api.ListMyPayoutsRequestObject) (api.ListMyPayoutsResponseObject, error) {
	me, err := s.myPartner(ctx)
	if err != nil {
		return nil, err
	}
	page, err := s.payoutPage(ctx, payout.Filter{PartnerID: me.ID}, req.Params.Cursor, req.Params.Limit)
	if err != nil {
		return nil, err
	}
	return api.ListMyPayouts200JSONResponse(page), nil
}

// GetMyPayout answers 404 for another partner's payout, so IDs reveal nothing.
func (s *Server) GetMyPayout(ctx context.Context, req api.GetMyPayoutRequestObject) (api.GetMyPayoutResponseObject, error) {
	me, err := s.myPartner(ctx)
	if err != nil {
		return nil, err
	}
	p, err := payout.Get(ctx, s.deps.DB, req.Id)
	if err != nil {
		return nil, orNotFound(err)
	}
	if p.PartnerID != me.ID {
		return nil, errNotFound()
	}
	return api.GetMyPayout200JSONResponse(toPayout(p)), nil
}
