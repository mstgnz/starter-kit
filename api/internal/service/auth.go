package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"
	"uuid"

	"golang.org/x/crypto/bcrypt"

	"github.com/mstgnz/starter-kit/api/internal/domain"
	"github.com/mstgnz/starter-kit/api/internal/platform/accesstoken"
	"github.com/mstgnz/starter-kit/api/internal/platform/ratelimit"
	"github.com/mstgnz/starter-kit/api/internal/platform/security"
	"github.com/mstgnz/starter-kit/api/internal/platform/validate"
)

// Session lifetimes (M-AUTH-04, M-AUTH-05) and the bcrypt cost (R-SECURITY-18).
const (
	RefreshIdleTTL         = 30 * 24 * time.Hour
	RefreshAbsoluteTTL     = 90 * 24 * time.Hour
	PrivilegedAbsoluteTTL  = 12 * time.Hour
	RefreshReuseGrace      = 30 * time.Second
	PasswordHashCost       = 12
	dummyPasswordForTiming = "timing-equaliser-not-a-password"
)

// hashCost is PasswordHashCost; the unit tests of this package lower it to keep the suite
// fast, nothing else writes it.
var hashCost = PasswordHashCost

// Auth errors. Every one is a 401 without detail.
var (
	ErrInvalidCredentials = errors.New("invalid credentials")
	ErrInvalidRefresh     = errors.New("invalid refresh token")
	ErrUnauthenticated    = errors.New("unauthenticated")
)

// Session is what a login or a refresh returns to the client.
type Session struct {
	AccessToken      string
	AccessExpiresAt  time.Time
	RefreshToken     string
	RefreshExpiresAt time.Time
	User             domain.User
}

type authStore interface {
	UserByEmail(ctx context.Context, email string) (domain.User, error)
	UserByID(ctx context.Context, id domain.UserID) (domain.User, error)
	IssueSession(ctx context.Context, id domain.UserID, expectedHash string, mint func(domain.AuthState) (domain.NewRefreshToken, error)) error
	RotateSession(ctx context.Context, hash []byte, mint func(domain.AuthState, domain.RefreshToken) (domain.NewRefreshToken, error)) (domain.RotateResult, error)
	RevokeFamily(ctx context.Context, familyID uuid.UUID) error
	RevokeFamilyByToken(ctx context.Context, hash []byte) error
}

type tokenSigner interface {
	Sign(userID uuid.UUID, issuedAt time.Time) (string, time.Time, error)
	Verify(token string) (accesstoken.Claims, error)
}

// AuthService runs login, refresh, logout and access-token authentication.
type AuthService struct {
	store     authStore
	perms     permissionReader
	signer    tokenSigner
	limits    limiter
	log       eventLog
	dummyHash []byte
}

// NewAuthService builds the service. It hashes a throwaway password once, so a login for
// an unknown email costs the same bcrypt time as a real one.
func NewAuthService(store authStore, perms permissionReader, signer tokenSigner, limits limiter, log eventLog) (*AuthService, error) {
	dummy, err := bcrypt.GenerateFromPassword([]byte(dummyPasswordForTiming), hashCost)
	if err != nil {
		return nil, fmt.Errorf("dummy hash: %w", err)
	}
	return &AuthService{store: store, perms: perms, signer: signer, limits: limits, log: log, dummyHash: dummy}, nil
}

// Login checks the credentials and starts a new token family. An unknown email, a wrong
// password, and an invited or disabled account all give ErrInvalidCredentials after the
// same bcrypt work. Attempts per email are limited whether or not the account exists.
func (s *AuthService) Login(ctx context.Context, email, password, ip string) (Session, error) {
	email = validate.NormalizeEmail(email)
	if err := s.limits.Check(ctx, LimitLoginEmail, email); err != nil {
		if errors.Is(err, ratelimit.ErrLimited) {
			s.log.Security(ctx, "ratelimit.hit", "login attempts for one email limited",
				slog.String("limit", LimitLoginEmail), slog.String("ip", ip))
		}
		return Session{}, err
	}
	u, err := s.store.UserByEmail(ctx, email)
	switch {
	case errors.Is(err, domain.ErrNotFound):
		s.burn(password)
		s.log.Security(ctx, "auth.login_failed", "login failed", slog.String("reason", "unknown_email"), slog.String("ip", ip))
		return Session{}, ErrInvalidCredentials
	case err != nil:
		return Session{}, fmt.Errorf("login: %w", err)
	}
	if u.Status != domain.UserActive || u.PasswordHash == "" {
		s.burn(password)
		s.log.Security(ctx, "auth.login_failed", "login failed", slog.String("reason", "not_active"),
			slog.String("user_id", u.ID.String()), slog.String("ip", ip))
		return Session{}, ErrInvalidCredentials
	}
	if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password)) != nil {
		s.log.Security(ctx, "auth.login_failed", "login failed", slog.String("reason", "wrong_password"),
			slog.String("user_id", u.ID.String()), slog.String("ip", ip))
		return Session{}, ErrInvalidCredentials
	}
	privileged, err := s.privileged(ctx, u)
	if err != nil {
		return Session{}, err
	}

	var sess Session
	err = s.store.IssueSession(ctx, u.ID, u.PasswordHash, func(st domain.AuthState) (domain.NewRefreshToken, error) {
		abs := st.Now.Add(RefreshAbsoluteTTL)
		if privileged {
			abs = st.Now.Add(PrivilegedAbsoluteTTL)
		}
		return s.mint(st, uuid.NewV7(), abs, &sess)
	})
	if errors.Is(err, domain.ErrStale) {
		// The password or the status changed between the check and the lock.
		return Session{}, ErrInvalidCredentials
	}
	if err != nil {
		return Session{}, fmt.Errorf("login: %w", err)
	}
	s.log.Security(ctx, "auth.login_succeeded", "login succeeded",
		slog.String("user_id", u.ID.String()), slog.String("ip", ip), slog.Bool("privileged", privileged))
	return sess, nil
}

// Refresh rotates a refresh token. A token shown again within RefreshReuseGrace of its
// rotation (two tabs, a retry) gets ErrInvalidRefresh and revokes nothing; shown later it
// revokes its whole family. Rotations per family are limited; a limited rotation rolls
// its claim back, so the token stays usable once the window passes.
func (s *AuthService) Refresh(ctx context.Context, raw, ip string) (Session, error) {
	if security.CheckTokenShape(raw) != nil {
		return Session{}, ErrInvalidRefresh
	}
	var sess Session
	res, err := s.store.RotateSession(ctx, security.HashToken(raw), func(st domain.AuthState, prev domain.RefreshToken) (domain.NewRefreshToken, error) {
		if err := s.limits.Check(ctx, LimitRefreshFamily, prev.FamilyID.String()); err != nil {
			return domain.NewRefreshToken{}, err
		}
		return s.mint(st, prev.FamilyID, prev.AbsoluteExpiresAt, &sess)
	})
	if errors.Is(err, domain.ErrNotFound) {
		return Session{}, ErrInvalidRefresh
	}
	if errors.Is(err, ratelimit.ErrLimited) {
		s.log.Security(ctx, "ratelimit.hit", "refreshes of one family limited",
			slog.String("limit", LimitRefreshFamily), slog.String("ip", ip))
		return Session{}, err
	}
	if err != nil {
		return Session{}, fmt.Errorf("refresh: %w", err)
	}
	t := res.Token
	attrs := []slog.Attr{slog.String("user_id", t.UserID.String()), slog.String("family_id", t.FamilyID.String()), slog.String("ip", ip)}
	if !res.Claimed {
		switch {
		case t.RevokedAt != nil:
			s.log.Security(ctx, "auth.refresh_revoked_family", "refresh with a revoked family", attrs...)
		case t.UsedAt != nil && res.State.Now.Sub(*t.UsedAt) <= RefreshReuseGrace:
			// A concurrent or retried refresh; the winner already has the new pair.
		case t.UsedAt != nil:
			if err := s.store.RevokeFamily(ctx, t.FamilyID); err != nil {
				return Session{}, fmt.Errorf("revoke reused family: %w", err)
			}
			s.log.Security(ctx, "auth.refresh_reuse", "refresh token reused, family revoked", attrs...)
		default:
			s.log.Security(ctx, "auth.refresh_expired", "refresh with an expired token", attrs...)
		}
		return Session{}, ErrInvalidRefresh
	}
	if res.State.User.Status != domain.UserActive {
		if err := s.store.RevokeFamily(ctx, t.FamilyID); err != nil {
			return Session{}, fmt.Errorf("revoke inactive user's family: %w", err)
		}
		s.log.Security(ctx, "auth.refresh_inactive_user", "refresh for an inactive user, family revoked", attrs...)
		return Session{}, ErrInvalidRefresh
	}
	return sess, nil
}

// Logout revokes the family of the presented refresh token. It answers the same whether
// or not the token was known.
func (s *AuthService) Logout(ctx context.Context, raw string) error {
	if security.CheckTokenShape(raw) != nil {
		return nil
	}
	if err := s.store.RevokeFamilyByToken(ctx, security.HashToken(raw)); err != nil {
		return fmt.Errorf("logout: %w", err)
	}
	return nil
}

// Authenticate verifies an access token and loads its user: the user must be active and
// the token issued after the user's revocation floor. One primary-key read per request;
// correctness over a cache.
func (s *AuthService) Authenticate(ctx context.Context, token string) (Principal, error) {
	claims, err := s.signer.Verify(token)
	if err != nil {
		return Principal{}, ErrUnauthenticated
	}
	u, err := s.store.UserByID(ctx, claims.UserID)
	if errors.Is(err, domain.ErrNotFound) {
		return Principal{}, ErrUnauthenticated
	}
	if err != nil {
		return Principal{}, fmt.Errorf("authenticate: %w", err)
	}
	if u.Status != domain.UserActive || !claims.IssuedAt.After(u.TokensValidAfter) {
		return Principal{}, ErrUnauthenticated
	}
	return Principal{UserID: u.ID, IsSuperuser: u.IsSuperuser}, nil
}

// mint builds the next refresh token of a family and signs the access token, both from
// the locked user and the database clock, and records them in sess.
func (s *AuthService) mint(st domain.AuthState, family uuid.UUID, abs time.Time, sess *Session) (domain.NewRefreshToken, error) {
	raw, hash := security.NewOpaqueToken()
	exp := st.Now.Add(RefreshIdleTTL)
	if abs.Before(exp) {
		exp = abs
	}
	if !exp.After(st.Now) {
		return domain.NewRefreshToken{}, fmt.Errorf("mint: family %s is past its absolute expiry", family)
	}
	access, accessExp, err := s.signer.Sign(st.User.ID, st.Now)
	if err != nil {
		return domain.NewRefreshToken{}, err
	}
	*sess = Session{AccessToken: access, AccessExpiresAt: accessExp, RefreshToken: raw, RefreshExpiresAt: exp, User: st.User}
	return domain.NewRefreshToken{FamilyID: family, TokenHash: hash, ExpiresAt: exp, AbsoluteExpiresAt: abs}, nil
}

func (s *AuthService) privileged(ctx context.Context, u domain.User) (bool, error) {
	if u.IsSuperuser {
		return true, nil
	}
	perms, err := s.perms.UserPermissions(ctx, u.ID)
	if err != nil {
		return false, fmt.Errorf("load permissions: %w", err)
	}
	return hasAny(perms, PrivilegedPermissions), nil
}

// burn spends the same bcrypt time as a real comparison, so the response time does not
// tell whether the account exists. Its result is never used to decide anything.
func (s *AuthService) burn(password string) bool {
	return bcrypt.CompareHashAndPassword(s.dummyHash, []byte(password)) == nil
}
