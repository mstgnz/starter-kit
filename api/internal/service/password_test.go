package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/mstgnz/starter-kit/api/internal/domain"
	"github.com/mstgnz/starter-kit/api/internal/platform/mail"
	"github.com/mstgnz/starter-kit/api/internal/platform/ratelimit"
)

const newPassword = "a brand new password"

// linkToken returns the raw token of the set-password link in a message.
func linkToken(t *testing.T, m mail.Message) string {
	t.Helper()
	_, rest, ok := strings.Cut(m.Text, "/set-password#token=")
	if !ok {
		t.Fatalf("no set-password link in %q", m.Text)
	}
	raw, _, _ := strings.Cut(rest, "\n")
	return raw
}

func lastMail(t *testing.T, e *env) mail.Message {
	t.Helper()
	msgs := e.mail.Messages()
	if len(msgs) == 0 {
		t.Fatal("no mail sent")
	}
	return msgs[len(msgs)-1]
}

func TestChangePassword_EndsEverySession(t *testing.T) {
	e := newEnv(t)
	u := e.store.addUser(t, "a@x.test", domain.UserActive, testPassword, false)
	ctx := context.Background()
	s := login(t, e, u.Email)
	if err := e.passwords.ChangePassword(ctx, Principal{UserID: u.ID}, testPassword, newPassword); err != nil {
		t.Fatal(err)
	}
	if e.store.liveTokens(u.ID) != 0 {
		t.Fatal("sessions survived a password change")
	}
	if _, err := e.auth.Refresh(ctx, s.RefreshToken, "ip"); !errors.Is(err, ErrInvalidRefresh) {
		t.Fatalf("old refresh token: err = %v", err)
	}
	if _, err := e.auth.Login(ctx, u.Email, testPassword, "ip"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("old password: err = %v", err)
	}
	if _, err := e.auth.Login(ctx, u.Email, newPassword, "ip"); err != nil {
		t.Fatalf("new password: %v", err)
	}
	if !e.log.has("security:auth.password_changed") {
		t.Fatal("change not logged")
	}
}

func TestChangePassword_Refusals(t *testing.T) {
	e := newEnv(t)
	u := e.store.addUser(t, "a@x.test", domain.UserActive, testPassword, false)
	ctx := context.Background()
	p := Principal{UserID: u.ID}
	if err := e.passwords.ChangePassword(ctx, p, testPassword, "short"); !errors.Is(err, ErrWeakPassword) {
		t.Fatalf("weak: err = %v", err)
	}
	if err := e.passwords.ChangePassword(ctx, p, "not my password", newPassword); !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("wrong current: err = %v", err)
	}
	if !e.log.has("security:auth.password_change_failed") {
		t.Fatal("wrong current password not logged")
	}
	if err := e.passwords.ChangePassword(ctx, Principal{UserID: domain.UserID{9}}, testPassword, newPassword); err == nil {
		t.Fatal("unknown user changed a password")
	}
	e.limits.limited[LimitPasswordUser] = true
	if err := e.passwords.ChangePassword(ctx, p, testPassword, newPassword); !errors.Is(err, ratelimit.ErrLimited) {
		t.Fatalf("limited: err = %v", err)
	}
	if !e.log.has("security:ratelimit.hit") {
		t.Fatal("limit hit not logged")
	}
	if e.store.user(u.ID).PasswordHash == "" {
		t.Fatal("hash lost")
	}
}

// racingStore changes the stored hash right after the service reads it, as a concurrent
// change or reset would.
type racingStore struct{ *fakeStore }

func (r racingStore) UserByID(ctx context.Context, id domain.UserID) (domain.User, error) {
	u, err := r.fakeStore.UserByID(ctx, id)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.users[id].PasswordHash = "changed elsewhere"
	return u, err
}

func TestChangePassword_LosesToAConcurrentChange(t *testing.T) {
	e := newEnv(t)
	u := e.store.addUser(t, "a@x.test", domain.UserActive, testPassword, false)
	svc := NewPasswordService(racingStore{e.store}, &Links{}, e.tasks, e.mail, e.limits, e.log)
	err := svc.ChangePassword(context.Background(), Principal{UserID: u.ID}, testPassword, newPassword)
	if !errors.Is(err, ErrPasswordChanged) {
		t.Fatalf("err = %v, want ErrPasswordChanged", err)
	}
	if e.store.user(u.ID).PasswordHash != "changed elsewhere" {
		t.Fatal("the stale write replaced the concurrent one")
	}
}

func TestReset_LinkSetsThePasswordOnce(t *testing.T) {
	e := newEnv(t)
	u := e.store.addUser(t, "a@x.test", domain.UserActive, testPassword, false)
	ctx := context.Background()
	s := login(t, e, u.Email)
	e.passwords.RequestReset(ctx, " A@X.test ", "ip")
	m := lastMail(t, e)
	if m.To != u.Email || !strings.Contains(m.Text, "https://panel.test/set-password#token=") {
		t.Fatalf("mail = %+v", m)
	}
	raw := linkToken(t, m)
	if err := e.passwords.CompleteToken(ctx, raw, newPassword, "ip"); err != nil {
		t.Fatal(err)
	}
	if e.store.liveTokens(u.ID) != 0 {
		t.Fatal("a reset must end every session")
	}
	if _, err := e.auth.Refresh(ctx, s.RefreshToken, "ip"); !errors.Is(err, ErrInvalidRefresh) {
		t.Fatal("old refresh token still works")
	}
	if _, err := e.auth.Login(ctx, u.Email, newPassword, "ip"); err != nil {
		t.Fatalf("new password: %v", err)
	}
	if err := e.passwords.CompleteToken(ctx, raw, "another fine password", "ip"); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("second use: err = %v", err)
	}
	if !e.log.has("security:auth.reset_sent") || !e.log.has("security:auth.token_completed") || !e.log.has("security:auth.token_rejected") {
		t.Fatalf("events = %v", e.log.events)
	}
}

func TestReset_ANewLinkSupersedesTheOld(t *testing.T) {
	e := newEnv(t)
	u := e.store.addUser(t, "a@x.test", domain.UserActive, testPassword, false)
	ctx := context.Background()
	e.passwords.RequestReset(ctx, u.Email, "ip")
	first := linkToken(t, lastMail(t, e))
	e.passwords.RequestReset(ctx, u.Email, "ip")
	second := linkToken(t, lastMail(t, e))
	if err := e.passwords.CompleteToken(ctx, first, newPassword, "ip"); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("superseded link: err = %v", err)
	}
	if err := e.passwords.CompleteToken(ctx, second, newPassword, "ip"); err != nil {
		t.Fatalf("latest link: %v", err)
	}
}

func TestReset_ExpiredLink(t *testing.T) {
	e := newEnv(t)
	u := e.store.addUser(t, "a@x.test", domain.UserActive, testPassword, false)
	ctx := context.Background()
	e.passwords.RequestReset(ctx, u.Email, "ip")
	raw := linkToken(t, lastMail(t, e))
	e.store.advance(ActionTokenTTL + time.Second)
	if err := e.passwords.CompleteToken(ctx, raw, newPassword, "ip"); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("err = %v", err)
	}
}

// Every address gets the same silent answer; only an active account gets mail.
func TestRequestReset_SendsOnlyToActiveAccounts(t *testing.T) {
	e := newEnv(t)
	e.store.addUser(t, "invited@x.test", domain.UserInvited, "", false)
	e.store.addUser(t, "disabled@x.test", domain.UserDisabled, testPassword, false)
	ctx := context.Background()
	for _, email := range []string{"nobody@x.test", "invited@x.test", "disabled@x.test", "not an email"} {
		e.passwords.RequestReset(ctx, email, "ip")
	}
	if n := len(e.mail.Messages()); n != 0 {
		t.Fatalf("%d mails sent", n)
	}
	if !e.log.has("security:auth.reset_unknown") || !e.log.has("security:auth.reset_not_active") {
		t.Fatalf("events = %v", e.log.events)
	}
}

func TestRequestReset_FailuresAreLoggedNotReturned(t *testing.T) {
	ctx := context.Background()

	t.Run("limited", func(t *testing.T) {
		e := newEnv(t)
		e.store.addUser(t, "a@x.test", domain.UserActive, testPassword, false)
		e.limits.limited[LimitForgotEmail] = true
		e.passwords.RequestReset(ctx, "a@x.test", "ip")
		if len(e.mail.Messages()) != 0 || !e.log.has("security:ratelimit.hit") {
			t.Fatalf("events = %v", e.log.events)
		}
	})
	t.Run("limiter down", func(t *testing.T) {
		e := newEnv(t)
		e.limits.err = errors.New("store down")
		e.passwords.RequestReset(ctx, "a@x.test", "ip")
		if !e.log.has("error:auth.reset_failed") {
			t.Fatalf("events = %v", e.log.events)
		}
	})
	t.Run("queue full", func(t *testing.T) {
		e := newEnv(t)
		e.tasks.full = true
		e.passwords.RequestReset(ctx, "a@x.test", "ip")
		if !e.log.has("warn:auth.reset_dropped") {
			t.Fatalf("events = %v", e.log.events)
		}
	})
	t.Run("token not issued", func(t *testing.T) {
		e := newEnv(t)
		e.store.addUser(t, "a@x.test", domain.UserActive, testPassword, false)
		e.store.issueTokenFn = func() error { return errors.New("db down") }
		e.passwords.RequestReset(ctx, "a@x.test", "ip")
		if len(e.mail.Messages()) != 0 || !e.log.has("error:auth.reset_failed") {
			t.Fatalf("events = %v", e.log.events)
		}
	})
	t.Run("mail fails", func(t *testing.T) {
		e := newEnv(t)
		e.store.addUser(t, "a@x.test", domain.UserActive, testPassword, false)
		svc := NewPasswordService(e.store, &Links{}, e.tasks, failMailer{}, e.limits, e.log)
		svc.RequestReset(ctx, "a@x.test", "ip")
		if !e.log.has("error:mail.send_failed") {
			t.Fatalf("events = %v", e.log.events)
		}
	})
}

func TestCompleteToken_RejectsBeforeTouchingTheStore(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	if err := e.passwords.CompleteToken(ctx, "whatever", "short", "ip"); !errors.Is(err, ErrWeakPassword) {
		t.Fatalf("weak: err = %v", err)
	}
	for _, raw := range []string{"", "short", "QUFBQUFBQUFBQUFBQUFBQUFBQUFBQUFBQUFBQUFBQUE"} {
		if err := e.passwords.CompleteToken(ctx, raw, newPassword, "ip"); !errors.Is(err, ErrInvalidToken) {
			t.Errorf("%q: err = %v", raw, err)
		}
	}
}

func TestLinks_TokenRidesInTheFragment(t *testing.T) {
	got := (&Links{PanelBaseURL: "https://panel.example"}).SetPassword("abc")
	if got != "https://panel.example/set-password#token=abc" {
		t.Fatalf("link = %q", got)
	}
}
