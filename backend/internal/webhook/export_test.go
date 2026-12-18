package webhook

import (
	"context"
	"encoding/json"
)

// ResolveInvoiceProduct exposes resolveProduct to the tests: the product ID an invoice
// object resolves to on account, or "" when none.
func (p *Processor) ResolveInvoiceProduct(ctx context.Context, account string, obj json.RawMessage) (string, error) {
	var inv invoice
	if err := json.Unmarshal(obj, &inv); err != nil {
		return "", err
	}
	prod, err := p.resolveProduct(ctx, p.DB, account, inv)
	if prod == nil {
		return "", err
	}
	return prod.ID, err
}
