package testutil

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stripe/stripe-go/v87"
	"github.com/stripe/stripe-go/v87/webhook"

	"github.com/jenslaufer/affiliate/backend/internal/store"
)

// WebhookSecret is the webhook signing secret of every Stripe account of the test server.
const WebhookSecret = "whsec_test_secret"

// StripeEvent loads backend/testdata/stripe/<fixture>.json, sets api_version to
// stripe.APIVersion and a fresh event id, and applies mutate (may be nil) to data.object.
func StripeEvent(t *testing.T, fixture string, mutate func(obj map[string]any)) []byte {
	t.Helper()
	_, file, _, _ := runtime.Caller(0)
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(file), "..", "..", "testdata", "stripe", fixture+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var ev map[string]any
	if err := json.Unmarshal(raw, &ev); err != nil {
		t.Fatalf("fixture %s: %v", fixture, err)
	}
	ev["api_version"] = stripe.APIVersion
	ev["id"] = "evt_" + store.NewID()
	if mutate != nil {
		mutate(ev["data"].(map[string]any)["object"].(map[string]any))
	}
	out, err := json.Marshal(ev)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// PostWebhook posts body to the account's webhook endpoint, signed with secret.
// The response is validated against the spec.
func PostWebhook(ts *TS, account, secret string, body []byte) *http.Response {
	ts.t.Helper()
	signed := webhook.GenerateTestSignedPayload(&webhook.UnsignedPayload{Payload: body, Secret: secret})
	return ts.DoH(http.MethodPost, "/v1/webhooks/stripe/"+account, "", map[string]string{"Stripe-Signature": signed.Header}, body)
}
