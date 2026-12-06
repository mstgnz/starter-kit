package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/jmoiron/sqlx"

	"github.com/mstgnz/starter-kit/api/internal/domain"
)

const refreshCols = `id, user_id, family_id, token_hash, expires_at, absolute_expires_at, used_at, revoked_at, created_at`

type refreshRow struct {
	ID                int64        `db:"id"`
	UserID            string       `db:"user_id"`
	FamilyID          string       `db:"family_id"`
	TokenHash         []byte       `db:"token_hash"`
	ExpiresAt         time.Time    `db:"expires_at"`
	AbsoluteExpiresAt time.Time    `db:"absolute_expires_at"`
	UsedAt            sql.NullTime `db:"used_at"`
	RevokedAt         sql.NullTime `db:"revoked_at"`
	CreatedAt         time.Time    `db:"created_at"`
}

func (r refreshRow) toDomain() (domain.RefreshToken, error) {
	uid, err := uuid.Parse(r.UserID)
	if err != nil {
		return domain.RefreshToken{}, fmt.Errorf("parse refresh user id: %w", err)
	}
	fid, err := uuid.Parse(r.FamilyID)
	if err != nil {
		return domain.RefreshToken{}, fmt.Errorf("parse family id: %w", err)
	}
	t := domain.RefreshToken{
		ID: r.ID, UserID: uid, FamilyID: fid, TokenHash: r.TokenHash,
		ExpiresAt: r.ExpiresAt, AbsoluteExpiresAt: r.AbsoluteExpiresAt, CreatedAt: r.CreatedAt,
	}
	if r.UsedAt.Valid {
		v := r.UsedAt.Time
		t.UsedAt = &v
	}
	if r.RevokedAt.Valid {
		v := r.RevokedAt.Time
		t.RevokedAt = &v
	}
	return t, nil
}

// IssueSession starts a new family for a login. The user row is locked first; when its
// hash is no longer expectedHash or the user is no longer active, nothing is issued and
// the error is domain.ErrStale. mint builds the token from the locked user and the
// database clock; it runs inside the transaction and its error rolls everything back.
func (s *Store) IssueSession(ctx context.Context, id domain.UserID, expectedHash string, mint func(domain.AuthState) (domain.NewRefreshToken, error)) error {
	return s.inTx(ctx, func(tx *sqlx.Tx) error {
		state, err := lockUserForIssue(ctx, tx, id)
		if err != nil {
			return err
		}
		if state.User.Status != domain.UserActive || state.User.PasswordHash != expectedHash {
			return fmt.Errorf("issue session: %w", domain.ErrStale)
		}
		next, err := mint(state)
		if err != nil {
			return err
		}
		return insertRefresh(ctx, tx, id, next)
	})
}

// RotateSession claims a refresh token and inserts the next one of its family in one
// transaction. The claim is one conditional UPDATE, so of two concurrent calls with the
// same token exactly one wins. A token that cannot be claimed comes back with Claimed
// false and its current row; an unknown token is domain.ErrNotFound. mint runs only for a
// claimed token of an active user.
func (s *Store) RotateSession(ctx context.Context, hash []byte, mint func(domain.AuthState, domain.RefreshToken) (domain.NewRefreshToken, error)) (domain.RotateResult, error) {
	var out domain.RotateResult
	err := s.inTx(ctx, func(tx *sqlx.Tx) error {
		var userID string
		if err := tx.GetContext(ctx, &userID, `SELECT user_id FROM refresh_tokens WHERE token_hash = $1`, hash); err != nil {
			return mapErr("find refresh token", err)
		}
		uid, err := uuid.Parse(userID)
		if err != nil {
			return fmt.Errorf("parse refresh user id: %w", err)
		}
		state, err := lockUserForIssue(ctx, tx, uid)
		if err != nil {
			return err
		}
		out.State = state

		var row refreshRow
		err = tx.GetContext(ctx, &row,
			`UPDATE refresh_tokens SET used_at = $2
			 WHERE token_hash = $1 AND used_at IS NULL AND revoked_at IS NULL AND expires_at > $2
			 RETURNING `+refreshCols, hash, state.Now)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			if err := tx.GetContext(ctx, &row, `SELECT `+refreshCols+` FROM refresh_tokens WHERE token_hash = $1`, hash); err != nil {
				return mapErr("read refresh token", err)
			}
			out.Token, err = row.toDomain()
			return err
		case err != nil:
			return mapErr("claim refresh token", err)
		}
		if out.Token, err = row.toDomain(); err != nil {
			return err
		}
		out.Claimed = true
		if state.User.Status != domain.UserActive {
			// The claim stands, so the token cannot be replayed; nothing new is issued.
			return nil
		}
		next, err := mint(state, out.Token)
		if err != nil {
			return err
		}
		return insertRefresh(ctx, tx, uid, next)
	})
	return out, err
}

// RevokeFamily revokes every live token of a family. An unknown family changes nothing.
func (s *Store) RevokeFamily(ctx context.Context, familyID uuid.UUID) error {
	return s.inTx(ctx, func(tx *sqlx.Tx) error {
		var userID string
		err := tx.GetContext(ctx, &userID, `SELECT user_id FROM refresh_tokens WHERE family_id = $1 LIMIT 1`, familyID.String())
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return mapErr("find family owner", err)
		}
		return revokeFamily(ctx, tx, userID, familyID.String())
	})
}

// RevokeFamilyByToken revokes the family of the token with this hash. An unknown token
// changes nothing and is not an error.
func (s *Store) RevokeFamilyByToken(ctx context.Context, hash []byte) error {
	return s.inTx(ctx, func(tx *sqlx.Tx) error {
		var row struct {
			UserID   string `db:"user_id"`
			FamilyID string `db:"family_id"`
		}
		err := tx.GetContext(ctx, &row, `SELECT user_id, family_id FROM refresh_tokens WHERE token_hash = $1`, hash)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return mapErr("find token family", err)
		}
		return revokeFamily(ctx, tx, row.UserID, row.FamilyID)
	})
}

// revokeFamily locks the owner's row FOR UPDATE before the UPDATE. A rotation in flight
// holds it FOR SHARE, so the lock waits for that rotation to commit, and the UPDATE, a later
// statement with a later snapshot, also sees the token the rotation inserted.
func revokeFamily(ctx context.Context, tx *sqlx.Tx, userID, familyID string) error {
	uid, err := uuid.Parse(userID)
	if err != nil {
		return fmt.Errorf("parse family owner id: %w", err)
	}
	if _, err := lockUserForUpdate(ctx, tx, uid); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE refresh_tokens SET revoked_at = now() WHERE family_id = $1 AND revoked_at IS NULL`, familyID); err != nil {
		return mapErr("revoke family", err)
	}
	return nil
}

func insertRefresh(ctx context.Context, tx *sqlx.Tx, id domain.UserID, t domain.NewRefreshToken) error {
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO refresh_tokens (user_id, family_id, token_hash, expires_at, absolute_expires_at)
		 VALUES ($1, $2, $3, $4, $5)`,
		id.String(), t.FamilyID.String(), t.TokenHash, t.ExpiresAt, t.AbsoluteExpiresAt); err != nil {
		return mapErr("insert refresh token", err)
	}
	return nil
}
