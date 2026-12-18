# Integrating a product

How a product team connects its site and Stripe checkout to the affiliate service.
Service base URL: `https://affiliate.example.com`.

Payments never depend on this service. If it is down, checkout works and Stripe retries the webhooks.

## 1. Register the product

An admin creates the product in the service (`POST /v1/admin/products`): slug, issuer, Stripe account name, `app_key`, allowed origins for the snippet, `cookie_days`, `hold_days`. `app_key` must equal `metadata.app` in your checkout (step 3). Only one active product per Stripe account may hold an `app_key` (409 `app_key_taken`); to replace a product, deactivate the old one first. Invoices resolve to active products only. Add a commission rule and a Stripe coupon for the partner codes.

## 2. Embed the snippet

Add to every landing page:

```html
<script src="https://affiliate.example.com/s.js" data-product="myapp" defer></script>
```

| Attribute | Meaning |
|---|---|
| `data-product` | Product slug. Required. |
| `data-consent` | `required` (default): the snippet does nothing until the site calls `window.affiliate.consent()`. `none`: it tracks at once. Use `none` only with legal sign-off. |
| `data-cookie-domain` | Cookie domain, e.g. `example.com`, to share the cookie with a subdomain such as `app.example.com`. Default: the current host. |

With consent `required`, call `window.affiliate.consent()` when the visitor accepts your consent banner. A visitor who arrives via `?via=<partner ref>` is then recorded as a click, and the snippet sets the first-party cookie `aff_ref=<ref>.<click_id>` (`SameSite=Lax`, lifetime = the product's `cookie_days`). The last click wins. `window.affiliate.ref()` returns the cookie value or `null`.

The snippet sets two first-party cookies: `aff_ref` (partner and click, `cookie_days`) and `aff_vid` (random visitor id, 365 days). Both are written only after consent (or with `data-consent="none"`). List both in your cookie policy.

The service keeps a click's visitor id, path and referrer for 13 months (`store.ClickRetention`), then deletes the click. A click that bound a customer keeps partner, product and time as proof of the attribution. State this period in your privacy policy.

Partner codes need no cookie and no consent.

## 3. Pass the reference into Stripe Checkout

Read the cookie `aff_ref` on your server (it is first-party, so the browser sends it). Pass the raw value on. The service validates it.

Stripe copies metadata onto invoices only from the places below. Set all of them, so every invoice carries the reference.

### `mode=subscription`

```python
session = stripe.checkout.Session.create(
    mode="subscription",
    allow_promotion_codes=True,           # partner codes
    metadata={"app": APP, "aff_ref": aff_ref},
    subscription_data={"metadata": {"app": APP, "aff_ref": aff_ref}},
    ...
)
```

Invoices carry `subscription_data.metadata` in `invoice.parent.subscription_details.metadata`. Do not pass `invoice_creation` in subscription mode: Stripe rejects it.

### `mode=payment`

```python
session = stripe.checkout.Session.create(
    mode="payment",
    allow_promotion_codes=True,
    metadata={"app": APP, "aff_ref": aff_ref},
    invoice_creation={
        "enabled": True,
        "invoice_data": {"metadata": {"app": APP, "aff_ref": aff_ref}},
    },
    ...
)
```

Without `invoice_creation` there is no invoice, so the service books no commission.

Omit `aff_ref` when the cookie is absent. `metadata.app` is always required: events without it are ignored (other apps share the Stripe account).

### Invoices created by hand

Some sales have no checkout: the customer asks via a form, the seller sends a Stripe invoice. There is no click, so `aff_ref` cannot apply. Name the partner instead, by the ref the customer gave:

| Invoice metadata | Value |
|---|---|
| `app` | the product's `app_key` |
| `aff_partner` | the partner's ref, e.g. `anna-schmidt` |

`aff_partner` binds the customer to that partner on the first paid invoice, ahead of a promotion code or an `aff_ref`, and the referral shows source `code`. Case and surrounding spaces are ignored. The partner must be active and in the product's program; otherwise the invoice records an `unknown_ref` or `partner_not_active` miss, and a partner promotion code or `aff_ref` on the same invoice can still bind the customer. Only the seller writes invoice metadata, so this signal needs no click.

## 4. Trial flow

Many products convert after a trial, days after the click, and the first invoice is 0 EUR. A 0 EUR invoice neither binds a customer nor starts the commission cap.

1. Read `aff_ref` at sign-up and store it on the user.
2. At checkout, pass the stored value as in step 3 (not the current cookie).

The cookie window (`cookie_days`) is checked against the invoice date, so keep trial length plus checkout delay inside it, or set a longer `cookie_days`.

## 5. Create the webhook endpoint

One endpoint per Stripe account name configured in the service:

`https://affiliate.example.com/v1/webhooks/stripe/<account>`

The endpoint's API version must equal the version pinned in the service (`stripe.APIVersion` of the vendored stripe-go, currently `2026-11-18.endive`). Events with another version get 400 `api_version_mismatch`. Create the endpoint with an explicit `api_version`. The account default does not matter.

```sh
curl https://api.stripe.com/v1/webhook_endpoints -H "Authorization: Bearer $STRIPE_SECRET_KEY" \
  -d url="https://affiliate.example.com/v1/webhooks/stripe/myaccount" \
  -d api_version="2026-11-18.endive" \
  -d "enabled_events[]=invoice.paid" \
  -d "enabled_events[]=charge.refunded" \
  -d "enabled_events[]=charge.dispute.created" \
  -d "enabled_events[]=charge.dispute.updated" \
  -d "enabled_events[]=charge.dispute.closed"
```

The response holds the signing secret (`whsec_...`). Put it in the service env as `STRIPE_<NAME>_WEBHOOK_SECRET`. Create a restricted API key for `STRIPE_<NAME>_API_KEY` with exactly these permissions (derived from `backend/internal/stripex/stripe.go`):

| Resource | Access | Used by |
|---|---|---|
| Invoices | read | `InvoiceDetails` (retrieve with expands), `FetchObject` for reconcile |
| Charges | read | `InvoiceDetails` (card fingerprint, charge lookup, refunded amount), `FetchObject` |
| Disputes | read | `FetchObject`: webhook dispute events (current dispute state) and reconcile; `InvoiceDetails` lists a disputed charge's disputes |
| Customers | read | `CardFingerprintsForEmail` (customer search, self-referral check) |
| PaymentMethods | read | `CardFingerprintsForEmail` (list a customer's cards) |
| Promotion codes | write | `CreatePromotionCode`, `SetPromotionCodeActive`; read (included) for the `discounts.promotion_code` expand in `InvoiceDetails` (partner metadata → `unknown_code` miss) |
| Events | read | `ListEvents` for `affiliate reconcile` |
| PaymentIntents | read | Required. `InvoiceDetails` expands `payments.data.payment.payment_intent` to reach the charge (`latest_charge`); expanding the charge directly would exceed Stripe's 4-level expand limit. Verified in test mode 2026-11-24. |

If the endpoint was down longer than Stripe's 3-day retry window, replay the events with `affiliate reconcile --account <name> --from YYYY-MM-DD` (at most 30 days back; see README "Reconcile").

The service never calls coupons directly: it only passes the coupon ID when it creates a promotion code.

## 6. Partner codes

An admin creates codes with `POST /v1/admin/partners/{id}/codes`. The service creates the Stripe promotion code on the product's coupon (first-time customers only, `metadata.partner = <ref>`). Your checkout needs `allow_promotion_codes: True` for customers to enter it.

## 7. Link "Partner werden" to the product's partner page

Every active product has a public partner page at `https://affiliate.example.com/p/<slug>`, e.g. `https://affiliate.example.com/p/myapp`. Link your site's "Partner werden" to it. The page shows the product's logo, headline, selling points and the commission rule in force now; its button signs the visitor in and opens the application. There is one partner program: the partner applies once and gets links and codes for every product.

An admin sets the branding in the product form, section "Partnerseite" (`partner_headline` up to 120 characters, up to 5 `partner_pitch` points of 160 characters, `logo_url` over https, `brand_color` as `#RRGGBB`). Host the logo on your own site over https.

## Deployment behind Caddy

The click endpoint rate-limits per client IP (60 clicks per minute). Behind Caddy every request arrives from Caddy's container IP, so the service must know which peers may report the client IP in `X-Forwarded-For`. Set `TRUSTED_PROXIES` in the server's `.env` to the subnet of the `deploy_default` network that Caddy and `affiliate-api` share:

```sh
docker network inspect deploy_default -f '{{(index .IPAM.Config 0).Subnet}}'
# e.g. 172.18.0.0/16  ->  TRUSTED_PROXIES=172.18.0.0/16
```

`docker-compose.prod.yml` passes the value through; it hardcodes no subnet. When `TRUSTED_PROXIES` is empty, `serve` logs a warning at startup and all clicks share one limit.

Only a single proxy hop is supported: the service takes the last `X-Forwarded-For` entry, the address Caddy saw. A CDN or second proxy in front of Caddy would make that the CDN's address.
