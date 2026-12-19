package httpapi_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/pb33f/libopenapi"

	"github.com/jenslaufer/affiliate/backend/internal/api"
	"github.com/jenslaufer/affiliate/backend/internal/httpapi"
	"github.com/jenslaufer/affiliate/backend/internal/testutil"
)

// extraHandlers stands in for the hand routes that later tasks implement.
var extraHandlers = map[string]http.Handler{
	"GET /healthz":                       okHandler(),
	"GET /v1/openapi.yaml":               okHandler(),
	"GET /s.js":                          okHandler(),
	"GET /llms.txt":                      okHandler(),
	"POST /v1/webhooks/stripe/{account}": okHandler(),
}

func okHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
}

var pathParam = regexp.MustCompile(`\{[^}]+\}`)

func TestEveryOperationIsRouted(t *testing.T) {
	doc, err := libopenapi.NewDocument(api.SpecYAML)
	if err != nil {
		t.Fatal(err)
	}
	model, err := doc.BuildV3Model()
	if err != nil {
		t.Fatal(err)
	}
	h := httpapi.Handler(httpapi.New(httpapi.Deps{DB: testutil.NewDB(t), Now: time.Now}), extraHandlers)

	n := 0
	for path, item := range model.Model.Paths.PathItems.FromOldest() {
		for method := range item.GetOperations().FromOldest() {
			method = strings.ToUpper(method)
			url := pathParam.ReplaceAllString(path, "x")
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(method, url, strings.NewReader("{}")))
			// A handler's not_found carries a detail; the mux's own 404 does not.
			handlerNotFound := rec.Code == http.StatusNotFound && strings.Contains(rec.Body.String(), `"detail"`)
			if (rec.Code == http.StatusNotFound && !handlerNotFound) || rec.Code == http.StatusMethodNotAllowed {
				t.Errorf("%s %s: status %d, want routed", method, path, rec.Code)
			}
			n++
		}
	}
	if n == 0 {
		t.Fatal("spec has no operations")
	}
}

func TestUnmatchedRequestsAnswerProblem(t *testing.T) {
	h := httpapi.Handler(httpapi.New(httpapi.Deps{}), extraHandlers)
	for _, c := range []struct {
		method, path string
		status       int
		code         string
	}{
		{http.MethodGet, "/nope", 404, "not_found"},
		{http.MethodDelete, "/healthz", 405, "method_not_allowed"},
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(c.method, c.path, nil))
		var p api.Problem
		if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
			t.Fatalf("%s %s: %v (%s)", c.method, c.path, err, rec.Body)
		}
		if rec.Code != c.status || p.Code != c.code || rec.Header().Get("Content-Type") != "application/problem+json" {
			t.Errorf("%s %s: %d %q %q", c.method, c.path, rec.Code, p.Code, rec.Header().Get("Content-Type"))
		}
		if c.status == 405 && rec.Header().Get("Allow") == "" {
			t.Error("405 without Allow header")
		}
	}
}
