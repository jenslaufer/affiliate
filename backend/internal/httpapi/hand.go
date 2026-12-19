package httpapi

import (
	"net/http"

	"github.com/jenslaufer/affiliate/backend/internal/api"
	"github.com/jenslaufer/affiliate/backend/internal/snippet"
	"github.com/jenslaufer/affiliate/backend/internal/webhook"
)

// HandRoutes returns the hand-written routes, keyed by ServeMux pattern.
func HandRoutes(d Deps) map[string]http.Handler {
	secrets := make(map[string]string, len(d.StripeAccounts))
	for name, acc := range d.StripeAccounts {
		secrets[name] = acc.WebhookSecret
	}
	return map[string]http.Handler{
		"POST /v1/webhooks/stripe/{account}": webhook.Handler(&webhook.Processor{DB: d.DB, Stripe: d.Stripe, Now: d.Now}, secrets),
		"GET /healthz": http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"status":"ok"}`))
		}),
		"GET /s.js": http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
			w.Header().Set("Cache-Control", "public, max-age=3600")
			_, _ = w.Write(snippet.JS)
		}),
		"GET /llms.txt": http.HandlerFunc(llmsHandler),
		"GET /v1/openapi.yaml": http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/yaml")
			_, _ = w.Write(api.SpecYAML)
		}),
	}
}
