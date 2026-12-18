package httpapi

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/jenslaufer/affiliate/backend/internal/api"
)

// problemError is an error that renders as an RFC 9457 problem+json response.
type problemError struct{ p api.Problem }

func (e *problemError) Error() string { return e.p.Code + ": " + e.p.Title }

// Problem returns an error that the strict error handler renders as problem+json.
// code is a stable snake_case string; detail may be empty.
func Problem(status int, code, detail string) error {
	p := api.Problem{Type: "about:blank", Title: http.StatusText(status), Status: status, Code: code}
	if detail != "" {
		p.Detail = &detail
	}
	return &problemError{p}
}

// writeError renders err as problem+json. Errors that are not a Problem become 500 internal.
func writeError(w http.ResponseWriter, err error) {
	var pe *problemError
	if !errors.As(err, &pe) {
		slog.Error("unhandled error", "err", err)
		pe = Problem(http.StatusInternalServerError, "internal", "").(*problemError)
	}
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(pe.p.Status)
	_ = json.NewEncoder(w).Encode(pe.p)
}

// writeBadRequest renders request decoding and parameter binding errors as 400 invalid_request.
// A malformed ID in the path names a resource that cannot exist, so it is 404 not_found.
func writeBadRequest(w http.ResponseWriter, _ *http.Request, err error) {
	var pe *api.InvalidParamFormatError
	if errors.As(err, &pe) && (pe.ParamName == "id" || pe.ParamName == "productId") {
		writeError(w, errNotFound())
		return
	}
	var me *http.MaxBytesError
	if errors.As(err, &me) {
		writeError(w, Problem(http.StatusRequestEntityTooLarge, "payload_too_large", "request body too large"))
		return
	}
	writeError(w, Problem(http.StatusBadRequest, "invalid_request", err.Error()))
}
