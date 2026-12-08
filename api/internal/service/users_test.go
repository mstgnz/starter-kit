package service

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/mstgnz/starter-kit/api/internal/domain"
	"github.com/mstgnz/starter-kit/api/internal/platform/ratelimit"
)

func TestMe_PermissionsBySource(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	root := e.store.addUser(t, "root@x.test", domain.UserActive, testPassword, true)
	viewer := e.store.addUser(t, "viewer@x.test", domain.UserActive, testPassword, false, "viewer")

	_, perms, err := e.users.Me(ctx, Principal{UserID: root.ID, IsSuperuser: true})
	if err != nil || !slices.Equal(perms, CatalogueKeys()) {
		t.Fatalf("superuser perms = %v, %v", perms, err)
	}
	u, perms, err := e.users.Me(ctx, Principal{UserID: viewer.ID})
	if err != nil || u.ID != viewer.ID || !slices.Equal(perms, []string{domain.PermUsersRead}) {
		t.Fatalf("viewer = %v, %v", perms, err)
	}
	if _, _, err := e.users.Me(ctx, Principal{UserID: domain.UserID{7}}); !errors.Is(err, ErrUserNotFound) {
		t.Fatalf("unknown: err = %v", err)
	}
}

func TestList_PageSizeBounds(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	for i := range 3 {
		e.store.addUser(t, string(rune('a'+i))+"@x.test", domain.UserActive, "", false)
	}
	page, err := e.users.List(ctx, nil, 2)
	if err != nil || len(page.Users) != 2 || page.Next == nil {
		t.Fatalf("page = %+v, %v", page, err)
	}
	rest, err := e.users.List(ctx, page.Next, 2)
	if err != nil || len(rest.Users) != 1 || rest.Next != nil {
		t.Fatalf("rest = %+v, %v", rest, err)
	}
	if rest.Users[0].ID == page.Users[0].ID || rest.Users[0].ID == page.Users[1].ID {
		t.Fatal("pages overlap")
	}
	all, err := e.users.List(ctx, nil, 0)
	if err != nil || len(all.Users) != 3 {
		t.Fatalf("default limit: %+v, %v", all, err)
	}
	capped, err := e.users.List(ctx, nil, MaxPageSize*10)
	if err != nil || len(capped.Users) != 3 {
		t.Fatalf("capped: %+v, %v", capped, err)
	}
}

func TestGet_UserWithRoles(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	u := e.store.addUser(t, "a@x.test", domain.UserActive, "", false, "viewer", "admin")
	d, err := e.users.Get(ctx, u.ID)
	if err != nil || d.User.ID != u.ID || !slices.Equal(d.Roles, []string{"admin", "viewer"}) {
		t.Fatalf("detail = %+v, %v", d, err)
	}
	if _, err := e.users.Get(ctx, domain.UserID{7}); !errors.Is(err, ErrUserNotFound) {
		t.Fatalf("unknown: err = %v", err)
	}
}

func TestInvite_CreatesAnInvitedAccountAndMailsTheLink(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	admin := e.store.addUser(t, "admin@x.test", domain.UserActive, testPassword, false, "admin")
	u, err := e.users.Invite(ctx, Principal{UserID: admin.ID}, " New@X.test ", "  New Person ")
	if err != nil {
		t.Fatal(err)
	}
	if u.Email != "new@x.test" || u.Name != "New Person" || u.Status != domain.UserInvited || u.IsSuperuser {
		t.Fatalf("user = %+v", u)
	}
	raw := linkToken(t, lastMail(t, e))
	if err := e.passwords.CompleteToken(ctx, raw, newPassword, "ip"); err != nil {
		t.Fatal(err)
	}
	got := e.store.user(u.ID)
	if got.Status != domain.UserActive || got.EmailVerifiedAt == nil {
		t.Fatalf("after link: %+v", got)
	}
	if _, err := e.auth.Login(ctx, u.Email, newPassword, "ip"); err != nil {
		t.Fatalf("login after invite: %v", err)
	}
}

func TestInvite_Refusals(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	p := Principal{UserID: e.store.addUser(t, "admin@x.test", domain.UserActive, testPassword, true).ID, IsSuperuser: true}
	cases := []struct {
		email, name string
		want        error
	}{
		{"not-an-email", "Name", ErrInvalidEmail},
		{"ok@x.test", "   ", ErrInvalidName},
		{"ok@x.test", "bad\x00name", ErrInvalidName},
		{"ADMIN@x.test", "Someone", ErrEmailTaken},
	}
	for _, tc := range cases {
		if _, err := e.users.Invite(ctx, p, tc.email, tc.name); !errors.Is(err, tc.want) {
			t.Errorf("%q %q: err = %v, want %v", tc.email, tc.name, err, tc.want)
		}
	}
	if len(e.mail.Messages()) != 0 {
		t.Fatal("a refused invite sent mail")
	}
}

func TestInvite_DeliveryProblemsAreLogged(t *testing.T) {
	ctx := context.Background()
	t.Run("queue full", func(t *testing.T) {
		e := newEnv(t)
		e.tasks.full = true
		if _, err := e.users.Invite(ctx, Principal{IsSuperuser: true}, "a@x.test", "A"); err != nil {
			t.Fatal(err)
		}
		if !e.log.has("warn:mail.dropped") {
			t.Fatalf("events = %v", e.log.events)
		}
	})
	t.Run("mail fails", func(t *testing.T) {
		e := newEnv(t)
		svc := NewUserService(e.store, e.store, &Links{}, e.tasks, failMailer{}, e.limits, e.log)
		if _, err := svc.Invite(ctx, Principal{IsSuperuser: true}, "a@x.test", "A"); err != nil {
			t.Fatal(err)
		}
		if !e.log.has("error:mail.send_failed") {
			t.Fatalf("events = %v", e.log.events)
		}
	})
	t.Run("token races", func(t *testing.T) {
		e := newEnv(t)
		for _, tc := range []struct{ store, want error }{
			{domain.ErrDuplicate, ErrInviteAlreadyInFlight},
			{domain.ErrStale, ErrNotInvited},
		} {
			e.store.issueTokenFn = func() error { return tc.store }
			u := e.store.addUser(t, tc.store.Error()+"@x.test", domain.UserInvited, "", false)
			if err := e.users.ResendInvite(ctx, Principal{IsSuperuser: true}, u.ID); !errors.Is(err, tc.want) {
				t.Errorf("%v: err = %v, want %v", tc.store, err, tc.want)
			}
		}
	})
}

func TestResendInvite(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	admin := e.store.addUser(t, "admin@x.test", domain.UserActive, testPassword, false, "admin")
	p := Principal{UserID: admin.ID}
	invited := e.store.addUser(t, "inv@x.test", domain.UserInvited, "", false)
	active := e.store.addUser(t, "act@x.test", domain.UserActive, testPassword, false)
	root := e.store.addUser(t, "root@x.test", domain.UserInvited, "", true)

	if err := e.users.ResendInvite(ctx, p, invited.ID); err != nil {
		t.Fatal(err)
	}
	if lastMail(t, e).To != invited.Email {
		t.Fatal("no new link mailed")
	}
	if err := e.users.ResendInvite(ctx, p, active.ID); !errors.Is(err, ErrNotInvited) {
		t.Fatalf("active: err = %v", err)
	}
	if err := e.users.ResendInvite(ctx, p, root.ID); !errors.Is(err, ErrTargetAbove) {
		t.Fatalf("superuser target: err = %v", err)
	}
	if err := e.users.ResendInvite(ctx, p, domain.UserID{7}); !errors.Is(err, ErrUserNotFound) {
		t.Fatalf("unknown: err = %v", err)
	}
}

// Each invitation mail counts under the caller's limit and the invited address's; a hit
// creates no account, sends nothing and is logged; a limiter failure is an error.
func TestInviteMails_AreLimitedPerCallerAndPerAddress(t *testing.T) {
	ctx := context.Background()
	for _, name := range []string{LimitInviteUser, LimitInviteTarget} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			admin := e.store.addUser(t, "admin@x.test", domain.UserActive, testPassword, false, "admin")
			p := Principal{UserID: admin.ID}
			invited := e.store.addUser(t, "inv@x.test", domain.UserInvited, "", false)
			e.limits.limited[name] = true

			if _, err := e.users.Invite(ctx, p, "new@x.test", "New"); !errors.Is(err, ratelimit.ErrLimited) {
				t.Fatalf("invite: err = %v, want a rate-limit hit", err)
			}
			if _, err := e.store.UserByEmail(ctx, "new@x.test"); !errors.Is(err, domain.ErrNotFound) {
				t.Fatalf("a limited invite created the account: %v", err)
			}
			if err := e.users.ResendInvite(ctx, p, invited.ID); !errors.Is(err, ratelimit.ErrLimited) {
				t.Fatalf("resend: err = %v, want a rate-limit hit", err)
			}
			if len(e.mail.Messages()) != 0 || !e.log.has("security:ratelimit.hit") {
				t.Fatalf("mails %d, events %v", len(e.mail.Messages()), e.log.events)
			}
			e.limits.err = errors.New("store down")
			if err := e.users.ResendInvite(ctx, p, invited.ID); err == nil || errors.Is(err, ratelimit.ErrLimited) {
				t.Fatalf("a limiter failure must surface as an error, got %v", err)
			}
		})
	}
}

func TestInviteSuperuser_SendsSynchronously(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	e.tasks.full = true // the command line path must not depend on the pool
	u, err := e.users.InviteSuperuser(ctx, "root@x.test", "Root")
	if err != nil {
		t.Fatal(err)
	}
	if !u.IsSuperuser || u.Status != domain.UserInvited || lastMail(t, e).To != "root@x.test" {
		t.Fatalf("user = %+v", u)
	}
	if _, err := e.users.InviteSuperuser(ctx, "root@x.test", "Root"); !errors.Is(err, ErrEmailTaken) {
		t.Fatalf("duplicate: err = %v", err)
	}
	if _, err := e.users.InviteSuperuser(ctx, "bad", "Root"); !errors.Is(err, ErrInvalidEmail) {
		t.Fatalf("bad email: err = %v", err)
	}
	if _, err := e.users.InviteSuperuser(ctx, "x@x.test", ""); !errors.Is(err, ErrInvalidName) {
		t.Fatalf("bad name: err = %v", err)
	}
	failing := NewUserService(e.store, e.store, &Links{}, e.tasks, failMailer{}, e.limits, e.log)
	if _, err := failing.InviteSuperuser(ctx, "other@x.test", "Other"); err == nil {
		t.Fatal("a failed delivery must reach the operator")
	}
	e.store.issueTokenFn = func() error { return errors.New("db down") }
	if _, err := e.users.InviteSuperuser(ctx, "third@x.test", "Third"); err == nil {
		t.Fatal("a failed token must reach the operator")
	}
}

// Role target guard: target below me, myself, and above me (M-USERS-01, M-USERS-02).
func TestUpdate_TargetGuard(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	admin := e.store.addUser(t, "admin@x.test", domain.UserActive, testPassword, false, "admin")
	p := Principal{UserID: admin.ID}
	below := e.store.addUser(t, "viewer@x.test", domain.UserActive, testPassword, false, "viewer")
	root := e.store.addUser(t, "root@x.test", domain.UserActive, testPassword, true)

	// A role holding a permission outside the catalogue the admin holds.
	e.store.mu.Lock()
	e.store.roles = append(e.store.roles, domain.Role{ID: 99, Key: "auditor", Permissions: []string{"audit.read"}})
	e.store.mu.Unlock()
	wider := e.store.addUser(t, "auditor@x.test", domain.UserActive, testPassword, false, "auditor")

	if _, err := e.users.Update(ctx, p, below.ID, new("Renamed"), nil); err != nil {
		t.Fatalf("below: %v", err)
	}
	if _, err := e.users.Update(ctx, p, admin.ID, new("Me Renamed"), nil); err != nil {
		t.Fatalf("own name: %v", err)
	}
	if _, err := e.users.Update(ctx, p, admin.ID, nil, new(domain.UserDisabled)); !errors.Is(err, ErrCannotTargetSelf) {
		t.Fatalf("own status: err = %v", err)
	}
	if _, err := e.users.Update(ctx, p, root.ID, new("x"), nil); !errors.Is(err, ErrTargetAbove) {
		t.Fatalf("superuser target: err = %v", err)
	}
	if _, err := e.users.Update(ctx, p, wider.ID, new("x"), nil); !errors.Is(err, ErrTargetAbove) {
		t.Fatalf("wider target: err = %v", err)
	}
	if _, err := e.users.Update(ctx, Principal{UserID: root.ID, IsSuperuser: true}, wider.ID, new("Fine"), nil); err != nil {
		t.Fatalf("superuser caller: %v", err)
	}
	if _, err := e.users.Update(ctx, Principal{UserID: root.ID, IsSuperuser: true}, root.ID, nil, new(domain.UserDisabled)); !errors.Is(err, ErrCannotTargetSelf) {
		t.Fatalf("superuser own status: err = %v", err)
	}
}

func TestUpdate_StatusRules(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	p := Principal{UserID: e.store.addUser(t, "root@x.test", domain.UserActive, testPassword, true).ID, IsSuperuser: true}
	u := e.store.addUser(t, "a@x.test", domain.UserActive, testPassword, false)
	invited := e.store.addUser(t, "inv@x.test", domain.UserInvited, "", false)
	s := login(t, e, u.Email)

	got, err := e.users.Update(ctx, p, u.ID, nil, new(domain.UserDisabled))
	if err != nil || got.Status != domain.UserDisabled {
		t.Fatalf("disable: %+v, %v", got, err)
	}
	if e.store.liveTokens(u.ID) != 0 {
		t.Fatal("disabling must end every session")
	}
	if _, err := e.auth.Authenticate(ctx, s.AccessToken); !errors.Is(err, ErrUnauthenticated) {
		t.Fatal("a disabled user's access token still works")
	}
	if !e.log.has("security:users.status_changed") {
		t.Fatal("status change not logged")
	}
	if got, err = e.users.Update(ctx, p, u.ID, nil, new(domain.UserActive)); err != nil || got.Status != domain.UserActive {
		t.Fatalf("re-enable: %+v, %v", got, err)
	}
	if _, err := e.users.Update(ctx, p, invited.ID, nil, new(domain.UserActive)); !errors.Is(err, ErrCannotActivateInvited) {
		t.Fatalf("activate invited: err = %v", err)
	}
	if _, err := e.users.Update(ctx, p, u.ID, nil, new(domain.UserInvited)); !errors.Is(err, ErrInvalidStatus) {
		t.Fatalf("status invited: err = %v", err)
	}
	if _, err := e.users.Update(ctx, p, u.ID, new("\t"), nil); !errors.Is(err, ErrInvalidName) {
		t.Fatalf("blank name: err = %v", err)
	}
	if _, err := e.users.Update(ctx, p, domain.UserID{7}, new("x"), nil); !errors.Is(err, ErrUserNotFound) {
		t.Fatalf("unknown: err = %v", err)
	}
}

func TestSetRoles(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	admin := e.store.addUser(t, "admin@x.test", domain.UserActive, testPassword, false, "admin")
	viewer := e.store.addUser(t, "viewer@x.test", domain.UserActive, testPassword, false, "viewer")
	target := e.store.addUser(t, "t@x.test", domain.UserActive, testPassword, false)
	root := e.store.addUser(t, "root@x.test", domain.UserActive, testPassword, true)
	s := login(t, e, target.Email)

	keys, err := e.users.SetRoles(ctx, Principal{UserID: admin.ID}, target.ID, []string{"viewer", "viewer"})
	if err != nil || !slices.Equal(keys, []string{"viewer"}) {
		t.Fatalf("grant viewer: %v, %v", keys, err)
	}
	if e.store.liveTokens(target.ID) != 0 {
		t.Fatal("a role change must end every session")
	}
	if _, err := e.auth.Authenticate(ctx, s.AccessToken); !errors.Is(err, ErrUnauthenticated) {
		t.Fatal("an access token survived a role change")
	}
	if _, err := e.users.SetRoles(ctx, Principal{UserID: viewer.ID}, target.ID, []string{"admin"}); !errors.Is(err, ErrRoleAboveCaller) {
		t.Fatalf("escalation: err = %v", err)
	}
	if _, err := e.users.SetRoles(ctx, Principal{UserID: admin.ID}, admin.ID, []string{}); !errors.Is(err, ErrCannotTargetSelf) {
		t.Fatalf("self: err = %v", err)
	}
	if _, err := e.users.SetRoles(ctx, Principal{UserID: admin.ID}, root.ID, []string{}); !errors.Is(err, ErrTargetAbove) {
		t.Fatalf("superuser target: err = %v", err)
	}
	if _, err := e.users.SetRoles(ctx, Principal{UserID: admin.ID}, target.ID, []string{"nope"}); !errors.Is(err, ErrUnknownRole) {
		t.Fatalf("unknown role: err = %v", err)
	}
	if _, err := e.users.SetRoles(ctx, Principal{UserID: admin.ID}, domain.UserID{7}, nil); !errors.Is(err, ErrUserNotFound) {
		t.Fatalf("unknown user: err = %v", err)
	}
	keys, err = e.users.SetRoles(ctx, Principal{UserID: root.ID, IsSuperuser: true}, target.ID, []string{})
	if err != nil || len(keys) != 0 {
		t.Fatalf("clear: %v, %v", keys, err)
	}
	if got, _ := e.store.UserRoleKeys(ctx, target.ID); len(got) != 0 {
		t.Fatalf("roles left: %v", got)
	}
	if !e.log.has("security:users.roles_changed") {
		t.Fatal("role change not logged")
	}
}

func TestRoles_ListsTheSeededRoles(t *testing.T) {
	e := newEnv(t)
	roles, err := e.users.Roles(context.Background())
	if err != nil || len(roles) != len(DefaultRoles) {
		t.Fatalf("roles = %v, %v", roles, err)
	}
}

// Every key a default role grants is in the catalogue grantz.Sync writes.
func TestDefaultRoles_UseOnlyCatalogueKeys(t *testing.T) {
	cat := CatalogueKeys()
	if len(cat) < 5 {
		t.Fatalf("catalogue walked %d keys", len(cat))
	}
	for _, r := range DefaultRoles {
		for _, k := range r.Permissions {
			if !slices.Contains(cat, k) {
				t.Errorf("role %s grants %s, which is not in the catalogue", r.Key, k)
			}
		}
	}
	for _, k := range PrivilegedPermissions {
		if !slices.Contains(cat, k) {
			t.Errorf("privileged key %s is not in the catalogue", k)
		}
	}
}
