// Package httpjson writes JSON responses and the API error model (spec 009):
// {"error": {"code": "...", "message": "...", "fields": {...}}}.
package httpjson

import (
	"encoding/json"
	"errors"
	"net/http"
)

var codes = map[int]string{
	http.StatusBadRequest:          "bad_request",
	http.StatusUnauthorized:        "unauthorized",
	http.StatusForbidden:           "forbidden",
	http.StatusNotFound:            "not_found",
	http.StatusMethodNotAllowed:    "method_not_allowed",
	http.StatusConflict:            "conflict",
	http.StatusUnprocessableEntity: "validation_failed",
	http.StatusServiceUnavailable:  "unavailable",
	http.StatusNotImplemented:      "not_implemented",
}

func Write(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

// Error writes the error model; fields may be nil.
func Error(w http.ResponseWriter, status int, msg string, fields map[string]string) {
	code, ok := codes[status]
	if !ok {
		code = "internal"
	}
	body := map[string]any{"code": code, "message": msg}
	if len(fields) > 0 {
		body["fields"] = fields
	}
	Write(w, status, map[string]any{"error": body})
}

// Decode reads a JSON body (max 1 MiB, unknown fields rejected). On failure
// it writes a 400 and returns false.
func Decode(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		var mb *http.MaxBytesError
		if errors.As(err, &mb) {
			Error(w, http.StatusRequestEntityTooLarge, "body too large", nil)
		} else {
			Error(w, http.StatusBadRequest, "invalid JSON body: "+err.Error(), nil)
		}
		return false
	}
	return true
}
