package webhook

// Parse structs: only the fields the service reads, named after stripe-go v87 (API 2026-11-18.endive).

type invoice struct {
	ID                string            `json:"id"`
	Customer          string            `json:"customer"`
	CustomerEmail     string            `json:"customer_email"`
	Currency          string            `json:"currency"`
	AmountPaid        int64             `json:"amount_paid"`
	TotalExcludingTax int64             `json:"total_excluding_tax"`
	Created           int64             `json:"created"`
	Metadata          map[string]string `json:"metadata"`
	StatusTransitions struct {
		PaidAt int64 `json:"paid_at"`
	} `json:"status_transitions"`
	Parent struct {
		SubscriptionDetails struct {
			Metadata map[string]string `json:"metadata"`
		} `json:"subscription_details"`
	} `json:"parent"`
	Lines struct {
		Data []struct {
			Pricing struct {
				PriceDetails struct {
					Price string `json:"price"`
				} `json:"price_details"`
			} `json:"pricing"`
		} `json:"data"`
	} `json:"lines"`
}

type charge struct {
	ID             string `json:"id"`
	PaymentIntent  string `json:"payment_intent"`
	Amount         int64  `json:"amount"`
	AmountRefunded int64  `json:"amount_refunded"`
}

type dispute struct {
	ID     string `json:"id"`
	Charge string `json:"charge"`
	Status string `json:"status"`
	Amount int64  `json:"amount"`
}
