package handler

import (
	"context"
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/go-chi/chi/v5"

	"github.com/mstgnz/starter-kit/api/internal/domain"
	"github.com/mstgnz/starter-kit/api/internal/middleware"
	"github.com/mstgnz/starter-kit/api/internal/platform/ratelimit"
	"github.com/mstgnz/starter-kit/api/internal/platform/response"
	"github.com/mstgnz/starter-kit/api/internal/service"
)

type recLog struct {
	mu     sync.Mutex
	events []string
}

func (l *recLog) Error(_ context.Context, event, _ string, _ ...slog.Attr) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.events = append(l.events, event)
}

// stub answers every service interface of this package with err, or the canned values.
type stub struct {
	err     error
	user    domain.User
	page    domain.UserPage
	perms   []string
	roles   []domain.Role
	keys    []string
	gotArgs []any
}

func (s *stub) rec(args ...any) { s.gotArgs = args }

func (s *stub) Login(_ context.Context, email, password, ip string) (service.Session, error) {
	s.rec(email, password, ip)
	return service.Session{AccessToken: "acc", RefreshToken: "ref", User: s.user}, s.err
}
func (s *stub) Refresh(_ context.Context, raw, ip string) (service.Session, error) {
	s.rec(raw, ip)
	return service.Session{AccessToken: "acc2", RefreshToken: "ref2", User: s.user}, s.err
}
func (s *stub) Logout(_ context.Context, raw string) error { s.rec(raw); return s.err }
func (s *stub) RequestReset(_ context.Context, email, ip string) {
	s.rec(email, ip)
}
func (s *stub) CompleteToken(_ context.Context, raw, password, ip string) error {
	s.rec(raw, password, ip)
	return s.err
}
func (s *stub) Me(context.Context, service.Principal) (domain.User, []string, error) {
	return s.user, s.perms, s.err
}
func (s *stub) ChangePassword(_ context.Context, _ service.Principal, current, next string) error {
	s.rec(current, next)
	return s.err
}
func (s *stub) List(_ context.Context, after *domain.UserID, limit int) (domain.UserPage, error) {
	s.rec(after, limit)
	return s.page, s.err
}
func (s *stub) Get(context.Context, domain.UserID) (service.UserDetail, error) {
	return service.UserDetail{User: s.user, Roles: s.keys}, s.err
}
func (s *stub) Invite(_ context.Context, _ service.Principal, email, name string) (domain.User, error) {
	s.rec(email, name)
	return s.user, s.err
}
func (s *stub) ResendInvite(_ context.Context, _ service.Principal, id domain.UserID) error {
	s.rec(id)
	return s.err
}
func (s *stub) Update(_ context.Context, _ service.Principal, id domain.UserID, name *string, status *domain.UserStatus) (domain.User, error) {
	s.rec(id, name, status)
	return s.user, s.err
}
func (s *stub) SetRoles(_ context.Context, _ service.Principal, _ domain.UserID, keys []string) ([]string, error) {
	s.rec(keys)
	return s.keys, s.err
}
func (s *stub) Roles(context.Context) ([]domain.Role, error) { return s.roles, s.err }

type result struct {
	status int
	env    response.Envelope
	raw    string
}

// call serves one request through a chi router so path parameters resolve, with a
// principal unless anonymous.
func call(t *testing.T, method, pattern, path, body string, h http.HandlerFunc, anonymous bool) result {
	t.Helper()
	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	if !anonymous {
		r.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				next.ServeHTTP(w, req.WithContext(middleware.WithPrincipal(req.Context(), service.Principal{UserID: uuid.NewV7()})))
			})
		})
	}
	r.MethodFunc(method, pattern, h)
	req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	var env response.Envelope
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("%s %s: body %q: %v", method, path, rec.Body, err)
	}
	return result{status: rec.Code, env: env, raw: rec.Body.String()}
}

func sampleUser() domain.User {
	now := time.Now().UTC()
	//nolint:gosec // G101: the hash is a marker the DTO test looks for, not a credential
	return domain.User{
		ID: uuid.NewV7(), Email: "a@x.test", Name: "A", Status: domain.UserActive,
		PasswordHash: "$2a$12$secret-hash", TokensValidAfter: now, CreatedAt: now, UpdatedAt: now,
	}
}

func TestWriteError_MapsSentinelsLimitsAndTheUnknown(t *testing.T) {
	specs := []errorSpec{
		{err: service.ErrEmailTaken, status: 409, code: CodeEmailTaken, message: "taken"},
		{err: service.ErrInvalidEmail, code: CodeInvalidEmail, message: "bad", field: "email"},
	}
	serve := func(err error) (*httptest.ResponseRecorder, *recLog) {
		log := &recLog{}
		rec := httptest.NewRecorder()
		r := httptest.NewRequestWithContext(t.Context(), "GET", "/", nil)
		middleware.RequestID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			writeError(w, r, log, "x.error.unknown", specs, err)
		})).ServeHTTP(rec, r)
		return rec, log
	}
	if rec, _ := serve(errors.Join(errors.New("ctx"), service.ErrEmailTaken)); rec.Code != 409 || !strings.Contains(rec.Body.String(), CodeEmailTaken) {
		t.Fatalf("wrapped sentinel: %d %s", rec.Code, rec.Body)
	}
	if rec, _ := serve(service.ErrInvalidEmail); rec.Code != 422 || !strings.Contains(rec.Body.String(), `"field":"email"`) {
		t.Fatalf("field sentinel: %d %s", rec.Code, rec.Body)
	}
	if rec, _ := serve(&ratelimit.Exceeded{Name: "x", RetryAfter: time.Second}); rec.Code != 429 {
		t.Fatalf("limit: %d", rec.Code)
	}
	rec, log := serve(errors.New("db down"))
	if rec.Code != 500 || !slices.Contains(log.events, "x.error.unknown") || !strings.Contains(rec.Body.String(), rec.Header().Get("X-Request-Id")) {
		t.Fatalf("unknown: %d %s %v", rec.Code, rec.Body, log.events)
	}
}

func TestUserDTO_NeverCarriesTheHashOrTheFloor(t *testing.T) {
	b, err := json.Marshal(toUserDTO(sampleUser()))
	if err != nil {
		t.Fatal(err)
	}
	for _, leak := range []string{"secret-hash", "password", "tokens_valid_after"} {
		if strings.Contains(string(b), leak) {
			t.Fatalf("DTO carries %q: %s", leak, b)
		}
	}
}

func TestAuthHandlers(t *testing.T) {
	u := sampleUser()
	t.Run("login", func(t *testing.T) {
		s := &stub{user: u}
		res := call(t, "POST", "/login", "/login", `{"email":"a@x.test","password":"pw"}`, NewAuth(s, s, &recLog{}).Login, true)
		if res.status != 200 || !strings.Contains(res.raw, `"access_token":"acc"`) || strings.Contains(res.raw, "secret-hash") {
			t.Fatalf("%d %s", res.status, res.raw)
		}
		if s.gotArgs[0] != "a@x.test" || s.gotArgs[2] != "unknown" {
			t.Fatalf("args = %v", s.gotArgs)
		}
	})
	t.Run("login wrong credentials", func(t *testing.T) {
		s := &stub{err: service.ErrInvalidCredentials}
		res := call(t, "POST", "/login", "/login", `{"email":"a","password":"b"}`, NewAuth(s, s, &recLog{}).Login, true)
		if res.status != 401 || res.env.LangCode != CodeInvalidCredentials {
			t.Fatalf("%d %+v", res.status, res.env)
		}
	})
	t.Run("login unknown field", func(t *testing.T) {
		s := &stub{}
		res := call(t, "POST", "/login", "/login", `{"email":"a","password":"b","is_admin":true}`, NewAuth(s, s, &recLog{}).Login, true)
		if res.status != 400 || s.gotArgs != nil {
			t.Fatalf("%d, service called with %v", res.status, s.gotArgs)
		}
	})
	t.Run("refresh", func(t *testing.T) {
		s := &stub{user: u}
		h := NewAuth(s, s, &recLog{})
		if res := call(t, "POST", "/r", "/r", `{"refresh_token":"tok"}`, h.Refresh, true); res.status != 200 || !strings.Contains(res.raw, "acc2") {
			t.Fatalf("%d %s", res.status, res.raw)
		}
		s.err = service.ErrInvalidRefresh
		if res := call(t, "POST", "/r", "/r", `{"refresh_token":"tok"}`, h.Refresh, true); res.status != 401 || res.env.LangCode != CodeInvalidRefresh {
			t.Fatalf("%d %+v", res.status, res.env)
		}
		if res := call(t, "POST", "/r", "/r", `[]`, h.Refresh, true); res.status != 400 {
			t.Fatalf("bad body: %d", res.status)
		}
	})
	t.Run("logout", func(t *testing.T) {
		s := &stub{}
		h := NewAuth(s, s, &recLog{})
		if res := call(t, "POST", "/o", "/o", `{"refresh_token":"tok"}`, h.Logout, true); res.status != 200 || s.gotArgs[0] != "tok" {
			t.Fatalf("%d %v", res.status, s.gotArgs)
		}
		s.err = errors.New("db down")
		if res := call(t, "POST", "/o", "/o", `{"refresh_token":"tok"}`, h.Logout, true); res.status != 500 {
			t.Fatalf("db down: %d", res.status)
		}
		if res := call(t, "POST", "/o", "/o", `{`, h.Logout, true); res.status != 400 {
			t.Fatalf("bad body: %d", res.status)
		}
	})
	t.Run("forgot always 202", func(t *testing.T) {
		s := &stub{}
		h := NewAuth(s, s, &recLog{})
		if res := call(t, "POST", "/f", "/f", `{"email":"nobody@x.test"}`, h.ForgotPassword, true); res.status != 202 || s.gotArgs[0] != "nobody@x.test" {
			t.Fatalf("%d %v", res.status, s.gotArgs)
		}
		if res := call(t, "POST", "/f", "/f", `{"mail":"x"}`, h.ForgotPassword, true); res.status != 400 {
			t.Fatalf("bad body: %d", res.status)
		}
	})
	t.Run("complete", func(t *testing.T) {
		s := &stub{}
		h := NewAuth(s, s, &recLog{})
		body := `{"token":"t","password":"p"}`
		if res := call(t, "POST", "/c", "/c", body, h.CompletePassword, true); res.status != 200 {
			t.Fatalf("%d", res.status)
		}
		s.err = service.ErrWeakPassword
		if res := call(t, "POST", "/c", "/c", body, h.CompletePassword, true); res.status != 422 || !strings.Contains(res.raw, `"field":"password"`) {
			t.Fatalf("%d %s", res.status, res.raw)
		}
		s.err = service.ErrInvalidToken
		if res := call(t, "POST", "/c", "/c", body, h.CompletePassword, true); res.status != 400 || res.env.LangCode != CodeInvalidToken {
			t.Fatalf("%d %+v", res.status, res.env)
		}
		if res := call(t, "POST", "/c", "/c", `nope`, h.CompletePassword, true); res.status != 400 {
			t.Fatalf("bad body: %d", res.status)
		}
	})
}

func TestMeHandlers(t *testing.T) {
	u := sampleUser()
	s := &stub{user: u, perms: []string{"users.read"}}
	h := NewMe(s, s, &recLog{})
	if res := call(t, "GET", "/me", "/me", "", h.Get, false); res.status != 200 || !strings.Contains(res.raw, `"permissions":["users.read"]`) {
		t.Fatalf("%d %s", res.status, res.raw)
	}
	if res := call(t, "GET", "/me", "/me", "", h.Get, true); res.status != 401 {
		t.Fatalf("no principal: %d", res.status)
	}
	if res := call(t, "POST", "/pw", "/pw", `{}`, h.ChangePassword, true); res.status != 401 {
		t.Fatalf("no principal: %d", res.status)
	}
	s.err = service.ErrUserNotFound
	if res := call(t, "GET", "/me", "/me", "", h.Get, false); res.status != 401 {
		t.Fatalf("vanished user: %d", res.status)
	}
	body := `{"current_password":"a","new_password":"b"}`
	for err, want := range map[error]struct {
		status int
		frag   string
	}{
		nil:                        {200, `"success":true`},
		service.ErrWeakPassword:    {422, `"field":"new_password"`},
		service.ErrWrongPassword:   {422, `"field":"current_password"`},
		service.ErrPasswordChanged: {409, CodePasswordChanged},
		errors.New("db down"):      {500, response.CodeInternal},
	} {
		s.err = err
		if res := call(t, "POST", "/pw", "/pw", body, h.ChangePassword, false); res.status != want.status || !strings.Contains(res.raw, want.frag) {
			t.Errorf("%v: %d %s", err, res.status, res.raw)
		}
	}
	if res := call(t, "POST", "/pw", "/pw", `{"password":"x"}`, h.ChangePassword, false); res.status != 400 {
		t.Fatalf("bad body: %d", res.status)
	}
}

func TestUsersHandlers(t *testing.T) {
	u := sampleUser()
	id := u.ID.String()
	t.Run("list", func(t *testing.T) {
		next := uuid.NewV7()
		s := &stub{page: domain.UserPage{Users: []domain.User{u}, Next: &next}}
		h := NewUsers(s, &recLog{})
		res := call(t, "GET", "/users", "/users?limit=1&after="+id, "", h.List, false)
		// The page shape of the kit layer guide: {items, pagination}.
		if res.status != 200 || !strings.Contains(res.raw, `"items":[{"id":"`+id+`"`) ||
			!strings.Contains(res.raw, `"pagination":{"next_cursor":"`+next.String()+`"}`) || s.gotArgs[1] != 1 {
			t.Fatalf("%d %s %v", res.status, res.raw, s.gotArgs)
		}
		s.page = domain.UserPage{}
		if res := call(t, "GET", "/users", "/users", "", h.List, false); res.status != 200 || !strings.Contains(res.raw, `"items":[]`) || !strings.Contains(res.raw, `"pagination":{"next_cursor":null}`) {
			t.Fatalf("empty page: %s", res.raw)
		}
		for q, code := range map[string]string{"after=7": CodeInvalidCursor, "limit=0": CodeInvalidLimit, "limit=101": CodeInvalidLimit, "limit=x": CodeInvalidLimit} {
			if res := call(t, "GET", "/users", "/users?"+q, "", h.List, false); res.status != 422 || !strings.Contains(res.raw, code) {
				t.Errorf("%s: %d %s", q, res.status, res.raw)
			}
		}
		s.err = errors.New("db down")
		if res := call(t, "GET", "/users", "/users", "", h.List, false); res.status != 500 {
			t.Fatalf("db down: %d", res.status)
		}
	})
	t.Run("get", func(t *testing.T) {
		s := &stub{user: u, keys: []string{"viewer"}}
		h := NewUsers(s, &recLog{})
		if res := call(t, "GET", "/users/{id}", "/users/"+id, "", h.Get, false); res.status != 200 || !strings.Contains(res.raw, `"roles":["viewer"]`) {
			t.Fatalf("%d %s", res.status, res.raw)
		}
		if res := call(t, "GET", "/users/{id}", "/users/42", "", h.Get, false); res.status != 404 || res.env.LangCode != CodeUserNotFound {
			t.Fatalf("bad id: %d", res.status)
		}
		s.err = service.ErrUserNotFound
		if res := call(t, "GET", "/users/{id}", "/users/"+id, "", h.Get, false); res.status != 404 {
			t.Fatalf("unknown: %d", res.status)
		}
	})
	t.Run("invite", func(t *testing.T) {
		s := &stub{user: u}
		h := NewUsers(s, &recLog{})
		if res := call(t, "POST", "/users", "/users", `{"email":"a@x.test","name":"A"}`, h.Invite, false); res.status != 201 {
			t.Fatalf("%d", res.status)
		}
		s.err = service.ErrEmailTaken
		if res := call(t, "POST", "/users", "/users", `{"email":"a@x.test","name":"A"}`, h.Invite, false); res.status != 409 {
			t.Fatalf("taken: %d", res.status)
		}
		if res := call(t, "POST", "/users", "/users", `{"email":"a@x.test","role":"admin"}`, h.Invite, false); res.status != 400 {
			t.Fatalf("mass assignment: %d", res.status)
		}
		if res := call(t, "POST", "/users", "/users", `{}`, h.Invite, true); res.status != 401 {
			t.Fatalf("anonymous: %d", res.status)
		}
	})
	t.Run("resend", func(t *testing.T) {
		s := &stub{}
		h := NewUsers(s, &recLog{})
		if res := call(t, "POST", "/users/{id}/invite", "/users/"+id+"/invite", "", h.ResendInvite, false); res.status != 202 {
			t.Fatalf("%d", res.status)
		}
		s.err = service.ErrNotInvited
		if res := call(t, "POST", "/users/{id}/invite", "/users/"+id+"/invite", "", h.ResendInvite, false); res.status != 409 {
			t.Fatalf("not invited: %d", res.status)
		}
		if res := call(t, "POST", "/users/{id}/invite", "/users/x/invite", "", h.ResendInvite, false); res.status != 404 {
			t.Fatalf("bad id: %d", res.status)
		}
		if res := call(t, "POST", "/users/{id}/invite", "/users/"+id+"/invite", "", h.ResendInvite, true); res.status != 401 {
			t.Fatalf("anonymous: %d", res.status)
		}
	})
	t.Run("update", func(t *testing.T) {
		s := &stub{user: u}
		h := NewUsers(s, &recLog{})
		if res := call(t, "PATCH", "/users/{id}", "/users/"+id, `{"status":"disabled"}`, h.Update, false); res.status != 200 {
			t.Fatalf("%d", res.status)
		}
		if st := s.gotArgs[2].(*domain.UserStatus); st == nil || *st != domain.UserDisabled || s.gotArgs[1].(*string) != nil {
			t.Fatalf("args = %v", s.gotArgs)
		}
		for err, status := range map[error]int{service.ErrTargetAbove: 403, service.ErrInvalidStatus: 422, service.ErrCannotActivateInvited: 409} {
			s.err = err
			if res := call(t, "PATCH", "/users/{id}", "/users/"+id, `{"name":"B"}`, h.Update, false); res.status != status {
				t.Errorf("%v: %d", err, res.status)
			}
		}
		if res := call(t, "PATCH", "/users/{id}", "/users/"+id, `{"is_superuser":true}`, h.Update, false); res.status != 400 {
			t.Fatalf("mass assignment: %d", res.status)
		}
		if res := call(t, "PATCH", "/users/{id}", "/users/1", `{}`, h.Update, false); res.status != 404 {
			t.Fatalf("bad id: %d", res.status)
		}
		if res := call(t, "PATCH", "/users/{id}", "/users/"+id, `{}`, h.Update, true); res.status != 401 {
			t.Fatalf("anonymous: %d", res.status)
		}
	})
	t.Run("set roles", func(t *testing.T) {
		s := &stub{keys: []string{"viewer"}}
		h := NewUsers(s, &recLog{})
		path := "/users/" + id + "/roles"
		if res := call(t, "PUT", "/users/{id}/roles", path, `{"roles":["viewer"]}`, h.SetRoles, false); res.status != 200 || !strings.Contains(res.raw, `"roles":["viewer"]`) {
			t.Fatalf("%d %s", res.status, res.raw)
		}
		if res := call(t, "PUT", "/users/{id}/roles", path, `{}`, h.SetRoles, false); res.status != 422 || !strings.Contains(res.raw, CodeInvalidRoles) {
			t.Fatalf("missing roles: %d %s", res.status, res.raw)
		}
		if res := call(t, "PUT", "/users/{id}/roles", path, `{"roles":null}`, h.SetRoles, false); res.status != 422 {
			t.Fatalf("null roles: %d", res.status)
		}
		for err, status := range map[error]int{service.ErrRoleAboveCaller: 403, service.ErrUnknownRole: 422, service.ErrCannotTargetSelf: 403} {
			s.err = err
			if res := call(t, "PUT", "/users/{id}/roles", path, `{"roles":[]}`, h.SetRoles, false); res.status != status {
				t.Errorf("%v: %d", err, res.status)
			}
		}
		if res := call(t, "PUT", "/users/{id}/roles", path, `{"roles":"admin"}`, h.SetRoles, false); res.status != 400 {
			t.Fatalf("bad body: %d", res.status)
		}
		if res := call(t, "PUT", "/users/{id}/roles", "/users/z/roles", `{"roles":[]}`, h.SetRoles, false); res.status != 404 {
			t.Fatalf("bad id: %d", res.status)
		}
		if res := call(t, "PUT", "/users/{id}/roles", path, `{"roles":[]}`, h.SetRoles, true); res.status != 401 {
			t.Fatalf("anonymous: %d", res.status)
		}
	})
	t.Run("roles", func(t *testing.T) {
		s := &stub{roles: []domain.Role{{Key: "viewer", Name: "Viewer", Permissions: []string{"users.read"}}}}
		h := NewUsers(s, &recLog{})
		if res := call(t, "GET", "/roles", "/roles", "", h.Roles, false); res.status != 200 || !strings.Contains(res.raw, `"key":"viewer"`) {
			t.Fatalf("%d %s", res.status, res.raw)
		}
		s.err = errors.New("db down")
		if res := call(t, "GET", "/roles", "/roles", "", h.Roles, false); res.status != 500 {
			t.Fatalf("db down: %d", res.status)
		}
	})
}

type pingErr struct{ err error }

func (p pingErr) Ping(context.Context) error { return p.err }

func TestHealth(t *testing.T) {
	out := slog.New(slog.DiscardHandler)
	h := NewHealth(pingErr{}, "abc123", out)
	if res := call(t, "GET", "/healthz", "/healthz", "", h.Live, true); res.status != 200 || !strings.Contains(res.raw, `"commit":"abc123"`) {
		t.Fatalf("live: %d %s", res.status, res.raw)
	}
	if res := call(t, "GET", "/readyz", "/readyz", "", h.Ready, true); res.status != 200 {
		t.Fatalf("ready: %d", res.status)
	}
	down := NewHealth(pingErr{errors.New("refused")}, "abc123", out)
	if res := call(t, "GET", "/readyz", "/readyz", "", down.Ready, true); res.status != 503 || res.env.LangCode != response.CodeNotReady {
		t.Fatalf("not ready: %d %+v", res.status, res.env)
	}
}

// Every sentinel the service package declares is answered by an errorSpec table, so none
// can reach a client as a 500. Walks the sources: a new sentinel fails here until mapped.
func TestEverySentinelIsMapped(t *testing.T) {
	declared := sentinelNames(t, "../service")
	mapped := mappedNames(t, ".")
	// Answered outside the handler package, with the reason.
	elsewhere := map[string]string{
		"ErrUnauthenticated": "middleware.Authn answers it with a 401",
	}
	if len(declared) < 19 || len(mapped) < 18 {
		t.Fatalf("walked only %d sentinels and %d mappings", len(declared), len(mapped))
	}
	for _, name := range declared {
		if _, ok := elsewhere[name]; ok {
			continue
		}
		if !slices.Contains(mapped, name) {
			t.Errorf("service.%s is in no errorSpec table", name)
		}
	}
}

func TestLangCodes_EveryMappedCodeIsListed(t *testing.T) {
	codes := LangCodes()
	if len(codes) != len(slices.Compact(slices.Sorted(slices.Values(codes)))) {
		t.Fatal("LangCodes has duplicates")
	}
	for _, table := range [][]errorSpec{authErrors, meErrors, userErrors} {
		for _, s := range table {
			if !slices.Contains(codes, s.code) {
				t.Errorf("%s is not in LangCodes", s.code)
			}
			if s.field == "" && (s.status < 400 || s.status > 499) {
				t.Errorf("%s maps to status %d", s.code, s.status)
			}
		}
	}
}

// The panel shows each code's text from apiErrors in its message files; a code missing
// there reaches the user as the generic UNKNOWN text instead of its reason.
func TestLangCodes_EveryCodeHasPanelMessages(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("..", "..", "..", "panel", "messages", "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	codes := LangCodes()
	if len(files) < 2 || len(codes) < 30 {
		t.Fatalf("walked only %d message files and %d codes", len(files), len(codes))
	}
	for _, file := range files {
		raw, err := os.ReadFile(file) //nolint:gosec // G304: a path from the fixed glob above
		if err != nil {
			t.Fatal(err)
		}
		var messages struct {
			APIErrors map[string]string `json:"apiErrors"`
		}
		if err := json.Unmarshal(raw, &messages); err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		for _, code := range codes {
			if strings.TrimSpace(messages.APIErrors[code]) == "" {
				t.Errorf("%s has no apiErrors.%s", filepath.Base(file), code)
			}
		}
	}
}

// sentinelNames lists the exported Err* variables the non-test files of dir declare.
func sentinelNames(t *testing.T, dir string) []string {
	t.Helper()
	var names []string
	for _, f := range parseDir(t, dir) {
		for _, d := range f.Decls {
			g, ok := d.(*ast.GenDecl)
			if !ok || g.Tok != token.VAR {
				continue
			}
			for _, spec := range g.Specs {
				for _, n := range spec.(*ast.ValueSpec).Names {
					if strings.HasPrefix(n.Name, "Err") {
						names = append(names, n.Name)
					}
				}
			}
		}
	}
	return names
}

// mappedNames lists X for every `err: service.X` inside an errorSpec literal in dir.
func mappedNames(t *testing.T, dir string) []string {
	t.Helper()
	var names []string
	for _, f := range parseDir(t, dir) {
		ast.Inspect(f, func(n ast.Node) bool {
			lit, ok := n.(*ast.CompositeLit)
			if !ok {
				return true
			}
			if id, ok := lit.Type.(*ast.Ident); !ok || id.Name != "errorSpec" {
				return true
			}
			for _, el := range lit.Elts {
				kv, ok := el.(*ast.KeyValueExpr)
				if !ok || kv.Key.(*ast.Ident).Name != "err" {
					continue
				}
				if sel, ok := kv.Value.(*ast.SelectorExpr); ok {
					names = append(names, sel.Sel.Name)
				}
			}
			return true
		})
		// Table rows are written without the type name: []errorSpec{{err: ...}}.
		ast.Inspect(f, func(n ast.Node) bool {
			lit, ok := n.(*ast.CompositeLit)
			if !ok {
				return true
			}
			arr, ok := lit.Type.(*ast.ArrayType)
			if !ok {
				return true
			}
			if id, ok := arr.Elt.(*ast.Ident); !ok || id.Name != "errorSpec" {
				return true
			}
			for _, row := range lit.Elts {
				for _, el := range row.(*ast.CompositeLit).Elts {
					kv := el.(*ast.KeyValueExpr)
					if kv.Key.(*ast.Ident).Name == "err" {
						if sel, ok := kv.Value.(*ast.SelectorExpr); ok {
							names = append(names, sel.Sel.Name)
						}
					}
				}
			}
			return false
		})
	}
	return names
}

func parseDir(t *testing.T, dir string) []*ast.File {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	var files []*ast.File
	for _, p := range paths {
		if strings.HasSuffix(p, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, p, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, f)
	}
	return files
}
