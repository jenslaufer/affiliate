package httpapi

import (
	"encoding/base64"
	"net/http"
)

const (
	defaultLimit = 50
	maxLimit     = 200
)

// pageLimit applies the default and validates the bound of the limit query parameter.
func pageLimit(limit *int) (int, error) {
	if limit == nil {
		return defaultLimit, nil
	}
	if *limit < 1 || *limit > maxLimit {
		return 0, errInvalid("limit must be 1..200")
	}
	return *limit, nil
}

// encodeCursor makes the opaque cursor of the last returned ID.
func encodeCursor(id string) string { return base64.RawURLEncoding.EncodeToString([]byte(id)) }

// decodeCursor returns the ID in cursor; a nil or empty cursor yields "".
func decodeCursor(cursor *string) (string, error) {
	if cursor == nil || *cursor == "" {
		return "", nil
	}
	b, err := base64.RawURLEncoding.DecodeString(*cursor)
	if err != nil || len(b) == 0 {
		return "", Problem(http.StatusBadRequest, "invalid_request", "invalid cursor")
	}
	return string(b), nil
}
