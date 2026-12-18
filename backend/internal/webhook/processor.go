// Package webhook verifies Stripe webhook events and applies each in one transaction.
package webhook

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jenslaufer/affiliate/backend/internal/store"
	"github.com/jenslaufer/affiliate/backend/internal/stripex"
)

// Event is a verified Stripe event; Object is its raw data.object.
type Event struct {
	ID, Type string
	Object   json.RawMessage
}

// Processor applies verified events to the ledger.
type Processor struct {
	DB     *sql.DB
	Stripe stripex.Gateway
	Now    func() time.Time
}

// Process applies ev of account in one immediate transaction. An event already in
// processed_events is a no-op, so Stripe retries and reconcile runs are harmless.
// Any error rolls everything back, including the processed_events row.
//
// Reads and Stripe calls happen before the transaction (prepare): BEGIN IMMEDIATE holds
// the write lock, and a slow Stripe call must not block clicks and other webhooks.
func (p *Processor) Process(ctx context.Context, account string, ev Event) error {
	apply, err := p.prepare(ctx, account, ev)
	if err != nil {
		return err
	}
	return store.InTx(ctx, p.DB, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `INSERT INTO processed_events (account, event_id, type, processed_at)
			VALUES (?, ?, ?, ?) ON CONFLICT DO NOTHING`, account, ev.ID, ev.Type, store.FormatTime(p.Now()))
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n == 0 {
			slog.Info("webhook duplicate", "account", account, "event", ev.ID, "type", ev.Type)
			return nil
		}
		if apply == nil {
			return nil
		}
		return apply(tx)
	})
}

// prepare does the read-only and Stripe work of ev and returns what to apply inside the
// write transaction, or nil when the event changes nothing beyond processed_events.
// What it read may be stale by then; apply re-checks state in the transaction.
func (p *Processor) prepare(ctx context.Context, account string, ev Event) (func(*sql.Tx) error, error) {
	if done, err := p.processed(ctx, account, ev.ID); err != nil || done {
		return nil, err
	}
	switch ev.Type {
	case "invoice.paid":
		return p.prepareInvoicePaid(ctx, account, ev)
	case "charge.refunded":
		var ch charge
		if err := json.Unmarshal(ev.Object, &ch); err != nil {
			return nil, fmt.Errorf("parse charge: %w", err)
		}
		return func(tx *sql.Tx) error { return p.applyChargeRefunded(ctx, tx, account, ev.ID, ch) }, nil
	case "charge.dispute.created", "charge.dispute.updated", "charge.dispute.closed":
		return p.prepareDispute(ctx, account, ev)
	}
	return nil, nil
}

// processed reports whether event eventID of account is in processed_events.
func (p *Processor) processed(ctx context.Context, account, eventID string) (bool, error) {
	var n int
	err := p.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM processed_events WHERE account = ? AND event_id = ?`,
		account, eventID).Scan(&n)
	return n > 0, err
}

// resolveProduct finds the active product of account an invoice belongs to: by the app
// key in invoice.metadata, then in parent.subscription_details.metadata, then by each
// line's price ID. Only active products count. nil means none (another app on the same
// account, or an inactive product).
func (p *Processor) resolveProduct(ctx context.Context, q store.Q, account string, inv invoice) (*store.Product, error) {
	var lookups []func() (store.Product, error)
	for _, app := range []string{inv.Metadata["app"], inv.Parent.SubscriptionDetails.Metadata["app"]} {
		if app != "" {
			lookups = append(lookups, func() (store.Product, error) { return store.ProductByAppKey(ctx, q, account, app) })
		}
	}
	for _, l := range inv.Lines.Data {
		if price := l.Pricing.PriceDetails.Price; price != "" {
			lookups = append(lookups, func() (store.Product, error) { return store.ProductByPriceID(ctx, q, account, price) })
		}
	}
	for _, lookup := range lookups {
		prod, err := lookup()
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		return &prod, nil
	}
	return nil, nil
}
