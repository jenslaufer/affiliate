package auth_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/jenslaufer/affiliate/backend/internal/auth"
	"github.com/jenslaufer/affiliate/backend/internal/testutil"
)

func TestMiddleware(t *testing.T) {
	fx := testutil.NewAuth(t)
	v, err := auth.NewVerifier(t.Context(), fx.Issuer, fx.JWKSURL, testutil.Audience)
	if err != nil {
		t.Fatal(err)
	}
	var seen auth.Principal
	h := auth.Middleware(v)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen, _ = auth.From(r.Context())
		w.WriteHeader(http.StatusNoContent)
	}))

	other := testutil.NewAuth(t) // different key, same kid
	expired := fx.Sign(jwt.MapClaims{
		"sub": "u", "iss": fx.Issuer, "aud": testutil.Audience, "role": "user",
		"exp": time.Now().Add(-time.Hour).Unix(),
	})
	wrongIss := fx.Sign(jwt.MapClaims{
		"sub": "u", "iss": "https://evil.test", "aud": testutil.Audience, "role": "user",
		"exp": time.Now().Add(time.Hour).Unix(),
	})
	wrongAud := fx.Sign(jwt.MapClaims{
		"sub": "u", "iss": fx.Issuer, "aud": "other", "role": "user",
		"exp": time.Now().Add(time.Hour).Unix(),
	})

	clientCreds := fx.Sign(jwt.MapClaims{ // a service token: no email claim
		"sub": "svc", "iss": fx.Issuer, "aud": testutil.Audience, "exp": time.Now().Add(time.Hour).Unix(),
	})

	cases := []struct {
		name, path, token string
		want              int
	}{
		{"no token on me", "/v1/me", "", 401},
		{"no token on me subpath", "/v1/me/links", "", 401},
		{"no token on admin", "/v1/admin/overview", "", 401},
		{"other key", "/v1/me", other.Token("u", "u@x.test", "user"), 401},
		{"other issuer", "/v1/me", wrongIss, 401},
		{"wrong audience", "/v1/me", wrongAud, 401},
		{"id token", "/v1/me", fx.IDToken("u", "u@x.test", "user"), 401},
		{"expired", "/v1/me", expired, 401},
		{"user on admin", "/v1/admin/overview", fx.Token("u", "u@x.test", "user"), 403},
		{"user on me", "/v1/me", fx.Token("u", "u@x.test", "user"), 204},
		{"empty email on me", "/v1/me/links", fx.Token("u", "", "user"), 403},
		{"client credentials on me", "/v1/me", clientCreds, 403},
		{"client credentials admin on admin", "/v1/admin/overview", fx.Sign(jwt.MapClaims{
			"sub": "svc", "iss": fx.Issuer, "aud": testutil.Audience, "role": "admin",
			"exp": time.Now().Add(time.Hour).Unix(),
		}), 204},
		{"admin on admin", "/v1/admin/overview", fx.Token("a", "a@x.test", "admin"), 204},
		{"public needs no token", "/v1/clicks", "", 204},
		{"sibling prefix is public", "/v1/adminx", "", 204},
		{"double slash is not admin", "/v1//admin/overview", "", 204},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, c.path, nil)
			if c.token != "" {
				req.Header.Set("Authorization", "Bearer "+c.token)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != c.want {
				t.Fatalf("status %d, want %d (%s)", rec.Code, c.want, rec.Body)
			}
			if c.want == 401 && rec.Header().Get("WWW-Authenticate") != "Bearer" {
				t.Fatalf("WWW-Authenticate %q", rec.Header().Get("WWW-Authenticate"))
			}
			if c.want == 401 || c.want == 403 {
				if ct := rec.Header().Get("Content-Type"); ct != "application/problem+json" {
					t.Fatalf("content type %q", ct)
				}
			}
		})
	}
	req := httptest.NewRequest(http.MethodGet, "/v1/me", nil)
	req.Header.Set("Authorization", "Bearer "+fx.Token("sub-1", "p@x.test", "user"))
	h.ServeHTTP(httptest.NewRecorder(), req)
	if seen != (auth.Principal{Sub: "sub-1", Email: "p@x.test", Role: "user"}) {
		t.Fatalf("principal %+v", seen)
	}
}

// A JWKS endpoint that is down at boot must not stop construction; once it is up
// a valid token passes without a restart.
func TestVerifierToleratesJWKSOutage(t *testing.T) {
	fx := testutil.NewAuth(t)
	var up atomic.Bool
	jwks := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !up.Load() {
			http.Error(w, "down", http.StatusServiceUnavailable)
			return
		}
		resp, err := http.Get(fx.JWKSURL)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.Copy(w, resp.Body)
	}))
	defer jwks.Close()

	v, err := auth.NewVerifier(t.Context(), fx.Issuer, jwks.URL, testutil.Audience)
	if err != nil {
		t.Fatalf("construction must succeed while the JWKS is down: %v", err)
	}
	h := auth.Middleware(v)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	token := fx.Token("u", "u@x.test", "user")
	status := func() int {
		req := httptest.NewRequest(http.MethodGet, "/v1/me", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	if got := status(); got != http.StatusUnauthorized {
		t.Fatalf("while down: status %d, want 401", got)
	}

	up.Store(true)
	deadline := time.Now().Add(5 * time.Second)
	for status() != http.StatusNoContent {
		if time.Now().After(deadline) {
			t.Fatal("valid token still rejected 5s after the JWKS came up")
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func TestVerifierDeadURL(t *testing.T) {
	v, err := auth.NewVerifier(t.Context(), "https://auth.test", "http://127.0.0.1:1/jwks", testutil.Audience)
	if err != nil {
		t.Fatalf("construction failed: %v", err)
	}
	if _, err := v.Verify(testutil.NewAuth(t).Token("u", "u@x.test", "user")); err == nil {
		t.Fatal("token accepted without keys")
	}
}

func TestVerifierRequiresAudience(t *testing.T) {
	if _, err := auth.NewVerifier(t.Context(), "https://auth.test", "http://127.0.0.1:1/jwks", ""); err == nil {
		t.Fatal("verifier without audience accepted")
	}
}

// A client_credentials token of a listed service client is an admin; nothing else gets in
// through the machine path. Launch Kit service tokens carry aud = sub = client ID and
// type client_credentials, no role and no email.
func TestVerifierMachineAdmin(t *testing.T) {
	fx := testutil.NewAuth(t)
	v, err := auth.NewVerifier(t.Context(), fx.Issuer, fx.JWKSURL, testutil.Audience, "ops-client")
	if err != nil {
		t.Fatal(err)
	}
	svc := func(sub, aud, typ string, extra jwt.MapClaims) string {
		c := jwt.MapClaims{"sub": sub, "aud": aud, "iss": fx.Issuer, "exp": time.Now().Add(time.Hour).Unix()}
		if typ != "" {
			c["type"] = typ
		}
		for k, val := range extra {
			c[k] = val
		}
		return fx.Sign(c)
	}
	p, err := v.Verify(svc("ops-client", "ops-client", "client_credentials", nil))
	if err != nil || p != (auth.Principal{Sub: "ops-client", Role: "admin"}) {
		t.Fatalf("listed service client: %+v, %v; want admin principal", p, err)
	}
	for name, tok := range map[string]string{
		"unlisted client":        svc("other-client", "other-client", "client_credentials", nil),
		"sub differs from aud":   svc("someone", "ops-client", "client_credentials", nil),
		"not client_credentials": svc("ops-client", "ops-client", "", jwt.MapClaims{"role": "admin", "email": "x@x.test"}),
		"other issuer":           testutil.NewAuthIssuer(t, "https://evil.test").Sign(jwt.MapClaims{"sub": "ops-client", "aud": "ops-client", "type": "client_credentials", "iss": "https://evil.test", "exp": time.Now().Add(time.Hour).Unix()}),
	} {
		if p, err := v.Verify(tok); err == nil {
			t.Errorf("%s: accepted as %+v", name, p)
		}
	}
	plain, err := auth.NewVerifier(t.Context(), fx.Issuer, fx.JWKSURL, testutil.Audience)
	if err != nil {
		t.Fatal(err)
	}
	if p, err := plain.Verify(svc("ops-client", "ops-client", "client_credentials", nil)); err == nil {
		t.Errorf("verifier without machine admins accepted %+v", p)
	}
	// The SPA audience still yields the user principal as before.
	if p, err := v.Verify(fx.Token("u", "u@x.test", "user")); err != nil || p.Role != "user" {
		t.Errorf("user token: %+v, %v", p, err)
	}
}
