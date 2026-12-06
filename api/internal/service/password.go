package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/mstgnz/starter-kit/api/internal/domain"
	"github.com/mstgnz/starter-kit/api/internal/platform/mail"
	"github.com/mstgnz/starter-kit/api/internal/platform/ratelimit"
	"github.com/mstgnz/starter-kit/api/internal/platform/security"
	"github.com/mstgnz/starter-kit/api/internal/platform/validate"
)

// ActionTokenTTL is the lifetime of invite and reset links (security-auth.md §3).
const ActionTokenTTL = time.Hour

// Password errors.
var (
	ErrWeakPassword    = errors.New("password does not meet the policy")
	ErrWrongPassword   = errors.New("current password is wrong")
	ErrPasswordChanged = errors.New("password changed meanwhile")
	ErrInvalidToken    = errors.New("invalid or expired link")
)

type passwordStore interface {
	UserByID(ctx context.Context, id domain.UserID) (domain.User, error)
	UserByEmail(ctx context.Context, email string) (domain.User, error)
	ChangePassword(ctx context.Context, id domain.UserID, oldHash, newHash string) error
	IssueActionToken(ctx context.Context, t domain.NewActionToken, requireStatus domain.UserStatus) error
	CompleteActionToken(ctx context.Context, hash []byte, passwordHash string) (domain.User, domain.TokenPurpose, error)
}

// PasswordService changes passwords and runs the emailed invite and reset links.
type PasswordService struct {
	store  passwordStore
	links  *Links
	tasks  taskRunner
	mailer mailer
	limits limiter
	log    eventLog
}

// NewPasswordService builds the service.
func NewPasswordService(store passwordStore, links *Links, tasks taskRunner, m mailer, limits limiter, log eventLog) *PasswordService {
	return &PasswordService{store: store, links: links, tasks: tasks, mailer: m, limits: limits, log: log}
}

// ChangePassword replaces the caller's password after checking the current one. Every
// session of the user ends, the current one included.
func (s *PasswordService) ChangePassword(ctx context.Context, p Principal, current, next string) error {
	if err := s.limits.Check(ctx, LimitPasswordUser, p.UserID.String()); err != nil {
		if errors.Is(err, ratelimit.ErrLimited) {
			s.log.Security(ctx, "ratelimit.hit", "password changes of one user limited",
				slog.String("limit", LimitPasswordUser), slog.String("user_id", p.UserID.String()))
		}
		return err
	}
	if !validate.Password(next) {
		return ErrWeakPassword
	}
	u, err := s.store.UserByID(ctx, p.UserID)
	if err != nil {
		return fmt.Errorf("change password: %w", err)
	}
	if u.PasswordHash == "" || bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(current)) != nil {
		s.log.Security(ctx, "auth.password_change_failed", "wrong current password", slog.String("user_id", u.ID.String()))
		return ErrWrongPassword
	}
	hash, err := hashPassword(next)
	if err != nil {
		return err
	}
	if err := s.store.ChangePassword(ctx, u.ID, u.PasswordHash, hash); err != nil {
		if errors.Is(err, domain.ErrStale) {
			return ErrPasswordChanged
		}
		return fmt.Errorf("change password: %w", err)
	}
	s.log.Security(ctx, "auth.password_changed", "password changed, sessions ended", slog.String("user_id", u.ID.String()))
	return nil
}

// RequestReset queues a reset email for an active account and returns at once, whatever
// the address, so neither the answer nor its timing tells whether the account exists. A
// limited address is dropped silently for the same reason.
func (s *PasswordService) RequestReset(ctx context.Context, email, ip string) {
	email = validate.NormalizeEmail(email)
	if !validate.Email(email) {
		return
	}
	if err := s.limits.Check(ctx, LimitForgotEmail, email); err != nil {
		if errors.Is(err, ratelimit.ErrLimited) {
			s.log.Security(ctx, "ratelimit.hit", "reset requests for one email limited",
				slog.String("limit", LimitForgotEmail), slog.String("ip", ip))
			return
		}
		s.log.Error(ctx, "auth.reset_failed", "reset rate limit check failed", slog.String("error", err.Error()))
		return
	}
	if !s.tasks.Submit("password-reset", func(tctx context.Context) { s.sendReset(tctx, email, ip) }) {
		s.log.Warn(ctx, "auth.reset_dropped", "reset task dropped, queue full")
	}
}

func (s *PasswordService) sendReset(ctx context.Context, email, ip string) {
	u, err := s.store.UserByEmail(ctx, email)
	if errors.Is(err, domain.ErrNotFound) {
		s.log.Security(ctx, "auth.reset_unknown", "reset asked for an unknown address", slog.String("ip", ip))
		return
	}
	if err != nil {
		s.log.Error(ctx, "auth.reset_failed", "reset lookup failed", slog.String("error", err.Error()))
		return
	}
	if u.Status != domain.UserActive {
		s.log.Security(ctx, "auth.reset_not_active", "reset asked for an account that is not active",
			slog.String("user_id", u.ID.String()), slog.String("ip", ip))
		return
	}
	raw, hash := security.NewOpaqueToken()
	err = s.store.IssueActionToken(ctx, domain.NewActionToken{UserID: u.ID, Purpose: domain.PurposeReset, TokenHash: hash, TTL: ActionTokenTTL}, domain.UserActive)
	if err != nil {
		s.log.Error(ctx, "auth.reset_failed", "reset token not issued",
			slog.String("user_id", u.ID.String()), slog.String("error", err.Error()))
		return
	}
	if err := s.mailer.Send(ctx, resetMail(u, s.links.SetPassword(raw))); err != nil {
		s.log.Error(ctx, "mail.send_failed", "reset mail not sent",
			slog.String("user_id", u.ID.String()), slog.String("error", err.Error()))
		return
	}
	s.log.Security(ctx, "auth.reset_sent", "reset link sent", slog.String("user_id", u.ID.String()), slog.String("ip", ip))
}

// CompleteToken uses an invite or reset link: it sets the password, activates the account
// and ends every session.
func (s *PasswordService) CompleteToken(ctx context.Context, raw, password, ip string) error {
	if !validate.Password(password) {
		return ErrWeakPassword
	}
	if security.CheckTokenShape(raw) != nil {
		return ErrInvalidToken
	}
	hash, err := hashPassword(password)
	if err != nil {
		return err
	}
	u, purpose, err := s.store.CompleteActionToken(ctx, security.HashToken(raw), hash)
	if errors.Is(err, domain.ErrNotFound) {
		s.log.Security(ctx, "auth.token_rejected", "invalid or expired link used", slog.String("ip", ip))
		return ErrInvalidToken
	}
	if err != nil {
		return fmt.Errorf("complete token: %w", err)
	}
	s.log.Security(ctx, "auth.token_completed", "password set from a link",
		slog.String("user_id", u.ID.String()), slog.String("purpose", string(purpose)), slog.String("ip", ip))
	return nil
}

func hashPassword(p string) (string, error) {
	h, err := bcrypt.GenerateFromPassword([]byte(p), hashCost)
	if err != nil {
		return "", fmt.Errorf("hash password: %w", err)
	}
	return string(h), nil
}

// Links builds the panel URLs that go into emails.
type Links struct {
	PanelBaseURL string
}

// SetPassword is the panel page that takes an invite or reset token. The token rides in
// the fragment, which browsers never send to a server or put in a Referer header.
func (l *Links) SetPassword(raw string) string {
	return l.PanelBaseURL + "/set-password#token=" + raw
}

func inviteMail(u domain.User, link string) mail.Message {
	return mail.Message{
		To:      u.Email,
		Subject: "You are invited",
		Text: "Hello " + u.Name + ",\n\n" +
			"An account was created for you. Set your password with this link within one hour:\n\n" +
			link + "\n\n" +
			"If the link has expired, ask an administrator to send a new invitation.\n",
	}
}

func resetMail(u domain.User, link string) mail.Message {
	return mail.Message{
		To:      u.Email,
		Subject: "Reset your password",
		Text: "Hello " + u.Name + ",\n\n" +
			"Someone asked to reset the password of this account. Set a new password with this link within one hour:\n\n" +
			link + "\n\n" +
			"If you did not ask for this, ignore this email; your password stays as it is.\n",
	}
}
