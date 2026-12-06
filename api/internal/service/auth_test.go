package service

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/mstgnz/starter-kit/api/internal/domain"
	"github.com/mstgnz/starter-kit/api/internal/platform/ratelimit"
)

func TestMain(m *testing.M) {
	if hashCost != PasswordHashCost || PasswordHashCost < 12 {
		panic("production bcrypt cost must be PasswordHashCost, at least 12")
	}
	hashCost = bcrypt.MinCost
	os.Exit(m.Run())
}

func login(t *testing.T, e *env, email string) Session {
	t.Helper()
	s, err := e.auth.Login(context.Background(), email, testPassword, "192.0.2.1")
	if err != nil {
		t.Fatalf("login %s: %v", email, err)
	}
	return s
}

func TestLogin_IssuesAPairThatAuthenticates(t *testing.T) {
	e := newEnv(t)
	u := e.store.addUser(t, "a@x.test", domain.UserActive, testPassword, false, "viewer")
	s := login(t, e, "  A@X.test ")
	if s.AccessToken == "" || s.RefreshToken == "" || s.User.ID != u.ID {
		t.Fatalf("session = %+v", s)
	}
	p, err := e.auth.Authenticate(context.Background(), s.AccessToken)
	if err != nil || p.UserID != u.ID || p.IsSuperuser {
		t.Fatalf("authenticate = %+v, %v", p, err)
	}
	if !e.log.has("security:auth.login_succeeded") {
		t.Fatal("login not logged")
	}
}

func TestLogin_EveryFailureLooksTheSame(t *testing.T) {
	e := newEnv(t)
	e.store.addUser(t, "active@x.test", domain.UserActive, testPassword, false)
	e.store.addUser(t, "invited@x.test", domain.UserInvited, "", false)
	e.store.addUser(t, "disabled@x.test", domain.UserDisabled, testPassword, false)
	for _, tc := range []struct{ email, password string }{
		{"nobody@x.test", testPassword},
		{"active@x.test", "wrong password here"},
		{"invited@x.test", testPassword},
		{"disabled@x.test", testPassword},
	} {
		_, err := e.auth.Login(context.Background(), tc.email, tc.password, "192.0.2.1")
		if !errors.Is(err, ErrInvalidCredentials) {
			t.Errorf("%s: err = %v, want ErrInvalidCredentials", tc.email, err)
		}
	}
	if !e.log.has("security:auth.login_failed") {
		t.Fatal("failures not logged")
	}
}

func TestLogin_PasswordChangedBetweenCheckAndLock(t *testing.T) {
	e := newEnv(t)
	u := e.store.addUser(t, "a@x.test", domain.UserActive, testPassword, false)
	e.store.onIssue = func(id domain.UserID) {
		e.store.mu.Lock()
		defer e.store.mu.Unlock()
		e.store.users[id].PasswordHash = "changed"
	}
	_, err := e.auth.Login(context.Background(), u.Email, testPassword, "192.0.2.1")
	if !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("err = %v, want ErrInvalidCredentials", err)
	}
	if e.store.liveTokens(u.ID) != 0 {
		t.Fatal("a session was issued on a stale check")
	}
}

func TestLogin_EmailLimit(t *testing.T) {
	e := newEnv(t)
	e.limits.limited[LimitLoginEmail] = true
	_, err := e.auth.Login(context.Background(), "a@x.test", testPassword, "192.0.2.1")
	if !errors.Is(err, ratelimit.ErrLimited) {
		t.Fatalf("err = %v, want a rate-limit hit", err)
	}
	if !e.log.has("security:ratelimit.hit") {
		t.Fatal("limit hit not logged")
	}
	e.limits.err = errors.New("store down")
	if _, err := e.auth.Login(context.Background(), "a@x.test", testPassword, "192.0.2.1"); err == nil || errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("a limiter failure must surface as an error, got %v", err)
	}
}

func TestLogin_AbsoluteLifetimeByPrivilege(t *testing.T) {
	e := newEnv(t)
	cases := []struct {
		email      string
		superuser  bool
		roles      []string
		privileged bool
	}{
		{"viewer@x.test", false, []string{"viewer"}, false},
		{"none@x.test", false, nil, false},
		{"admin@x.test", false, []string{"admin"}, true},
		{"root@x.test", true, nil, true},
	}
	for _, tc := range cases {
		u := e.store.addUser(t, tc.email, domain.UserActive, testPassword, tc.superuser, tc.roles...)
		login(t, e, tc.email)
		e.store.mu.Lock()
		tok := e.store.refresh[len(e.store.refresh)-1]
		e.store.mu.Unlock()
		if tok.UserID != u.ID {
			t.Fatalf("%s: last token belongs to another user", tc.email)
		}
		life := tok.AbsoluteExpiresAt.Sub(tok.CreatedAt)
		want := RefreshAbsoluteTTL
		if tc.privileged {
			want = PrivilegedAbsoluteTTL
		}
		if life < want-time.Second || life > want+time.Second {
			t.Errorf("%s: absolute lifetime %v, want %v", tc.email, life, want)
		}
		if tok.ExpiresAt.After(tok.AbsoluteExpiresAt) {
			t.Errorf("%s: idle expiry past absolute expiry", tc.email)
		}
	}
}

func TestRefresh_RotatesAndRetiresTheOldToken(t *testing.T) {
	e := newEnv(t)
	u := e.store.addUser(t, "a@x.test", domain.UserActive, testPassword, false)
	s1 := login(t, e, u.Email)
	s2, err := e.auth.Refresh(context.Background(), s1.RefreshToken, "192.0.2.1")
	if err != nil {
		t.Fatal(err)
	}
	if s2.RefreshToken == s1.RefreshToken || s2.AccessToken == "" {
		t.Fatal("refresh did not rotate")
	}
	if _, err := e.auth.Authenticate(context.Background(), s2.AccessToken); err != nil {
		t.Fatalf("new access token: %v", err)
	}
	if e.store.liveTokens(u.ID) != 1 {
		t.Fatalf("live tokens = %d, want 1", e.store.liveTokens(u.ID))
	}
}

// Two tabs refresh with the same token at once: exactly one pair is issued.
func TestRefresh_ConcurrentUseOfOneTokenHasOneWinner(t *testing.T) {
	e := newEnv(t)
	u := e.store.addUser(t, "a@x.test", domain.UserActive, testPassword, false)
	s := login(t, e, u.Email)
	const n = 16
	var (
		wg     sync.WaitGroup
		mu     sync.Mutex
		wins   int
		losses int
	)
	for range n {
		wg.Go(func() {
			_, err := e.auth.Refresh(context.Background(), s.RefreshToken, "192.0.2.1")
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				wins++
			case errors.Is(err, ErrInvalidRefresh):
				losses++
			default:
				t.Errorf("unexpected error: %v", err)
			}
		})
	}
	wg.Wait()
	if wins != 1 || losses != n-1 {
		t.Fatalf("wins = %d, losses = %d", wins, losses)
	}
	if e.store.liveTokens(u.ID) != 1 {
		t.Fatal("the losers must not revoke the winner's family inside the grace window")
	}
}

func TestRefresh_ReuseAfterGraceRevokesTheFamily(t *testing.T) {
	e := newEnv(t)
	u := e.store.addUser(t, "a@x.test", domain.UserActive, testPassword, false)
	s1 := login(t, e, u.Email)
	s2, err := e.auth.Refresh(context.Background(), s1.RefreshToken, "192.0.2.1")
	if err != nil {
		t.Fatal(err)
	}
	e.store.advance(RefreshReuseGrace + time.Second)
	if _, err := e.auth.Refresh(context.Background(), s1.RefreshToken, "192.0.2.1"); !errors.Is(err, ErrInvalidRefresh) {
		t.Fatalf("replay: err = %v", err)
	}
	if !e.log.has("security:auth.refresh_reuse") {
		t.Fatal("reuse not logged")
	}
	if _, err := e.auth.Refresh(context.Background(), s2.RefreshToken, "192.0.2.1"); !errors.Is(err, ErrInvalidRefresh) {
		t.Fatalf("the family's newest token must be revoked too, err = %v", err)
	}
	if !e.log.has("security:auth.refresh_revoked_family") {
		t.Fatal("use of a revoked family not logged")
	}
}

func TestRefresh_Rejections(t *testing.T) {
	e := newEnv(t)
	u := e.store.addUser(t, "a@x.test", domain.UserActive, testPassword, false)
	ctx := context.Background()
	for _, raw := range []string{"", "short", "!!!!", "QUFBQUFBQUFBQUFBQUFBQUFBQUFBQUFBQUFBQUFBQUE"} {
		if _, err := e.auth.Refresh(ctx, raw, "ip"); !errors.Is(err, ErrInvalidRefresh) {
			t.Errorf("%q: err = %v", raw, err)
		}
	}

	expired := login(t, e, u.Email)
	e.store.advance(RefreshIdleTTL + time.Hour)
	if _, err := e.auth.Refresh(ctx, expired.RefreshToken, "ip"); !errors.Is(err, ErrInvalidRefresh) {
		t.Fatalf("expired: err = %v", err)
	}
	if !e.log.has("security:auth.refresh_expired") {
		t.Fatal("expired use not logged")
	}

	// Claimed for a user disabled behind the token's back: nothing issued, family revoked.
	s := login(t, e, u.Email)
	e.store.setStatus(u.ID, domain.UserDisabled)
	if _, err := e.auth.Refresh(ctx, s.RefreshToken, "ip"); !errors.Is(err, ErrInvalidRefresh) {
		t.Fatalf("disabled: err = %v", err)
	}
	if !e.log.has("security:auth.refresh_inactive_user") || e.store.liveTokens(u.ID) != 0 {
		t.Fatal("inactive user's family not revoked")
	}
}

func TestRefresh_FamilyLimitKeepsTheTokenUsable(t *testing.T) {
	e := newEnv(t)
	u := e.store.addUser(t, "a@x.test", domain.UserActive, testPassword, false)
	s := login(t, e, u.Email)
	e.limits.limited[LimitRefreshFamily] = true
	if _, err := e.auth.Refresh(context.Background(), s.RefreshToken, "ip"); !errors.Is(err, ratelimit.ErrLimited) {
		t.Fatalf("err = %v, want a rate-limit hit", err)
	}
	e.limits.limited[LimitRefreshFamily] = false
	if _, err := e.auth.Refresh(context.Background(), s.RefreshToken, "ip"); err != nil {
		t.Fatalf("a limited refresh must roll its claim back: %v", err)
	}
}

func TestRefresh_NeverPastTheAbsoluteExpiry(t *testing.T) {
	e := newEnv(t)
	u := e.store.addUser(t, "root@x.test", domain.UserActive, testPassword, true)
	s := login(t, e, u.Email)
	e.store.advance(PrivilegedAbsoluteTTL - time.Hour)
	s2, err := e.auth.Refresh(context.Background(), s.RefreshToken, "ip")
	if err != nil {
		t.Fatal(err)
	}
	if !s2.RefreshExpiresAt.Equal(s.RefreshExpiresAt) {
		t.Fatalf("privileged refresh extended the session: %v then %v", s.RefreshExpiresAt, s2.RefreshExpiresAt)
	}
}

func TestAuthenticate_Floor(t *testing.T) {
	e := newEnv(t)
	u := e.store.addUser(t, "a@x.test", domain.UserActive, testPassword, false)
	ctx := context.Background()
	old := login(t, e, u.Email)
	if err := e.passwords.ChangePassword(ctx, Principal{UserID: u.ID}, testPassword, "a brand new password"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.auth.Authenticate(ctx, old.AccessToken); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("access token issued before the floor: err = %v", err)
	}
	fresh, err := e.auth.Login(ctx, u.Email, "a brand new password", "ip")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.auth.Authenticate(ctx, fresh.AccessToken); err != nil {
		t.Fatalf("access token issued after the floor: %v", err)
	}

	e.store.setStatus(u.ID, domain.UserDisabled)
	if _, err := e.auth.Authenticate(ctx, fresh.AccessToken); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("disabled user: err = %v", err)
	}
	if _, err := e.auth.Authenticate(ctx, "not.a.jwt"); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("garbage: err = %v", err)
	}
	ghost, _, err := e.signer.Sign(domain.UserID{1}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.auth.Authenticate(ctx, ghost); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("unknown user: err = %v", err)
	}
}

func TestLogout_RevokesTheFamilyAndIgnoresUnknownTokens(t *testing.T) {
	e := newEnv(t)
	u := e.store.addUser(t, "a@x.test", domain.UserActive, testPassword, false)
	s := login(t, e, u.Email)
	ctx := context.Background()
	if err := e.auth.Logout(ctx, s.RefreshToken); err != nil {
		t.Fatal(err)
	}
	if e.store.liveTokens(u.ID) != 0 {
		t.Fatal("family not revoked")
	}
	if err := e.auth.Logout(ctx, "garbage"); err != nil {
		t.Fatal(err)
	}
	if err := e.auth.Logout(ctx, "QUFBQUFBQUFBQUFBQUFBQUFBQUFBQUFBQUFBQUFBQUE"); err != nil {
		t.Fatal(err)
	}
}
