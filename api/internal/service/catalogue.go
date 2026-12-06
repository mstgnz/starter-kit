// Package service holds the business rules. Each service declares the narrow interfaces it
// consumes and owns its sentinel errors.
package service

import (
	"context"
	"log/slog"
	"slices"

	"github.com/mstgnz/grantz"

	"github.com/mstgnz/starter-kit/api/internal/domain"
	"github.com/mstgnz/starter-kit/api/internal/platform/mail"
	"github.com/mstgnz/starter-kit/api/internal/platform/worker"
)

// Catalogue is every permission the API checks. grantz.Sync writes it at boot.
var Catalogue = []grantz.Permission{
	{Key: domain.PermUsersRead, Description: "List and view staff accounts"},
	{Key: domain.PermUsersInvite, Description: "Invite staff and resend invitations"},
	{Key: domain.PermUsersUpdate, Description: "Rename, disable and re-enable staff accounts"},
	{Key: domain.PermUsersAssignRoles, Description: "Change the roles of a staff account"},
	{Key: domain.PermRolesRead, Description: "List roles"},
}

// PrivilegedPermissions mark a staff session: a user who holds any of them, or a
// superuser, gets the 12-hour absolute session (security-auth.md §3).
var PrivilegedPermissions = []string{domain.PermUsersInvite, domain.PermUsersUpdate, domain.PermUsersAssignRoles}

// DefaultRoles are seeded once, into an empty grantz_roles.
var DefaultRoles = []domain.Role{
	{
		Key: "admin", Name: "Administrator", Description: "Manages staff accounts and their roles",
		Permissions: []string{
			domain.PermUsersRead, domain.PermUsersInvite, domain.PermUsersUpdate,
			domain.PermUsersAssignRoles, domain.PermRolesRead,
		},
	},
	{Key: "viewer", Name: "Viewer", Description: "Sees staff accounts", Permissions: []string{domain.PermUsersRead}},
}

// CatalogueKeys returns every key of the catalogue, sorted.
func CatalogueKeys() []string {
	keys := make([]string, 0, len(Catalogue))
	for _, p := range Catalogue {
		keys = append(keys, p.Key)
	}
	slices.Sort(keys)
	return keys
}

// Principal is the authenticated caller.
type Principal struct {
	UserID      domain.UserID
	IsSuperuser bool
}

// permissionReader is the part of the grantz authorizer the services use.
type permissionReader interface {
	UserPermissions(ctx context.Context, userID domain.UserID) ([]string, error)
}

// eventLog keeps security events and errors.
type eventLog interface {
	Security(ctx context.Context, event, msg string, attrs ...slog.Attr)
	Error(ctx context.Context, event, msg string, attrs ...slog.Attr)
	Warn(ctx context.Context, event, msg string, attrs ...slog.Attr)
}

// taskRunner runs work off the request path.
type taskRunner interface {
	Submit(name string, t worker.Task) bool
}

// mailer delivers one message.
type mailer interface {
	Send(ctx context.Context, m mail.Message) error
}

func hasAny(have []string, want []string) bool {
	for _, w := range want {
		if slices.Contains(have, w) {
			return true
		}
	}
	return false
}

func subset(of []string, have []string) bool {
	for _, k := range of {
		if !slices.Contains(have, k) {
			return false
		}
	}
	return true
}
