package httpapi

import (
	"context"
	"strings"

	"github.com/jenslaufer/affiliate/backend/internal/api"
	"github.com/jenslaufer/affiliate/backend/internal/money"
	"github.com/jenslaufer/affiliate/backend/internal/store"
)

func (s *Server) ListLedger(ctx context.Context, req api.ListLedgerRequestObject) (api.ListLedgerResponseObject, error) {
	page, err := s.ledgerPage(ctx, deref(req.Params.Partner), deref(req.Params.Product), req.Params.Cursor, req.Params.Limit)
	if err != nil {
		return nil, err
	}
	return api.ListLedger200JSONResponse(page), nil
}

// CreateAdjustment books a manual entry that is payable at once; the issuer is the product's.
func (s *Server) CreateAdjustment(ctx context.Context, req api.CreateAdjustmentRequestObject) (api.CreateAdjustmentResponseObject, error) {
	in := req.Body
	if in == nil || in.Amount.Amount == 0 || !currencyRE.MatchString(in.Amount.Currency) || strings.TrimSpace(in.Note) == "" {
		return nil, errInvalid("amount must be non-zero with a lowercase currency, and note is required")
	}
	_, prod, err := s.pairInProgram(ctx, in.PartnerId, in.ProductId)
	if err != nil {
		return nil, err
	}
	now := s.deps.Now()
	e := store.Entry{PartnerID: in.PartnerId, ProductID: prod.ID, IssuerID: prod.IssuerID, Kind: store.KindAdjustment,
		Amount: money.Money{Amount: in.Amount.Amount, Currency: in.Amount.Currency}, Note: in.Note,
		EarnedAt: now, HoldUntil: now, CreatedAt: now}
	if err := store.InsertEntry(ctx, s.deps.DB, &e); err != nil {
		return nil, err
	}
	rec, err := store.EntryByID(ctx, s.deps.DB, e.ID, now)
	if err != nil {
		return nil, err
	}
	return api.CreateAdjustment201JSONResponse(toLedgerEntry(rec)), nil
}

func (s *Server) ListAttributionMisses(ctx context.Context, req api.ListAttributionMissesRequestObject) (api.ListAttributionMissesResponseObject, error) {
	limit, err := pageLimit(req.Params.Limit)
	if err != nil {
		return nil, err
	}
	before, err := decodeCursor(req.Params.Cursor)
	if err != nil {
		return nil, err
	}
	ms, err := store.ListMisses(ctx, s.deps.DB, before, limit+1)
	if err != nil {
		return nil, err
	}
	page := api.AttributionMissPage{Items: []api.AttributionMiss{}}
	if len(ms) > limit {
		ms = ms[:limit]
		page.NextCursor = new(encodeCursor(ms[limit-1].ID))
	}
	for _, m := range ms {
		page.Items = append(page.Items, api.AttributionMiss{Id: m.ID, ProductId: m.ProductID, InvoiceId: m.InvoiceID,
			Reason: api.AttributionMissReason(m.Reason), Amount: api.Money{Amount: m.Amount.Amount, Currency: m.Amount.Currency},
			CreatedAt: m.CreatedAt})
	}
	return api.ListAttributionMisses200JSONResponse(page), nil
}

func (s *Server) GetOverview(ctx context.Context, _ api.GetOverviewRequestObject) (api.GetOverviewResponseObject, error) {
	now := s.deps.Now()
	products, err := store.Products(ctx, s.deps.DB, "", false)
	if err != nil {
		return nil, err
	}
	out := api.Overview{Products: make([]api.ProductTotals, 0, len(products)), NegativeBalances: []api.NegativeBalance{}}
	for _, p := range products {
		totals, err := store.StatusTotals(ctx, s.deps.DB, store.TotalsFilter{ProductID: p.ID}, now)
		if err != nil {
			return nil, err
		}
		out.Products = append(out.Products, api.ProductTotals{Product: toProduct(p), Totals: toStatusTotals(totals)})
	}
	bs, err := store.NegativeBalances(ctx, s.deps.DB, now)
	if err != nil {
		return nil, err
	}
	for _, b := range bs {
		out.NegativeBalances = append(out.NegativeBalances, api.NegativeBalance{PartnerId: b.PartnerID, Ref: b.Ref,
			Balance: api.Money{Amount: b.Amount.Amount, Currency: b.Amount.Currency}})
	}
	c, err := store.OverviewCounts(ctx, s.deps.DB)
	if err != nil {
		return nil, err
	}
	out.PendingApplications, out.AttributionMisses, out.BlockedReferrals = c.PendingApplications, c.Misses, c.BlockedReferrals
	return api.GetOverview200JSONResponse(out), nil
}
