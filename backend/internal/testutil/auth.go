package testutil

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// Audience is the audience the fixture's tokens carry.
const Audience = "affiliate"

// AdminClientID is the service client the test server admits as admin (ADMIN_CLIENT_IDS).
const AdminClientID = "ops-client"

// AuthFixture is a stand-in for Launch Kit: a JWKS server plus a token signer.
type AuthFixture struct {
	Issuer, JWKSURL, Aud string
	key                  *rsa.PrivateKey
}

// NewAuth starts a JWKS server (kid "main", RS256) that closes with the test, with the default
// issuer https://auth.test.
func NewAuth(t *testing.T) *AuthFixture { return NewAuthIssuer(t, "https://auth.test") }

// NewAuthIssuer is NewAuth with a chosen issuer, for multi-program tests with two Launch Kit tenants.
func NewAuthIssuer(t *testing.T, issuer string) *AuthFixture {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	jwks, _ := json.Marshal(map[string]any{"keys": []map[string]string{{
		"kty": "RSA", "kid": "main", "alg": "RS256", "use": "sig",
		"n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
		"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes()),
	}}})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write(jwks)
	}))
	t.Cleanup(srv.Close)
	return &AuthFixture{Issuer: issuer, JWKSURL: srv.URL, Aud: Audience, key: key}
}

// Token signs a valid access token valid for one hour.
func (f *AuthFixture) Token(sub, email, role string) string {
	return f.Sign(f.claims(sub, email, role))
}

// IDToken signs an ID token (token_use "id"), which the API must reject.
func (f *AuthFixture) IDToken(sub, email, role string) string {
	c := f.claims(sub, email, role)
	c["token_use"] = "id"
	return f.Sign(c)
}

// Sign signs arbitrary claims with the fixture key, e.g. to build expired tokens.
func (f *AuthFixture) Sign(claims jwt.MapClaims) string {
	tok := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	tok.Header["kid"] = "main"
	s, err := tok.SignedString(f.key)
	if err != nil {
		panic(err)
	}
	return s
}

func (f *AuthFixture) claims(sub, email, role string) jwt.MapClaims {
	now := time.Now()
	return jwt.MapClaims{
		"sub": sub, "iss": f.Issuer, "aud": f.Aud, "email": email, "name": "Test", "role": role,
		"tid": "affiliate", "iat": now.Unix(), "exp": now.Add(time.Hour).Unix(),
	}
}
