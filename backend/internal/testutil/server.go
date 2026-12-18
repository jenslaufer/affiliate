package testutil

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pb33f/libopenapi"
	validator "github.com/pb33f/libopenapi-validator"

	"github.com/jenslaufer/affiliate/backend/internal/api"
	"github.com/jenslaufer/affiliate/backend/internal/config"
	"github.com/jenslaufer/affiliate/backend/internal/httpapi"
	"github.com/jenslaufer/affiliate/backend/internal/program"
	"github.com/jenslaufer/affiliate/backend/internal/store"
	"github.com/jenslaufer/affiliate/backend/internal/stripex"
)

// DefaultHost is the hostname the test program answers on. The default client connects to
// 127.0.0.1, so the program also lists that; Do with another Host hits another program.
const DefaultHost = "affiliate.test"

// TermsVersion is the current partner terms version of the test server.
const TermsVersion = "2026-11"

// Clock is a settable clock. The zero value is not usable; NewServer creates one.
type Clock struct {
	mu sync.Mutex
	t  time.Time
}

// Now returns the current fake time.
func (c *Clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

// Set moves the clock to t.
func (c *Clock) Set(t time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = t
}

// Advance moves the clock forward by d.
func (c *Clock) Advance(d time.Duration) { c.Set(c.Now().Add(d)) }

// TS is a running API server for tests. Every response from Do is validated
// against the OpenAPI spec; a violation fails the test.
type TS struct {
	URL   string
	DB    *sql.DB
	Clock *Clock
	Auth  *AuthFixture
	// Stripe is the fake gateway the server calls. Stripe.SetErr makes Stripe fail.
	Stripe *stripex.Fake
	// Deps is what the server was built with. Options adjust it before the handler is built.
	Deps httpapi.Deps
	// ProgramID is the id of the default test program (the migrated 'solytics' program,
	// reconfigured with the test issuer). Host is its hostname.
	ProgramID string
	Host      string

	t   *testing.T
	val validator.Validator
	reg *program.Registry
}

// Option adjusts the server before it starts.
type Option func(*TS)

// NewServer starts the API on a temp database, a fake clock and a test JWKS issuer.
func NewServer(t *testing.T, opts ...Option) *TS {
	t.Helper()
	ts := &TS{t: t, DB: NewDB(t), Auth: NewAuth(t), Clock: &Clock{t: time.Date(2026, 11, 23, 10, 0, 0, 0, time.UTC)},
		Stripe: &stripex.Fake{}}
	ts.Deps = httpapi.Deps{DB: ts.DB, Now: ts.Clock.Now, Stripe: ts.Stripe,
		StripeAccounts: map[string]config.StripeAccount{"acme": {Name: "acme", WebhookSecret: WebhookSecret}}, TermsVersion: TermsVersion,
		PayoutMinimum: 5000}
	for _, o := range opts {
		o(ts)
	}

	doc, err := libopenapi.NewDocument(api.SpecYAML)
	if err != nil {
		t.Fatal(err)
	}
	val, errs := validator.NewValidator(doc)
	if len(errs) > 0 {
		t.Fatalf("build spec validator: %v", errs)
	}
	ts.val = val

	// Reconfigure the migrated 'solytics' program as the default test program: the test issuer,
	// the test terms and the hosts the default client and named requests reach.
	ts.ProgramID = store.SeedProgramID
	ts.Host = DefaultHost
	prog, err := store.ProgramByID(t.Context(), ts.DB, store.SeedProgramID)
	if err != nil {
		t.Fatalf("seed program: %v", err)
	}
	prog.Hosts = []string{"127.0.0.1", DefaultHost}
	prog.OIDCIssuer, prog.OIDCJWKSURI, prog.OIDCClientID = ts.Auth.Issuer, ts.Auth.JWKSURL, "affiliate-web"
	prog.OIDCAudience, prog.TermsVersion = ts.Auth.Aud, ts.Deps.TermsVersion
	if err := store.UpdateProgram(t.Context(), ts.DB, prog); err != nil {
		t.Fatalf("configure program: %v", err)
	}

	ts.reg = program.New(t.Context(), nil, AdminClientID)
	if err := ts.reg.Load(ts.DB); err != nil {
		t.Fatalf("load programs: %v", err)
	}
	ts.Deps.Programs = ts.reg
	h := ts.reg.Middleware()(httpapi.Handler(httpapi.New(ts.Deps), httpapi.HandRoutes(ts.Deps)))
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	ts.URL = srv.URL
	return ts
}

// AddProgram inserts a program with the given slug, host and auth fixture, reloads the registry,
// and returns its id. It is for multi-program isolation tests.
func (ts *TS) AddProgram(slug, host string, af *AuthFixture) string {
	ts.t.Helper()
	p := store.Program{Slug: slug, Name: slug, Hosts: []string{host}, OIDCIssuer: af.Issuer, OIDCJWKSURI: af.JWKSURL,
		OIDCClientID: slug + "-web", OIDCAudience: af.Aud, TermsVersion: TermsVersion, Font: "system"}
	if err := store.InsertProgram(ts.t.Context(), ts.DB, &p, ts.Clock.Now()); err != nil {
		ts.t.Fatalf("add program: %v", err)
	}
	if err := ts.reg.Load(ts.DB); err != nil {
		ts.t.Fatalf("reload programs: %v", err)
	}
	return p.ID
}

// Do sends a request. token may be empty. A non-nil body is sent as JSON (a string
// or []byte is sent as is). The response is validated against the spec.
func (ts *TS) Do(method, path, token string, body any) *http.Response {
	ts.t.Helper()
	return ts.DoH(method, path, token, nil, body)
}

// DoH is Do with extra request headers, e.g. Origin.
func (ts *TS) DoH(method, path, token string, headers map[string]string, body any) *http.Response {
	ts.t.Helper()
	var rd io.Reader
	switch b := body.(type) {
	case nil:
	case string:
		rd = strings.NewReader(b)
	case []byte:
		rd = bytes.NewReader(b)
	default:
		raw, err := json.Marshal(b)
		if err != nil {
			ts.t.Fatal(err)
		}
		rd = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, ts.URL+path, rd)
	if err != nil {
		ts.t.Fatal(err)
	}
	if rd != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for k, v := range headers {
		if strings.EqualFold(k, "Host") {
			req.Host = v // net/http ignores a Host header; the Request.Host field is what is sent.
			continue
		}
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		ts.t.Fatal(err)
	}
	raw, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		ts.t.Fatal(err)
	}
	resp.Body = io.NopCloser(bytes.NewReader(raw))
	for _, msg := range validateResponse(ts.val, req, resp) {
		ts.t.Errorf("%s %s: response violates the spec: %s", method, path, msg)
	}
	resp.Body = io.NopCloser(bytes.NewReader(raw))
	return resp
}

// validateResponse returns the spec violations of resp, as messages.
func validateResponse(val validator.Validator, req *http.Request, resp *http.Response) []string {
	var msgs []string
	ok, errs := val.ValidateHttpResponse(req, resp)
	if ok {
		return nil
	}
	for _, e := range errs {
		msg := e.Message
		if e.Reason != "" {
			msg += ": " + e.Reason
		}
		for _, ve := range e.SchemaValidationErrors {
			msg += "; " + ve.Reason
		}
		msgs = append(msgs, msg)
	}
	return msgs
}

// Prefixes parses CIDRs for Deps.TrustedProxies.
func Prefixes(cidrs ...string) []netip.Prefix {
	out := make([]netip.Prefix, len(cidrs))
	for i, c := range cidrs {
		out[i] = netip.MustParsePrefix(c)
	}
	return out
}
