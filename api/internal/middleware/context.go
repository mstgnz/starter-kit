// Package middleware holds the HTTP wrappers and the request-scoped values they put in
// the context: request id, client address and the authenticated principal.
package middleware

import (
	"context"
	"log/slog"
	"uuid"

	"github.com/mstgnz/starter-kit/api/internal/service"
)

type ctxKey int

const (
	keyRequestID ctxKey = iota
	keyClientIP
	keyPrincipal
)

// RequestIDFrom returns the request id, or "" outside a request.
func RequestIDFrom(ctx context.Context) string {
	v, _ := ctx.Value(keyRequestID).(string)
	return v
}

// ClientIPFrom returns the client address resolved by ClientIP, or "unknown".
func ClientIPFrom(ctx context.Context) string {
	if v, ok := ctx.Value(keyClientIP).(string); ok {
		return v
	}
	return "unknown"
}

// PrincipalFrom returns the authenticated caller set by Authn.
func PrincipalFrom(ctx context.Context) (service.Principal, bool) {
	p, ok := ctx.Value(keyPrincipal).(service.Principal)
	return p, ok
}

// WithPrincipal returns ctx carrying p. Authn is its only production caller; tests use it
// to call a handler without a token.
func WithPrincipal(ctx context.Context, p service.Principal) context.Context {
	return context.WithValue(ctx, keyPrincipal, p)
}

// PrincipalUserID is grantz's UserID hook.
func PrincipalUserID(ctx context.Context) (uuid.UUID, bool) {
	p, ok := PrincipalFrom(ctx)
	return p.UserID, ok
}

// PrincipalIsSuperuser is grantz's Superuser hook: true only for the caller's own id, and
// only when the caller's row says superuser.
func PrincipalIsSuperuser(ctx context.Context, userID uuid.UUID) bool {
	p, ok := PrincipalFrom(ctx)
	return ok && p.IsSuperuser && p.UserID == userID
}

// eventLog keeps errors and security events.
type eventLog interface {
	Error(ctx context.Context, event, msg string, attrs ...slog.Attr)
	Security(ctx context.Context, event, msg string, attrs ...slog.Attr)
}
