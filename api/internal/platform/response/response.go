// Package response writes the JSON envelope every endpoint answers with and reads
// request bodies with a size cap.
package response

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"time"
)

// MaxBodyBytes caps every JSON request body (security.md §7).
const MaxBodyBytes = 1 << 20

// Lang codes of the transport: the ones any route can answer with. Business codes live
// in the handler package, whose LangCodes lists both sets.
const (
	CodeOK               = "OK"
	CodeBadRequest       = "BAD_REQUEST"
	CodeBodyTooLarge     = "BODY_TOO_LARGE"
	CodeValidationFailed = "VALIDATION_FAILED"
	CodeRateLimited      = "RATE_LIMITED"
	CodeUnauthorized     = "UNAUTHORIZED"
	CodeForbidden        = "FORBIDDEN"
	CodeNotFound         = "NOT_FOUND"
	CodeMethodNotAllowed = "METHOD_NOT_ALLOWED"
	CodeInternal         = "INTERNAL_ERROR"
	CodeNotReady         = "NOT_READY"
)

// TransportCodes lists every code above.
var TransportCodes = []string{
	CodeOK, CodeBadRequest, CodeBodyTooLarge, CodeValidationFailed, CodeRateLimited,
	CodeUnauthorized, CodeForbidden, CodeNotFound, CodeMethodNotAllowed, CodeInternal,
	CodeNotReady,
}

// Envelope is the shape of every JSON response. LangCode is the key the clients look up
// in their message files; Message is the English fallback.
type Envelope struct {
	Success  bool   `json:"success"`
	Code     int    `json:"code"`
	LangCode string `json:"lang_code"`
	Message  string `json:"message"`
	Data     any    `json:"data"`
}

// FieldError names one invalid input field.
type FieldError struct {
	Field    string `json:"field"`
	LangCode string `json:"lang_code"`
	Message  string `json:"message"`
}

// Success writes a successful envelope.
func Success(w http.ResponseWriter, status int, data any) {
	write(w, status, Envelope{Success: true, Code: status, LangCode: CodeOK, Message: "ok", Data: data})
}

// Unauthorized writes a 401 without detail.
func Unauthorized(w http.ResponseWriter) {
	ErrorWithCode(w, http.StatusUnauthorized, CodeUnauthorized, "authentication required", nil)
}

// Forbidden writes a 403 without detail.
func Forbidden(w http.ResponseWriter) {
	ErrorWithCode(w, http.StatusForbidden, CodeForbidden, "permission denied", nil)
}

// Internal writes a 500 carrying the request id, so a report can be matched to the log.
// The caller logs the cause first.
func Internal(w http.ResponseWriter, requestID string) {
	ErrorWithCode(w, http.StatusInternalServerError, CodeInternal, "internal error", map[string]string{"request_id": requestID})
}

// ErrorWithCode writes a failure the client shows to a person.
func ErrorWithCode(w http.ResponseWriter, status int, langCode, message string, data any) {
	write(w, status, Envelope{Success: false, Code: status, LangCode: langCode, Message: message, Data: data})
}

// ValidationError writes a 422 that lists the invalid fields.
func ValidationError(w http.ResponseWriter, fields []FieldError) {
	ErrorWithCode(w, http.StatusUnprocessableEntity, CodeValidationFailed, "some fields are invalid", fields)
}

// TooManyRequests writes a 429 with Retry-After in whole seconds, at least one.
func TooManyRequests(w http.ResponseWriter, retryAfter time.Duration) {
	secs := max(int((retryAfter+time.Second-1)/time.Second), 1)
	w.Header().Set("Retry-After", strconv.Itoa(secs))
	ErrorWithCode(w, http.StatusTooManyRequests, CodeRateLimited, "too many requests, try again later", nil)
}

func write(w http.ResponseWriter, status int, body Envelope) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		// The status line is already sent; the client sees a truncated body.
		slog.Warn("response encode failed", "error", err)
	}
}

// ErrBadJSON is returned by ReadJSON for a body that is not one valid JSON object of the
// expected shape, unknown fields included.
var ErrBadJSON = errors.New("bad json body")

// ErrBodyTooLarge is returned by ReadJSON when the body passes MaxBodyBytes.
var ErrBodyTooLarge = errors.New("body too large")

// ReadJSON decodes one JSON object into dst, refusing unknown fields, trailing data and
// bodies over MaxBodyBytes.
func ReadJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, MaxBodyBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			return ErrBodyTooLarge
		}
		return fmt.Errorf("%w: %w", ErrBadJSON, err)
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return fmt.Errorf("%w: trailing data", ErrBadJSON)
	}
	return nil
}

// BadBody answers a ReadJSON error.
func BadBody(w http.ResponseWriter, err error) {
	if errors.Is(err, ErrBodyTooLarge) {
		ErrorWithCode(w, http.StatusRequestEntityTooLarge, CodeBodyTooLarge, "request body too large", nil)
		return
	}
	ErrorWithCode(w, http.StatusBadRequest, CodeBadRequest, "malformed request body", nil)
}
