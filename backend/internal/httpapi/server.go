// Package httpapi implements the HTTP API defined in api/openapi.yaml.
package httpapi

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"time"

	"github.com/jenslaufer/affiliate/backend/internal/api"
	"github.com/jenslaufer/affiliate/backend/internal/config"
	"github.com/jenslaufer/affiliate/backend/internal/program"
	"github.com/jenslaufer/affiliate/backend/internal/stripex"
)

// Deps holds the dependencies of the API handlers. Later tasks add fields.
type Deps struct {
	DB  *sql.DB
	Now func() time.Time
	// StripeAccounts are the configured Stripe accounts, keyed by name.
	StripeAccounts map[string]config.StripeAccount
	// TermsVersion is the legacy global terms version; per-program terms come from the program.
	TermsVersion string
	// Programs is the host-to-program registry; admin program changes reload it.
	Programs *program.Registry
	// Stripe calls the Stripe accounts in StripeAccounts.
	Stripe stripex.Gateway
	// TrustedProxies are the networks whose X-Forwarded-For header is believed when rate-limiting clicks.
	TrustedProxies []netip.Prefix
	// PayoutMinimum is the smallest balance, in minor units, that a payout run pays out.
	PayoutMinimum int64
}

// Server implements api.StrictServerInterface.
type Server struct {
	deps   Deps
	limits *ipLimiter
}

var _ api.StrictServerInterface = (*Server)(nil)

// New returns a Server with the given dependencies.
func New(deps Deps) *Server {
	return &Server{deps: deps, limits: newIPLimiter()}
}

// Handler mounts the generated strict handler for s, then the hand routes in extra,
// keyed by ServeMux pattern (e.g. "GET /healthz"). Hand routes serve the spec
// operations excluded from codegen: raw request bodies or non-JSON responses.
func Handler(s *Server, extra map[string]http.Handler) http.Handler {
	mux := http.NewServeMux()
	strict := api.NewStrictHandlerWithOptions(s, nil, api.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  writeBadRequest,
		ResponseErrorHandlerFunc: func(w http.ResponseWriter, _ *http.Request, err error) { writeError(w, err) },
	})
	api.HandlerWithOptions(strict, api.StdHTTPServerOptions{
		BaseRouter:       mux,
		ErrorHandlerFunc: writeBadRequest,
	})
	for pattern, h := range extra {
		mux.Handle(pattern, h)
	}
	mux.HandleFunc("OPTIONS /v1/clicks", s.preflight)
	return limitBody(withClickMeta(s, notFoundAsProblem(mux)))
}

// maxBody caps every request body. The routes are partly public (clicks), and the generated
// handlers decode JSON without a limit.
const maxBody = 1 << 20

func limitBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, maxBody)
		next.ServeHTTP(w, r)
	})
}

// notFoundAsProblem renders the mux's plain-text 404 and 405 as problem+json.
func notFoundAsProblem(mux *http.ServeMux) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h, pattern := mux.Handler(r)
		if pattern != "" {
			// mux.ServeHTTP, not h: only the mux sets the request's path values.
			mux.ServeHTTP(w, r)
			return
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		if allow := rec.Header().Get("Allow"); allow != "" {
			w.Header().Set("Allow", allow)
		}
		if rec.Code == http.StatusMethodNotAllowed {
			writeError(w, Problem(http.StatusMethodNotAllowed, "method_not_allowed", ""))
			return
		}
		writeError(w, Problem(http.StatusNotFound, "not_found", ""))
	})
}
