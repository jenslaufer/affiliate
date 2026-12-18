package httpapi_test

import (
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jenslaufer/affiliate/backend/internal/store"
	"github.com/jenslaufer/affiliate/backend/internal/testutil"
)

const demoOrigin = "https://demoapp.de"

// clickFixture creates the product demoapp (origin demoapp.de) and an active partner "alice".
func clickFixture(t *testing.T, ts *testutil.TS) {
	t.Helper()
	body := productBody(createIssuer(t, ts, "BP"), "demoapp")
	body["allowed_origins"] = []string{demoOrigin}
	createProduct(t, ts, body)
	id := applied(t, ts, "u-click", "alice")
	adminPost(t, ts, id, "approve", nil, 200, "")
}

func postClick(ts *testutil.TS, origin string, body any) *http.Response {
	h := map[string]string{}
	if origin != "" {
		h["Origin"] = origin
	}
	return ts.DoH("POST", "/v1/clicks", "", h, body)
}

func clickBody(visitor string) obj {
	return obj{"product": "demoapp", "ref": "alice", "visitor_id": visitor}
}

func clickRows(t *testing.T, ts *testutil.TS) int {
	t.Helper()
	var n int
	if err := ts.DB.QueryRow(`SELECT count(*) FROM clicks`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestClickCreated(t *testing.T) {
	ts := testutil.NewServer(t)
	clickFixture(t, ts)
	b := clickBody("v-1")
	b["path"] = "/pricing?utm=secret#frag"
	b["referrer"] = "https://news.example.org/a/b?email=x@y.z"
	resp := postClick(ts, demoOrigin, b)
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != demoOrigin {
		t.Fatalf("ACAO = %q", got)
	}
	if !strings.Contains(resp.Header.Get("Vary"), "Origin") {
		t.Fatalf("Vary = %q", resp.Header.Get("Vary"))
	}
	wantStatus(t, resp, 201, "")
	out := decode[obj](t, resp)
	if !regexp.MustCompile(`^[a-z2-7]{12}$`).MatchString(out["click_id"].(string)) || out["cookie_days"] != float64(30) {
		t.Fatalf("response: %v", out)
	}
	var path, referrer, tsText string
	if err := ts.DB.QueryRow(`SELECT path, referrer, ts FROM clicks WHERE id = ?`, out["click_id"]).Scan(&path, &referrer, &tsText); err != nil {
		t.Fatal(err)
	}
	if path != "/pricing" || referrer != "news.example.org" || tsText != store.FormatTime(ts.Clock.Now()) {
		t.Fatalf("stored: %q %q %q", path, referrer, tsText)
	}
	c, err := store.ClickByID(t.Context(), ts.DB, out["click_id"].(string))
	if err != nil || c.ID != out["click_id"] || !c.TS.Equal(ts.Clock.Now()) || c.PartnerID == "" || c.ProductID == "" {
		t.Fatalf("ClickByID: %+v %v", c, err)
	}
	if _, err := store.ClickByID(t.Context(), ts.DB, "nope"); err != store.ErrNotFound {
		t.Fatalf("missing click: %v", err)
	}
}

func TestClickTruncatesPathAndReferrer(t *testing.T) {
	ts := testutil.NewServer(t)
	clickFixture(t, ts)
	b := clickBody("v-1")
	b["path"] = "/" + strings.Repeat("a", 400)
	wantStatus(t, postClick(ts, demoOrigin, b), 201, "")
	var path string
	if err := ts.DB.QueryRow(`SELECT path FROM clicks`).Scan(&path); err != nil || len(path) != 255 {
		t.Fatalf("path len %d: %v", len(path), err)
	}
}

func TestClickOriginNotAllowed(t *testing.T) {
	ts := testutil.NewServer(t)
	clickFixture(t, ts)
	for _, origin := range []string{"https://evil.example", ""} {
		resp := postClick(ts, origin, clickBody("v-1"))
		if resp.Header.Get("Access-Control-Allow-Origin") != "" {
			t.Fatalf("ACAO set for %q", origin)
		}
		wantStatus(t, resp, 403, "origin_not_allowed")
	}
	if clickRows(t, ts) != 0 {
		t.Fatal("click stored")
	}
}

func TestClickInvalidRequest(t *testing.T) {
	ts := testutil.NewServer(t)
	clickFixture(t, ts)
	bad := []obj{
		{"product": "demoapp", "ref": "alice"},
		{"product": "demoapp", "ref": "Al Ice", "visitor_id": "v-1"},
		{"product": "demoapp", "ref": "alice", "visitor_id": "bad id!"},
		{"product": "demoapp", "ref": "alice", "visitor_id": strings.Repeat("a", 65)},
		{"product": "", "ref": "alice", "visitor_id": "v-1"},
	}
	for i, b := range bad {
		t.Run(fmt.Sprint(i), func(t *testing.T) { wantStatus(t, postClick(ts, demoOrigin, b), 400, "invalid_request") })
	}
}

func TestClickInactivePartner(t *testing.T) {
	ts := testutil.NewServer(t)
	clickFixture(t, ts)
	applied(t, ts, "u-app", "applied-one")
	sus := applied(t, ts, "u-sus", "suspended-one")
	adminPost(t, ts, sus, "approve", nil, 200, "")
	adminPost(t, ts, sus, "suspend", obj{"mode": "all"}, 200, "")
	for _, ref := range []string{"applied-one", "suspended-one", "nobody-here"} {
		b := clickBody("v-1")
		b["ref"] = ref
		wantStatus(t, postClick(ts, demoOrigin, b), 404, "unknown_partner_or_product")
	}
	b := clickBody("v-1")
	b["product"] = "nope"
	wantStatus(t, postClick(ts, demoOrigin, b), 404, "unknown_partner_or_product")
	if clickRows(t, ts) != 0 {
		t.Fatal("click stored")
	}
}

func TestClickDedup24h(t *testing.T) {
	ts := testutil.NewServer(t)
	clickFixture(t, ts)
	first := decode[obj](t, postClick(ts, demoOrigin, clickBody("v-1")))["click_id"]
	ts.Clock.Advance(24 * time.Hour)
	resp := postClick(ts, demoOrigin, clickBody("v-1"))
	wantStatus(t, resp, 201, "")
	if got := decode[obj](t, resp)["click_id"]; got != first {
		t.Fatalf("within 24h: %v != %v", got, first)
	}
	if clickRows(t, ts) != 1 {
		t.Fatalf("rows = %d", clickRows(t, ts))
	}
	other := decode[obj](t, postClick(ts, demoOrigin, clickBody("v-2")))["click_id"]
	if other == first {
		t.Fatal("other visitor got the same click")
	}
	ts.Clock.Advance(time.Second)
	if got := decode[obj](t, postClick(ts, demoOrigin, clickBody("v-1")))["click_id"]; got == first {
		t.Fatal("after 24h+1s the click id repeats")
	}
}

func TestClickRateLimit(t *testing.T) {
	ts := testutil.NewServer(t)
	clickFixture(t, ts)
	for i := 1; i <= 60; i++ {
		wantStatus(t, postClick(ts, demoOrigin, clickBody("v-1")), 201, "")
	}
	wantStatus(t, postClick(ts, demoOrigin, clickBody("v-1")), 429, "rate_limited")
	ts.Clock.Advance(2 * time.Second)
	wantStatus(t, postClick(ts, demoOrigin, clickBody("v-1")), 201, "")
}

func TestClickRateLimitUsesForwardedForFromTrustedProxy(t *testing.T) {
	ts := testutil.NewServer(t, func(ts *testutil.TS) { ts.Deps.TrustedProxies = testutil.Prefixes("127.0.0.0/8") })
	clickFixture(t, ts)
	post := func(xff string) *http.Response {
		return ts.DoH("POST", "/v1/clicks", "", map[string]string{"Origin": demoOrigin, "X-Forwarded-For": xff}, clickBody("v-1"))
	}
	for i := 0; i < 60; i++ {
		wantStatus(t, post("9.9.9.9, 1.1.1.1"), 201, "")
	}
	wantStatus(t, post("6.6.6.6, 1.1.1.1"), 429, "rate_limited") // last entry decides, not the client-supplied first
	wantStatus(t, post("6.6.6.6, 2.2.2.2"), 201, "")
}

func TestClickIgnoresForwardedForFromUntrustedPeer(t *testing.T) {
	ts := testutil.NewServer(t) // no trusted proxies
	clickFixture(t, ts)
	for i := 0; i < 60; i++ {
		wantStatus(t, ts.DoH("POST", "/v1/clicks", "", map[string]string{"Origin": demoOrigin, "X-Forwarded-For": fmt.Sprintf("10.0.0.%d", i)}, clickBody("v-1")), 201, "")
	}
	wantStatus(t, ts.DoH("POST", "/v1/clicks", "", map[string]string{"Origin": demoOrigin, "X-Forwarded-For": "10.9.9.9"}, clickBody("v-1")), 429, "rate_limited")
}

func TestClickStoresNoIP(t *testing.T) {
	ts := testutil.NewServer(t)
	rows, err := ts.DB.Query(`SELECT name FROM pragma_table_info('clicks')`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		if n := strings.ToLower(name); strings.Contains(n, "ip") || strings.Contains(n, "agent") || n == "ua" {
			t.Fatalf("clicks has column %q", name)
		}
	}
}

func TestPreflight(t *testing.T) {
	ts := testutil.NewServer(t)
	clickFixture(t, ts)
	// An inactive product's origins do not count.
	off := productBody(createIssuer(t, ts, "OF"), "offline")
	off["allowed_origins"] = []string{"https://offline.example"}
	off["active"] = false
	createProduct(t, ts, off)

	resp := ts.DoH("OPTIONS", "/v1/clicks", "", map[string]string{"Origin": demoOrigin, "Access-Control-Request-Method": "POST"}, nil)
	if resp.StatusCode != 204 {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	h := resp.Header
	if h.Get("Access-Control-Allow-Origin") != demoOrigin || !strings.Contains(h.Get("Access-Control-Allow-Methods"), "POST") ||
		!strings.Contains(strings.ToLower(h.Get("Access-Control-Allow-Headers")), "content-type") || !strings.Contains(h.Get("Vary"), "Origin") {
		t.Fatalf("headers: %v", h)
	}
	for _, o := range []string{"https://evil.example", "https://offline.example", ""} {
		resp := ts.DoH("OPTIONS", "/v1/clicks", "", map[string]string{"Origin": o}, nil)
		wantStatus(t, resp, 403, "origin_not_allowed")
	}
}

func TestServeSnippet(t *testing.T) {
	ts := testutil.NewServer(t)
	resp := ts.Do("GET", "/s.js", "", nil)
	if resp.StatusCode != 200 || resp.Header.Get("Cache-Control") != "public, max-age=3600" ||
		!strings.HasPrefix(resp.Header.Get("Content-Type"), "text/javascript") {
		t.Fatalf("status %d, headers %v", resp.StatusCode, resp.Header)
	}
	var sb strings.Builder
	if _, err := io.Copy(&sb, resp.Body); err != nil || !strings.Contains(sb.String(), "/v1/clicks") {
		t.Fatalf("body: %v", err)
	}
}

func TestClickConcurrentDedup(t *testing.T) {
	ts := testutil.NewServer(t)
	clickFixture(t, ts)
	const n = 20
	ids := make(chan string, n)
	for i := 0; i < n; i++ {
		go func() {
			resp := ts.DoH("POST", "/v1/clicks", "", map[string]string{"Origin": demoOrigin}, clickBody("v-1"))
			if resp.StatusCode != 201 {
				ids <- fmt.Sprint("status ", resp.StatusCode)
				return
			}
			ids <- decode[obj](t, resp)["click_id"].(string)
		}()
	}
	seen := map[string]bool{}
	for i := 0; i < n; i++ {
		seen[<-ids] = true
	}
	if len(seen) != 1 || clickRows(t, ts) != 1 {
		t.Fatalf("distinct ids %v, rows %d", seen, clickRows(t, ts))
	}
}

func TestClickBadForwardedForFallsBackToPeer(t *testing.T) {
	ts := testutil.NewServer(t, func(ts *testutil.TS) { ts.Deps.TrustedProxies = testutil.Prefixes("127.0.0.0/8") })
	clickFixture(t, ts)
	for i := 0; i < 60; i++ {
		wantStatus(t, ts.DoH("POST", "/v1/clicks", "", map[string]string{"Origin": demoOrigin, "X-Forwarded-For": "1.1.1.1, garbage"}, clickBody("v-1")), 201, "")
	}
	wantStatus(t, ts.DoH("POST", "/v1/clicks", "", map[string]string{"Origin": demoOrigin, "X-Forwarded-For": "1.1.1.1,"}, clickBody("v-1")), 429, "rate_limited")
}

// The click endpoint is public: a huge body must be refused before it is read into memory.
func TestClickBodyOverLimitRejected(t *testing.T) {
	ts := testutil.NewServer(t)
	clickFixture(t, ts)
	b := clickBody("v-1")
	b["path"] = strings.Repeat("a", 2<<20)
	resp := postClick(ts, demoOrigin, b)
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want 413", resp.StatusCode)
	}
	if n := clickRows(t, ts); n != 0 {
		t.Fatalf("%d clicks stored", n)
	}
}
