package stripex

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sync"
	"time"
)

// Fake is an in-memory Gateway for tests. Fill the maps before use; Err makes every
// method fail. Every call is recorded in Calls as e.g. "SetPromotionCodeActive(acme, promo_1, false)".
// Read Calls through CallLog while a server may still be running.
type Fake struct {
	mu sync.Mutex

	Invoices     map[string]InvoiceDetails  // by invoice ID
	Fingerprints map[string][]string        // by email
	Promos       map[string]bool            // promotion code ID → active
	Events       map[string][]EventRef      // by account
	Objects      map[string]json.RawMessage // by object ID
	// Taken holds codes that already exist in Stripe; creating one returns ErrCodeTaken.
	Taken []string
	Err   error
	Calls []string

	promoSeq int
}

var _ Gateway = (*Fake)(nil)

func (f *Fake) record(format string, args ...any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Calls = append(f.Calls, fmt.Sprintf(format, args...))
	return f.Err
}

// SetErr sets Err while a server may be running.
func (f *Fake) SetErr(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Err = err
}

// SetInvoice stores the details of an invoice while a server may be running.
func (f *Fake) SetInvoice(invoiceID string, d InvoiceDetails) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Invoices == nil {
		f.Invoices = map[string]InvoiceDetails{}
	}
	f.Invoices[invoiceID] = d
}

// SetObject stores the current JSON of an object while a server may be running.
func (f *Fake) SetObject(objectID string, raw json.RawMessage) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Objects == nil {
		f.Objects = map[string]json.RawMessage{}
	}
	f.Objects[objectID] = raw
}

// CallLog returns a copy of Calls.
func (f *Fake) CallLog() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.Calls)
}

func (f *Fake) InvoiceDetails(_ context.Context, account, invoiceID string) (InvoiceDetails, error) {
	if err := f.record("InvoiceDetails(%s, %s)", account, invoiceID); err != nil {
		return InvoiceDetails{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	d, ok := f.Invoices[invoiceID]
	if !ok {
		return InvoiceDetails{}, fmt.Errorf("fake: no invoice %s", invoiceID)
	}
	return d, nil
}

func (f *Fake) CardFingerprintsForEmail(_ context.Context, account, email string) ([]string, error) {
	if err := f.record("CardFingerprintsForEmail(%s)", account); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.Fingerprints[email]), nil
}

func (f *Fake) CreatePromotionCode(_ context.Context, account, couponID, code, partnerRef string) (string, error) {
	if err := f.record("CreatePromotionCode(%s, %s, %s, %s)", account, couponID, code, partnerRef); err != nil {
		return "", err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if slices.Contains(f.Taken, code) {
		return "", ErrCodeTaken
	}
	if f.Promos == nil {
		f.Promos = map[string]bool{}
	}
	f.promoSeq++
	id := fmt.Sprintf("promo_%d", f.promoSeq)
	f.Promos[id] = true
	return id, nil
}

func (f *Fake) SetPromotionCodeActive(_ context.Context, account, promoID string, active bool) error {
	if err := f.record("SetPromotionCodeActive(%s, %s, %t)", account, promoID, active); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Promos == nil {
		f.Promos = map[string]bool{}
	}
	f.Promos[promoID] = active
	return nil
}

func (f *Fake) ListEvents(_ context.Context, account string, since time.Time, types []string) ([]EventRef, error) {
	if err := f.record("ListEvents(%s)", account); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []EventRef
	for _, e := range f.Events[account] {
		if !e.Created.Before(since) && (len(types) == 0 || slices.Contains(types, e.Type)) {
			out = append(out, e)
		}
	}
	return out, nil
}

func (f *Fake) FetchObject(_ context.Context, account, objectType, objectID string) (json.RawMessage, error) {
	if err := f.record("FetchObject(%s, %s, %s)", account, objectType, objectID); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	raw, ok := f.Objects[objectID]
	if !ok {
		return nil, fmt.Errorf("fake: no %s %s", objectType, objectID)
	}
	return raw, nil
}
