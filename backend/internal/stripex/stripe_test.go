package stripex

import (
	"errors"
	"testing"

	"github.com/stripe/stripe-go/v87"
)

func TestIsCodeTaken(t *testing.T) {
	for _, c := range []struct {
		err  error
		want bool
	}{
		{&stripe.Error{HTTPStatusCode: 400, Code: stripe.ErrorCodeResourceAlreadyExists}, true},
		{&stripe.Error{HTTPStatusCode: 400, Param: "code", Msg: "An active promotion code with `code: X` already exists."}, true},
		// Live shape (test mode, 2026-11-24): no code, no param, only the message.
		{&stripe.Error{HTTPStatusCode: 400, Type: stripe.ErrorTypeInvalidRequest, Msg: "An active promotion code with `code: X` already exists."}, true},
		{&stripe.Error{HTTPStatusCode: 400, Type: stripe.ErrorTypeInvalidRequest, Msg: "No such coupon: 'x'"}, false},
		{&stripe.Error{HTTPStatusCode: 400, Param: "promotion[coupon]"}, false},
		{&stripe.Error{HTTPStatusCode: 400, Type: stripe.ErrorTypeInvalidRequest, Msg: "Customer already exists."}, false},
		{&stripe.Error{HTTPStatusCode: 400, Msg: "An active promotion code with `code: X` already exists."}, false},
		{&stripe.Error{HTTPStatusCode: 500, Type: stripe.ErrorTypeInvalidRequest, Msg: "An active promotion code with `code: X` already exists."}, false},
		{&stripe.Error{HTTPStatusCode: 500, Code: stripe.ErrorCodeResourceAlreadyExists}, false},
		{errors.New("connection reset"), false},
		{nil, false},
	} {
		if got := isCodeTaken(c.err); got != c.want {
			t.Errorf("isCodeTaken(%v) = %t, want %t", c.err, got, c.want)
		}
	}
}

func TestPaidChargeMissingPaymentsIsError(t *testing.T) {
	var d InvoiceDetails
	if _, err := paidCharge(&stripe.Invoice{ID: "in_1"}, &d); err == nil {
		t.Fatal("no error for an invoice without payments, want one: the expand did not include them")
	}
}

func TestPaidChargeFromPayments(t *testing.T) {
	inv := &stripe.Invoice{ID: "in_1", Payments: &stripe.InvoicePaymentList{Data: []*stripe.InvoicePayment{
		{Status: "open", Payment: &stripe.InvoicePaymentPayment{Type: stripe.InvoicePaymentPaymentTypeCharge, Charge: &stripe.Charge{ID: "ch_open"}}},
		{Status: "paid", Payment: &stripe.InvoicePaymentPayment{Type: stripe.InvoicePaymentPaymentTypePaymentIntent,
			PaymentIntent: &stripe.PaymentIntent{ID: "pi_1", LatestCharge: &stripe.Charge{ID: "ch_1"}}}},
	}}}
	var d InvoiceDetails
	ch, err := paidCharge(inv, &d)
	if err != nil || ch == nil || ch.ID != "ch_1" || d.PaymentIntentID != "pi_1" {
		t.Fatalf("charge %+v, details %+v, err %v; want ch_1 via pi_1", ch, d, err)
	}
	var empty InvoiceDetails
	if ch, err := paidCharge(&stripe.Invoice{Payments: &stripe.InvoicePaymentList{}}, &empty); ch != nil || err != nil {
		t.Fatalf("no payments: charge %+v, err %v; want nil, nil", ch, err)
	}
}

// stripe-go logs every API error to stderr itself; the service logs errors through slog.
func TestNewSilencesStripeLogger(t *testing.T) {
	prev := stripe.DefaultLeveledLogger
	t.Cleanup(func() { stripe.DefaultLeveledLogger = prev })
	New(nil)
	l, ok := stripe.DefaultLeveledLogger.(*stripe.LeveledLogger)
	if !ok || l.Level != stripe.LevelNull {
		t.Fatalf("stripe logger %#v, want level null", stripe.DefaultLeveledLogger)
	}
}
