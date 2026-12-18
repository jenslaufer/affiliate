package webhook

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"

	"github.com/stripe/stripe-go/v87"
	stripewebhook "github.com/stripe/stripe-go/v87/webhook"

	"github.com/jenslaufer/affiliate/backend/internal/api"
)

// maxBody caps the event size; Stripe events are far smaller.
const maxBody = 1 << 20

var signatureErrs = []error{stripewebhook.ErrInvalidHeader, stripewebhook.ErrNoValidSignature,
	stripewebhook.ErrNotSigned, stripewebhook.ErrTooOld, stripewebhook.ErrEmptySecret}

// Handler serves POST /v1/webhooks/stripe/{account}. secrets maps account names to
// their webhook signing secrets. It logs event IDs, never bodies or secrets.
func Handler(p *Processor, secrets map[string]string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		account := r.PathValue("account")
		secret, ok := secrets[account]
		if !ok {
			writeProblem(w, http.StatusNotFound, "unknown_account")
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
		if err != nil {
			writeProblem(w, http.StatusBadRequest, "invalid_payload")
			return
		}
		// The version check below is exact, stricter than stripe-go's same-release-train check.
		se, err := stripewebhook.ConstructEventWithOptions(body, r.Header.Get("Stripe-Signature"), secret,
			stripewebhook.ConstructEventOptions{IgnoreAPIVersionMismatch: true})
		switch {
		case isSignatureErr(err):
			writeProblem(w, http.StatusBadRequest, "invalid_signature")
			return
		case err != nil || se.ID == "" || se.Data == nil:
			writeProblem(w, http.StatusBadRequest, "invalid_payload")
			return
		case se.APIVersion != stripe.APIVersion:
			slog.Warn("webhook api version mismatch", "account", account, "event", se.ID, "api_version", se.APIVersion)
			writeProblem(w, http.StatusBadRequest, "api_version_mismatch")
			return
		}
		ev := Event{ID: se.ID, Type: string(se.Type), Object: se.Data.Raw}
		if err := p.Process(r.Context(), account, ev); err != nil {
			slog.Error("webhook failed", "account", account, "event", ev.ID, "type", ev.Type, "err", err)
			writeProblem(w, http.StatusInternalServerError, "internal")
			return
		}
		slog.Info("webhook processed", "account", account, "event", ev.ID, "type", ev.Type)
		w.WriteHeader(http.StatusOK)
	})
}

func isSignatureErr(err error) bool {
	for _, e := range signatureErrs {
		if errors.Is(err, e) {
			return true
		}
	}
	return false
}

func writeProblem(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(api.Problem{Type: "about:blank", Title: http.StatusText(status), Status: status, Code: code})
}
