package program_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jenslaufer/affiliate/backend/internal/auth"
	"github.com/jenslaufer/affiliate/backend/internal/program"
	"github.com/jenslaufer/affiliate/backend/internal/store"
	"github.com/jenslaufer/affiliate/backend/internal/testutil"
)

// fakeVerifier accepts tokens shaped "issuer|audience|sub|email|role"; it rejects any whose
// issuer or audience does not match the one it was built for.
type fakeVerifier struct{ issuer, audience string }

func (f fakeVerifier) Verify(token string) (auth.Principal, error) {
	p := strings.Split(token, "|")
	if len(p) != 5 || p[0] != f.issuer || p[1] != f.audience {
		return auth.Principal{}, errors.New("issuer or audience mismatch")
	}
	return auth.Principal{Sub: p[2], Email: p[3], Role: p[4]}, nil
}

func fakeFactory(_ context.Context, issuer, _, audience string, _ []string) (auth.TokenVerifier, error) {
	return fakeVerifier{issuer: issuer, audience: audience}, nil
}

var ts0 = time.Date(2026, 11, 23, 10, 0, 0, 0, time.UTC)

func tok(issuer, audience, sub, email, role string) string {
	return strings.Join([]string{issuer, audience, sub, email, role}, "|")
}

func newRegistry(t *testing.T) (*program.Registry, string, string) {
	t.Helper()
	db := testutil.NewDB(t)
	a := store.Program{Slug: "a", Name: "A", Hosts: []string{"a.test"}, OIDCIssuer: "https://a.test",
		OIDCJWKSURI: "https://a.test/jwks", OIDCClientID: "a", OIDCAudience: "aud-a", TermsVersion: "v1", Font: "system"}
	b := store.Program{Slug: "b", Name: "B", Hosts: []string{"b.test"}, OIDCIssuer: "https://b.test",
		OIDCJWKSURI: "https://b.test/jwks", OIDCClientID: "b", OIDCAudience: "aud-b", TermsVersion: "v1", Font: "system"}
	for _, p := range []*store.Program{&a, &b} {
		if err := store.InsertProgram(t.Context(), db, p, ts0); err != nil {
			t.Fatal(err)
		}
	}
	// The seed program (solytics, migration 006) is the admin program; give it its own issuer.
	if err := store.ConfigureLegacyProgram(t.Context(), db, "https://admin.test", "https://admin.test/jwks",
		"admin-web", "aud-admin", "v1"); err != nil {
		t.Fatal(err)
	}
	reg := program.New(t.Context(), fakeFactory)
	if err := reg.Load(db); err != nil {
		t.Fatal(err)
	}
	return reg, a.ID, b.ID
}

// next records whether it ran and the program it saw.
func probe() (http.Handler, *bool, *string) {
	ran := new(bool)
	slug := new(string)
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*ran = true
		if p, ok := program.From(r.Context()); ok {
			*slug = p.Slug
		}
		w.WriteHeader(http.StatusOK)
	})
	return h, ran, slug
}

func do(t *testing.T, reg *program.Registry, method, host, path, token string) (int, bool, string) {
	t.Helper()
	next, ran, slug := probe()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(method, path, nil)
	req.Host = host
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	reg.Middleware()(next).ServeHTTP(rec, req)
	return rec.Code, *ran, *slug
}

func TestMiddlewareResolvesHost(t *testing.T) {
	reg, _, _ := newRegistry(t)
	// Public route on a known host: passes through with the program in context.
	if code, ran, slug := do(t, reg, "GET", "a.test", "/v1/program", ""); code != 200 || !ran || slug != "a" {
		t.Fatalf("a.test /v1/program: code=%d ran=%v slug=%q", code, ran, slug)
	}
	// Port is ignored.
	if code, _, slug := do(t, reg, "GET", "b.test:8080", "/v1/program", ""); code != 200 || slug != "b" {
		t.Fatalf("b.test:8080: code=%d slug=%q", code, slug)
	}
}

func TestMiddlewareUnknownHost404(t *testing.T) {
	reg, _, _ := newRegistry(t)
	if code, ran, _ := do(t, reg, "GET", "unknown.test", "/v1/program", ""); code != 404 || ran {
		t.Fatalf("unknown host program route: code=%d ran=%v, want 404 and no passthrough", code, ran)
	}
	// Non-program routes pass through even on an unknown host (healthcheck, webhooks, spec).
	for _, path := range []string{"/healthz", "/v1/webhooks/stripe/acme", "/v1/openapi.yaml"} {
		if code, ran, _ := do(t, reg, "GET", "unknown.test", path, ""); code != 200 || !ran {
			t.Fatalf("%s on unknown host: code=%d ran=%v, want passthrough", path, code, ran)
		}
	}
}

func TestMiddlewareTokenScopedToProgram(t *testing.T) {
	reg, _, _ := newRegistry(t)
	aTok := tok("https://a.test", "aud-a", "u1", "u1@a.test", "")
	// A's token on A's host: authorized.
	if code, ran, slug := do(t, reg, "GET", "a.test", "/v1/me", aTok); code != 200 || !ran || slug != "a" {
		t.Fatalf("A token on a.test: code=%d ran=%v slug=%q", code, ran, slug)
	}
	// A's token on B's host: the issuer does not match B's verifier -> 401.
	if code, ran, _ := do(t, reg, "GET", "b.test", "/v1/me", aTok); code != 401 || ran {
		t.Fatalf("A token on b.test: code=%d ran=%v, want 401", code, ran)
	}
	// No token on a protected route: 401.
	if code, _, _ := do(t, reg, "GET", "a.test", "/v1/me", ""); code != 401 {
		t.Fatalf("no token: code=%d, want 401", code)
	}
}

// TestMiddlewareAdminOnlyFromAdminProgram: admin routes verify against the admin program's
// issuer on every host; program a's own admin role grants nothing.
func TestMiddlewareAdminOnlyFromAdminProgram(t *testing.T) {
	reg, _, _ := newRegistry(t)
	aAdmin := tok("https://a.test", "aud-a", "a-admin", "admin@a.test", "admin")
	if code, ran, _ := do(t, reg, "GET", "a.test", "/v1/admin/programs", aAdmin); code != 401 || ran {
		t.Fatalf("program a admin on admin route: code=%d ran=%v, want 401", code, ran)
	}
	user := tok("https://admin.test", "aud-admin", "u1", "u1@admin.test", "")
	if code, _, _ := do(t, reg, "GET", "a.test", "/v1/admin/programs", user); code != 403 {
		t.Fatalf("admin-program non-admin on admin route: code=%d, want 403", code)
	}
	admin := tok("https://admin.test", "aud-admin", "admin", "admin@admin.test", "admin")
	for _, host := range []string{"a.test", "b.test"} {
		if code, ran, _ := do(t, reg, "GET", host, "/v1/admin/programs", admin); code != 200 || !ran {
			t.Fatalf("admin on %s admin route: code=%d ran=%v", host, code, ran)
		}
	}
}
