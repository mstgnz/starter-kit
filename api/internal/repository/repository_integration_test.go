//go:build integration

package repository

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jmoiron/sqlx"

	"github.com/mstgnz/starter-kit/api/internal/domain"
	"github.com/mstgnz/starter-kit/api/internal/platform/logger"
)

// The suite runs against the throwaway database of `make test-db`, as the app role.

var testStore *Store

var testOptions = Options{
	MaxOpenConns: 20, MaxIdleConns: 20, ConnMaxLifetime: time.Minute, ConnMaxIdleTime: time.Minute,
	StatementTimeout: 5 * time.Second, IdleInTxTimeout: 10 * time.Second, LockTimeout: 3 * time.Second,
}

func TestMain(m *testing.M) { os.Exit(runSuite(m)) }

func runSuite(m *testing.M) int {
	dsn := os.Getenv("STARTER_TEST_DATABASE_URL")
	if dsn == "" {
		fmt.Fprintln(os.Stderr, "STARTER_TEST_DATABASE_URL is not set: run make test-db, then make test-integration")
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	s, err := Open(ctx, dsn, testOptions)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer func() {
		if err := s.Close(); err != nil {
			fmt.Fprintln(os.Stderr, err)
		}
	}()
	if err := refuseKeptData(ctx, s.db); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	testStore = s
	code := m.Run()
	// The suite can outlast the boot deadline; the final reset gets its own.
	rctx, rcancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer rcancel()
	if err := reset(rctx, s.db); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return code
}

// refuseKeptData stops the suite before its first delete unless the database is a test
// database that holds no account.
func refuseKeptData(ctx context.Context, db *sqlx.DB) error {
	var name string
	var users int
	if err := db.GetContext(ctx, &name, `SELECT current_database()`); err != nil {
		return err
	}
	if !strings.HasSuffix(name, "_test") {
		return fmt.Errorf("refusing database %q: the suite runs only on a *_test database", name)
	}
	if err := db.GetContext(ctx, &users, `SELECT count(*) FROM users`); err != nil {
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

func reset(ctx context.Context, db *sqlx.DB) error {
	for _, q := range resetStatements {
		if _, err := db.ExecContext(ctx, q); err != nil {
			return fmt.Errorf("%s: %w", q, err)
		}
	}
	return nil
}

func fresh(t *testing.T) *Store {
	t.Helper()
	if err := reset(t.Context(), testStore.db); err != nil {
		t.Fatal(err)
	}
	return testStore
}

func sha(s string) []byte {
	h := sha256.Sum256([]byte(s))
	return h[:]
}

func user(t *testing.T, s *Store, email string, status domain.UserStatus, hash string) domain.User {
	t.Helper()
	u, err := s.CreateUser(t.Context(), domain.NewUser{Email: email, Name: "Test"})
	if err != nil {
		t.Fatal(err)
	}
	if status != domain.UserInvited {
		if _, err := s.db.ExecContext(t.Context(), `UPDATE users SET status = $2, password_hash = $3 WHERE id = $1`,
			u.ID.String(), string(status), hash); err != nil {
			t.Fatal(err)
		}
	}
	return reload(t, s, u.ID)
}

func reload(t *testing.T, s *Store, id domain.UserID) domain.User {
	t.Helper()
	u, err := s.UserByID(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

type issued struct {
	hash   []byte
	family uuid.UUID
	now    time.Time
}

func issue(t *testing.T, s *Store, u domain.User) issued {
	t.Helper()
	out := issued{hash: sha(uuid.NewV7().String()), family: uuid.NewV7()}
	err := s.IssueSession(t.Context(), u.ID, u.PasswordHash, func(st domain.AuthState) (domain.NewRefreshToken, error) {
		out.now = st.Now
		return domain.NewRefreshToken{FamilyID: out.family, TokenHash: out.hash, ExpiresAt: st.Now.Add(time.Hour), AbsoluteExpiresAt: st.Now.Add(2 * time.Hour)}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func count(t *testing.T, s *Store, query string, args ...any) int {
	t.Helper()
	var n int
	if err := s.db.GetContext(t.Context(), &n, query, args...); err != nil {
		t.Fatal(err)
	}
	return n
}

func liveSessions(t *testing.T, s *Store, id domain.UserID) int {
	return count(t, s, `SELECT count(*) FROM refresh_tokens WHERE user_id = $1 AND revoked_at IS NULL`, id.String())
}

func pgCode(err error) string {
	if pe, ok := errors.AsType[*pgconn.PgError](err); ok {
		return pe.Code
	}
	return ""
}

func TestOpen_RefusesABadURLAndAnUnreachableServer(t *testing.T) {
	if _, err := Open(t.Context(), "postgres://%zz", testOptions); err == nil || !strings.Contains(err.Error(), "parse database url") {
		t.Fatalf("bad url: %v", err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if _, err := Open(ctx, "postgres://starter_app@127.0.0.1:1/x_test?sslmode=disable&connect_timeout=2", testOptions); err == nil || !strings.Contains(err.Error(), "ping database") {
		t.Fatalf("unreachable: %v", err)
	}
}

// The API's role reads and writes rows and nothing more: no DDL, no TRUNCATE
// (database.md §12), and the session timeouts arrive as startup parameters.
func TestAppRole_CannotChangeTheSchema(t *testing.T) {
	s := fresh(t)
	ctx := t.Context()
	if can, err := s.CanCreateInPublic(ctx); err != nil || can {
		t.Fatalf("can create = %v, %v", can, err)
	}
	for _, ddl := range []string{
		`CREATE TABLE intruder (id int)`,
		`DROP TABLE users`,
		`ALTER TABLE users ADD COLUMN x int`,
		`TRUNCATE users`,
		`CREATE SCHEMA intruder`,
	} {
		if _, err := s.db.ExecContext(ctx, ddl); pgCode(err) != "42501" {
			t.Errorf("%s: %v, want insufficient_privilege", ddl, err)
		}
	}
	settings, err := s.SessionSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"statement_timeout": "5s", "idle_in_transaction_session_timeout": "10s", "lock_timeout": "3s"}
	for k, v := range want {
		if settings[k] != v {
			t.Errorf("%s = %q, want %q", k, settings[k], v)
		}
	}
	if err := s.Ping(ctx); err != nil || s.DB() == nil {
		t.Fatalf("ping: %v", err)
	}
	if mapErr("x", nil) != nil {
		t.Fatal("mapErr(nil) is not nil")
	}
}

func TestUsers_CreateReadAndTheUniqueEmail(t *testing.T) {
	s := fresh(t)
	ctx := t.Context()
	u, err := s.CreateUser(ctx, domain.NewUser{Email: "a@x.test", Name: "A", IsSuperuser: true})
	if err != nil {
		t.Fatal(err)
	}
	if u.Status != domain.UserInvited || u.PasswordHash != "" || !u.IsSuperuser || u.EmailVerifiedAt != nil || u.TokensValidAfter.IsZero() {
		t.Fatalf("created = %+v", u)
	}
	byID, err := s.UserByID(ctx, u.ID)
	if err != nil || byID.Email != u.Email {
		t.Fatalf("by id: %+v %v", byID, err)
	}
	byEmail, err := s.UserByEmail(ctx, "a@x.test")
	if err != nil || byEmail.ID != u.ID {
		t.Fatalf("by email: %+v %v", byEmail, err)
	}
	if _, err := s.CreateUser(ctx, domain.NewUser{Email: "a@x.test", Name: "B"}); !errors.Is(err, domain.ErrDuplicate) {
		t.Fatalf("duplicate: %v", err)
	}
	if _, err := s.CreateUser(ctx, domain.NewUser{Email: "Upper@x.test", Name: "B"}); err == nil || errors.Is(err, domain.ErrDuplicate) || pgCode(err) != "23514" {
		t.Fatalf("mixed case email: %v", err)
	}
	if _, err := s.UserByID(ctx, uuid.NewV7()); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("unknown id: %v", err)
	}
	if _, err := s.UserByEmail(ctx, "nobody@x.test"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("unknown email: %v", err)
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE users SET status = 'active' WHERE id = $1`, u.ID.String()); pgCode(err) != "23514" {
		t.Fatalf("active without a password: %v", err)
	}
}

func TestListUsers_WalksKeysetPages(t *testing.T) {
	s := fresh(t)
	ctx := t.Context()
	var ids []domain.UserID
	for i := range 5 {
		ids = append(ids, user(t, s, fmt.Sprintf("u%d@x.test", i), domain.UserInvited, "").ID)
	}
	slices.SortFunc(ids, func(a, b domain.UserID) int { return a.Compare(b) })

	var got []domain.UserID
	var after *domain.UserID
	pages := 0
	for {
		page, err := s.ListUsers(ctx, after, 2)
		if err != nil {
			t.Fatal(err)
		}
		pages++
		for _, u := range page.Users {
			got = append(got, u.ID)
		}
		if page.Next == nil {
			break
		}
		if *page.Next != got[len(got)-1] {
			t.Fatalf("next %v is not the last id of the page", page.Next)
		}
		after = page.Next
	}
	if pages != 3 || !slices.Equal(got, ids) {
		t.Fatalf("pages %d, got %v, want %v", pages, got, ids)
	}
	// A page that ends exactly at the last row has no next.
	page, err := s.ListUsers(ctx, &ids[2], 2)
	if err != nil || len(page.Users) != 2 || page.Next != nil {
		t.Fatalf("exact page: %+v %v", page, err)
	}
}

func TestUpdateUser_DisablingEndsEverySession(t *testing.T) {
	s := fresh(t)
	ctx := t.Context()
	u := user(t, s, "a@x.test", domain.UserActive, "h1")
	issue(t, s, u)

	name := "Renamed"
	renamed, err := s.UpdateUser(ctx, u.ID, domain.UserUpdate{Name: &name})
	if err != nil || renamed.Name != name || !renamed.TokensValidAfter.Equal(u.TokensValidAfter) || liveSessions(t, s, u.ID) != 1 {
		t.Fatalf("rename: %+v %v", renamed, err)
	}
	same := domain.UserActive
	if got, err := s.UpdateUser(ctx, u.ID, domain.UserUpdate{Status: &same}); err != nil || !got.TokensValidAfter.Equal(u.TokensValidAfter) {
		t.Fatalf("same status: %+v %v", got, err)
	}
	disabled := domain.UserDisabled
	got, err := s.UpdateUser(ctx, u.ID, domain.UserUpdate{Status: &disabled})
	if err != nil || got.Status != domain.UserDisabled || !got.TokensValidAfter.After(u.TokensValidAfter) || liveSessions(t, s, u.ID) != 0 {
		t.Fatalf("disable: %+v %v, live %d", got, err, liveSessions(t, s, u.ID))
	}
	active := domain.UserActive
	back, err := s.UpdateUser(ctx, u.ID, domain.UserUpdate{Status: &active})
	if err != nil || back.Status != domain.UserActive || !back.TokensValidAfter.Equal(got.TokensValidAfter) {
		t.Fatalf("enable: %+v %v", back, err)
	}
	if _, err := s.UpdateUser(ctx, uuid.NewV7(), domain.UserUpdate{Name: &name}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("unknown: %v", err)
	}
	long := strings.Repeat("x", 201)
	if _, err := s.UpdateUser(ctx, u.ID, domain.UserUpdate{Name: &long}); pgCode(err) != "23514" {
		t.Fatalf("long name: %v", err)
	}
}

func TestChangePassword_OnlyFromTheHashItWasDecidedOn(t *testing.T) {
	s := fresh(t)
	ctx := t.Context()
	u := user(t, s, "a@x.test", domain.UserActive, "h1")
	invited := user(t, s, "b@x.test", domain.UserInvited, "")
	issue(t, s, u)
	for name, err := range map[string]error{
		"changed meanwhile": s.ChangePassword(ctx, u.ID, "h0", "h2"),
		"unknown user":      s.ChangePassword(ctx, uuid.NewV7(), "h1", "h2"),
		"not active":        s.ChangePassword(ctx, invited.ID, "", "h2"),
	} {
		if !errors.Is(err, domain.ErrStale) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if liveSessions(t, s, u.ID) != 1 {
		t.Fatal("a refused change ended sessions")
	}
	if err := s.ChangePassword(ctx, u.ID, "h1", "h2"); err != nil {
		t.Fatal(err)
	}
	got := reload(t, s, u.ID)
	if got.PasswordHash != "h2" || !got.TokensValidAfter.After(u.TokensValidAfter) || liveSessions(t, s, u.ID) != 0 {
		t.Fatalf("changed: %+v, live %d", got, liveSessions(t, s, u.ID))
	}
}

func seedTestRoles(t *testing.T, s *Store) map[string]domain.Role {
	t.Helper()
	if _, err := s.db.ExecContext(t.Context(),
		`INSERT INTO grantz_permissions (key, resource, action) VALUES ('docs.read', 'docs', 'read'), ('docs.write', 'docs', 'write')`); err != nil {
		t.Fatal(err)
	}
	seeded, err := s.SeedRoles(t.Context(), []domain.Role{
		{Key: "writer", Name: "Writer", Description: "Writes", Permissions: []string{"docs.write", "docs.read"}},
		{Key: "reader", Name: "Reader", Permissions: []string{"docs.read"}},
		{Key: "empty", Name: "Empty"},
	})
	if err != nil || !seeded {
		t.Fatalf("seed: %v %v", seeded, err)
	}
	roles, err := s.ListRoles(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]domain.Role{}
	for _, r := range roles {
		out[r.Key] = r
	}
	return out
}

func TestRoles_SeedOnceListAndLookUp(t *testing.T) {
	s := fresh(t)
	ctx := t.Context()
	roles := seedTestRoles(t, s)
	if len(roles) != 3 || !slices.Equal(roles["writer"].Permissions, []string{"docs.read", "docs.write"}) ||
		roles["empty"].Permissions == nil || len(roles["empty"].Permissions) != 0 || roles["reader"].Description != "" {
		t.Fatalf("roles = %+v", roles)
	}
	if again, err := s.SeedRoles(ctx, []domain.Role{{Key: "other", Name: "Other"}}); err != nil || again {
		t.Fatalf("second seed: %v %v", again, err)
	}
	found, err := s.RolesByKeys(ctx, []string{"reader", "nope"})
	if err != nil || len(found) != 1 || found[0].Key != "reader" {
		t.Fatalf("by keys: %+v %v", found, err)
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE grantz_roles SET active = false WHERE key = 'empty'`); err != nil {
		t.Fatal(err)
	}
	if list, err := s.ListRoles(ctx); err != nil || len(list) != 2 {
		t.Fatalf("inactive role listed: %+v %v", list, err)
	}
}

func TestReplaceUserRoles_EndsSessionsAndRollsBackAsOne(t *testing.T) {
	s := fresh(t)
	ctx := t.Context()
	roles := seedTestRoles(t, s)
	u := user(t, s, "a@x.test", domain.UserActive, "h1")
	issue(t, s, u)

	if err := s.ReplaceUserRoles(ctx, u.ID, []int64{roles["writer"].ID, roles["reader"].ID}); err != nil {
		t.Fatal(err)
	}
	keys, err := s.UserRoleKeys(ctx, u.ID)
	moved := reload(t, s, u.ID)
	if err != nil || !slices.Equal(keys, []string{"reader", "writer"}) || !moved.TokensValidAfter.After(u.TokensValidAfter) || liveSessions(t, s, u.ID) != 0 {
		t.Fatalf("keys %v %v, floor moved %v", keys, err, moved.TokensValidAfter.After(u.TokensValidAfter))
	}
	// An unknown role id fails the insert; the delete and the floor move roll back with it.
	if err := s.ReplaceUserRoles(ctx, u.ID, []int64{roles["reader"].ID, 999999}); pgCode(err) != "23503" {
		t.Fatalf("unknown role: %v", err)
	}
	if keys, _ := s.UserRoleKeys(ctx, u.ID); !slices.Equal(keys, []string{"reader", "writer"}) || !reload(t, s, u.ID).TokensValidAfter.Equal(moved.TokensValidAfter) {
		t.Fatalf("partial write survived: %v", keys)
	}
	if err := s.ReplaceUserRoles(ctx, u.ID, nil); err != nil {
		t.Fatal(err)
	}
	if keys, err := s.UserRoleKeys(ctx, u.ID); err != nil || keys == nil || len(keys) != 0 {
		t.Fatalf("cleared: %v %v", keys, err)
	}
	if err := s.ReplaceUserRoles(ctx, uuid.NewV7(), nil); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("unknown user: %v", err)
	}
}

func TestIssueSession_OnlyForTheCheckedActiveUser(t *testing.T) {
	s := fresh(t)
	ctx := t.Context()
	u := user(t, s, "a@x.test", domain.UserActive, "h1")
	disabled := user(t, s, "b@x.test", domain.UserDisabled, "h1")
	got := issue(t, s, u)
	if !got.now.After(u.TokensValidAfter) || liveSessions(t, s, u.ID) != 1 {
		t.Fatalf("issued at %v, floor %v", got.now, u.TokensValidAfter)
	}
	mint := func(st domain.AuthState) (domain.NewRefreshToken, error) {
		return domain.NewRefreshToken{FamilyID: uuid.NewV7(), TokenHash: sha("x"), ExpiresAt: st.Now.Add(time.Hour), AbsoluteExpiresAt: st.Now.Add(time.Hour)}, nil
	}
	if err := s.IssueSession(ctx, u.ID, "h0", mint); !errors.Is(err, domain.ErrStale) {
		t.Fatalf("changed hash: %v", err)
	}
	if err := s.IssueSession(ctx, disabled.ID, "h1", mint); !errors.Is(err, domain.ErrStale) {
		t.Fatalf("disabled: %v", err)
	}
	if err := s.IssueSession(ctx, uuid.NewV7(), "h1", mint); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("unknown: %v", err)
	}
	boom := errors.New("sign failed")
	if err := s.IssueSession(ctx, u.ID, "h1", func(domain.AuthState) (domain.NewRefreshToken, error) { return domain.NewRefreshToken{}, boom }); !errors.Is(err, boom) {
		t.Fatalf("mint error: %v", err)
	}
	// A token whose expiry passes its family's absolute expiry is refused by the schema.
	err := s.IssueSession(ctx, u.ID, "h1", func(st domain.AuthState) (domain.NewRefreshToken, error) {
		return domain.NewRefreshToken{FamilyID: uuid.NewV7(), TokenHash: sha("y"), ExpiresAt: st.Now.Add(2 * time.Hour), AbsoluteExpiresAt: st.Now.Add(time.Hour)}, nil
	})
	if pgCode(err) != "23514" || liveSessions(t, s, u.ID) != 1 {
		t.Fatalf("expiry order: %v, live %d", err, liveSessions(t, s, u.ID))
	}
}

func nextMint() func(domain.AuthState, domain.RefreshToken) (domain.NewRefreshToken, error) {
	return func(st domain.AuthState, prev domain.RefreshToken) (domain.NewRefreshToken, error) {
		return domain.NewRefreshToken{FamilyID: prev.FamilyID, TokenHash: sha(uuid.NewV7().String()),
			ExpiresAt: st.Now.Add(time.Hour), AbsoluteExpiresAt: prev.AbsoluteExpiresAt}, nil
	}
}

func familySize(t *testing.T, s *Store, family uuid.UUID) int {
	return count(t, s, `SELECT count(*) FROM refresh_tokens WHERE family_id = $1`, family.String())
}

func TestRotateSession_ClaimsOnceAndReportsWhatItFound(t *testing.T) {
	s := fresh(t)
	ctx := t.Context()
	u := user(t, s, "a@x.test", domain.UserActive, "h1")
	first := issue(t, s, u)

	res, err := s.RotateSession(ctx, first.hash, nextMint())
	if err != nil || !res.Claimed || res.Token.UsedAt == nil || res.Token.FamilyID != first.family || res.State.User.ID != u.ID || familySize(t, s, first.family) != 2 {
		t.Fatalf("first rotation: %+v %v", res, err)
	}
	again, err := s.RotateSession(ctx, first.hash, nextMint())
	if err != nil || again.Claimed || again.Token.UsedAt == nil || again.Token.RevokedAt != nil || familySize(t, s, first.family) != 2 {
		t.Fatalf("replay: %+v %v", again, err)
	}
	if _, err := s.RotateSession(ctx, sha("unknown"), nextMint()); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("unknown: %v", err)
	}

	t.Run("a failed mint leaves the token unclaimed", func(t *testing.T) {
		tok := issue(t, s, u)
		boom := errors.New("limited")
		if _, err := s.RotateSession(ctx, tok.hash, func(domain.AuthState, domain.RefreshToken) (domain.NewRefreshToken, error) {
			return domain.NewRefreshToken{}, boom
		}); !errors.Is(err, boom) {
			t.Fatalf("mint error: %v", err)
		}
		if res, err := s.RotateSession(ctx, tok.hash, nextMint()); err != nil || !res.Claimed {
			t.Fatalf("after rollback: %+v %v", res, err)
		}
	})
	t.Run("expired", func(t *testing.T) {
		tok := issue(t, s, u)
		if _, err := s.db.ExecContext(ctx, `UPDATE refresh_tokens SET expires_at = now() - interval '1 second' WHERE token_hash = $1`, tok.hash); err != nil {
			t.Fatal(err)
		}
		res, err := s.RotateSession(ctx, tok.hash, nextMint())
		if err != nil || res.Claimed || res.Token.UsedAt != nil || res.Token.RevokedAt != nil {
			t.Fatalf("%+v %v", res, err)
		}
	})
	t.Run("revoked", func(t *testing.T) {
		tok := issue(t, s, u)
		if err := s.RevokeFamily(ctx, tok.family); err != nil {
			t.Fatal(err)
		}
		res, err := s.RotateSession(ctx, tok.hash, nextMint())
		if err != nil || res.Claimed || res.Token.RevokedAt == nil {
			t.Fatalf("%+v %v", res, err)
		}
	})
	t.Run("inactive user: claimed, nothing issued", func(t *testing.T) {
		v := user(t, s, "b@x.test", domain.UserActive, "h1")
		tok := issue(t, s, v)
		if _, err := s.db.ExecContext(ctx, `UPDATE users SET status = 'disabled' WHERE id = $1`, v.ID.String()); err != nil {
			t.Fatal(err)
		}
		minted := false
		res, err := s.RotateSession(ctx, tok.hash, func(domain.AuthState, domain.RefreshToken) (domain.NewRefreshToken, error) {
			minted = true
			return domain.NewRefreshToken{}, nil
		})
		if err != nil || !res.Claimed || minted || res.State.User.Status != domain.UserDisabled || familySize(t, s, tok.family) != 1 {
			t.Fatalf("%+v %v minted=%v", res, err, minted)
		}
	})
}

// Of N concurrent rotations of one token exactly one wins and one successor exists
// (security-auth.md §3, concurrency.md §4).
func TestRotateSession_ConcurrentCallsHaveOneWinner(t *testing.T) {
	s := fresh(t)
	u := user(t, s, "a@x.test", domain.UserActive, "h1")
	tok := issue(t, s, u)
	const n = 16
	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		winners int
		errs    []error
	)
	start := make(chan struct{})
	for range n {
		wg.Go(func() {
			<-start
			res, err := s.RotateSession(context.Background(), tok.hash, nextMint())
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				errs = append(errs, err)
			}
			if res.Claimed {
				winners++
			}
		})
	}
	close(start)
	wg.Wait()
	if len(errs) > 0 || winners != 1 || familySize(t, s, tok.family) != 2 {
		t.Fatalf("winners %d, errors %v, family %d", winners, errs, familySize(t, s, tok.family))
	}
}

func TestRevokeFamilyByToken_TouchesOnlyThatFamily(t *testing.T) {
	s := fresh(t)
	ctx := t.Context()
	u := user(t, s, "a@x.test", domain.UserActive, "h1")
	a, b := issue(t, s, u), issue(t, s, u)
	if _, err := s.RotateSession(ctx, a.hash, nextMint()); err != nil {
		t.Fatal(err)
	}
	if err := s.RevokeFamilyByToken(ctx, sha("unknown")); err != nil {
		t.Fatalf("unknown token: %v", err)
	}
	if err := s.RevokeFamily(ctx, uuid.NewV7()); err != nil {
		t.Fatalf("unknown family: %v", err)
	}
	if err := s.RevokeFamilyByToken(ctx, a.hash); err != nil {
		t.Fatal(err)
	}
	live := count(t, s, `SELECT count(*) FROM refresh_tokens WHERE family_id = $1 AND revoked_at IS NULL`, a.family.String())
	other := count(t, s, `SELECT count(*) FROM refresh_tokens WHERE family_id = $1 AND revoked_at IS NULL`, b.family.String())
	if live != 0 || other != 1 {
		t.Fatalf("family a live %d, family b live %d", live, other)
	}
}

// A family revoke that meets a rotation of the same family in flight also revokes the
// token that rotation inserts (security-auth.md §3: reuse and logout end the family). The
// rotation is held inside its transaction, after the claim, until the revoke waits.
func TestRevokeFamily_AlsoEndsTheTokenARotationInFlightInserts(t *testing.T) {
	revokes := []struct {
		name   string
		revoke func(*Store, issued) error
	}{
		{"by family", func(s *Store, tok issued) error { return s.RevokeFamily(context.Background(), tok.family) }},
		{"by token", func(s *Store, tok issued) error { return s.RevokeFamilyByToken(context.Background(), tok.hash) }},
	}
	for _, rv := range revokes {
		t.Run(rv.name, func(t *testing.T) {
			s := fresh(t)
			u := user(t, s, "a@x.test", domain.UserActive, "h1")
			tok := issue(t, s, u)
			inMint, release := make(chan struct{}), make(chan struct{})
			var once sync.Once
			free := func() { once.Do(func() { close(release) }) }
			defer free() // a failed wait below must not leave the rotation holding its locks
			rotated, revoked := make(chan error, 1), make(chan error, 1)
			go func() {
				_, err := s.RotateSession(context.Background(), tok.hash, func(st domain.AuthState, prev domain.RefreshToken) (domain.NewRefreshToken, error) {
					close(inMint)
					<-release
					return nextMint()(st, prev)
				})
				rotated <- err
			}()
			<-inMint
			go func() { revoked <- rv.revoke(s, tok) }()
			waitForLockWait(t, s)
			free()
			if err := <-rotated; err != nil {
				t.Fatal(err)
			}
			if err := <-revoked; err != nil {
				t.Fatal(err)
			}
			if n := familySize(t, s, tok.family); n != 2 {
				t.Fatalf("family has %d tokens, want the claimed one and its successor", n)
			}
			live := count(t, s, `SELECT count(*) FROM refresh_tokens WHERE family_id = $1 AND revoked_at IS NULL`, tok.family.String())
			if live != 0 {
				t.Fatalf("%d token(s) of the revoked family still live", live)
			}
		})
	}
}

// rollback ends a transaction the test held open; after a commit there is nothing to end.
func rollback(t *testing.T, tx *sqlx.Tx) {
	t.Helper()
	if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
		t.Error(err)
	}
}

// waitForLockWait returns once some session of this database waits on a lock.
func waitForLockWait(t *testing.T, s *Store) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if count(t, s, `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`) > 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("no session waited on the user row")
}

// The revocation floor and a token's iat are ordered by the user row lock, whichever side
// waits: a token issued before a floor move is rejected by it, one issued after is not.
func TestFloorAndIssueAreOrderedByTheUserRowLock(t *testing.T) {
	t.Run("a floor move that waited on an issue stamps after it", func(t *testing.T) {
		s := fresh(t)
		ctx := t.Context()
		u := user(t, s, "a@x.test", domain.UserActive, "h1")
		tx, err := s.db.BeginTxx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer rollback(t, tx)
		if _, err := tx.ExecContext(ctx, `SELECT id FROM users WHERE id = $1 FOR SHARE`, u.ID.String()); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { done <- s.ReplaceUserRoles(context.Background(), u.ID, nil) }()
		waitForLockWait(t, s)
		var iat time.Time
		if err := tx.GetContext(ctx, &iat, `SELECT clock_timestamp()`); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if floor := reload(t, s, u.ID).TokensValidAfter; !floor.After(iat) {
			t.Fatalf("floor %v is not after the iat %v of the token issued before it", floor, iat)
		}
	})
	t.Run("an issue that waited on a floor move reads the clock after it", func(t *testing.T) {
		s := fresh(t)
		ctx := t.Context()
		u := user(t, s, "a@x.test", domain.UserActive, "h1")
		tx, err := s.db.BeginTxx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer rollback(t, tx)
		if _, err := lockUserForUpdate(ctx, tx, u.ID); err != nil {
			t.Fatal(err)
		}
		issuedAt := make(chan time.Time, 1)
		done := make(chan error, 1)
		go func() {
			done <- s.IssueSession(context.Background(), u.ID, "h1", func(st domain.AuthState) (domain.NewRefreshToken, error) {
				issuedAt <- st.Now
				return domain.NewRefreshToken{FamilyID: uuid.NewV7(), TokenHash: sha("w"), ExpiresAt: st.Now.Add(time.Hour), AbsoluteExpiresAt: st.Now.Add(time.Hour)}, nil
			})
		}()
		waitForLockWait(t, s)
		var floor time.Time
		if err := tx.GetContext(ctx, &floor,
			`UPDATE users SET tokens_valid_after = clock_timestamp() WHERE id = $1 RETURNING tokens_valid_after`, u.ID.String()); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if iat := <-issuedAt; !iat.After(floor) {
			t.Fatalf("iat %v of a token issued after the move is not after the floor %v", iat, floor)
		}
	})
}

func TestIssueActionToken_SupersedesAndChecksTheStatus(t *testing.T) {
	s := fresh(t)
	ctx := t.Context()
	invited := user(t, s, "a@x.test", domain.UserInvited, "")
	other := user(t, s, "b@x.test", domain.UserInvited, "")
	tok := func(id domain.UserID, raw string, ttl time.Duration) domain.NewActionToken {
		return domain.NewActionToken{UserID: id, Purpose: domain.PurposeInvite, TokenHash: sha(raw), TTL: ttl}
	}
	if err := s.IssueActionToken(ctx, tok(invited.ID, "t1", time.Hour), domain.UserInvited); err != nil {
		t.Fatal(err)
	}
	if err := s.IssueActionToken(ctx, tok(invited.ID, "t2", time.Hour), domain.UserInvited); err != nil {
		t.Fatal(err)
	}
	live := `SELECT count(*) FROM action_tokens WHERE user_id = $1 AND used_at IS NULL`
	if n := count(t, s, live, invited.ID.String()); n != 1 {
		t.Fatalf("live tokens = %d", n)
	}
	if err := s.IssueActionToken(ctx, tok(invited.ID, "t3", time.Hour), domain.UserActive); !errors.Is(err, domain.ErrStale) {
		t.Fatalf("wrong status: %v", err)
	}
	if err := s.IssueActionToken(ctx, tok(other.ID, "t2", time.Hour), domain.UserInvited); !errors.Is(err, domain.ErrDuplicate) {
		t.Fatalf("same hash: %v", err)
	}
	if err := s.IssueActionToken(ctx, tok(other.ID, "t4", 2*time.Hour), domain.UserInvited); pgCode(err) != "23514" {
		t.Fatalf("two-hour link: %v", err)
	}
	if err := s.IssueActionToken(ctx, tok(uuid.NewV7(), "t5", time.Hour), domain.UserInvited); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("unknown user: %v", err)
	}
	if n := count(t, s, live, invited.ID.String()); n != 1 {
		t.Fatalf("live tokens after refusals = %d", n)
	}
}

func TestCompleteActionToken(t *testing.T) {
	t.Run("reset ends every session and every other link", func(t *testing.T) {
		s := fresh(t)
		ctx := t.Context()
		u := user(t, s, "a@x.test", domain.UserActive, "h1")
		issue(t, s, u)
		for _, p := range []domain.TokenPurpose{domain.PurposeReset, domain.PurposeInvite} {
			if err := s.IssueActionToken(ctx, domain.NewActionToken{UserID: u.ID, Purpose: p, TokenHash: sha(string(p)), TTL: time.Hour}, domain.UserActive); err != nil {
				t.Fatal(err)
			}
		}
		got, purpose, err := s.CompleteActionToken(ctx, sha("reset"), "h2")
		if err != nil || purpose != domain.PurposeReset || got.PasswordHash != "h2" || got.EmailVerifiedAt == nil ||
			!got.TokensValidAfter.After(u.TokensValidAfter) || liveSessions(t, s, u.ID) != 0 {
			t.Fatalf("%+v %s %v", got, purpose, err)
		}
		if n := count(t, s, `SELECT count(*) FROM action_tokens WHERE user_id = $1 AND used_at IS NULL`, u.ID.String()); n != 0 {
			t.Fatalf("live links left: %d", n)
		}
		if _, _, err := s.CompleteActionToken(ctx, sha("reset"), "h3"); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("used twice: %v", err)
		}
		if _, _, err := s.CompleteActionToken(ctx, sha("invite"), "h3"); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("superseded: %v", err)
		}
	})
	t.Run("invite activates and verifies once", func(t *testing.T) {
		s := fresh(t)
		ctx := t.Context()
		u := user(t, s, "a@x.test", domain.UserInvited, "")
		if err := s.IssueActionToken(ctx, domain.NewActionToken{UserID: u.ID, Purpose: domain.PurposeInvite, TokenHash: sha("i"), TTL: time.Hour}, domain.UserInvited); err != nil {
			t.Fatal(err)
		}
		got, purpose, err := s.CompleteActionToken(ctx, sha("i"), "h1")
		if err != nil || purpose != domain.PurposeInvite || got.Status != domain.UserActive || got.EmailVerifiedAt == nil {
			t.Fatalf("%+v %v", got, err)
		}
	})
	t.Run("refusals", func(t *testing.T) {
		s := fresh(t)
		ctx := t.Context()
		u := user(t, s, "a@x.test", domain.UserActive, "h1")
		if _, err := s.db.ExecContext(ctx,
			`INSERT INTO action_tokens (user_id, purpose, token_hash, created_at, expires_at)
			 VALUES ($1, 'reset', $2, now() - interval '2 hours', now() - interval '1 hour')`, u.ID.String(), sha("old")); err != nil {
			t.Fatal(err)
		}
		if _, _, err := s.CompleteActionToken(ctx, sha("old"), "h2"); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("expired: %v", err)
		}
		if _, _, err := s.CompleteActionToken(ctx, sha("never issued"), "h2"); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("unknown: %v", err)
		}
		v := user(t, s, "b@x.test", domain.UserActive, "h1")
		if err := s.IssueActionToken(ctx, domain.NewActionToken{UserID: v.ID, Purpose: domain.PurposeReset, TokenHash: sha("d"), TTL: time.Hour}, domain.UserActive); err != nil {
			t.Fatal(err)
		}
		if _, err := s.db.ExecContext(ctx, `UPDATE users SET status = 'disabled' WHERE id = $1`, v.ID.String()); err != nil {
			t.Fatal(err)
		}
		if _, _, err := s.CompleteActionToken(ctx, sha("d"), "h2"); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("disabled: %v", err)
		}
		if reload(t, s, v.ID).PasswordHash != "h1" {
			t.Fatal("a refused link changed the password")
		}
	})
}

func TestWriteLog(t *testing.T) {
	s := fresh(t)
	ctx := t.Context()
	if err := s.WriteLog(ctx, logger.Entry{Level: logger.LevelSecurity, Event: "auth.login_failed", Message: "m", RequestID: "r1", Attrs: map[string]any{"ip": "10.0.0.1"}}); err != nil {
		t.Fatal(err)
	}
	if err := s.WriteLog(ctx, logger.Entry{Level: logger.LevelError, Event: "x", Message: "m"}); err != nil {
		t.Fatal(err)
	}
	if n := count(t, s, `SELECT count(*) FROM system_logs WHERE request_id = 'r1' AND attrs->>'ip' = '10.0.0.1'`); n != 1 {
		t.Fatalf("kept with attrs: %d", n)
	}
	if n := count(t, s, `SELECT count(*) FROM system_logs WHERE request_id IS NULL AND attrs IS NULL`); n != 1 {
		t.Fatalf("kept without attrs: %d", n)
	}
	if err := s.WriteLog(ctx, logger.Entry{Level: "debug", Event: "x", Message: "m"}); pgCode(err) != "23514" {
		t.Fatalf("unknown level: %v", err)
	}
	if err := s.WriteLog(ctx, logger.Entry{Level: logger.LevelWarn, Event: "x", Attrs: map[string]any{"c": make(chan int)}}); err == nil || !strings.Contains(err.Error(), "encode log attrs") {
		t.Fatalf("unencodable attrs: %v", err)
	}
}

// Each cleanup removes only rows a day past their time, in batches.
func TestCleanup_DeletesOnlyWhatIsPastItsTime(t *testing.T) {
	s := fresh(t)
	ctx := t.Context()
	u := user(t, s, "a@x.test", domain.UserActive, "h1")
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := s.db.ExecContext(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	// Three of each are past the cut, the last one is not.
	for i, age := range []struct{ token, log string }{
		{"3 days", "100 days"}, {"2 days", "95 days"}, {"25 hours", "91 days"}, {"12 hours", "10 days"},
	} {
		exec(`INSERT INTO refresh_tokens (user_id, family_id, token_hash, expires_at, absolute_expires_at)
		      VALUES ($1, $2, $3, now() - $4::interval, now() - $4::interval)`, u.ID.String(), uuid.NewV7().String(), sha(fmt.Sprint("r", i)), age.token)
		exec(`INSERT INTO action_tokens (user_id, purpose, token_hash, created_at, expires_at, used_at)
		      VALUES ($1, 'reset', $2, now() - $3::interval - interval '30 minutes', now() - $3::interval, now())`, u.ID.String(), sha(fmt.Sprint("a", i)), age.token)
		exec(`INSERT INTO system_logs (level, event, message, created_at) VALUES ('warn', 'x', 'm', now() - $1::interval)`, age.log)
	}
	issue(t, s, u)

	for name, del := range map[string]func(int) (int64, error){
		"refresh": func(b int) (int64, error) { return s.DeleteExpiredRefreshTokens(ctx, b) },
		"action":  func(b int) (int64, error) { return s.DeleteExpiredActionTokens(ctx, b) },
		"logs":    func(b int) (int64, error) { return s.DeleteOldLogs(ctx, 90, b) },
	} {
		first, err := del(2)
		if err != nil || first != 2 {
			t.Fatalf("%s first batch: %d %v", name, first, err)
		}
		second, err := del(2)
		if err != nil || second != 1 {
			t.Fatalf("%s second batch: %d %v", name, second, err)
		}
		if third, err := del(2); err != nil || third != 0 {
			t.Fatalf("%s third batch: %d %v", name, third, err)
		}
	}
	if n := count(t, s, `SELECT count(*) FROM refresh_tokens`); n != 2 {
		t.Fatalf("refresh tokens kept: %d", n)
	}
	if n := count(t, s, `SELECT count(*) FROM action_tokens`); n != 1 {
		t.Fatalf("action tokens kept: %d", n)
	}
	if n := count(t, s, `SELECT count(*) FROM system_logs`); n != 1 {
		t.Fatalf("logs kept: %d", n)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.DeleteOldLogs(cancelled, 90, 10); err == nil {
		t.Fatal("cancelled delete succeeded")
	}
}

func TestInTx_RollsBackOnAnErrorAndOnAPanic(t *testing.T) {
	s := fresh(t)
	ctx := t.Context()
	insert := func(tx *sqlx.Tx, email string) {
		if _, err := tx.ExecContext(ctx, `INSERT INTO users (email, name) VALUES ($1, 'X')`, email); err != nil {
			t.Fatal(err)
		}
	}
	boom := errors.New("boom")
	if err := s.inTx(ctx, func(tx *sqlx.Tx) error { insert(tx, "err@x.test"); return boom }); !errors.Is(err, boom) {
		t.Fatalf("error: %v", err)
	}
	func() {
		defer func() {
			if rec := recover(); rec != "kaboom" {
				t.Fatalf("recovered %v", rec)
			}
		}()
		err := s.inTx(ctx, func(tx *sqlx.Tx) error { insert(tx, "panic@x.test"); panic("kaboom") })
		t.Fatalf("inTx returned %v instead of re-panicking", err)
	}()
	if n := count(t, s, `SELECT count(*) FROM users`); n != 0 {
		t.Fatalf("rows survived: %d", n)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if err := s.inTx(cancelled, func(*sqlx.Tx) error { return nil }); err == nil || !strings.Contains(err.Error(), "begin") {
		t.Fatalf("cancelled begin: %v", err)
	}
}
