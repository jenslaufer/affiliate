package testutil

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestServerValidatesResponses(t *testing.T) {
	ts := NewServer(t)

	resp := ts.Do("GET", "/healthz", "", nil)
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 || !strings.Contains(string(body), `"ok"`) {
		t.Fatalf("healthz: %d %s", resp.StatusCode, body)
	}
	if resp := ts.Do("GET", "/v1/me", "", nil); resp.StatusCode != 401 {
		t.Fatalf("me without token: %d", resp.StatusCode)
	}
	if resp := ts.Do("GET", "/v1/admin/payouts", ts.Auth.Token("a", "a@x.test", "admin"), nil); resp.StatusCode != 200 {
		t.Fatalf("admin payouts: %d", resp.StatusCode)
	}
}

func TestValidateResponseFlagsViolations(t *testing.T) {
	ts := NewServer(t)
	req := httptest.NewRequest("GET", ts.URL+"/healthz", nil)
	bad := &http.Response{
		StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}},
		Body: io.NopCloser(strings.NewReader(`{"status":42}`)),
	}
	if msgs := validateResponse(ts.val, req, bad); len(msgs) == 0 {
		t.Fatal("wrong body type passed validation")
	}
}

func TestClockIsSettable(t *testing.T) {
	ts := NewServer(t)
	before := ts.Deps.Now()
	ts.Clock.Advance(3600e9)
	if !ts.Deps.Now().After(before) {
		t.Fatal("Deps.Now does not follow Clock")
	}
}
