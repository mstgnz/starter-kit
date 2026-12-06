package service

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"testing"
	"time"
	"uuid"

	"golang.org/x/crypto/bcrypt"

	"github.com/mstgnz/starter-kit/api/internal/domain"
	"github.com/mstgnz/starter-kit/api/internal/platform/accesstoken"
	"github.com/mstgnz/starter-kit/api/internal/platform/mail"
	"github.com/mstgnz/starter-kit/api/internal/platform/ratelimit"
	"github.com/mstgnz/starter-kit/api/internal/platform/worker"
)

// fakeStore keeps real state behind one mutex, so its answers follow the same rules as
// the repository's transactions: a claim wins once, a floor move revokes what exists.
type fakeStore struct {
	mu        sync.Mutex
	now       time.Time
	users     map[domain.UserID]*domain.User
	refresh   []*domain.RefreshToken
	action    []*fakeAction
	roles     []domain.Role
	userRoles map[domain.UserID][]int64
	nextID    int64

	onIssue      func(id domain.UserID) // runs at the start of IssueSession, before the lock check
	issueTokenFn func() error           // replaces IssueActionToken's result when set
}

type fakeAction struct {
	userID    domain.UserID
	purpose   domain.TokenPurpose
	hash      []byte
	expiresAt time.Time
	usedAt    *time.Time
}

func newFakeStore() *fakeStore {
	f := &fakeStore{
		// Real time: access tokens signed on this clock are verified against time.Now.
		now:       time.Now().UTC().Truncate(time.Millisecond),
		users:     map[domain.UserID]*domain.User{},
		userRoles: map[domain.UserID][]int64{},
	}
	for i, r := range DefaultRoles {
		r.ID = int64(i + 1)
		f.roles = append(f.roles, r)
	}
	return f
}

// clock is clock_timestamp(): strictly increasing.
func (f *fakeStore) clock() time.Time {
	f.now = f.now.Add(time.Millisecond)
	return f.now
}

func (f *fakeStore) advance(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.now = f.now.Add(d)
}

func (f *fakeStore) addUser(t *testing.T, email string, status domain.UserStatus, password string, superuser bool, roleKeys ...string) domain.User {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	u := &domain.User{
		ID: uuid.NewV7(), Email: email, Name: "User " + email, Status: status, IsSuperuser: superuser,
		TokensValidAfter: f.clock(), CreatedAt: f.now, UpdatedAt: f.now,
	}
	if password != "" {
		h, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
		if err != nil {
			t.Fatal(err)
		}
		u.PasswordHash = string(h)
	}
	for _, k := range roleKeys {
		i := slices.IndexFunc(f.roles, func(r domain.Role) bool { return r.Key == k })
		if i < 0 {
			t.Fatalf("no role %s", k)
		}
		f.userRoles[u.ID] = append(f.userRoles[u.ID], f.roles[i].ID)
	}
	f.users[u.ID] = u
	return *u
}

func (f *fakeStore) user(id domain.UserID) domain.User {
	f.mu.Lock()
	defer f.mu.Unlock()
	return *f.users[id]
}

func (f *fakeStore) setStatus(id domain.UserID, s domain.UserStatus) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.users[id].Status = s
}

// liveTokens counts the user's refresh tokens that a refresh could still claim.
func (f *fakeStore) liveTokens(id domain.UserID) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, t := range f.refresh {
		if t.UserID == id && t.RevokedAt == nil && t.UsedAt == nil && t.ExpiresAt.After(f.now) {
			n++
		}
	}
	return n
}

func (f *fakeStore) findUserByEmail(email string) *domain.User {
	for _, u := range f.users {
		if u.Email == email {
			return u
		}
	}
	return nil
}

func (f *fakeStore) UserByEmail(_ context.Context, email string) (domain.User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if u := f.findUserByEmail(email); u != nil {
		return *u, nil
	}
	return domain.User{}, fmt.Errorf("user by email: %w", domain.ErrNotFound)
}

func (f *fakeStore) UserByID(_ context.Context, id domain.UserID) (domain.User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if u, ok := f.users[id]; ok {
		return *u, nil
	}
	return domain.User{}, fmt.Errorf("user by id: %w", domain.ErrNotFound)
}

func (f *fakeStore) IssueSession(_ context.Context, id domain.UserID, expectedHash string, mint func(domain.AuthState) (domain.NewRefreshToken, error)) error {
	if f.onIssue != nil {
		f.onIssue(id)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	u, ok := f.users[id]
	if !ok {
		return domain.ErrNotFound
	}
	if u.Status != domain.UserActive || u.PasswordHash != expectedHash {
		return fmt.Errorf("issue session: %w", domain.ErrStale)
	}
	next, err := mint(domain.AuthState{User: *u, Now: f.clock()})
	if err != nil {
		return err
	}
	f.insertRefresh(id, next)
	return nil
}

func (f *fakeStore) insertRefresh(id domain.UserID, t domain.NewRefreshToken) {
	f.nextID++
	f.refresh = append(f.refresh, &domain.RefreshToken{
		ID: f.nextID, UserID: id, FamilyID: t.FamilyID, TokenHash: t.TokenHash,
		ExpiresAt: t.ExpiresAt, AbsoluteExpiresAt: t.AbsoluteExpiresAt, CreatedAt: f.now,
	})
}

func (f *fakeStore) RotateSession(_ context.Context, hash []byte, mint func(domain.AuthState, domain.RefreshToken) (domain.NewRefreshToken, error)) (domain.RotateResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	i := slices.IndexFunc(f.refresh, func(t *domain.RefreshToken) bool { return bytes.Equal(t.TokenHash, hash) })
	if i < 0 {
		return domain.RotateResult{}, fmt.Errorf("find refresh token: %w", domain.ErrNotFound)
	}
	t := f.refresh[i]
	u := f.users[t.UserID]
	out := domain.RotateResult{State: domain.AuthState{User: *u, Now: f.clock()}}
	now := out.State.Now
	if t.UsedAt != nil || t.RevokedAt != nil || !t.ExpiresAt.After(now) {
		out.Token = *t
		return out, nil
	}
	t.UsedAt = &now
	out.Token = *t
	out.Claimed = true
	if u.Status != domain.UserActive {
		return out, nil
	}
	next, err := mint(out.State, *t)
	if err != nil {
		t.UsedAt = nil // the transaction rolls back
		return domain.RotateResult{}, err
	}
	f.insertRefresh(t.UserID, next)
	return out, nil
}

func (f *fakeStore) RevokeFamily(_ context.Context, familyID uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.revokeWhere(func(t *domain.RefreshToken) bool { return t.FamilyID == familyID })
	return nil
}

func (f *fakeStore) RevokeFamilyByToken(_ context.Context, hash []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	i := slices.IndexFunc(f.refresh, func(t *domain.RefreshToken) bool { return bytes.Equal(t.TokenHash, hash) })
	if i < 0 {
		return nil
	}
	fam := f.refresh[i].FamilyID
	f.revokeWhere(func(t *domain.RefreshToken) bool { return t.FamilyID == fam })
	return nil
}

func (f *fakeStore) revokeWhere(match func(*domain.RefreshToken) bool) {
	now := f.now
	for _, t := range f.refresh {
		if match(t) && t.RevokedAt == nil {
			t.RevokedAt = &now
		}
	}
}

// moveFloor is the floor move every revoking write starts with.
func (f *fakeStore) moveFloor(u *domain.User) {
	u.TokensValidAfter = f.clock()
	f.revokeWhere(func(t *domain.RefreshToken) bool { return t.UserID == u.ID })
}

func (f *fakeStore) ChangePassword(_ context.Context, id domain.UserID, oldHash, newHash string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	u, ok := f.users[id]
	if !ok || u.PasswordHash != oldHash || u.Status != domain.UserActive {
		return fmt.Errorf("change password: %w", domain.ErrStale)
	}
	u.PasswordHash = newHash
	f.moveFloor(u)
	return nil
}

func (f *fakeStore) IssueActionToken(_ context.Context, t domain.NewActionToken, requireStatus domain.UserStatus) error {
	if f.issueTokenFn != nil {
		if err := f.issueTokenFn(); err != nil {
			return err
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	u, ok := f.users[t.UserID]
	if !ok {
		return domain.ErrNotFound
	}
	if u.Status != requireStatus {
		return fmt.Errorf("issue token: %w", domain.ErrStale)
	}
	now := f.clock()
	for _, a := range f.action {
		if a.userID == t.UserID && a.purpose == t.Purpose && a.usedAt == nil {
			a.usedAt = &now
		}
	}
	f.action = append(f.action, &fakeAction{userID: t.UserID, purpose: t.Purpose, hash: t.TokenHash, expiresAt: now.Add(t.TTL)})
	return nil
}

func (f *fakeStore) CompleteActionToken(_ context.Context, hash []byte, passwordHash string) (domain.User, domain.TokenPurpose, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	i := slices.IndexFunc(f.action, func(a *fakeAction) bool { return bytes.Equal(a.hash, hash) })
	if i < 0 {
		return domain.User{}, "", fmt.Errorf("find action token: %w", domain.ErrNotFound)
	}
	a := f.action[i]
	u := f.users[a.userID]
	now := f.clock()
	if u.Status == domain.UserDisabled || a.usedAt != nil || !a.expiresAt.After(now) {
		return domain.User{}, "", fmt.Errorf("claim action token: %w", domain.ErrNotFound)
	}
	for _, o := range f.action {
		if o.userID == a.userID && o.usedAt == nil {
			o.usedAt = &now
		}
	}
	u.PasswordHash = passwordHash
	u.Status = domain.UserActive
	if u.EmailVerifiedAt == nil {
		u.EmailVerifiedAt = &now
	}
	f.moveFloor(u)
	return *u, a.purpose, nil
}

func (f *fakeStore) ListUsers(_ context.Context, after *domain.UserID, limit int) (domain.UserPage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	all := make([]domain.User, 0, len(f.users))
	for _, u := range f.users {
		if after == nil || u.ID.String() > after.String() {
			all = append(all, *u)
		}
	}
	slices.SortFunc(all, func(a, b domain.User) int { return cmp.Compare(a.ID.String(), b.ID.String()) })
	page := domain.UserPage{Users: all}
	if len(all) > limit {
		page.Users = all[:limit]
		next := all[limit-1].ID
		page.Next = &next
	}
	return page, nil
}

func (f *fakeStore) CreateUser(_ context.Context, nu domain.NewUser) (domain.User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.findUserByEmail(nu.Email) != nil {
		return domain.User{}, fmt.Errorf("create user: %w", domain.ErrDuplicate)
	}
	u := &domain.User{
		ID: uuid.NewV7(), Email: nu.Email, Name: nu.Name, Status: domain.UserInvited,
		IsSuperuser: nu.IsSuperuser, TokensValidAfter: f.clock(), CreatedAt: f.now, UpdatedAt: f.now,
	}
	f.users[u.ID] = u
	return *u, nil
}

func (f *fakeStore) UpdateUser(_ context.Context, id domain.UserID, upd domain.UserUpdate) (domain.User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	u, ok := f.users[id]
	if !ok {
		return domain.User{}, fmt.Errorf("update user: %w", domain.ErrNotFound)
	}
	if upd.Name != nil {
		u.Name = *upd.Name
	}
	if upd.Status != nil && *upd.Status != u.Status {
		u.Status = *upd.Status
		if *upd.Status == domain.UserDisabled {
			f.moveFloor(u)
		}
	}
	return *u, nil
}

func (f *fakeStore) ReplaceUserRoles(_ context.Context, id domain.UserID, roleIDs []int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	u, ok := f.users[id]
	if !ok {
		return fmt.Errorf("replace roles: %w", domain.ErrNotFound)
	}
	f.userRoles[id] = slices.Clone(roleIDs)
	f.moveFloor(u)
	return nil
}

func (f *fakeStore) UserRoleKeys(_ context.Context, id domain.UserID) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	keys := []string{}
	for _, rid := range f.userRoles[id] {
		for _, r := range f.roles {
			if r.ID == rid {
				keys = append(keys, r.Key)
			}
		}
	}
	slices.Sort(keys)
	return keys, nil
}

func (f *fakeStore) ListRoles(context.Context) ([]domain.Role, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.roles), nil
}

func (f *fakeStore) RolesByKeys(_ context.Context, keys []string) ([]domain.Role, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []domain.Role
	for _, r := range f.roles {
		if slices.Contains(keys, r.Key) {
			out = append(out, r)
		}
	}
	return out, nil
}

// UserPermissions folds the user's roles, as grantz does without exceptions.
func (f *fakeStore) UserPermissions(_ context.Context, id domain.UserID) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var perms []string
	for _, rid := range f.userRoles[id] {
		for _, r := range f.roles {
			if r.ID == rid {
				perms = append(perms, r.Permissions...)
			}
		}
	}
	slices.Sort(perms)
	return slices.Compact(perms), nil
}

// recLog records every kept event.
type recLog struct {
	mu     sync.Mutex
	events []string
}

func (l *recLog) add(level, event string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.events = append(l.events, level+":"+event)
}

func (l *recLog) Security(_ context.Context, event, _ string, _ ...slog.Attr) {
	l.add("security", event)
}
func (l *recLog) Error(_ context.Context, event, _ string, _ ...slog.Attr) { l.add("error", event) }
func (l *recLog) Warn(_ context.Context, event, _ string, _ ...slog.Attr)  { l.add("warn", event) }

func (l *recLog) has(entry string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Contains(l.events, entry)
}

// inlineTasks runs a task at once, on a fresh context, the way the pool would; full
// makes Submit refuse.
type inlineTasks struct{ full bool }

func (r *inlineTasks) Submit(_ string, t worker.Task) bool {
	if r.full {
		return false
	}
	t(context.Background())
	return true
}

// stubLimiter limits the names in limited and allows everything else.
type stubLimiter struct {
	limited map[string]bool
	err     error
}

func (s *stubLimiter) Check(_ context.Context, name, _ string) error {
	if s.err != nil {
		return s.err
	}
	if s.limited[name] {
		return &ratelimit.Exceeded{Name: name, RetryAfter: time.Minute}
	}
	return nil
}

// failMailer fails every send.
type failMailer struct{}

func (failMailer) Send(context.Context, mail.Message) error { return fmt.Errorf("smtp down") }

type env struct {
	store     *fakeStore
	log       *recLog
	limits    *stubLimiter
	tasks     *inlineTasks
	mail      *mail.Memory
	signer    *accesstoken.Issuer
	auth      *AuthService
	passwords *PasswordService
	users     *UserService
}

const testPassword = "correct horse battery"

func newEnv(t *testing.T) *env {
	t.Helper()
	e := &env{
		store: newFakeStore(), log: &recLog{}, limits: &stubLimiter{limited: map[string]bool{}},
		tasks: &inlineTasks{}, mail: &mail.Memory{},
	}
	var err error
	e.signer, err = accesstoken.New([]byte("0123456789abcdef0123456789abcdef"), "test-api", "test-panel")
	if err != nil {
		t.Fatal(err)
	}
	e.auth, err = NewAuthService(e.store, e.store, e.signer, e.limits, e.log)
	if err != nil {
		t.Fatal(err)
	}
	links := &Links{PanelBaseURL: "https://panel.test"}
	e.passwords = NewPasswordService(e.store, links, e.tasks, e.mail, e.limits, e.log)
	e.users = NewUserService(e.store, e.store, links, e.tasks, e.mail, e.limits, e.log)
	return e
}
