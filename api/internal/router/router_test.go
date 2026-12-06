package router

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/go-chi/chi/v5"
	"github.com/mstgnz/grantz"

	"github.com/mstgnz/starter-kit/api/internal/domain"
	"github.com/mstgnz/starter-kit/api/internal/handler"
	"github.com/mstgnz/starter-kit/api/internal/middleware"
	"github.com/mstgnz/starter-kit/api/internal/platform/ratelimit"
	"github.com/mstgnz/starter-kit/api/internal/service"
)

type recLog struct {
	mu     sync.Mutex
	events []string
}

func (l *recLog) add(e string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.events = append(l.events, e)
}

func (l *recLog) Error(_ context.Context, event, _ string, _ ...slog.Attr) { l.add("error:" + event) }
func (l *recLog) Security(_ context.Context, event, _ string, _ ...slog.Attr) {
	l.add("security:" + event)
}

func (l *recLog) has(e string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Contains(l.events, e)
}

// svc answers every handler interface with zero values.
type svc struct{}

func (svc) Login(context.Context, string, string, string) (service.Session, error) {
	return service.Session{}, nil
}
func (svc) Refresh(context.Context, string, string) (service.Session, error) {
	return service.Session{}, nil
}
func (svc) Logout(context.Context, string) error                        { return nil }
func (svc) RequestReset(context.Context, string, string)                {}
func (svc) CompleteToken(context.Context, string, string, string) error { return nil }
func (svc) Me(context.Context, service.Principal) (domain.User, []string, error) {
	return domain.User{}, nil, nil
}
func (svc) ChangePassword(context.Context, service.Principal, string, string) error { return nil }
func (svc) List(context.Context, *domain.UserID, int) (domain.UserPage, error) {
	return domain.UserPage{}, nil
}
func (svc) Get(context.Context, domain.UserID) (service.UserDetail, error) {
	return service.UserDetail{}, nil
}
func (svc) Invite(context.Context, service.Principal, string, string) (domain.User, error) {
	return domain.User{}, nil
}
func (svc) ResendInvite(context.Context, service.Principal, domain.UserID) error { return nil }
func (svc) Update(context.Context, service.Principal, domain.UserID, *string, *domain.UserStatus) (domain.User, error) {
	return domain.User{}, nil
}
func (svc) SetRoles(context.Context, service.Principal, domain.UserID, []string) ([]string, error) {
	return nil, nil
}
func (svc) Roles(context.Context) ([]domain.Role, error) { return nil, nil }

// tokenAuth accepts "valid" as a principal with no grants.
type tokenAuth struct{ id uuid.UUID }

func (a tokenAuth) Authenticate(_ context.Context, token string) (service.Principal, error) {
	if token == "valid" {
		return service.Principal{UserID: a.id}, nil
	}
	return service.Principal{}, service.ErrUnauthenticated
}

type noGrants struct{}

func (noGrants) LoadUserGrants(context.Context, uuid.UUID) ([]grantz.Grant, error) { return nil, nil }
func (noGrants) SyncPermissions(context.Context, []grantz.Permission) ([]string, error) {
	return nil, nil
}

type limiter struct{ all bool }

func (l limiter) Check(_ context.Context, name, _ string) error {
	if l.all {
		return &ratelimit.Exceeded{Name: name, RetryAfter: time.Second}
	}
	return nil
}

type pinger struct{ panics bool }

func (p pinger) Ping(context.Context) error {
	if p.panics {
		panic("ping exploded")
	}
	return nil
}

type fixture struct {
	t    *testing.T
	h    http.Handler
	log  *recLog
	logs *bytes.Buffer
}

func build(t *testing.T, limitAll, panicky bool) fixture {
	t.Helper()
	authz, err := grantz.NewOf(grantz.ConfigOf[uuid.UUID]{Store: noGrants{}, UserID: middleware.PrincipalUserID, Superuser: middleware.PrincipalIsSuperuser})
	if err != nil {
		t.Fatal(err)
	}
	log := &recLog{}
	var logs bytes.Buffer
	out := slog.New(slog.NewJSONHandler(&logs, nil))
	s := svc{}
	h := New(Deps{
		Auth: handler.NewAuth(s, s, log), Me: handler.NewMe(s, s, log), Users: handler.NewUsers(s, log),
		Health: handler.NewHealth(pinger{panics: panicky}, "test", out),
		Authn:  tokenAuth{id: uuid.NewV7()}, Permissions: middleware.NewPermissions(authz, log),
		Limits: limiter{all: limitAll}, Log: log, Slog: out,
	})
	return fixture{t: t, h: h, log: log, logs: &logs}
}

type walked struct{ method, pattern string }

func walk(t *testing.T, h http.Handler) []walked {
	t.Helper()
	var out []walked
	err := chi.Walk(h.(chi.Routes), func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		out = append(out, walked{method, strings.TrimSuffix(route, "/")})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(out) < 16 {
		t.Fatalf("walked only %d routes", len(out))
	}
	return out
}

func in(list []Route, w walked) bool {
	return slices.ContainsFunc(list, func(r Route) bool { return r.Method == w.method && r.Pattern == w.pattern })
}

func do(f fixture, method, path, token string) *httptest.ResponseRecorder {
	r := httptest.NewRequestWithContext(f.t.Context(), method, strings.ReplaceAll(path, "{id}", uuid.NewV7().String()), strings.NewReader("{}"))
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, r)
	return rec
}

// Every route outside PublicRoutes refuses a request without a valid token, and every
// entry of the list is a real route.
func TestWalk_EveryNonPublicRouteNeedsAToken(t *testing.T) {
	f := build(t, false, false)
	routes := walk(t, f.h)
	for _, p := range PublicRoutes {
		if !slices.Contains(routes, walked{p.Method, p.Pattern}) {
			t.Errorf("public route %s %s is not mounted", p.Method, p.Pattern)
		}
	}
	for _, r := range routes {
		if in(PublicRoutes, r) {
			if rec := do(f, r.method, r.pattern, ""); rec.Code == http.StatusUnauthorized {
				t.Errorf("public %s %s answered 401", r.method, r.pattern)
			}
			continue
		}
		for _, token := range []string{"", "forged"} {
			if rec := do(f, r.method, r.pattern, token); rec.Code != http.StatusUnauthorized {
				t.Errorf("%s %s with token %q: %d, want 401", r.method, r.pattern, token, rec.Code)
			}
		}
	}
}

// Every route that is neither public nor self-service refuses a valid caller who holds no
// permission.
func TestWalk_EveryStaffRouteNeedsAPermission(t *testing.T) {
	f := build(t, false, false)
	checked := 0
	for _, r := range walk(t, f.h) {
		if in(PublicRoutes, r) || in(SelfServiceRoutes, r) {
			continue
		}
		checked++
		if rec := do(f, r.method, r.pattern, "valid"); rec.Code != http.StatusForbidden {
			t.Errorf("%s %s without a permission: %d, want 403", r.method, r.pattern, rec.Code)
		}
	}
	if checked < 7 {
		t.Fatalf("checked only %d staff routes", checked)
	}
	if !f.log.has("security:authz.denied") {
		t.Fatal("denials not logged")
	}
	for _, r := range SelfServiceRoutes {
		if rec := do(f, r.Method, r.Pattern, "valid"); rec.Code == http.StatusForbidden || rec.Code == http.StatusUnauthorized {
			t.Errorf("self-service %s %s: %d", r.Method, r.Pattern, rec.Code)
		}
	}
}

// Every public route that takes a credential or sends mail carries an IP rate limit.
func TestWalk_EveryPublicAuthRouteIsRateLimited(t *testing.T) {
	f := build(t, true, false)
	probes := map[string]string{"/healthz": "probe, data-free", "/readyz": "probe, data-free"}
	for _, r := range PublicRoutes {
		if _, ok := probes[r.Pattern]; ok {
			continue
		}
		if rec := do(f, r.Method, r.Pattern, ""); rec.Code != http.StatusTooManyRequests {
			t.Errorf("%s %s: %d, want 429", r.Method, r.Pattern, rec.Code)
		}
	}
	if rec := do(f, http.MethodPost, "/v1/me/password", "valid"); rec.Code != http.StatusTooManyRequests {
		t.Errorf("password change: %d, want 429", rec.Code)
	}
}

// Every route that sends mail is mounted and answers 429 when its IP limit refuses, before
// the permission check, so a caller without the permission cannot spend the budget either.
func TestWalk_EveryMailRouteIsRateLimited(t *testing.T) {
	f := build(t, true, false)
	routes := walk(t, f.h)
	if len(MailRoutes) < 3 {
		t.Fatalf("only %d mail routes listed", len(MailRoutes))
	}
	for _, r := range MailRoutes {
		if !slices.Contains(routes, walked{r.Method, r.Pattern}) {
			t.Errorf("mail route %s %s is not mounted", r.Method, r.Pattern)
			continue
		}
		token := "valid"
		if in(PublicRoutes, walked{r.Method, r.Pattern}) {
			token = ""
		}
		if rec := do(f, r.Method, r.Pattern, token); rec.Code != http.StatusTooManyRequests {
			t.Errorf("%s %s: %d, want 429", r.Method, r.Pattern, rec.Code)
		}
	}
}

// security.md §16, pinned on the real router: a panic is kept AND answered 500, and the
// request line still records it.
func TestPanicIsLoggedAndAnswered(t *testing.T) {
	f := build(t, false, true)
	rec := do(f, http.MethodGet, "/readyz", "")
	if rec.Code != http.StatusInternalServerError || !f.log.has("error:http.panic") {
		t.Fatalf("status %d, events %v", rec.Code, f.log.events)
	}
	if !strings.Contains(f.logs.String(), `"status":500`) {
		t.Fatalf("request line missing the 500: %s", f.logs)
	}
}

func TestFallbacksAnswerInTheEnvelope(t *testing.T) {
	f := build(t, false, false)
	if rec := do(f, http.MethodGet, "/nope", ""); rec.Code != 404 || !strings.Contains(rec.Body.String(), `"lang_code":"NOT_FOUND"`) {
		t.Fatalf("404: %d %s", rec.Code, rec.Body)
	}
	if rec := do(f, http.MethodDelete, "/healthz", ""); rec.Code != 405 || !strings.Contains(rec.Body.String(), "METHOD_NOT_ALLOWED") {
		t.Fatalf("405: %d %s", rec.Code, rec.Body)
	}
	rec := do(f, http.MethodGet, "/healthz", "")
	if rec.Header().Get("X-Request-Id") == "" || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("headers = %v", rec.Header())
	}
}
