// Package handler maps HTTP to service calls and service errors to responses. Every
// error a client can see carries a lang_code listed in LangCodes.
package handler

import (
	"slices"

	"github.com/mstgnz/starter-kit/api/internal/platform/response"
)

// Business lang codes: the keys the panel looks up under apiErrors in its message files.
const (
	CodeInvalidCredentials    = "INVALID_CREDENTIALS" //nolint:gosec // a message key, not a credential
	CodeInvalidRefresh        = "INVALID_REFRESH"
	CodeWeakPassword          = "WEAK_PASSWORD"
	CodeWrongPassword         = "WRONG_PASSWORD"
	CodePasswordChanged       = "PASSWORD_CHANGED"
	CodeInvalidToken          = "INVALID_TOKEN"
	CodeUserNotFound          = "USER_NOT_FOUND"
	CodeEmailTaken            = "EMAIL_TAKEN"
	CodeInvalidEmail          = "INVALID_EMAIL"
	CodeInvalidName           = "INVALID_NAME"
	CodeInvalidStatus         = "INVALID_STATUS"
	CodeInvalidLimit          = "INVALID_LIMIT"
	CodeInvalidCursor         = "INVALID_CURSOR"
	CodeInvalidRoles          = "INVALID_ROLES"
	CodeCannotTargetSelf      = "CANNOT_TARGET_SELF"
	CodeTargetAbove           = "TARGET_ABOVE"
	CodeCannotActivateInvited = "CANNOT_ACTIVATE_INVITED"
	CodeNotInvited            = "NOT_INVITED"
	CodeInviteInFlight        = "INVITE_IN_FLIGHT"
	CodeUnknownRole           = "UNKNOWN_ROLE"
	CodeRoleAboveCaller       = "ROLE_ABOVE_CALLER"
)

var businessCodes = []string{
	CodeInvalidCredentials, CodeInvalidRefresh, CodeWeakPassword, CodeWrongPassword,
	CodePasswordChanged, CodeInvalidToken, CodeUserNotFound, CodeEmailTaken,
	CodeInvalidEmail, CodeInvalidName, CodeInvalidStatus, CodeInvalidLimit,
	CodeInvalidCursor, CodeInvalidRoles, CodeCannotTargetSelf, CodeTargetAbove, CodeCannotActivateInvited, CodeNotInvited,
	CodeInviteInFlight, CodeUnknownRole, CodeRoleAboveCaller,
}

// LangCodes lists every code a response can carry, transport and business.
// TestLangCodes_EveryCodeHasPanelMessages checks that each one has a message in every
// panel message file.
func LangCodes() []string {
	return slices.Concat(response.TransportCodes, businessCodes)
}
