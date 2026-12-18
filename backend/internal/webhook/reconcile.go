package webhook

import (
	"context"
	"fmt"
	"sort"
	"time"
)

// stripeEventRetention is how far back Stripe keeps events for listing.
const stripeEventRetention = 30 * 24 * time.Hour

// reconcileTypes maps each event type Reconcile replays to the type of its object.
var reconcileTypes = map[string]string{
	"invoice.paid":           "invoice",
	"charge.refunded":        "charge",
	"charge.dispute.created": "dispute",
	"charge.dispute.updated": "dispute",
	"charge.dispute.closed":  "dispute",
}

// ReconcileResult counts listed events (Seen), newly applied ones (Processed) and ones
// already in processed_events (Skipped).
type ReconcileResult struct{ Seen, Processed, Skipped int }

// Reconcile replays the events of account since `since` that webhooks may have missed,
// for example after an outage longer than Stripe's webhook retries. Events listed through
// the API render in the account's default API version, so only their ID, type and object ID
// count: the object is fetched fresh in the pinned version and goes through Process. State-based
// rules and processed_events make a rerun safe. The first error stops the run.
func Reconcile(ctx context.Context, p *Processor, account string, since time.Time) (ReconcileResult, error) {
	var res ReconcileResult
	now := p.Now()
	if since.Before(now.Add(-stripeEventRetention)) {
		return res, fmt.Errorf("since %s is older than Stripe's 30-day event retention", since.Format(time.DateOnly))
	}
	if since.After(now) {
		return res, fmt.Errorf("since %s is in the future", since.Format(time.RFC3339))
	}
	types := make([]string, 0, len(reconcileTypes))
	for typ := range reconcileTypes {
		types = append(types, typ)
	}
	sort.Strings(types)
	events, err := p.Stripe.ListEvents(ctx, account, since, types)
	if err != nil {
		return res, fmt.Errorf("list events: %w", err)
	}
	sort.SliceStable(events, func(i, j int) bool { return events[i].Created.Before(events[j].Created) })
	res.Seen = len(events)
	for _, ref := range events {
		objType, ok := reconcileTypes[ref.Type]
		if !ok {
			return res, fmt.Errorf("event %s: unexpected type %s", ref.ID, ref.Type)
		}
		done, err := p.processed(ctx, account, ref.ID)
		if err != nil {
			return res, fmt.Errorf("event %s: %w", ref.ID, err)
		}
		if done {
			res.Skipped++
			continue
		}
		obj, err := p.Stripe.FetchObject(ctx, account, objType, ref.ObjectID)
		if err != nil {
			return res, fmt.Errorf("event %s: fetch %s %s: %w", ref.ID, objType, ref.ObjectID, err)
		}
		if err := p.Process(ctx, account, Event{ID: ref.ID, Type: ref.Type, Object: obj}); err != nil {
			return res, fmt.Errorf("event %s: %w", ref.ID, err)
		}
		res.Processed++
	}
	return res, nil
}
