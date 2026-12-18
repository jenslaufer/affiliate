package stripex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/stripe/stripe-go/v87"

	"github.com/jenslaufer/affiliate/backend/internal/config"
)

// Stripe is the Gateway backed by the Stripe API, one client per configured account.
// It is not unit-tested; the manual test-mode run covers it.
type Stripe struct {
	clients map[string]*stripe.Client
}

var _ Gateway = (*Stripe)(nil)

// New returns a Gateway with one client per account. It silences stripe-go's own logger,
// which would print every API error to stderr outside slog; callers log the returned errors.
func New(accounts map[string]config.StripeAccount) *Stripe {
	stripe.DefaultLeveledLogger = &stripe.LeveledLogger{Level: stripe.LevelNull}
	s := &Stripe{clients: map[string]*stripe.Client{}}
	for name, acc := range accounts {
		s.clients[name] = stripe.NewClient(acc.APIKey)
	}
	return s
}

func (s *Stripe) client(account string) (*stripe.Client, error) {
	c, ok := s.clients[account]
	if !ok {
		return nil, fmt.Errorf("unknown stripe account %q", account)
	}
	return c, nil
}

// InvoiceDetails reads the promotion codes of the invoice's discounts and the charge
// of its first paid payment, with its refunded amount and, when disputed, its disputes.
// Stripe expands at most four levels, so the charge of a PaymentIntent payment is
// fetched with a second call.
func (s *Stripe) InvoiceDetails(ctx context.Context, account, invoiceID string) (InvoiceDetails, error) {
	sc, err := s.client(account)
	if err != nil {
		return InvoiceDetails{}, err
	}
	params := &stripe.InvoiceRetrieveParams{}
	params.AddExpand("discounts.promotion_code")
	params.AddExpand("payments.data.payment.payment_intent")
	params.AddExpand("payments.data.payment.charge")
	inv, err := sc.V1Invoices.Retrieve(ctx, invoiceID, params)
	if err != nil {
		return InvoiceDetails{}, err
	}
	var d InvoiceDetails
	for _, disc := range inv.Discounts {
		if disc == nil || disc.PromotionCode == nil || disc.PromotionCode.ID == "" {
			continue
		}
		d.PromotionCodeIDs = append(d.PromotionCodeIDs, disc.PromotionCode.ID)
		if disc.PromotionCode.Metadata["partner"] != "" {
			d.PartnerPromoIDs = append(d.PartnerPromoIDs, disc.PromotionCode.ID)
		}
	}
	charge, err := paidCharge(inv, &d)
	if err != nil || charge == nil || charge.ID == "" {
		return d, err
	}
	if charge.PaymentMethodDetails == nil {
		if charge, err = sc.V1Charges.Retrieve(ctx, charge.ID, nil); err != nil {
			return InvoiceDetails{}, err
		}
	}
	d.ChargeID = charge.ID
	d.ChargeAmount, d.AmountRefunded = charge.Amount, charge.AmountRefunded
	if pm := charge.PaymentMethodDetails; pm != nil && pm.Card != nil {
		d.CardFingerprint = pm.Card.Fingerprint
	}
	if charge.Disputed {
		for dp, err := range sc.V1Disputes.List(ctx, &stripe.DisputeListParams{Charge: stripe.String(charge.ID)}).All(ctx) {
			if err != nil {
				return InvoiceDetails{}, err
			}
			d.Disputes = append(d.Disputes, Dispute{ID: dp.ID, Status: string(dp.Status)})
		}
	}
	return d, nil
}

// paidCharge returns the charge of the invoice's first paid payment, possibly unexpanded
// (ID only), and sets d.PaymentIntentID. payments is includable: it is only in the
// response when the expand worked. Its absence is an error, because a commission without
// a charge can never be reversed by a refund or dispute.
func paidCharge(inv *stripe.Invoice, d *InvoiceDetails) (*stripe.Charge, error) {
	if inv.Payments == nil {
		return nil, fmt.Errorf("invoice %s: payments not in the response; check the expand", inv.ID)
	}
	for _, ip := range inv.Payments.Data {
		if ip == nil || ip.Status != "paid" || ip.Payment == nil {
			continue
		}
		switch ip.Payment.Type {
		case stripe.InvoicePaymentPaymentTypePaymentIntent:
			if pi := ip.Payment.PaymentIntent; pi != nil {
				d.PaymentIntentID = pi.ID
				return pi.LatestCharge, nil
			}
		case stripe.InvoicePaymentPaymentTypeCharge:
			return ip.Payment.Charge, nil
		}
	}
	return nil, nil
}

// CardFingerprintsForEmail returns the card fingerprints of every customer with the email.
func (s *Stripe) CardFingerprintsForEmail(ctx context.Context, account, email string) ([]string, error) {
	sc, err := s.client(account)
	if err != nil {
		return nil, err
	}
	q := "email:'" + strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(email) + "'"
	var out []string
	for cust, err := range sc.V1Customers.Search(ctx, &stripe.CustomerSearchParams{SearchParams: stripe.SearchParams{Query: q}}).All(ctx) {
		if err != nil {
			return nil, err
		}
		pms := sc.V1PaymentMethods.List(ctx, &stripe.PaymentMethodListParams{Customer: stripe.String(cust.ID), Type: stripe.String("card")})
		for pm, err := range pms.All(ctx) {
			if err != nil {
				return nil, err
			}
			if pm.Card != nil && pm.Card.Fingerprint != "" {
				out = append(out, pm.Card.Fingerprint)
			}
		}
	}
	return out, nil
}

// CreatePromotionCode creates a first-time-only promotion code on the coupon, tagged with
// the partner's ref, and returns its ID.
func (s *Stripe) CreatePromotionCode(ctx context.Context, account, couponID, code, partnerRef string) (string, error) {
	sc, err := s.client(account)
	if err != nil {
		return "", err
	}
	params := &stripe.PromotionCodeCreateParams{
		Code:         stripe.String(code),
		Promotion:    &stripe.PromotionCodeCreatePromotionParams{Type: stripe.String("coupon"), Coupon: stripe.String(couponID)},
		Restrictions: &stripe.PromotionCodeCreateRestrictionsParams{FirstTimeTransaction: stripe.Bool(true)},
	}
	params.AddMetadata("partner", partnerRef)
	pc, err := sc.V1PromotionCodes.Create(ctx, params)
	if isCodeTaken(err) {
		return "", fmt.Errorf("%w: %v", ErrCodeTaken, err)
	} else if err != nil {
		return "", err
	}
	return pc.ID, nil
}

// isCodeTaken reports whether Stripe rejected a create because the code exists: a 400
// with code resource_already_exists, naming the code param, or (the live shape for promotion
// codes) an invalid_request_error whose message names a promotion code that "already exists".
// 5xx and transport errors are not.
func isCodeTaken(err error) bool {
	var se *stripe.Error
	if !errors.As(err, &se) || se.HTTPStatusCode != http.StatusBadRequest {
		return false
	}
	msg := strings.ToLower(se.Msg)
	return se.Code == stripe.ErrorCodeResourceAlreadyExists || se.Param == "code" ||
		se.Type == stripe.ErrorTypeInvalidRequest && strings.Contains(msg, "promotion code") && strings.Contains(msg, "already exists")
}

// SetPromotionCodeActive activates or deactivates a promotion code. It is idempotent.
func (s *Stripe) SetPromotionCodeActive(ctx context.Context, account, promoID string, active bool) error {
	sc, err := s.client(account)
	if err != nil {
		return err
	}
	_, err = sc.V1PromotionCodes.Update(ctx, promoID, &stripe.PromotionCodeUpdateParams{Active: stripe.Bool(active)})
	return err
}

// ListEvents returns the events created at or after since, of the given types (all when empty).
func (s *Stripe) ListEvents(ctx context.Context, account string, since time.Time, types []string) ([]EventRef, error) {
	sc, err := s.client(account)
	if err != nil {
		return nil, err
	}
	params := &stripe.EventListParams{CreatedRange: &stripe.RangeQueryParams{GreaterThanOrEqual: since.Unix()}}
	if len(types) > 0 { // an empty slice would be sent as types= and match nothing
		params.Types = stripe.StringSlice(types)
	}
	var out []EventRef
	for e, err := range sc.V1Events.List(ctx, params).All(ctx) {
		if err != nil {
			return nil, err
		}
		ref := EventRef{ID: e.ID, Type: string(e.Type), Created: time.Unix(e.Created, 0).UTC()}
		if e.Data != nil {
			ref.ObjectType, ref.ObjectID = e.GetObjectValue("object"), e.GetObjectValue("id")
		}
		out = append(out, ref)
	}
	return out, nil
}

// FetchObject returns the current JSON of an invoice, charge or dispute.
func (s *Stripe) FetchObject(ctx context.Context, account, objectType, objectID string) (json.RawMessage, error) {
	sc, err := s.client(account)
	if err != nil {
		return nil, err
	}
	var res *stripe.APIResource
	switch objectType {
	case "invoice":
		v, err := sc.V1Invoices.Retrieve(ctx, objectID, nil)
		if err != nil {
			return nil, err
		}
		res = &v.APIResource
	case "charge":
		v, err := sc.V1Charges.Retrieve(ctx, objectID, nil)
		if err != nil {
			return nil, err
		}
		res = &v.APIResource
	case "dispute":
		v, err := sc.V1Disputes.Retrieve(ctx, objectID, nil)
		if err != nil {
			return nil, err
		}
		res = &v.APIResource
	default:
		return nil, fmt.Errorf("unsupported stripe object type %q", objectType)
	}
	return json.RawMessage(res.LastResponse.RawJSON), nil
}
