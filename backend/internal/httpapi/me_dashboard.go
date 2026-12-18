package httpapi

import (
	"context"
	"net/http"
	"strings"

	"github.com/jenslaufer/affiliate/backend/internal/api"
	"github.com/jenslaufer/affiliate/backend/internal/store"
)

func toStatusTotals(ts []store.Totals) []api.StatusTotals {
	out := make([]api.StatusTotals, 0, len(ts))
	for _, t := range ts {
		out = append(out, api.StatusTotals{Currency: t.Currency, Pending: t.Pending, Payable: t.Payable,
			InPayout: t.InPayout, Paid: t.Paid, Blocked: t.Blocked})
	}
	return out
}

func toLedgerEntry(e store.EntryRecord) api.LedgerEntry {
	out := api.LedgerEntry{Id: e.ID, PartnerId: e.PartnerID, ProductId: e.ProductID, Kind: api.LedgerKind(e.Kind),
		Amount: api.Money{Amount: e.Amount.Amount, Currency: e.Amount.Currency}, Status: api.EntryStatus(e.Status),
		InvoiceId: strPtr(e.InvoiceID), ChargeId: strPtr(e.ChargeID), DisputeId: strPtr(e.DisputeID),
		EarnedAt: e.EarnedAt, HoldUntil: e.HoldUntil, PayoutId: strPtr(e.PayoutID), Note: strPtr(e.Note)}
	if e.BaseAmount != nil {
		out.Base = &api.Money{Amount: *e.BaseAmount, Currency: e.Amount.Currency}
	}
	return out
}

// ledgerPage lists a page of entries, newest first. Empty partner or product match all.
func (s *Server) ledgerPage(ctx context.Context, partnerID, productID string, cursor *string, limitParam *int) (api.LedgerPage, error) {
	limit, err := pageLimit(limitParam)
	if err != nil {
		return api.LedgerPage{}, err
	}
	before, err := decodeCursor(cursor)
	if err != nil {
		return api.LedgerPage{}, err
	}
	es, err := store.ListEntries(ctx, s.deps.DB, partnerID, productID, before, limit+1, s.deps.Now())
	if err != nil {
		return api.LedgerPage{}, err
	}
	page := api.LedgerPage{Items: []api.LedgerEntry{}}
	if len(es) > limit {
		es = es[:limit]
		page.NextCursor = new(encodeCursor(es[limit-1].ID))
	}
	for _, e := range es {
		page.Items = append(page.Items, toLedgerEntry(e))
	}
	return page, nil
}

func (s *Server) ListMyLedger(ctx context.Context, req api.ListMyLedgerRequestObject) (api.ListMyLedgerResponseObject, error) {
	p, err := s.myPartner(ctx)
	if err != nil {
		return nil, err
	}
	page, err := s.ledgerPage(ctx, p.ID, "", req.Params.Cursor, req.Params.Limit)
	if err != nil {
		return nil, err
	}
	return api.ListMyLedger200JSONResponse(page), nil
}

func (s *Server) ListMyLinks(ctx context.Context, _ api.ListMyLinksRequestObject) (api.ListMyLinksResponseObject, error) {
	p, err := s.myPartner(ctx)
	if err != nil {
		return nil, err
	}
	if p.Status != "active" {
		return nil, Problem(http.StatusForbidden, "partner_not_active", "")
	}
	products, err := store.Products(ctx, s.deps.DB, p.ProgramID, true)
	if err != nil {
		return nil, err
	}
	codes, err := store.PartnerCodes(ctx, s.deps.DB, p.ID)
	if err != nil {
		return nil, err
	}
	out := make(api.ListMyLinks200JSONResponse, 0, len(products))
	for _, prod := range products {
		sep := "?"
		if strings.Contains(prod.LandingURL, "?") {
			sep = "&"
		}
		l := api.PartnerLink{Product: api.PublicProduct{Slug: prod.Slug, Name: prod.Name, LandingUrl: prod.LandingURL},
			Url: prod.LandingURL + sep + "via=" + p.Ref, Codes: []string{}}
		for _, c := range codes {
			if c.Active && c.ProductID == prod.ID {
				l.Codes = append(l.Codes, c.Code)
			}
		}
		out = append(out, l)
	}
	return out, nil
}

func (s *Server) GetMyStats(ctx context.Context, req api.GetMyStatsRequestObject) (api.GetMyStatsResponseObject, error) {
	from, to := req.Params.From, req.Params.To
	if from != nil && to != nil && !from.Before(*to) {
		return nil, errInvalid("from must be before to")
	}
	p, err := s.myPartner(ctx)
	if err != nil {
		return nil, err
	}
	productID := ""
	if slug := req.Params.Product; slug != nil && *slug != "" {
		prod, err := store.ProductBySlug(ctx, s.deps.DB, p.ProgramID, *slug)
		if err != nil {
			return nil, orNotFound(err)
		}
		productID = prod.ID
	}
	act, err := store.PartnerActivity(ctx, s.deps.DB, p.ID, productID, from, to)
	if err != nil {
		return nil, err
	}
	totals, err := store.StatusTotals(ctx, s.deps.DB, store.TotalsFilter{PartnerID: p.ID, ProductID: productID, From: from, To: to},
		s.deps.Now())
	if err != nil {
		return nil, err
	}
	return api.GetMyStats200JSONResponse{Clicks: act.Clicks, Customers: act.Customers, Commission: toStatusTotals(totals)}, nil
}
