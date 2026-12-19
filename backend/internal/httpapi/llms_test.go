package httpapi_test

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jenslaufer/affiliate/backend/internal/httpapi"
)

func getLLMS(t *testing.T, host string, withTLS bool) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/llms.txt", nil)
	req.Host = host
	if withTLS {
		req.TLS = &tls.ConnectionState{}
	}
	rec := httptest.NewRecorder()
	httpapi.HandRoutes(httpapi.Deps{})["GET /llms.txt"].ServeHTTP(rec, req)
	return rec
}

func TestLLMSTxtServed(t *testing.T) {
	rec := getLLMS(t, "affiliate.test", false)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "text/plain; charset=utf-8" {
		t.Errorf("content-type %q", ct)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Errorf("cache-control %q", cc)
	}
	body := rec.Body.String()
	for _, want := range []string{"# affiliate", "## API", "/v1/openapi.yaml", "client_credentials", "/v1/admin", "## Docs", "AGENTS.md", "## Operate with an agent", "tools/affiliate-admin.mjs"} {
		if !strings.Contains(body, want) {
			t.Errorf("body lacks %q", want)
		}
	}
}

func TestLLMSTxtUsesRequestHost(t *testing.T) {
	body := getLLMS(t, "unknown.test", false).Body.String()
	if !strings.Contains(body, "https://unknown.test/v1/openapi.yaml") {
		t.Errorf("body lacks host-derived URL:\n%s", body)
	}
}

func TestLLMSTxtScheme(t *testing.T) {
	for _, c := range []struct {
		host string
		tls  bool
		want string
	}{
		{"localhost:18181", false, "http://localhost:18181/v1/openapi.yaml"},
		{"127.0.0.1:8080", false, "http://127.0.0.1:8080/v1/openapi.yaml"},
		{"localhost:18181", true, "https://localhost:18181/v1/openapi.yaml"},
		{"[::1]:8080", false, "http://[::1]:8080/v1/openapi.yaml"},
		{"[::1]", false, "http://[::1]/v1/openapi.yaml"},
		{"", false, "http://localhost/v1/openapi.yaml"},
		{"partners.example.com:8080", false, "https://partners.example.com:8080/v1/openapi.yaml"},
	} {
		if body := getLLMS(t, c.host, c.tls).Body.String(); !strings.Contains(body, c.want) {
			t.Errorf("host %s tls=%v: body lacks %q", c.host, c.tls, c.want)
		}
	}
}

func TestLLMSTxtLeavesNoPlaceholder(t *testing.T) {
	if body := getLLMS(t, "a.test", false).Body.String(); strings.Contains(body, "@BASE_URL@") {
		t.Errorf("placeholder left in body:\n%s", body)
	}
}
