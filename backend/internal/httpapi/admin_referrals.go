package httpapi

import (
	"context"
	"database/sql"
	"errors"
	"net/http"

	"github.com/jenslaufer/affiliate/backend/internal/api"
	"github.com/jenslaufer/affiliate/backend/internal/store"
)

func toReferral(r store.ReferralRecord) api.Referral {
	return api.Referral{Id: r.ID, PartnerId: r.PartnerID, ProductId: r.ProductID, StripeAccount: r.Account,
		StripeCustomer: r.Customer, Source: api.ReferralSource(r.Source), BoundAt: r.BoundAt, BlockedReason: strPtr(r.BlockedReason)}
}

func (s *Server) ListReferrals(ctx context.Context, req api.ListReferralsRequestObject) (api.ListReferralsResponseObject, error) {
	limit, err := pageLimit(req.Params.Limit)
	if err != nil {
		return nil, err
	}
	before, err := decodeCursor(req.Params.Cursor)
	if err != nil {
		return nil, err
	}
	rs, err := store.ListReferrals(ctx, s.deps.DB, req.Params.Blocked, before, limit+1)
	if err != nil {
		return nil, err
	}
	page := api.ReferralPage{Items: []api.Referral{}}
	if len(rs) > limit {
		rs = rs[:limit]
		page.NextCursor = new(encodeCursor(rs[limit-1].ID))
	}
	for _, r := range rs {
		page.Items = append(page.Items, toReferral(r))
	}
	return api.ListReferrals200JSONResponse(page), nil
}

func (s *Server) UnblockReferral(ctx context.Context, req api.UnblockReferralRequestObject) (api.UnblockReferralResponseObject, error) {
	err := store.InTx(ctx, s.deps.DB, func(tx *sql.Tx) error { return store.UnblockReferral(ctx, tx, req.Id) })
	if errors.Is(err, store.ErrNotBlocked) {
		return nil, Problem(http.StatusConflict, "not_blocked", "referral is not blocked")
	}
	if err != nil {
		return nil, orNotFound(err)
	}
	r, err := store.ReferralRecordByID(ctx, s.deps.DB, req.Id)
	if err != nil {
		return nil, orNotFound(err)
	}
	return api.UnblockReferral200JSONResponse(toReferral(r)), nil
}
