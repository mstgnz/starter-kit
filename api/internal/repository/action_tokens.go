package repository

import (
	"context"
	"fmt"
	"uuid"

	"github.com/jmoiron/sqlx"

	"github.com/mstgnz/starter-kit/api/internal/domain"
)

// IssueActionToken supersedes the user's live token of the same purpose and stores the
// new one, in one transaction. The user row is locked and must be in requireStatus,
// otherwise the error is domain.ErrStale. The partial UNIQUE index on (user_id, purpose)
// is the guard; a lost race surfaces as domain.ErrDuplicate.
func (s *Store) IssueActionToken(ctx context.Context, t domain.NewActionToken, requireStatus domain.UserStatus) error {
	return s.inTx(ctx, func(tx *sqlx.Tx) error {
		u, err := lockUserForUpdate(ctx, tx, t.UserID)
		if err != nil {
			return err
		}
		if u.Status != requireStatus {
			return fmt.Errorf("issue %s token: %w", t.Purpose, domain.ErrStale)
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE action_tokens SET used_at = now() WHERE user_id = $1 AND purpose = $2 AND used_at IS NULL`,
			t.UserID.String(), string(t.Purpose)); err != nil {
			return mapErr("supersede action token", err)
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO action_tokens (user_id, purpose, token_hash, expires_at)
			 VALUES ($1, $2, $3, now() + make_interval(secs => $4))`,
			t.UserID.String(), string(t.Purpose), t.TokenHash, t.TTL.Seconds()); err != nil {
			return mapErr("insert action token", err)
		}
		return nil
	})
}

// CompleteActionToken uses a live invite or reset token: it sets the password, makes the
// user active, marks the address verified, ends every other live token and every session,
// and moves the access-token floor, in one transaction. A token that is unknown, used,
// expired, or belongs to a disabled user is domain.ErrNotFound.
func (s *Store) CompleteActionToken(ctx context.Context, hash []byte, passwordHash string) (domain.User, domain.TokenPurpose, error) {
	var (
		u       domain.User
		purpose string
	)
	err := s.inTx(ctx, func(tx *sqlx.Tx) error {
		var userID string
		if err := tx.GetContext(ctx, &userID, `SELECT user_id FROM action_tokens WHERE token_hash = $1`, hash); err != nil {
			return mapErr("find action token", err)
		}
		uid, err := uuid.Parse(userID)
		if err != nil {
			return fmt.Errorf("parse action token user id: %w", err)
		}
		locked, err := lockUserForUpdate(ctx, tx, uid)
		if err != nil {
			return err
		}
		if locked.Status == domain.UserDisabled {
			return fmt.Errorf("complete token: %w", domain.ErrNotFound)
		}
		if err := tx.GetContext(ctx, &purpose,
			`UPDATE action_tokens SET used_at = now()
			 WHERE token_hash = $1 AND used_at IS NULL AND expires_at > now() RETURNING purpose`, hash); err != nil {
			return mapErr("claim action token", err)
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE action_tokens SET used_at = now() WHERE user_id = $1 AND used_at IS NULL`, uid.String()); err != nil {
			return mapErr("supersede other action tokens", err)
		}
		u, err = getUser(ctx, tx, "complete token",
			`UPDATE users SET password_hash = $2, status = 'active',
			        email_verified_at = coalesce(email_verified_at, now()),
			        tokens_valid_after = clock_timestamp(), updated_at = now()
			 WHERE id = $1 RETURNING `+userCols, uid.String(), passwordHash)
		if err != nil {
			return err
		}
		return revokeUserSessions(ctx, tx, uid)
	})
	return u, domain.TokenPurpose(purpose), err
}
