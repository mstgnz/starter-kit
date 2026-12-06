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

const userCols = `id, email, name, coalesce(password_hash, '') AS password_hash, status,
	is_superuser, email_verified_at, tokens_valid_after, created_at, updated_at`

// userRow is the scan target: pgx's database/sql driver hands a uuid over as text.
type userRow struct {
	ID               string       `db:"id"`
	Email            string       `db:"email"`
	Name             string       `db:"name"`
	PasswordHash     string       `db:"password_hash"`
	Status           string       `db:"status"`
	IsSuperuser      bool         `db:"is_superuser"`
	EmailVerifiedAt  sql.NullTime `db:"email_verified_at"`
	TokensValidAfter time.Time    `db:"tokens_valid_after"`
	CreatedAt        time.Time    `db:"created_at"`
	UpdatedAt        time.Time    `db:"updated_at"`
}

func (r userRow) toDomain() (domain.User, error) {
	id, err := uuid.Parse(r.ID)
	if err != nil {
		return domain.User{}, fmt.Errorf("parse user id: %w", err)
	}
	u := domain.User{
		ID:               id,
		Email:            r.Email,
		Name:             r.Name,
		PasswordHash:     r.PasswordHash,
		Status:           domain.UserStatus(r.Status),
		IsSuperuser:      r.IsSuperuser,
		TokensValidAfter: r.TokensValidAfter,
		CreatedAt:        r.CreatedAt,
		UpdatedAt:        r.UpdatedAt,
	}
	if r.EmailVerifiedAt.Valid {
		t := r.EmailVerifiedAt.Time
		u.EmailVerifiedAt = &t
	}
	return u, nil
}

func getUser(ctx context.Context, q sqlx.QueryerContext, op, query string, args ...any) (domain.User, error) {
	var row userRow
	if err := sqlx.GetContext(ctx, q, &row, query, args...); err != nil {
		return domain.User{}, mapErr(op, err)
	}
	return row.toDomain()
}

// CreateUser inserts an invited user. A taken email is domain.ErrDuplicate.
func (s *Store) CreateUser(ctx context.Context, nu domain.NewUser) (domain.User, error) {
	return getUser(ctx, s.db, "create user",
		`INSERT INTO users (email, name, is_superuser) VALUES ($1, $2, $3) RETURNING `+userCols,
		nu.Email, nu.Name, nu.IsSuperuser)
}

// UserByID loads one user.
func (s *Store) UserByID(ctx context.Context, id domain.UserID) (domain.User, error) {
	return getUser(ctx, s.db, "user by id", `SELECT `+userCols+` FROM users WHERE id = $1`, id.String())
}

// UserByEmail loads one user by normalized email.
func (s *Store) UserByEmail(ctx context.Context, email string) (domain.User, error) {
	return getUser(ctx, s.db, "user by email", `SELECT `+userCols+` FROM users WHERE email = $1`, email)
}

// ListUsers returns one keyset page ordered by id, which is time-ordered.
func (s *Store) ListUsers(ctx context.Context, after *domain.UserID, limit int) (domain.UserPage, error) {
	var rows []userRow
	var err error
	if after == nil {
		err = s.db.SelectContext(ctx, &rows, `SELECT `+userCols+` FROM users ORDER BY id LIMIT $1`, limit+1)
	} else {
		err = s.db.SelectContext(ctx, &rows, `SELECT `+userCols+` FROM users WHERE id > $1 ORDER BY id LIMIT $2`,
			after.String(), limit+1)
	}
	if err != nil {
		return domain.UserPage{}, mapErr("list users", err)
	}
	page := domain.UserPage{Users: make([]domain.User, 0, min(len(rows), limit))}
	for i, r := range rows {
		if i == limit {
			next := page.Users[limit-1].ID
			page.Next = &next
			break
		}
		u, err := r.toDomain()
		if err != nil {
			return domain.UserPage{}, err
		}
		page.Users = append(page.Users, u)
	}
	return page, nil
}

// UpdateUser applies the non-nil fields of upd in one transaction. Disabling a user also
// moves the access-token floor and ends every session.
func (s *Store) UpdateUser(ctx context.Context, id domain.UserID, upd domain.UserUpdate) (domain.User, error) {
	var u domain.User
	err := s.inTx(ctx, func(tx *sqlx.Tx) error {
		var err error
		u, err = lockUserForUpdate(ctx, tx, id)
		if err != nil {
			return err
		}
		if upd.Name != nil {
			if u, err = getUser(ctx, tx, "update user name",
				`UPDATE users SET name = $2, updated_at = now() WHERE id = $1 RETURNING `+userCols, id.String(), *upd.Name); err != nil {
				return err
			}
		}
		if upd.Status == nil || *upd.Status == u.Status {
			return nil
		}
		if *upd.Status == domain.UserDisabled {
			if u, err = getUser(ctx, tx, "disable user",
				`UPDATE users SET status = 'disabled', tokens_valid_after = clock_timestamp(), updated_at = now()
				 WHERE id = $1 RETURNING `+userCols, id.String()); err != nil {
				return err
			}
			return revokeUserSessions(ctx, tx, id)
		}
		u, err = getUser(ctx, tx, "set user status",
			`UPDATE users SET status = $2, updated_at = now() WHERE id = $1 RETURNING `+userCols, id.String(), string(*upd.Status))
		return err
	})
	return u, err
}

// ChangePassword replaces the hash only while it is still oldHash and the user is active,
// moves the access-token floor and ends every session, in one transaction. A hash that
// changed since the caller read it is domain.ErrStale.
func (s *Store) ChangePassword(ctx context.Context, id domain.UserID, oldHash, newHash string) error {
	return s.inTx(ctx, func(tx *sqlx.Tx) error {
		u, err := lockUserForUpdate(ctx, tx, id)
		if errors.Is(err, domain.ErrNotFound) {
			return fmt.Errorf("change password: %w", domain.ErrStale)
		}
		if err != nil {
			return err
		}
		if u.PasswordHash != oldHash || u.Status != domain.UserActive {
			return fmt.Errorf("change password: %w", domain.ErrStale)
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE users SET password_hash = $2, tokens_valid_after = clock_timestamp(), updated_at = now()
			 WHERE id = $1`, id.String(), newHash); err != nil {
			return mapErr("change password", err)
		}
		return revokeUserSessions(ctx, tx, id)
	})
}

// ReplaceUserRoles sets a user's roles to exactly roleIDs, moves the access-token floor
// and ends every session, in one transaction.
func (s *Store) ReplaceUserRoles(ctx context.Context, id domain.UserID, roleIDs []int64) error {
	return s.inTx(ctx, func(tx *sqlx.Tx) error {
		if _, err := lockUserForUpdate(ctx, tx, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE users SET tokens_valid_after = clock_timestamp(), updated_at = now() WHERE id = $1`, id.String()); err != nil {
			return mapErr("move token floor", err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM grantz_user_roles WHERE user_id = $1`, id.String()); err != nil {
			return mapErr("clear user roles", err)
		}
		if len(roleIDs) > 0 {
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO grantz_user_roles (user_id, role_id) SELECT $1, unnest($2::integer[])`,
				id.String(), roleIDs); err != nil {
				return mapErr("insert user roles", err)
			}
		}
		return revokeUserSessions(ctx, tx, id)
	})
}

// UserRoleKeys lists the keys of the roles a user holds.
func (s *Store) UserRoleKeys(ctx context.Context, id domain.UserID) ([]string, error) {
	keys := []string{}
	err := s.db.SelectContext(ctx, &keys,
		`SELECT r.key FROM grantz_user_roles ur JOIN grantz_roles r ON r.id = ur.role_id
		 WHERE ur.user_id = $1 ORDER BY r.key`, id.String())
	if err != nil {
		return nil, mapErr("user role keys", err)
	}
	return keys, nil
}

// The revocation floor and token issue are ordered by the user row lock. A transaction
// that issues a token holds lockUserForIssue (FOR SHARE); one that moves the floor holds
// lockUserForUpdate (FOR UPDATE). Each reads clock_timestamp() in a LATER statement, once
// the lock is held: a statement evaluates its expressions before it waits for a row, so a
// clock read in the locking statement could predate the other side's critical section.
// Then an iat is after the floor exactly when the issue ran after the move. A family revoke
// also holds lockUserForUpdate, so it waits for a rotation in flight and sees its new token.

// lockUserForIssue takes a share lock on the user row, then reads the database clock.
func lockUserForIssue(ctx context.Context, tx *sqlx.Tx, id domain.UserID) (domain.AuthState, error) {
	u, err := getUser(ctx, tx, "lock user for issue", `SELECT `+userCols+` FROM users WHERE id = $1 FOR SHARE`, id.String())
	if err != nil {
		return domain.AuthState{}, err
	}
	var now time.Time
	if err := tx.GetContext(ctx, &now, `SELECT clock_timestamp()`); err != nil {
		return domain.AuthState{}, mapErr("read clock", err)
	}
	return domain.AuthState{User: u, Now: now}, nil
}

// lockUserForUpdate takes the exclusive lock on the user row. Every write to the row
// takes it first, and every floor move stamps clock_timestamp() after it.
func lockUserForUpdate(ctx context.Context, tx *sqlx.Tx, id domain.UserID) (domain.User, error) {
	return getUser(ctx, tx, "lock user for update", `SELECT `+userCols+` FROM users WHERE id = $1 FOR UPDATE`, id.String())
}

// revokeUserSessions revokes every live refresh token of a user. Callers run it after
// updating the user row, inside the same transaction.
func revokeUserSessions(ctx context.Context, tx *sqlx.Tx, id domain.UserID) error {
	if _, err := tx.ExecContext(ctx,
		`UPDATE refresh_tokens SET revoked_at = now() WHERE user_id = $1 AND revoked_at IS NULL`, id.String()); err != nil {
		return mapErr("revoke user sessions", err)
	}
	return nil
}
