package response

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func decode(t *testing.T, rec *httptest.ResponseRecorder) Envelope {
	t.Helper()
	var e Envelope
	if err := json.Unmarshal(rec.Body.Bytes(), &e); err != nil {
		t.Fatalf("body %q: %v", rec.Body.String(), err)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
		t.Fatalf("content type %q", ct)
	}
	return e
}

func TestEnvelopes(t *testing.T) {
	cases := []struct {
		name   string
		write  func(http.ResponseWriter)
		status int
		code   string
		ok     bool
	}{
		{"success", func(w http.ResponseWriter) { Success(w, 201, map[string]int{"n": 1}) }, 201, CodeOK, true},
		{"unauthorized", Unauthorized, 401, CodeUnauthorized, false},
		{"forbidden", Forbidden, 403, CodeForbidden, false},
		{"internal", func(w http.ResponseWriter) { Internal(w, "req-1") }, 500, CodeInternal, false},
		{"validation", func(w http.ResponseWriter) { ValidationError(w, []FieldError{{Field: "email"}}) }, 422, CodeValidationFailed, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			tc.write(rec)
			e := decode(t, rec)
			if rec.Code != tc.status || e.Code != tc.status || e.LangCode != tc.code || e.Success != tc.ok || e.Message == "" {
				t.Fatalf("got %d %+v", rec.Code, e)
			}
		})
	}
	rec := httptest.NewRecorder()
	Internal(rec, "req-1")
	if !strings.Contains(rec.Body.String(), `"request_id":"req-1"`) {
		t.Fatalf("500 without request id: %s", rec.Body)
	}
}

func TestTooManyRequests_RetryAfterInWholeSeconds(t *testing.T) {
	for d, want := range map[time.Duration]string{0: "1", 1500 * time.Millisecond: "2", time.Minute: "60"} {
		rec := httptest.NewRecorder()
		TooManyRequests(rec, d)
		if rec.Code != 429 || rec.Header().Get("Retry-After") != want || decode(t, rec).LangCode != CodeRateLimited {
			t.Errorf("%v: %d Retry-After %q", d, rec.Code, rec.Header().Get("Retry-After"))
		}
	}
}

func TestWrite_UnencodableDataStillSendsTheStatus(t *testing.T) {
	rec := httptest.NewRecorder()
	Success(rec, 200, make(chan int))
	if rec.Code != 200 {
		t.Fatalf("status %d", rec.Code)
	}
}

func TestReadJSON(t *testing.T) {
	type body struct {
		Email string `json:"email"`
	}
	cases := []struct {
		name string
		in   string
		want error
	}{
		{"valid", `{"email":"a@x.test"}`, nil},
		{"unknown field", `{"email":"a","is_admin":true}`, ErrBadJSON},
		{"trailing data", `{"email":"a"} {}`, ErrBadJSON},
		{"empty", ``, ErrBadJSON},
		{"wrong type", `{"email":1}`, ErrBadJSON},
		{"too large", `{"email":"` + strings.Repeat("a", MaxBodyBytes) + `"}`, ErrBodyTooLarge},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequestWithContext(t.Context(), "POST", "/", strings.NewReader(tc.in))
			rec := httptest.NewRecorder()
			var b body
			err := ReadJSON(rec, r, &b)
			if tc.want == nil {
				if err != nil || b.Email != "a@x.test" {
					t.Fatalf("%v %+v", err, b)
				}
				return
			}
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			out := httptest.NewRecorder()
			BadBody(out, err)
			wantStatus, wantCode := 400, CodeBadRequest
			if errors.Is(tc.want, ErrBodyTooLarge) {
				wantStatus, wantCode = 413, CodeBodyTooLarge
			}
			if out.Code != wantStatus || decode(t, out).LangCode != wantCode {
				t.Fatalf("BadBody = %d", out.Code)
			}
		})
	}
}
