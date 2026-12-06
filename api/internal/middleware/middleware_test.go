package middleware

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	chimw "github.com/go-chi/chi/v5/middleware"
	"github.com/mstgnz/grantz"

	"github.com/mstgnz/starter-kit/api/internal/platform/clientip"
	"github.com/mstgnz/starter-kit/api/internal/platform/ratelimit"
	"github.com/mstgnz/starter-kit/api/internal/service"
)

type recLog struct {
	mu     sync.Mutex
	events []string
}

func (l *recLog) Error(_ context.Context, event, _ string, _ ...slog.Attr) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.events = append(l.events, "error:"+event)
}

func (l *recLog) Security(_ context.Context, event, _ string, _ ...slog.Attr) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.events = append(l.events, "security:"+event)
}

func (l *recLog) has(e string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Contains(l.events, e)
}

var ok = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })

func TestRequestID_FreshPerRequestAndIgnoresTheClient(t *testing.T) {
	var seen []string
	h := RequestID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, RequestIDFrom(r.Context()))
	}))
	for range 2 {
		r := httptest.NewRequestWithContext(t.Context(), "GET", "/", nil)
		r.Header.Set("X-Request-Id", "client-chosen")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		if rec.Header().Get("X-Request-Id") != seen[len(seen)-1] {
			t.Fatal("header and context disagree")
		}
	}
	if seen[0] == "client-chosen" || seen[0] == seen[1] {
		t.Fatalf("ids = %v", seen)
	}
	if _, err := uuid.Parse(seen[0]); err != nil {
		t.Fatalf("id %q is not a uuid", seen[0])
	}
	if RequestIDFrom(context.Background()) != "" || ClientIPFrom(context.Background()) != "unknown" {
		t.Fatal("defaults outside a request")
	}
}

func TestClientIP_StoresTheResolvedAddress(t *testing.T) {
	var got string
	h := ClientIP(clientip.Resolver{TrustedHops: 1})(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		got = ClientIPFrom(r.Context())
	}))
	r := httptest.NewRequestWithContext(t.Context(), "GET", "/", nil)
	r.Header.Set("X-Forwarded-For", "6.6.6.6, 203.0.113.9")
	h.ServeHTTP(httptest.NewRecorder(), r)
	if got != "203.0.113.9" {
		t.Fatalf("ip = %q", got)
	}
}

// security.md §16: Recoverer outside, PanicLogger inside. The panic is kept AND the client
// gets a 500.
func TestPanicLogger_InsideRecoverer(t *testing.T) {
	log := &recLog{}
	h := chimw.Recoverer(PanicLogger(log)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom") })))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), "GET", "/boom", nil))
	if rec.Code != http.StatusInternalServerError || !log.has("error:http.panic") {
		t.Fatalf("status %d, events %v", rec.Code, log.events)
	}
}

func TestPanicLogger_AbortHandlerIsNotAnError(t *testing.T) {
	log := &recLog{}
	h := PanicLogger(log)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }))
	defer func() {
		if rec := recover(); rec != http.ErrAbortHandler { //nolint:errorlint // the panic value is compared
			t.Fatalf("recovered %v, want the abort re-panicked", rec)
		}
		if len(log.events) != 0 {
			t.Fatalf("abort logged: %v", log.events)
		}
	}()
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(t.Context(), "GET", "/", nil))
}

func TestPanicLogger_PassesThroughWithoutAPanic(t *testing.T) {
	log := &recLog{}
	rec := httptest.NewRecorder()
	PanicLogger(log)(ok).ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), "GET", "/", nil))
	if rec.Code != http.StatusNoContent || len(log.events) != 0 {
		t.Fatalf("status %d, events %v", rec.Code, log.events)
	}
}

func TestRequestLogger_OneLineWithoutTheQuery(t *testing.T) {
	var b bytes.Buffer
	out := slog.New(slog.NewJSONHandler(&b, nil))
	h := RequestID(RequestLogger(out)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTeapot)
		if _, err := fmt.Fprint(w, "hello"); err != nil {
			t.Error(err)
		}
	})))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(t.Context(), "GET", "/v1/x?token=secret-value", nil))
	line := b.String()
	for _, want := range []string{`"status":418`, `"bytes":5`, `"path":"/v1/x"`, `"method":"GET"`, `"request_id":"`} {
		if !strings.Contains(line, want) {
			t.Errorf("missing %s in %s", want, line)
		}
	}
	if strings.Contains(line, "secret-value") {
		t.Fatalf("query string logged: %s", line)
	}
}

func TestSecurityHeaders(t *testing.T) {
	for _, prod := range []bool{false, true} {
		rec := httptest.NewRecorder()
		SecurityHeaders(prod)(ok).ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), "GET", "/", nil))
		h := rec.Header()
		if h.Get("X-Content-Type-Options") != "nosniff" || h.Get("X-Frame-Options") != "DENY" ||
			h.Get("Cache-Control") != "no-store" || !strings.Contains(h.Get("Content-Security-Policy"), "frame-ancestors 'none'") ||
			h.Get("Referrer-Policy") != "no-referrer" {
			t.Fatalf("headers = %v", h)
		}
		if (h.Get("Strict-Transport-Security") != "") != prod {
			t.Fatalf("production=%v HSTS=%q", prod, h.Get("Strict-Transport-Security"))
		}
	}
}

type stubAuth struct {
	p   service.Principal
	err error
	got string
}

func (s *stubAuth) Authenticate(_ context.Context, token string) (service.Principal, error) {
	s.got = token
	return s.p, s.err
}

func TestAuthn(t *testing.T) {
	id := uuid.NewV7()
	cases := []struct {
		name   string
		header string
		err    error
		status int
	}{
		{"no header", "", nil, 401},
		{"basic scheme", "Basic abc", nil, 401},
		{"bearer without token", "Bearer   ", nil, 401},
		{"invalid token", "Bearer bad", service.ErrUnauthenticated, 401},
		{"lookup failed", "Bearer tok", errors.New("db down"), 500},
		{"valid, scheme case ignored", "bearer tok", nil, 204},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			auth := &stubAuth{p: service.Principal{UserID: id}, err: tc.err}
			log := &recLog{}
			var got service.Principal
			h := Authn(auth, log)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				got, _ = PrincipalFrom(r.Context())
				w.WriteHeader(http.StatusNoContent)
			}))
			r := httptest.NewRequestWithContext(t.Context(), "GET", "/", nil)
			if tc.header != "" {
				r.Header.Set("Authorization", tc.header)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, r)
			if rec.Code != tc.status {
				t.Fatalf("status %d, want %d", rec.Code, tc.status)
			}
			if tc.status == 204 && (got.UserID != id || auth.got != "tok") {
				t.Fatalf("principal %v, token %q", got, auth.got)
			}
			if tc.status == 500 && !log.has("error:auth.authenticate_failed") {
				t.Fatal("500 not logged")
			}
		})
	}
}

func TestGrantzHooks(t *testing.T) {
	id := uuid.NewV7()
	ctx := WithPrincipal(context.Background(), service.Principal{UserID: id, IsSuperuser: true})
	if got, ok := PrincipalUserID(ctx); !ok || got != id {
		t.Fatal("PrincipalUserID")
	}
	if !PrincipalIsSuperuser(ctx, id) {
		t.Fatal("superuser for own id")
	}
	if PrincipalIsSuperuser(ctx, uuid.NewV7()) {
		t.Fatal("superuser hook answered for another user's id")
	}
	plain := WithPrincipal(context.Background(), service.Principal{UserID: id})
	if PrincipalIsSuperuser(plain, id) || PrincipalIsSuperuser(context.Background(), id) {
		t.Fatal("superuser without the flag")
	}
	if _, ok := PrincipalUserID(context.Background()); ok {
		t.Fatal("user id outside a request")
	}
}

// grantStore is a grantz store with fixed grants per user.
type grantStore struct {
	grants map[uuid.UUID][]string
	err    error
}

func (g grantStore) LoadUserGrants(_ context.Context, id uuid.UUID) ([]grantz.Grant, error) {
	if g.err != nil {
		return nil, g.err
	}
	var out []grantz.Grant
	for _, k := range g.grants[id] {
		out = append(out, grantz.Grant{Key: k, Effect: grantz.EffectAllow, FromRole: true})
	}
	return out, nil
}

func (grantStore) SyncPermissions(context.Context, []grantz.Permission) ([]string, error) {
	return nil, nil
}

func TestPermissions_Require(t *testing.T) {
	reader, nobody, root := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	build := func(err error) (*Permissions, *recLog) {
		authz, e := grantz.NewOf(grantz.ConfigOf[uuid.UUID]{
			Store:     grantStore{grants: map[uuid.UUID][]string{reader: {"users.read"}}, err: err},
			UserID:    PrincipalUserID,
			Superuser: PrincipalIsSuperuser,
		})
		if e != nil {
			t.Fatal(e)
		}
		log := &recLog{}
		return NewPermissions(authz, log), log
	}
	call := func(p *Permissions, ctx context.Context) int {
		rec := httptest.NewRecorder()
		p.Require("users.read")(ok).ServeHTTP(rec, httptest.NewRequestWithContext(ctx, "GET", "/v1/users", nil))
		return rec.Code
	}
	p, log := build(nil)
	if code := call(p, WithPrincipal(context.Background(), service.Principal{UserID: reader})); code != 204 {
		t.Fatalf("holder: %d", code)
	}
	if code := call(p, WithPrincipal(context.Background(), service.Principal{UserID: root, IsSuperuser: true})); code != 204 {
		t.Fatalf("superuser: %d", code)
	}
	if code := call(p, WithPrincipal(context.Background(), service.Principal{UserID: nobody})); code != 403 || !log.has("security:authz.denied") {
		t.Fatalf("no grant: %d %v", code, log.events)
	}
	if code := call(p, context.Background()); code != 401 {
		t.Fatalf("no principal: %d", code)
	}
	broken, blog := build(errors.New("db down"))
	if code := call(broken, WithPrincipal(context.Background(), service.Principal{UserID: reader})); code != 500 || !blog.has("error:authz.resolve_failed") {
		t.Fatalf("store down: %d %v", code, blog.events)
	}
}

type stubChecker struct {
	err  error
	keys []string
}

func (s *stubChecker) Check(_ context.Context, name, key string) error {
	s.keys = append(s.keys, name+":"+key)
	return s.err
}

func TestRateLimit(t *testing.T) {
	serve := func(c *stubChecker, log *recLog) *httptest.ResponseRecorder {
		h := ClientIP(clientip.Resolver{})(RateLimit(c, "login_ip", log)(ok))
		r := httptest.NewRequestWithContext(t.Context(), "POST", "/v1/auth/login", nil)
		r.RemoteAddr = "192.0.2.10:5555"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec
	}
	c := &stubChecker{}
	if rec := serve(c, &recLog{}); rec.Code != 204 || c.keys[0] != "login_ip:192.0.2.10" {
		t.Fatalf("allowed: %d %v", rec.Code, c.keys)
	}
	log := &recLog{}
	rec := serve(&stubChecker{err: &ratelimit.Exceeded{Name: "login_ip", RetryAfter: 3 * time.Second}}, log)
	if rec.Code != 429 || rec.Header().Get("Retry-After") != "3" || !log.has("security:ratelimit.hit") {
		t.Fatalf("limited: %d %v", rec.Code, log.events)
	}
	log = &recLog{}
	if rec := serve(&stubChecker{err: errors.New("store down")}, log); rec.Code != 500 || !log.has("error:ratelimit.check_failed") {
		t.Fatalf("store down: %d %v", rec.Code, log.events)
	}
}
