package domain

// Permission keys: business verbs, "<resource>.<action>". The catalogue with
// descriptions is service.Catalogue; routes and services name the keys through these
// constants so a typo is a compile error.
const (
	PermUsersRead        = "users.read"
	PermUsersInvite      = "users.invite"
	PermUsersUpdate      = "users.update"
	PermUsersAssignRoles = "users.assign_roles"
	PermRolesRead        = "roles.read"
)

// Role is a grantz role with the permission keys it holds.
type Role struct {
	ID          int64
	Key         string
	Name        string
	Description string
	Permissions []string
}
