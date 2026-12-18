package webhook

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/jenslaufer/affiliate/backend/internal/attribution"
	"github.com/jenslaufer/affiliate/backend/internal/commission"
	"github.com/jenslaufer/affiliate/backend/internal/money"
	"github.com/jenslaufer/affiliate/backend/internal/selfref"
	"github.com/jenslaufer/affiliate/backend/internal/store"
	"github.com/jenslaufer/affiliate/backend/internal/stripex"
)

// paidInvoice is an invoice.paid event with everything fetched before the transaction.
type paidInvoice struct {
	account, eventID string
	inv              invoice
	prod             store.Product
	details          stripex.InvoiceDetails
	paidAt           time.Time
	// partnerFingerprints are the card fingerprints of Stripe customers with the email of
	// fpPartner, the partner the pre-transaction attribution decided on. Both are empty when
	// no lookup was needed.
	partnerFingerprints []string
	fpPartner           string
}

// base is the commission base: total after discounts, excluding tax.
func (pi paidInvoice) base() money.Money {
	return money.Money{Amount: pi.inv.TotalExcludingTax, Currency: strings.ToLower(pi.inv.Currency)}
}

// prepareInvoicePaid resolves the product and fetches the invoice details from Stripe.
// Zero invoices (trials) neither bind nor book, and a customer who first paid without
// attribution never earns commission, so neither needs Stripe.
func (p *Processor) prepareInvoicePaid(ctx context.Context, account string, ev Event) (func(*sql.Tx) error, error) {
	var inv invoice
	if err := json.Unmarshal(ev.Object, &inv); err != nil {
		return nil, fmt.Errorf("parse invoice: %w", err)
	}
	prod, err := p.resolveProduct(ctx, p.DB, account, inv)
	if err != nil || prod == nil || inv.AmountPaid <= 0 || inv.Customer == "" {
		return nil, err
	}
	ref, err := store.ReferralFor(ctx, p.DB, account, inv.Customer, prod.ID)
	if err != nil || (ref != nil && ref.PartnerID == "") {
		return nil, err
	}
	det, err := p.Stripe.InvoiceDetails(ctx, account, inv.ID)
	if err != nil {
		return nil, fmt.Errorf("invoice details %s: %w", inv.ID, err)
	}
	pi := paidInvoice{account: account, eventID: ev.ID, inv: inv, prod: *prod, details: det, paidAt: paidAt(inv)}
	if ref == nil {
		if err := p.lookupFingerprints(ctx, &pi); err != nil {
			return nil, err
		}
	}
	return func(tx *sql.Tx) error { return p.applyInvoicePaid(ctx, tx, pi) }, nil
}

// lookupFingerprints fetches the partner's card fingerprints from Stripe, outside the write
// transaction, when this invoice will bind to a partner and could be a self-referral by
// card. The transaction decides again; if it picks another partner, only the email counts.
func (p *Processor) lookupFingerprints(ctx context.Context, pi *paidInvoice) error {
	if pi.details.CardFingerprint == "" {
		return nil
	}
	in, err := attributionInput(ctx, p.DB, *pi)
	if err != nil {
		return err
	}
	partnerID := attribution.Decide(in).PartnerID
	if partnerID == "" {
		return nil
	}
	partner, err := store.PartnerByID(ctx, p.DB, partnerID)
	if err != nil {
		return err
	}
	if selfref.Match(partner.Email, pi.inv.CustomerEmail, nil, "") {
		return nil
	}
	fps, err := p.Stripe.CardFingerprintsForEmail(ctx, pi.account, partner.Email)
	if err != nil {
		return fmt.Errorf("card fingerprints for partner %s: %w", partnerID, err)
	}
	pi.partnerFingerprints, pi.fpPartner = fps, partnerID
	return nil
}

func paidAt(inv invoice) time.Time {
	if inv.StatusTransitions.PaidAt > 0 {
		return time.Unix(inv.StatusTransitions.PaidAt, 0).UTC()
	}
	return time.Unix(inv.Created, 0).UTC()
}

// applyInvoicePaid binds the customer on its first paid invoice and books the commission.
func (p *Processor) applyInvoicePaid(ctx context.Context, tx *sql.Tx, pi paidInvoice) error {
	booked, err := store.CommissionBooked(ctx, tx, pi.inv.ID)
	if err != nil || booked {
		return err
	}
	ref, err := store.ReferralFor(ctx, tx, pi.account, pi.inv.Customer, pi.prod.ID)
	if err != nil {
		return err
	}
	if ref == nil {
		if ref, err = p.bind(ctx, tx, pi); err != nil {
			return err
		}
	}
	return p.book(ctx, tx, pi, *ref)
}

// bind stores the referral of the invoice's customer: bound to the decided partner with
// the rule in force at paid_at, or unattributed. A failed signal is recorded as a miss.
func (p *Processor) bind(ctx context.Context, tx *sql.Tx, pi paidInvoice) (*store.Referral, error) {
	in, err := attributionInput(ctx, tx, pi)
	if err != nil {
		return nil, err
	}
	d := attribution.Decide(in)
	ref := store.Referral{PartnerID: d.PartnerID, ProductID: pi.prod.ID, Account: pi.account, Customer: pi.inv.Customer,
		Source: d.Source, ClickID: d.ClickID, BindingInvoiceID: pi.inv.ID, BoundAt: pi.paidAt}
	if d.PartnerID != "" {
		override, err := store.PartnerRate(ctx, tx, d.PartnerID, pi.prod.ID)
		if err != nil {
			return nil, err
		}
		rules, err := store.RulesForProduct(ctx, tx, pi.prod.ID)
		if err != nil {
			return nil, err
		}
		if r, ok := commission.Pick(override, rules, pi.paidAt); ok {
			ref.Rule = &r
		}
		if ref.Blocked, err = p.isSelfReferral(ctx, tx, pi, d.PartnerID); err != nil {
			return nil, err
		}
		if ref.Blocked {
			ref.BlockedReason = "self_referral"
		}
	}
	if err := store.InsertReferral(ctx, tx, &ref); err != nil {
		return nil, err
	}
	if d.Miss != "" {
		if err := p.miss(ctx, tx, pi, d.Miss); err != nil {
			return nil, err
		}
	}
	slog.Info("referral stored", "referral", ref.ID, "partner", ref.PartnerID, "source", ref.Source,
		"invoice", pi.inv.ID, "miss", d.Miss)
	if d.PartnerID != "" && ref.Rule == nil {
		slog.Warn("referral bound without commission rule", "referral", ref.ID, "product", pi.prod.ID)
	}
	return &ref, nil
}

// attributionInput looks up the partners and click behind the invoice's signals.
// A promotion code not in partner_codes is an ordinary discount, not a signal, unless
// its Stripe metadata names a partner: then it is an unknown code.
func attributionInput(ctx context.Context, tx store.Q, pi paidInvoice) (attribution.Input, error) {
	in := attribution.Input{ProductID: pi.prod.ID, CookieDays: pi.prod.CookieDays,
		InvoiceCreated: time.Unix(pi.inv.Created, 0).UTC(), AffRef: pi.inv.Metadata["aff_ref"]}
	if in.AffRef == "" {
		in.AffRef = pi.inv.Parent.SubscriptionDetails.Metadata["aff_ref"]
	}
	// aff_partner names the partner by ref on an invoice the seller created by hand (no
	// checkout, so no click); scoped to the product's program like aff_ref. The seller types
	// it, so case and surrounding spaces are ignored (refs are lowercase).
	if in.NamedRef = strings.ToLower(strings.TrimSpace(pi.inv.Metadata["aff_partner"])); in.NamedRef != "" {
		partner, err := store.PartnerByRef(ctx, tx, pi.prod.ProgramID, in.NamedRef)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return in, err
		}
		if err == nil {
			in.NamedPartner = &attribution.Partner{ID: partner.ID, Status: partner.Status}
		}
	}
	for _, promo := range pi.details.PromotionCodeIDs {
		c, err := store.PartnerCodeByPromoID(ctx, tx, pi.prod.ID, promo)
		if errors.Is(err, store.ErrNotFound) {
			in.UnknownCode = in.UnknownCode || slices.Contains(pi.details.PartnerPromoIDs, promo)
			continue
		}
		if err != nil {
			return in, err
		}
		partner, err := store.PartnerByID(ctx, tx, c.PartnerID)
		if err != nil {
			return in, err
		}
		if partner.ProgramID != pi.prod.ProgramID { // another program's partner: no commission
			in.UnknownCode = true
			continue
		}
		in.CodePartner = &attribution.Partner{ID: partner.ID, Status: partner.Status}
		break
	}
	ref, clickID, ok := attribution.ParseAffRef(in.AffRef)
	if !ok {
		return in, nil
	}
	// Scope the ref to the product's program: a ref of another program's partner does not
	// resolve, so the link yields an unknown_ref miss and no commission crosses programs.
	partner, err := store.PartnerByRef(ctx, tx, pi.prod.ProgramID, ref)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return in, err
	}
	if err == nil {
		in.RefPartner = &attribution.Partner{ID: partner.ID, Status: partner.Status}
	}
	click, err := store.ClickByID(ctx, tx, clickID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return in, err
	}
	if err == nil {
		in.Click = &attribution.Click{ID: click.ID, PartnerID: click.PartnerID, ProductID: click.ProductID, TS: click.TS}
	}
	return in, nil
}

// isSelfReferral reports whether the customer is the partner: same email, or the payment's
// card fingerprint is one of the partner's. Fingerprints were fetched before the
// transaction for fpPartner only.
func (p *Processor) isSelfReferral(ctx context.Context, tx *sql.Tx, pi paidInvoice, partnerID string) (bool, error) {
	partner, err := store.PartnerByID(ctx, tx, partnerID)
	if err != nil {
		return false, err
	}
	var fps []string
	if partnerID == pi.fpPartner {
		fps = pi.partnerFingerprints
	}
	return selfref.Match(partner.Email, pi.inv.CustomerEmail, fps, pi.details.CardFingerprint), nil
}

// book adds the commission of a bound referral, unless the partner is suspended with
// mode all or the snapshot rule does not cover this invoice.
func (p *Processor) book(ctx context.Context, tx *sql.Tx, pi paidInvoice, ref store.Referral) error {
	if ref.PartnerID == "" || ref.Rule == nil {
		return nil
	}
	partner, err := store.PartnerByID(ctx, tx, ref.PartnerID)
	if err != nil {
		return err
	}
	if partner.Status == store.StatusSuspended && partner.SuspendMode == "all" {
		return nil
	}
	if !commission.Eligible(*ref.Rule, ref.BoundAt, pi.paidAt, pi.inv.ID == ref.BindingInvoiceID) {
		return nil
	}
	base := pi.base()
	amount, err := commission.Amount(*ref.Rule, base)
	if errors.Is(err, commission.ErrCurrencyMismatch) {
		slog.Warn("commission currency mismatch", "referral", ref.ID, "invoice", pi.inv.ID, "currency", base.Currency)
		return p.miss(ctx, tx, pi, attribution.MissCurrencyMismatch)
	}
	if err != nil {
		return err
	}
	e := store.Entry{PartnerID: ref.PartnerID, ProductID: pi.prod.ID, IssuerID: pi.prod.IssuerID, ReferralID: ref.ID,
		Kind: store.KindCommission, Amount: amount, BaseAmount: &base.Amount, InvoiceID: pi.inv.ID,
		ChargeID: pi.details.ChargeID, PaymentIntentID: pi.details.PaymentIntentID, StripeEventID: pi.eventID,
		EarnedAt: pi.paidAt, HoldUntil: pi.paidAt.AddDate(0, 0, pi.prod.HoldDays), CreatedAt: p.Now(), Blocked: ref.Blocked}
	if err := store.InsertEntry(ctx, tx, &e); err != nil {
		return err
	}
	slog.Info("commission booked", "entry", e.ID, "partner", e.PartnerID, "invoice", e.InvoiceID, "amount", amount.Amount)
	if e.ChargeID == "" {
		slog.Warn("commission booked without charge: refunds and disputes cannot reverse it", "entry", e.ID,
			"invoice", e.InvoiceID)
	}
	return p.applyChargeState(ctx, tx, pi.account, pi.eventID, pi.details)
}

func (p *Processor) miss(ctx context.Context, tx *sql.Tx, pi paidInvoice, reason string) error {
	return store.InsertMiss(ctx, tx, store.Miss{ProductID: pi.prod.ID, InvoiceID: pi.inv.ID, Reason: reason, Amount: pi.base()}, p.Now())
}
