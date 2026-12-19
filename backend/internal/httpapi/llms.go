package httpapi

import (
	_ "embed"
	"net"
	"net/http"
	"strings"
)

//go:embed llms.txt
var llmsTemplate string

// llmsTxt renders the agent entry point for the instance at baseURL. It holds no program data.
func llmsTxt(baseURL string) []byte {
	return []byte(strings.ReplaceAll(llmsTemplate, "@BASE_URL@", baseURL))
}

// llmsBaseURL derives the instance URL from the request: https, except plain http on loopback.
// An empty Host counts as localhost.
func llmsBaseURL(r *http.Request) string {
	authority := r.Host
	if authority == "" {
		authority = "localhost"
	}
	host, _, err := net.SplitHostPort(authority)
	if err != nil {
		host = strings.Trim(authority, "[]")
	}
	scheme := "https"
	if r.TLS == nil && (host == "localhost" || host == "127.0.0.1" || host == "::1") {
		scheme = "http"
	}
	return scheme + "://" + authority
}

func llmsHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store") // the body echoes the request Host
	_, _ = w.Write(llmsTxt(llmsBaseURL(r)))
}
