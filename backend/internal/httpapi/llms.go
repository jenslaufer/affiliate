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
	return []byte(strings.ReplaceAll(llmsTemplate, "{{.}}", baseURL))
}

// llmsBaseURL derives the instance URL from the request: https, except plain http on loopback.
func llmsBaseURL(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.Host)
	if err != nil {
		host = r.Host
	}
	scheme := "https"
	if r.TLS == nil && (host == "localhost" || host == "127.0.0.1") {
		scheme = "http"
	}
	return scheme + "://" + r.Host
}

func llmsHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store") // the body echoes the request Host
	_, _ = w.Write(llmsTxt(llmsBaseURL(r)))
}
