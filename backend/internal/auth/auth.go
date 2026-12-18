// Package auth verifies Launch Kit access tokens and guards the /v1/me and /v1/admin routes.
package auth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/MicahParks/keyfunc/v3"
	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/time/rate"

	"github.com/jenslaufer/affiliate/backend/internal/api"
)

// Principal is the authenticated caller.
type Principal struct{ Sub, Email, Role string }

// IsAdmin reports whether the caller has the admin role.
func (p Principal) IsAdmin() bool { return p.Role == "admin" }

type ctxKey struct{}

// From returns the principal stored by Middleware.
func From(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(ctxKey{}).(Principal)
	return p, ok
}

// WithPrincipal returns ctx carrying p.
func WithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, ctxKey{}, p)
}

// TokenVerifier turns a bearer token into a Principal.
type TokenVerifier interface {
	Verify(token string) (Principal, error)
}

// Verifier checks RS256 tokens against a remote JWKS.
type Verifier struct {
	keys          keyfunc.Keyfunc
	issuer        string
	audience      string
	machineAdmins map[string]bool // service client IDs whose client_credentials tokens are admins
}

// NewVerifier loads the JWKS from jwksURI and refreshes it in the background until
// ctx ends. An unreachable JWKS does not fail construction: tokens are rejected until
// the keys load, which an unknown key ID triggers (at most once per second) or the
// five-minute refresh. audience is required: the issuer mints tokens for other clients too.
// machineAdmins are Launch Kit service clients of the same issuer whose client_credentials
// tokens (aud = sub = client ID) count as admins; agents use them instead of a user login.
func NewVerifier(ctx context.Context, issuer, jwksURI, audience string, machineAdmins ...string) (*Verifier, error) {
	if audience == "" {
		return nil, errors.New("audience is required")
	}
	k, err := keyfunc.NewDefaultOverrideCtx(ctx, []string{jwksURI}, keyfunc.Override{
		RefreshInterval:   5 * time.Minute,
		RefreshUnknownKID: rate.NewLimiter(rate.Every(time.Second), 1),
		RateLimitWaitMax:  10 * time.Millisecond,
		HTTPTimeout:       5 * time.Second,
	})
	if err != nil {
		return nil, err
	}
	admins := map[string]bool{}
	for _, id := range machineAdmins {
		if id != "" {
			admins[id] = true
		}
	}
	return &Verifier{keys: k, issuer: issuer, audience: audience, machineAdmins: admins}, nil
}

type claims struct {
	jwt.RegisteredClaims
	Email    string `json:"email"`
	Role     string `json:"role"`
	TokenUse string `json:"token_use"`
	Type     string `json:"type"` // "client_credentials" on Launch Kit service tokens
}

// Verify validates signature, issuer, audience and expiry. ID tokens are rejected. A token
// for another audience passes only as a listed service client's client_credentials token,
// whose audience and subject are both its client ID; it becomes an admin without email.
func (v *Verifier) Verify(token string) (Principal, error) {
	opts := []jwt.ParserOption{
		jwt.WithValidMethods([]string{"RS256"}),
		jwt.WithIssuer(v.issuer),
		jwt.WithExpirationRequired(),
	}
	var c claims
	if _, err := jwt.ParseWithClaims(token, &c, v.keys.Keyfunc, opts...); err != nil {
		return Principal{}, err
	}
	if !slices.Contains(c.Audience, v.audience) {
		if c.Type == "client_credentials" && len(c.Audience) == 1 && c.Audience[0] == c.Subject && v.machineAdmins[c.Subject] {
			return Principal{Sub: c.Subject, Role: "admin"}, nil
		}
		return Principal{}, errors.New("token has the wrong audience")
	}
	if c.TokenUse == "id" {
		return Principal{}, errors.New("id token not accepted")
	}
	if c.Subject == "" {
		return Principal{}, errors.New("token has no subject")
	}
	return Principal{Sub: c.Subject, Email: c.Email, Role: c.Role}, nil
}

// Middleware requires a valid token on /v1/me* and /v1/admin*, role admin on /v1/admin*
// and an email claim on /v1/me*.
// Other paths pass through untouched.
func Middleware(v TokenVerifier) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			path := r.URL.Path
			admin := hasPrefix(path, "/v1/admin")
			if !admin && !hasPrefix(path, "/v1/me") {
				next.ServeHTTP(w, r)
				return
			}
			token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
			if !ok || token == "" {
				problem(w, http.StatusUnauthorized, "unauthorized")
				return
			}
			p, err := v.Verify(token)
			if err != nil {
				problem(w, http.StatusUnauthorized, "unauthorized")
				return
			}
			// Partner self-service needs a person: a token without email (a client_credentials
			// token of the tenant) would create or overwrite a partner row with an empty email.
			if admin && !p.IsAdmin() || !admin && p.Email == "" {
				problem(w, http.StatusForbidden, "forbidden")
				return
			}
			next.ServeHTTP(w, r.WithContext(WithPrincipal(r.Context(), p)))
		})
	}
}

// hasPrefix matches prefix itself and everything below it, not siblings like /v1/mealtime.
func hasPrefix(path, prefix string) bool {
	return path == prefix || strings.HasPrefix(path, prefix+"/")
}

// WriteProblem writes an RFC 9457 problem response with the given status and stable code.
// It is the writer the auth and program middleware share.
func WriteProblem(w http.ResponseWriter, status int, code string) { problem(w, status, code) }

func problem(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/problem+json")
	if status == http.StatusUnauthorized {
		w.Header().Set("WWW-Authenticate", "Bearer")
	}
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(api.Problem{Type: "about:blank", Title: http.StatusText(status), Status: status, Code: code})
}
