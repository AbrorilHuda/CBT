package httpapi

import (
	"net/http"
)

// Uniform JSON error format used by EVERY non-2xx API response:
//
//	{"error": "<human readable message>", "code": "<stable machine code>"}
//
// Some errors add extra fields (e.g. rate_limited adds retry_after_seconds). Clients must branch on `code`, not on `error`.
var defaultErrorCodes = map[int]string{
	http.StatusBadRequest:            "bad_request",
	http.StatusUnauthorized:          "unauthorized",
	http.StatusForbidden:             "forbidden",
	http.StatusNotFound:              "not_found",
	http.StatusMethodNotAllowed:      "method_not_allowed",
	http.StatusConflict:              "conflict",
	http.StatusRequestEntityTooLarge: "payload_too_large",
	http.StatusTooManyRequests:       "rate_limited",
	http.StatusInternalServerError:   "internal_error",
}

func writeError(w http.ResponseWriter, status int, msg string) {
	code := defaultErrorCodes[status]
	if code == "" {
		code = "error"
	}
	writeErrorCode(w, status, code, msg)
}

func writeErrorCode(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]any{"error": msg, "code": code})
}
