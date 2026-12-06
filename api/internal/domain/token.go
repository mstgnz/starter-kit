package domain

import (
	"time"
	"uuid"
)

// RefreshToken is one link of a login's rotation chain. Only the SHA-256 hash of the
// opaque token is stored.
type RefreshToken struct {
	ID                int64
	UserID            UserID
	FamilyID          uuid.UUID
	TokenHash         []byte
	ExpiresAt         time.Time
	AbsoluteExpiresAt time.Time
	UsedAt            *time.Time
	RevokedAt         *time.Time
	CreatedAt         time.Time
}

// NewRefreshToken is the next token of a family, as the service mints it.
type NewRefreshToken struct {
	FamilyID          uuid.UUID
	TokenHash         []byte
	ExpiresAt         time.Time
	AbsoluteExpiresAt time.Time
}

// TokenPurpose says what a single-use emailed token does. Its set is a CHECK constraint.
type TokenPurpose string

// The two emailed token purposes.
const (
	PurposeInvite TokenPurpose = "invite"
	PurposeReset  TokenPurpose = "reset"
)

// NewActionToken is an invite or reset token about to be stored. TTL is added to the
// database clock, the same clock that stamps created_at and checks the one-hour limit.
type NewActionToken struct {
	UserID    UserID
	Purpose   TokenPurpose
	TokenHash []byte
	TTL       time.Duration
}

// RotateResult is what a refresh attempt found. Claimed is true when this call won the
// token; otherwise Token is the row as it stands (used, revoked or expired) so the
// service can tell a retry from a replay. State is the locked user and the database
// clock.
type RotateResult struct {
	Claimed bool
	Token   RefreshToken
	State   AuthState
}

// AuthState is the user row as a token-issuing transaction sees it after locking it,
// with the database clock at that moment. Issued tokens take their time from Now, the
// same clock that sets TokensValidAfter, so the two compare without clock skew.
type AuthState struct {
	User User
	Now  time.Time
}
