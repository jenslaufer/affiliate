package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"strings"

	"github.com/jenslaufer/affiliate/backend/internal/api"
	"github.com/jenslaufer/affiliate/backend/internal/store"
	"github.com/jenslaufer/affiliate/backend/internal/stripex"
)

// codeRE is what Stripe accepts as a promotion code, in our uppercase form.
var codeRE = regexp.MustCompile(`^[A-Z0-9-]{1,64}$`)

func errStripe(err error, msg string, args ...any) error {
	slog.Error(msg, append(args, "err", err)...)
	return Problem(http.StatusBadGateway, "stripe_unavailable", "")
}

func toPartnerCode(c store.PartnerCode) api.PartnerCode {
	return api.PartnerCode{Id: c.ID, ProductId: c.ProductID, Code: c.Code, Active: c.Active}
}

// setStripeCodesActive sets the Stripe promotion codes of a partner to active, skipping
// codes whose DB flag already matches. It stops at the first error.
func (s *Server) setStripeCodesActive(ctx context.Context, partnerID string, active bool) error {
	codes, err := store.PartnerCodes(ctx, s.deps.DB, partnerID)
	if err != nil {
		return err
	}
	for _, c := range codes {
		if c.Active == active || c.PromotionCodeID == "" {
			continue
		}
		if err := s.deps.Stripe.SetPromotionCodeActive(ctx, c.Account, c.PromotionCodeID, active); err != nil {
			return errStripe(err, "set promotion code active", "partner_id", partnerID,
				"promotion_code_id", c.PromotionCodeID, "active", active)
		}
	}
	return nil
}

// pairInProgram loads a partner and a product that an admin pairs (code, rate, adjustment).
// Both must exist (404) and belong to the same program (409), so no commission crosses programs.
func (s *Server) pairInProgram(ctx context.Context, partnerID, productID string) (store.Partner, store.Product, error) {
	p, err := store.PartnerByID(ctx, s.deps.DB, partnerID)
	if err != nil {
		return p, store.Product{}, orNotFound(err)
	}
	prod, err := store.ProductByID(ctx, s.deps.DB, productID)
	if err != nil {
		return p, prod, orNotFound(err)
	}
	if p.ProgramID != prod.ProgramID {
		return p, prod, Problem(http.StatusConflict, "program_mismatch", "partner and product belong to different programs")
	}
	return p, prod, nil
}

func (s *Server) CreatePartnerCode(ctx context.Context, req api.CreatePartnerCodeRequestObject) (api.CreatePartnerCodeResponseObject, error) {
	if req.Body == nil || req.Body.ProductId == "" {
		return nil, errInvalid("product_id required")
	}
	code := strings.ToUpper(strings.TrimSpace(req.Body.Code))
	if !codeRE.MatchString(code) {
		return nil, errInvalid("code must be 1-64 letters, digits or dashes")
	}
	p, prod, err := s.pairInProgram(ctx, req.Id, req.Body.ProductId)
	if err != nil {
		return nil, err
	}
	if p.Status != store.StatusActive {
		return nil, Problem(http.StatusConflict, "partner_not_active", "")
	}
	if prod.StripeCouponID == nil || *prod.StripeCouponID == "" {
		return nil, Problem(http.StatusConflict, "product_has_no_coupon", "")
	}
	errTaken := Problem(http.StatusConflict, "code_taken", "")
	if taken, err := store.CodeExists(ctx, s.deps.DB, prod.ID, code); err != nil {
		return nil, err
	} else if taken {
		return nil, errTaken
	}
	promo, err := s.deps.Stripe.CreatePromotionCode(ctx, prod.StripeAccount, *prod.StripeCouponID, code, p.Ref)
	if errors.Is(err, stripex.ErrCodeTaken) {
		return nil, errTaken
	} else if err != nil {
		return nil, errStripe(err, "create promotion code", "partner_id", p.ID, "product_id", prod.ID)
	}
	c := store.PartnerCode{PartnerID: p.ID, ProductID: prod.ID, Code: code, PromotionCodeID: promo}
	if err := store.InsertPartnerCode(ctx, s.deps.DB, &c); store.IsUnique(err) {
		// Lost a race for the code: the Stripe code just created must not stay live.
		if derr := s.deps.Stripe.SetPromotionCodeActive(ctx, prod.StripeAccount, promo, false); derr != nil {
			slog.Error("deactivate orphan promotion code", "promotion_code_id", promo, "err", derr)
		}
		return nil, errTaken
	} else if err != nil {
		return nil, err
	}
	return api.CreatePartnerCode201JSONResponse(toPartnerCode(c)), nil
}
