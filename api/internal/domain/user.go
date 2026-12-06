// Package domain holds the types and errors that cross layers. It imports the
// standard library only.
package domain

import (
	"errors"
	"time"
	"uuid"
)

// ErrNotFound and ErrDuplicate are what the repository turns driver errors into, so no
// driver error reaches a service.
var (
	ErrNotFound  = errors.New("not found")
	ErrDuplicate = errors.New("duplicate")
	// ErrStale means a row changed between the read a decision was based on and the
	// write that acted on it, for example a password changed while a login was checked.
	ErrStale = errors.New("stale")
)

// UserID is a time-ordered uuid (v7), exposed in URLs.
type UserID = uuid.UUID

// UserStatus is the account lifecycle. Its set is a CHECK constraint in the schema.
type UserStatus string

// The three account states.
const (
	UserInvited  UserStatus = "invited"
	UserActive   UserStatus = "active"
	UserDisabled UserStatus = "disabled"
)

// User is one staff account.
type User struct {
	ID    UserID
	Email string
	Name  string
	// PasswordHash is empty while the user is invited and has never set a password.
	PasswordHash     string
	Status           UserStatus
	IsSuperuser      bool
	EmailVerifiedAt  *time.Time
	TokensValidAfter time.Time
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

// NewUser is what an invite creates.
type NewUser struct {
	Email       string
	Name        string
	IsSuperuser bool
}

// UserUpdate is a partial change to a user; nil fields stay as they are.
type UserUpdate struct {
	Name   *string
	Status *UserStatus
}

// UserPage is one keyset page of users ordered by id.
type UserPage struct {
	Users []User
	// Next is the id to pass as "after" for the next page; nil on the last page.
	Next *UserID
}
