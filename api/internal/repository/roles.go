package repository

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/jmoiron/sqlx"

	"github.com/mstgnz/starter-kit/api/internal/domain"
)

const roleQuery = `SELECT r.id, r.key, r.name, coalesce(r.description, '') AS description,
	coalesce(json_agg(rp.permission_key ORDER BY rp.permission_key)
	         FILTER (WHERE rp.permission_key IS NOT NULL), '[]') AS permissions
	FROM grantz_roles r LEFT JOIN grantz_role_permissions rp ON rp.role_id = r.id
	WHERE r.active`

type roleRow struct {
	ID          int64  `db:"id"`
	Key         string `db:"key"`
	Name        string `db:"name"`
	Description string `db:"description"`
	Permissions []byte `db:"permissions"`
}

func (r roleRow) toDomain() (domain.Role, error) {
	role := domain.Role{ID: r.ID, Key: r.Key, Name: r.Name, Description: r.Description}
	if err := json.Unmarshal(r.Permissions, &role.Permissions); err != nil {
		return domain.Role{}, fmt.Errorf("decode role permissions: %w", err)
	}
	return role, nil
}

func selectRoles(ctx context.Context, q sqlx.QueryerContext, op, query string, args ...any) ([]domain.Role, error) {
	var rows []roleRow
	if err := sqlx.SelectContext(ctx, q, &rows, query, args...); err != nil {
		return nil, mapErr(op, err)
	}
	roles := make([]domain.Role, 0, len(rows))
	for _, r := range rows {
		role, err := r.toDomain()
		if err != nil {
			return nil, err
		}
		roles = append(roles, role)
	}
	return roles, nil
}

// ListRoles returns every active role with its permission keys, ordered by key.
func (s *Store) ListRoles(ctx context.Context) ([]domain.Role, error) {
	return selectRoles(ctx, s.db, "list roles", roleQuery+` GROUP BY r.id ORDER BY r.key`)
}

// RolesByKeys returns the active roles among keys. A key with no active role is missing
// from the result; the caller compares lengths.
func (s *Store) RolesByKeys(ctx context.Context, keys []string) ([]domain.Role, error) {
	return selectRoles(ctx, s.db, "roles by keys", roleQuery+` AND r.key = ANY($1) GROUP BY r.id ORDER BY r.key`, keys)
}

// SeedRoles inserts the given roles and their permissions when grantz_roles is empty, so
// an administrator's later edits are never overwritten. Two instances booting at once
// both find it empty; ON CONFLICT DO NOTHING makes the second one a no-op.
func (s *Store) SeedRoles(ctx context.Context, roles []domain.Role) (bool, error) {
	seeded := false
	err := s.inTx(ctx, func(tx *sqlx.Tx) error {
		var exists bool
		if err := tx.GetContext(ctx, &exists, `SELECT EXISTS (SELECT 1 FROM grantz_roles)`); err != nil {
			return mapErr("check roles", err)
		}
		if exists {
			return nil
		}
		for _, r := range roles {
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO grantz_roles (key, name, description) VALUES ($1, $2, $3) ON CONFLICT (key) DO NOTHING`,
				r.Key, r.Name, r.Description); err != nil {
				return mapErr("seed role", err)
			}
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO grantz_role_permissions (role_id, permission_key)
				 SELECT r.id, p FROM grantz_roles r, unnest($2::text[]) AS p WHERE r.key = $1
				 ON CONFLICT DO NOTHING`, r.Key, r.Permissions); err != nil {
				return mapErr("seed role permissions", err)
			}
		}
		seeded = true
		return nil
	})
	return seeded, err
}
