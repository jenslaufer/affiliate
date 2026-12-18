// Package stripex is the service's narrow view of the Stripe API, one client per account.
// Handlers depend on Gateway; tests use Fake and never call Stripe.
package stripex

import (
	"context"
	"encoding/json"
	"errors"
	"time"
)

// ErrCodeTaken is returned by CreatePromotionCode when the Stripe account already has the code.
var ErrCodeTaken = errors.New("stripe: promotion code already exists")

// Gateway is every Stripe call the service makes. account names a configured Stripe account.
type Gateway interface {
	InvoiceDetails(ctx context.Context, account, invoiceID string) (InvoiceDetails, error)
	CardFingerprintsForEmail(ctx context.Context, account, email string) ([]string, error)
	CreatePromotionCode(ctx context.Context, account, couponID, code, partnerRef string) (string, error)
	SetPromotionCodeActive(ctx context.Context, account, promoID string, active bool) error
	ListEvents(ctx context.Context, account string, since time.Time, types []string) ([]EventRef, error)
	FetchObject(ctx context.Context, account, objectType, objectID string) (json.RawMessage, error)
}

// InvoiceDetails is what attribution needs from an invoice. CardFingerprint is empty
// for non-card payments such as SEPA. ChargeAmount, AmountRefunded and Disputes are the
// charge's state at fetch time: a refund or dispute processed before the commission was
// booked is reversed from them.
type InvoiceDetails struct {
	PromotionCodeIDs []string
	// PartnerPromoIDs are the promotion codes among PromotionCodeIDs whose Stripe metadata names a partner.
	PartnerPromoIDs                            []string
	PaymentIntentID, ChargeID, CardFingerprint string
	ChargeAmount, AmountRefunded               int64
	Disputes                                   []Dispute
}

// Dispute is a dispute of the invoice's charge and its current status.
type Dispute struct{ ID, Status string }

// EventRef identifies a Stripe event and the object it is about.
type EventRef struct {
	ID, Type, ObjectType, ObjectID string
	Created                        time.Time
}
