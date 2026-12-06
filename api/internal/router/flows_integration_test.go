//go:build integration

package router

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/mstgnz/grantz"
	"github.com/mstgnz/grantz/sqlstore"

	"github.com/mstgnz/starter-kit/api/internal/domain"
	"github.com/mstgnz/starter-kit/api/internal/handler"
	"github.com/mstgnz/starter-kit/api/internal/middleware"
	"github.com/mstgnz/starter-kit/api/internal/platform/accesstoken"
	"github.com/mstgnz/starter-kit/api/internal/platform/clientip"
	"github.com/mstgnz/starter-kit/api/internal/platform/logger"
	"github.com/mstgnz/starter-kit/api/internal/platform/mail"
	"github.com/mstgnz/starter-kit/api/internal/platform/ratelimit"
	"github.com/mstgnz/starter-kit/api/internal/platform/security"
	"github.com/mstgnz/starter-kit/api/internal/platform/worker"
	"github.com/mstgnz/starter-kit/api/internal/repository"
	"github.com/mstgnz/starter-kit/api/internal/service"
)

// The critical flows through the real router, services and database: the suite wires
// what cmd/api wires, with an in-memory mailer.

var flowStore *repository.Store

func TestMain(m *testing.M) { os.Exit(runFlows(m)) }

func runFlows(m *testing.M) int {
	dsn := os.Getenv("STARTER_TEST_DATABASE_URL")
	if dsn == "" {
		fmt.Fprintln(os.Stderr, "STARTER_TEST_DATABASE_URL is not set: run make test-db, then make test-integration")
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	s, err := repository.Open(ctx, dsn, repository.Options{
		MaxOpenConns: 20, MaxIdleConns: 20, ConnMaxLifetime: time.Minute, ConnMaxIdleTime: time.Minute,
		StatementTimeout: 5 * time.Second, IdleInTxTimeout: 10 * time.Second, LockTimeout: 3 * time.Second,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer func() {
		if err := s.Close(); err != nil {
			fmt.Fprintln(os.Stderr, err)
		}
	}()
	if err := refuseKeptData(ctx, s.DB()); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	flowStore = s
	code := m.Run()
	// The suite can outlast the boot deadline; the final reset gets its own.
	rctx, rcancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer rcancel()
	if err := resetDB(rctx, s.DB()); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return code
}

// refuseKeptData stops the suite before its first delete unless the database is a test
// database that holds no account.
func refuseKeptData(ctx context.Context, db *sql.DB) error {
	var name string
	var users int
	if err := db.QueryRowContext(ctx, `SELECT current_database()`).Scan(&name); err != nil {
		return err
	}
	if !strings.HasSuffix(name, "_test") {
		return fmt.Errorf("refusing database %q: the suite runs only on a *_test database", name)
	}
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM users`).Scan(&users); err != nil {
		return err
	}
	if users > 0 {
		return fmt.Errorf("refusing database %q: it holds %d users; recreate it with make test-db-down test-db", name, users)
	}
	return nil
}

// Children first, so no foreign key refuses a delete.
var resetStatements = []string{
	`DELETE FROM grantz_user_permissions`,
	`DELETE FROM grantz_user_roles`,
	`DELETE FROM grantz_role_permissions`,
	`DELETE FROM grantz_roles`,
	`DELETE FROM grantz_permissions`,
	`DELETE FROM system_logs`,
	`DELETE FROM action_tokens`,
	`DELETE FROM refresh_tokens`,
	`DELETE FROM users`,
}

func resetDB(ctx context.Context, db *sql.DB) error {
	for _, q := range resetStatements {
		if _, err := db.ExecContext(ctx, q); err != nil {
			return fmt.Errorf("%s: %w", q, err)
		}
	}
	return nil
}

const flowPassword = "correct horse battery staple"

type flowApp struct {
	t         *testing.T
	h         http.Handler
	db        *sql.DB
	log       *logger.Logger
	mail      *mail.Memory
	users     *service.UserService
	passwords *service.PasswordService
}

// newFlowApp resets the database and wires the API as cmd/api does.
func newFlowApp(t *testing.T) *flowApp {
	t.Helper()
	ctx := t.Context()
	s := flowStore
	if err := resetDB(ctx, s.DB()); err != nil {
		t.Fatal(err)
	}
	out := slog.New(slog.DiscardHandler)
	log := logger.New(out, middleware.RequestIDFrom, 256)
	log.Start(s)
	authz, err := grantz.NewOf(grantz.ConfigOf[uuid.UUID]{
		Store: sqlstore.NewOf[uuid.UUID](s.DB()), UserID: middleware.PrincipalUserID, Superuser: middleware.PrincipalIsSuperuser,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := authz.Sync(ctx, service.Catalogue); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SeedRoles(ctx, service.DefaultRoles); err != nil {
		t.Fatal(err)
	}
	signer, err := accesstoken.New([]byte("0123456789abcdef0123456789abcdef"), "starter-test", "starter-panel")
	if err != nil {
		t.Fatal(err)
	}
	buckets := ratelimit.NewMemory(time.Hour)
	limits, err := ratelimit.NewLimiter(buckets, service.RateLimits)
	if err != nil {
		t.Fatal(err)
	}
	pool, err := worker.New(worker.Config{Concurrency: 2, QueueSize: 16, TaskTimeout: 10 * time.Second,
		OnPanic: func(name string, rec any, _ []byte) { t.Errorf("task %s panicked: %v", name, rec) }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := pool.Shutdown(ctx); err != nil {
			t.Error(err)
		}
		buckets.Close()
		if err := log.Close(ctx); err != nil {
			t.Error(err)
		}
	})

	sender := &mail.Memory{}
	links := &service.Links{PanelBaseURL: "http://panel.test"}
	auth, err := service.NewAuthService(s, authz, signer, limits, log)
	if err != nil {
		t.Fatal(err)
	}
	passwords := service.NewPasswordService(s, links, pool, sender, limits, log)
	users := service.NewUserService(s, authz, links, pool, sender, limits, log)
	h := New(Deps{
		Auth: handler.NewAuth(auth, passwords, log), Me: handler.NewMe(users, passwords, log), Users: handler.NewUsers(users, log),
		Health: handler.NewHealth(s, "test", out), Authn: auth, Permissions: middleware.NewPermissions(authz, log),
		Limits: limits, Log: log, Slog: out, ClientIP: clientip.Resolver{},
	})
	return &flowApp{t: t, h: h, db: s.DB(), log: log, mail: sender, users: users, passwords: passwords}
}

type reply struct {
	status   int
	langCode string
	data     json.RawMessage
}

func (a *flowApp) call(method, path, token string, body any) reply {
	a.t.Helper()
	var payload string
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			a.t.Fatal(err)
		}
		payload = string(b)
	}
	r := httptest.NewRequestWithContext(a.t.Context(), method, path, strings.NewReader(payload))
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	a.h.ServeHTTP(rec, r)
	var env struct {
		LangCode string          `json:"lang_code"`
		Data     json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		a.t.Fatalf("%s %s: body %q: %v", method, path, rec.Body, err)
	}
	return reply{status: rec.Code, langCode: env.LangCode, data: env.Data}
}

func (a *flowApp) expect(r reply, status int) reply {
	a.t.Helper()
	if r.status != status {
		a.t.Fatalf("status %d (%s), want %d", r.status, r.langCode, status)
	}
	return r
}

type session struct {
	Access  string `json:"access_token"`
	Refresh string `json:"refresh_token"`
	User    struct {
		ID string `json:"id"`
	} `json:"user"`
}

func decode[T any](t *testing.T, raw json.RawMessage) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatalf("decode %s: %v", raw, err)
	}
	return v
}

func (a *flowApp) login(email, password string) session {
	a.t.Helper()
	r := a.expect(a.call("POST", "/v1/auth/login", "", map[string]string{"email": email, "password": password}), http.StatusOK)
	return decode[session](a.t, r.data)
}

func (a *flowApp) refresh(raw string) reply {
	return a.call("POST", "/v1/auth/refresh", "", map[string]string{"refresh_token": raw})
}

// linkToken waits for the newest mail to email and returns the token in its link.
func (a *flowApp) linkToken(email string, after int) string {
	a.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		var mine []mail.Message
		for _, m := range a.mail.Messages() {
			if m.To == email {
				mine = append(mine, m)
			}
		}
		if len(mine) > after {
			_, rest, ok := strings.Cut(mine[len(mine)-1].Text, "/set-password#token=")
			if !ok {
				a.t.Fatalf("no link in %q", mine[len(mine)-1].Text)
			}
			return strings.Fields(rest)[0]
		}
		time.Sleep(10 * time.Millisecond)
	}
	a.t.Fatalf("no mail to %s", email)
	return ""
}

// superuser creates the first account as `api invite-admin` does and signs it in.
func (a *flowApp) superuser() session {
	a.t.Helper()
	if _, err := a.users.InviteSuperuser(a.t.Context(), "root@x.test", "Root"); err != nil {
		a.t.Fatal(err)
	}
	tok := a.linkToken("root@x.test", 0)
	a.expect(a.call("POST", "/v1/auth/password/complete", "", map[string]string{"token": tok, "password": flowPassword}), http.StatusOK)
	return a.login("root@x.test", flowPassword)
}

// staff is invited by root through the API, given roles, and completes its invite.
func (a *flowApp) staff(root session, email string, roles ...string) string {
	a.t.Helper()
	r := a.expect(a.call("POST", "/v1/users", root.Access, map[string]string{"email": email, "name": "Staff"}), http.StatusCreated)
	id := decode[struct {
		ID string `json:"id"`
	}](a.t, r.data).ID
	a.expect(a.call("PUT", "/v1/users/"+id+"/roles", root.Access, map[string][]string{"roles": append([]string{}, roles...)}), http.StatusOK)
	tok := a.linkToken(email, 0)
	a.expect(a.call("POST", "/v1/auth/password/complete", "", map[string]string{"token": tok, "password": flowPassword}), http.StatusOK)
	return id
}

// waitForEvent returns once the drainer has kept n entries of event; background tasks
// log their outcome, so this is how a test knows they ran.
func (a *flowApp) waitForEvent(event string, n int) {
	a.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		var got int
		if err := a.db.QueryRowContext(a.t.Context(), `SELECT count(*) FROM system_logs WHERE event = $1`, event).Scan(&got); err != nil {
			a.t.Fatal(err)
		}
		if got >= n {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	a.t.Fatalf("%s was not kept %d times", event, n)
}

// keptEvents flushes the log queue and counts event; the logger takes no entry after it.
func (a *flowApp) keptEvents(event string) int {
	a.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := a.log.Close(ctx); err != nil {
		a.t.Fatal(err)
	}
	var n int
	if err := a.db.QueryRowContext(ctx, `SELECT count(*) FROM system_logs WHERE event = $1`, event).Scan(&n); err != nil {
		a.t.Fatal(err)
	}
	return n
}

func TestFlow_InviteToSignedInStaffWithItsPermissions(t *testing.T) {
	a := newFlowApp(t)
	root := a.superuser()
	me := a.expect(a.call("GET", "/v1/me", root.Access, nil), http.StatusOK)
	if perms := decode[struct {
		Permissions []string `json:"permissions"`
	}](t, me.data).Permissions; !slices.Equal(perms, service.CatalogueKeys()) {
		t.Fatalf("superuser permissions = %v", perms)
	}

	id := a.staff(root, "viewer@x.test", "viewer")
	viewer := a.login("viewer@x.test", flowPassword)
	me = a.expect(a.call("GET", "/v1/me", viewer.Access, nil), http.StatusOK)
	if perms := decode[struct {
		Permissions []string `json:"permissions"`
	}](t, me.data).Permissions; !slices.Equal(perms, []string{domain.PermUsersRead}) {
		t.Fatalf("viewer permissions = %v", perms)
	}
	// Two accounts, one per page: the cursor of the first page leads to the second, the last.
	type page struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
		Pagination struct {
			NextCursor *string `json:"next_cursor"`
		} `json:"pagination"`
	}
	first := decode[page](t, a.expect(a.call("GET", "/v1/users?limit=1", viewer.Access, nil), http.StatusOK).data)
	if len(first.Items) != 1 || first.Pagination.NextCursor == nil || *first.Pagination.NextCursor != first.Items[0].ID {
		t.Fatalf("first page = %+v", first)
	}
	last := decode[page](t, a.expect(a.call("GET", "/v1/users?limit=1&after="+*first.Pagination.NextCursor, viewer.Access, nil), http.StatusOK).data)
	if len(last.Items) != 1 || last.Items[0].ID == first.Items[0].ID || last.Pagination.NextCursor != nil {
		t.Fatalf("last page = %+v", last)
	}
	a.expect(a.call("GET", "/v1/users/"+id, viewer.Access, nil), http.StatusOK)
	a.expect(a.call("POST", "/v1/users", viewer.Access, map[string]string{"email": "x@x.test", "name": "X"}), http.StatusForbidden)
	a.expect(a.call("PUT", "/v1/users/"+root.User.ID+"/roles", viewer.Access, map[string][]string{"roles": {"admin"}}), http.StatusForbidden)
	a.expect(a.call("GET", "/v1/roles", viewer.Access, nil), http.StatusForbidden)

	// A used invite link does not work twice.
	tok := a.linkToken("viewer@x.test", 0)
	if r := a.call("POST", "/v1/auth/password/complete", "", map[string]string{"token": tok, "password": flowPassword}); r.status != http.StatusBadRequest || r.langCode != handler.CodeInvalidToken {
		t.Fatalf("second use: %d %s", r.status, r.langCode)
	}
	if n := a.keptEvents("authz.denied"); n != 3 {
		t.Fatalf("kept denials = %d", n)
	}
}

// Of 16 concurrent refreshes with one token exactly one gets a pair; the others are
// inside the reuse grace, so the family survives and the winner's token works.
func TestFlow_ConcurrentRefreshesGetOnePair(t *testing.T) {
	a := newFlowApp(t)
	root := a.superuser()
	const n = 16
	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		statuses = map[int]int{}
		winner   session
	)
	start := make(chan struct{})
	for range n {
		wg.Go(func() {
			<-start
			r := httptest.NewRequestWithContext(t.Context(), "POST", "/v1/auth/refresh", strings.NewReader(`{"refresh_token":"`+root.Refresh+`"}`))
			rec := httptest.NewRecorder()
			a.h.ServeHTTP(rec, r)
			mu.Lock()
			defer mu.Unlock()
			statuses[rec.Code]++
			if rec.Code == http.StatusOK {
				var env struct {
					Data session `json:"data"`
				}
				if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
					t.Error(err)
				}
				winner = env.Data
			}
		})
	}
	close(start)
	wg.Wait()
	if statuses[http.StatusOK] != 1 || statuses[http.StatusUnauthorized] != n-1 {
		t.Fatalf("statuses = %v", statuses)
	}
	a.expect(a.refresh(winner.Refresh), http.StatusOK)
}

// A rotated token shown again inside the grace is refused alone; shown after it, it ends
// the whole family (security-auth.md §3).
func TestFlow_ReuseAfterTheGraceRevokesTheFamily(t *testing.T) {
	a := newFlowApp(t)
	root := a.superuser()
	second := decode[session](t, a.expect(a.refresh(root.Refresh), http.StatusOK).data)
	a.expect(a.refresh(root.Refresh), http.StatusUnauthorized)
	third := decode[session](t, a.expect(a.refresh(second.Refresh), http.StatusOK).data)

	if _, err := a.db.ExecContext(t.Context(), `UPDATE refresh_tokens SET used_at = used_at - interval '1 minute' WHERE token_hash = $1`,
		security.HashToken(second.Refresh)); err != nil {
		t.Fatal(err)
	}
	a.expect(a.refresh(second.Refresh), http.StatusUnauthorized)
	a.expect(a.refresh(third.Refresh), http.StatusUnauthorized)
	if n := a.keptEvents("auth.refresh_reuse"); n != 1 {
		t.Fatalf("kept reuse events = %d", n)
	}
}

// A role change ends the staff member's access tokens and sessions at once, and a login
// right after the change is accepted: iat and the floor compare in microseconds.
func TestFlow_RoleChangeEndsAccessAndALoginRightAfterWorks(t *testing.T) {
	a := newFlowApp(t)
	root := a.superuser()
	id := a.staff(root, "staff@x.test", "viewer")
	before := a.login("staff@x.test", flowPassword)
	a.expect(a.call("GET", "/v1/users", before.Access, nil), http.StatusOK)

	for i, roles := range [][]string{{}, {"viewer"}, {}} {
		a.expect(a.call("PUT", "/v1/users/"+id+"/roles", root.Access, map[string][]string{"roles": roles}), http.StatusOK)
		a.expect(a.call("GET", "/v1/me", before.Access, nil), http.StatusUnauthorized)
		a.expect(a.refresh(before.Refresh), http.StatusUnauthorized)
		after := a.login("staff@x.test", flowPassword)
		if r := a.call("GET", "/v1/me", after.Access, nil); r.status != http.StatusOK {
			t.Fatalf("round %d: a login right after the change got %d", i, r.status)
		}
		before = after
	}
	a.expect(a.call("GET", "/v1/users", before.Access, nil), http.StatusForbidden)
}

func TestFlow_PasswordChangeEndsEverySession(t *testing.T) {
	a := newFlowApp(t)
	root := a.superuser()
	other := a.login("root@x.test", flowPassword)
	const next = "an entirely new passphrase"
	if r := a.call("POST", "/v1/me/password", root.Access, map[string]string{"current_password": "wrong one entirely", "new_password": next}); r.status != http.StatusUnprocessableEntity {
		t.Fatalf("wrong current: %d", r.status)
	}
	a.expect(a.call("POST", "/v1/me/password", root.Access, map[string]string{"current_password": flowPassword, "new_password": next}), http.StatusOK)
	for _, s := range []session{root, other} {
		a.expect(a.call("GET", "/v1/me", s.Access, nil), http.StatusUnauthorized)
		a.expect(a.refresh(s.Refresh), http.StatusUnauthorized)
	}
	a.expect(a.call("POST", "/v1/auth/login", "", map[string]string{"email": "root@x.test", "password": flowPassword}), http.StatusUnauthorized)
	a.login("root@x.test", next)
}

func TestFlow_DisableThenResetByMail(t *testing.T) {
	a := newFlowApp(t)
	root := a.superuser()
	id := a.staff(root, "staff@x.test", "viewer")
	staff := a.login("staff@x.test", flowPassword)

	a.expect(a.call("PATCH", "/v1/users/"+id, root.Access, map[string]string{"status": "disabled"}), http.StatusOK)
	a.expect(a.call("GET", "/v1/me", staff.Access, nil), http.StatusUnauthorized)
	a.expect(a.refresh(staff.Refresh), http.StatusUnauthorized)
	if r := a.call("POST", "/v1/auth/login", "", map[string]string{"email": "staff@x.test", "password": flowPassword}); r.status != http.StatusUnauthorized || r.langCode != handler.CodeInvalidCredentials {
		t.Fatalf("disabled login: %d %s", r.status, r.langCode)
	}
	// A disabled account asks for a reset: the answer is the same, and no mail leaves.
	mailsBefore := len(a.mail.Messages())
	a.expect(a.call("POST", "/v1/auth/password/forgot", "", map[string]string{"email": "staff@x.test"}), http.StatusAccepted)
	a.expect(a.call("POST", "/v1/auth/password/forgot", "", map[string]string{"email": "nobody@x.test"}), http.StatusAccepted)
	a.waitForEvent("auth.reset_not_active", 1)
	a.waitForEvent("auth.reset_unknown", 1)

	a.expect(a.call("PATCH", "/v1/users/"+id, root.Access, map[string]string{"status": "active"}), http.StatusOK)
	a.expect(a.call("POST", "/v1/auth/password/forgot", "", map[string]string{"email": "staff@x.test"}), http.StatusAccepted)
	tok := a.linkToken("staff@x.test", 1)
	if got := len(a.mail.Messages()); got != mailsBefore+1 {
		t.Fatalf("mails sent = %d, want exactly the reset after re-enabling", got-mailsBefore)
	}
	const next = "reset by mail passphrase"
	a.expect(a.call("POST", "/v1/auth/password/complete", "", map[string]string{"token": tok, "password": next}), http.StatusOK)
	a.expect(a.call("POST", "/v1/auth/login", "", map[string]string{"email": "staff@x.test", "password": flowPassword}), http.StatusUnauthorized)
	a.login("staff@x.test", next)
}

func TestFlow_LogoutEndsTheFamily(t *testing.T) {
	a := newFlowApp(t)
	root := a.superuser()
	a.expect(a.call("POST", "/v1/auth/logout", "", map[string]string{"refresh_token": root.Refresh}), http.StatusOK)
	a.expect(a.refresh(root.Refresh), http.StatusUnauthorized)
	a.expect(a.call("POST", "/v1/auth/logout", "", map[string]string{"refresh_token": root.Refresh}), http.StatusOK)
	a.expect(a.call("GET", "/readyz", "", nil), http.StatusOK)
}
