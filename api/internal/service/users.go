package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/mstgnz/starter-kit/api/internal/domain"
	"github.com/mstgnz/starter-kit/api/internal/platform/ratelimit"
	"github.com/mstgnz/starter-kit/api/internal/platform/security"
	"github.com/mstgnz/starter-kit/api/internal/platform/validate"
)

// Page size bounds for the user list.
const (
	DefaultPageSize = 50
	MaxPageSize     = 100
)

// User management errors.
var (
	ErrUserNotFound          = errors.New("user not found")
	ErrEmailTaken            = errors.New("email already in use")
	ErrInvalidEmail          = errors.New("invalid email")
	ErrInvalidName           = errors.New("invalid name")
	ErrInvalidStatus         = errors.New("status must be active or disabled")
	ErrCannotTargetSelf      = errors.New("cannot change your own status or roles")
	ErrTargetAbove           = errors.New("cannot change an account with more access than yours")
	ErrCannotActivateInvited = errors.New("an invited account becomes active by setting its password")
	ErrNotInvited            = errors.New("account is not waiting for an invitation")
	ErrUnknownRole           = errors.New("unknown role")
	ErrRoleAboveCaller       = errors.New("cannot grant a role with permissions you do not hold")
	ErrInviteAlreadyInFlight = errors.New("an invitation is being sent")
)

type userStore interface {
	UserByID(ctx context.Context, id domain.UserID) (domain.User, error)
	ListUsers(ctx context.Context, after *domain.UserID, limit int) (domain.UserPage, error)
	CreateUser(ctx context.Context, nu domain.NewUser) (domain.User, error)
	UpdateUser(ctx context.Context, id domain.UserID, upd domain.UserUpdate) (domain.User, error)
	ReplaceUserRoles(ctx context.Context, id domain.UserID, roleIDs []int64) error
	UserRoleKeys(ctx context.Context, id domain.UserID) ([]string, error)
	ListRoles(ctx context.Context) ([]domain.Role, error)
	RolesByKeys(ctx context.Context, keys []string) ([]domain.Role, error)
	IssueActionToken(ctx context.Context, t domain.NewActionToken, requireStatus domain.UserStatus) error
}

// UserService manages staff accounts. Route middleware checks the permission; this
// service checks the target: nobody changes their own status or roles, and nobody but a
// superuser changes an account that holds access they do not (M-USERS-01, M-USERS-02).
type UserService struct {
	store  userStore
	perms  permissionReader
	links  *Links
	tasks  taskRunner
	mailer mailer
	limits limiter
	log    eventLog
}

// NewUserService builds the service.
func NewUserService(store userStore, perms permissionReader, links *Links, tasks taskRunner, m mailer, limits limiter, log eventLog) *UserService {
	return &UserService{store: store, perms: perms, links: links, tasks: tasks, mailer: m, limits: limits, log: log}
}

// UserDetail is a user with the keys of its roles.
type UserDetail struct {
	User  domain.User
	Roles []string
}

// Me returns the caller and every permission they hold. A superuser holds the whole
// catalogue.
func (s *UserService) Me(ctx context.Context, p Principal) (domain.User, []string, error) {
	u, err := s.store.UserByID(ctx, p.UserID)
	if err != nil {
		return domain.User{}, nil, s.notFound("me", err)
	}
	if u.IsSuperuser {
		return u, CatalogueKeys(), nil
	}
	perms, err := s.perms.UserPermissions(ctx, u.ID)
	if err != nil {
		return domain.User{}, nil, fmt.Errorf("me: permissions: %w", err)
	}
	return u, perms, nil
}

// List returns one page of users. limit 0 means the default; it is capped at MaxPageSize.
func (s *UserService) List(ctx context.Context, after *domain.UserID, limit int) (domain.UserPage, error) {
	if limit <= 0 {
		limit = DefaultPageSize
	}
	limit = min(limit, MaxPageSize)
	page, err := s.store.ListUsers(ctx, after, limit)
	if err != nil {
		return domain.UserPage{}, fmt.Errorf("list users: %w", err)
	}
	return page, nil
}

// Get returns one user with its roles.
func (s *UserService) Get(ctx context.Context, id domain.UserID) (UserDetail, error) {
	u, err := s.store.UserByID(ctx, id)
	if err != nil {
		return UserDetail{}, s.notFound("get user", err)
	}
	roles, err := s.store.UserRoleKeys(ctx, id)
	if err != nil {
		return UserDetail{}, fmt.Errorf("get user roles: %w", err)
	}
	return UserDetail{User: u, Roles: roles}, nil
}

// Invite creates an invited account and emails its set-password link. The account has no
// password and no role until the link is used and an administrator assigns roles.
func (s *UserService) Invite(ctx context.Context, p Principal, email, name string) (domain.User, error) {
	email = validate.NormalizeEmail(email)
	name = strings.TrimSpace(name)
	if !validate.Email(email) {
		return domain.User{}, ErrInvalidEmail
	}
	if !validate.Name(name) {
		return domain.User{}, ErrInvalidName
	}
	if err := s.limitInvite(ctx, p, email); err != nil {
		return domain.User{}, err
	}
	u, err := s.store.CreateUser(ctx, domain.NewUser{Email: email, Name: name})
	if errors.Is(err, domain.ErrDuplicate) {
		return domain.User{}, ErrEmailTaken
	}
	if err != nil {
		return domain.User{}, fmt.Errorf("invite: %w", err)
	}
	s.log.Security(ctx, "users.invited", "user invited",
		slog.String("user_id", u.ID.String()), slog.String("by", p.UserID.String()))
	if err := s.sendInvite(ctx, u); err != nil {
		return u, err
	}
	return u, nil
}

// ResendInvite issues a new link for an account that is still invited; the old link stops
// working.
func (s *UserService) ResendInvite(ctx context.Context, p Principal, id domain.UserID) error {
	u, err := s.store.UserByID(ctx, id)
	if err != nil {
		return s.notFound("resend invite", err)
	}
	if err := s.guardTarget(ctx, p, u); err != nil {
		return err
	}
	if u.Status != domain.UserInvited {
		return ErrNotInvited
	}
	if err := s.limitInvite(ctx, p, u.Email); err != nil {
		return err
	}
	return s.sendInvite(ctx, u)
}

// limitInvite counts one invitation mail under the caller's limit and under the invited
// address's (M-USERS-07). A hit is logged; a limiter failure is returned as it is.
func (s *UserService) limitInvite(ctx context.Context, p Principal, email string) error {
	for _, l := range []struct{ name, key string }{
		{LimitInviteUser, p.UserID.String()},
		{LimitInviteTarget, email},
	} {
		if err := s.limits.Check(ctx, l.name, l.key); err != nil {
			if errors.Is(err, ratelimit.ErrLimited) {
				s.log.Security(ctx, "ratelimit.hit", "invitation mails limited",
					slog.String("limit", l.name), slog.String("by", p.UserID.String()))
			}
			return err
		}
	}
	return nil
}

// InviteSuperuser creates the first superuser from the command line and sends the link
// synchronously, so the operator sees a delivery failure.
func (s *UserService) InviteSuperuser(ctx context.Context, email, name string) (domain.User, error) {
	email = validate.NormalizeEmail(email)
	name = strings.TrimSpace(name)
	if !validate.Email(email) {
		return domain.User{}, ErrInvalidEmail
	}
	if !validate.Name(name) {
		return domain.User{}, ErrInvalidName
	}
	u, err := s.store.CreateUser(ctx, domain.NewUser{Email: email, Name: name, IsSuperuser: true})
	if errors.Is(err, domain.ErrDuplicate) {
		return domain.User{}, ErrEmailTaken
	}
	if err != nil {
		return domain.User{}, fmt.Errorf("invite superuser: %w", err)
	}
	raw, hash := security.NewOpaqueToken()
	if err := s.store.IssueActionToken(ctx, domain.NewActionToken{UserID: u.ID, Purpose: domain.PurposeInvite, TokenHash: hash, TTL: ActionTokenTTL}, domain.UserInvited); err != nil {
		return u, fmt.Errorf("invite superuser: token: %w", err)
	}
	if err := s.mailer.Send(ctx, inviteMail(u, s.links.SetPassword(raw))); err != nil {
		return u, fmt.Errorf("invite superuser: mail: %w", err)
	}
	s.log.Security(ctx, "users.superuser_invited", "superuser invited from the command line", slog.String("user_id", u.ID.String()))
	return u, nil
}

// Update renames a user or moves it between active and disabled. Disabling ends every
// session of the user.
func (s *UserService) Update(ctx context.Context, p Principal, id domain.UserID, name *string, status *domain.UserStatus) (domain.User, error) {
	u, err := s.store.UserByID(ctx, id)
	if err != nil {
		return domain.User{}, s.notFound("update user", err)
	}
	if err := s.guardTarget(ctx, p, u); err != nil {
		return domain.User{}, err
	}
	upd := domain.UserUpdate{}
	if name != nil {
		n := strings.TrimSpace(*name)
		if !validate.Name(n) {
			return domain.User{}, ErrInvalidName
		}
		upd.Name = &n
	}
	if status != nil {
		switch *status {
		case domain.UserActive, domain.UserDisabled:
		default:
			return domain.User{}, ErrInvalidStatus
		}
		if p.UserID == u.ID {
			return domain.User{}, ErrCannotTargetSelf
		}
		if *status == domain.UserActive && u.PasswordHash == "" {
			return domain.User{}, ErrCannotActivateInvited
		}
		upd.Status = status
	}
	updated, err := s.store.UpdateUser(ctx, id, upd)
	if err != nil {
		return domain.User{}, s.notFound("update user", err)
	}
	if status != nil && *status != u.Status {
		s.log.Security(ctx, "users.status_changed", "user status changed",
			slog.String("user_id", u.ID.String()), slog.String("by", p.UserID.String()), slog.String("status", string(*status)))
	}
	return updated, nil
}

// SetRoles replaces a user's roles. A caller who is not a superuser can grant only roles
// whose permissions they hold themselves. The user's sessions end, so the new access
// applies at the next login.
func (s *UserService) SetRoles(ctx context.Context, p Principal, id domain.UserID, keys []string) ([]string, error) {
	u, err := s.store.UserByID(ctx, id)
	if err != nil {
		return nil, s.notFound("set roles", err)
	}
	if p.UserID == u.ID {
		return nil, ErrCannotTargetSelf
	}
	if err := s.guardTarget(ctx, p, u); err != nil {
		return nil, err
	}
	keys = slices.Compact(slices.Sorted(slices.Values(keys)))
	roles, err := s.store.RolesByKeys(ctx, keys)
	if err != nil {
		return nil, fmt.Errorf("set roles: %w", err)
	}
	if len(roles) != len(keys) {
		return nil, ErrUnknownRole
	}
	if !p.IsSuperuser {
		mine, err := s.perms.UserPermissions(ctx, p.UserID)
		if err != nil {
			return nil, fmt.Errorf("set roles: caller permissions: %w", err)
		}
		for _, r := range roles {
			if !subset(r.Permissions, mine) {
				return nil, ErrRoleAboveCaller
			}
		}
	}
	ids := make([]int64, 0, len(roles))
	for _, r := range roles {
		ids = append(ids, r.ID)
	}
	if err := s.store.ReplaceUserRoles(ctx, id, ids); err != nil {
		return nil, s.notFound("set roles", err)
	}
	s.log.Security(ctx, "users.roles_changed", "user roles replaced, sessions ended",
		slog.String("user_id", u.ID.String()), slog.String("by", p.UserID.String()), slog.String("roles", strings.Join(keys, ",")))
	return keys, nil
}

// Roles lists the active roles.
func (s *UserService) Roles(ctx context.Context) ([]domain.Role, error) {
	roles, err := s.store.ListRoles(ctx)
	if err != nil {
		return nil, fmt.Errorf("list roles: %w", err)
	}
	return roles, nil
}

// guardTarget refuses a target that holds more than the caller: a superuser when the
// caller is not one, or any permission the caller lacks.
func (s *UserService) guardTarget(ctx context.Context, p Principal, target domain.User) error {
	if p.IsSuperuser {
		return nil
	}
	if target.IsSuperuser {
		return ErrTargetAbove
	}
	if p.UserID == target.ID {
		return nil
	}
	theirs, err := s.perms.UserPermissions(ctx, target.ID)
	if err != nil {
		return fmt.Errorf("target permissions: %w", err)
	}
	mine, err := s.perms.UserPermissions(ctx, p.UserID)
	if err != nil {
		return fmt.Errorf("caller permissions: %w", err)
	}
	if !subset(theirs, mine) {
		return ErrTargetAbove
	}
	return nil
}

func (s *UserService) sendInvite(ctx context.Context, u domain.User) error {
	raw, hash := security.NewOpaqueToken()
	err := s.store.IssueActionToken(ctx, domain.NewActionToken{UserID: u.ID, Purpose: domain.PurposeInvite, TokenHash: hash, TTL: ActionTokenTTL}, domain.UserInvited)
	switch {
	case errors.Is(err, domain.ErrStale):
		return ErrNotInvited
	case errors.Is(err, domain.ErrDuplicate):
		return ErrInviteAlreadyInFlight
	case err != nil:
		return fmt.Errorf("issue invite: %w", err)
	}
	msg := inviteMail(u, s.links.SetPassword(raw))
	if !s.tasks.Submit("invite-mail", func(tctx context.Context) {
		if err := s.mailer.Send(tctx, msg); err != nil {
			s.log.Error(tctx, "mail.send_failed", "invite mail not sent",
				slog.String("user_id", u.ID.String()), slog.String("error", err.Error()))
		}
	}) {
		s.log.Warn(ctx, "mail.dropped", "invite mail dropped, queue full", slog.String("user_id", u.ID.String()))
	}
	return nil
}

func (s *UserService) notFound(op string, err error) error {
	if errors.Is(err, domain.ErrNotFound) {
		return ErrUserNotFound
	}
	return fmt.Errorf("%s: %w", op, err)
}
