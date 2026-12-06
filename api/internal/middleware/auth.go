package middleware

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"uuid"

	"github.com/mstgnz/grantz"

	"github.com/mstgnz/starter-kit/api/internal/platform/ratelimit"
	"github.com/mstgnz/starter-kit/api/internal/platform/response"
	"github.com/mstgnz/starter-kit/api/internal/service"
)

type authenticator interface {
	Authenticate(ctx context.Context, token string) (service.Principal, error)
}

// Authn accepts a request that carries a valid access token as "Authorization: Bearer"
// and puts its principal in the context; anything else is a 401 without detail.
func Authn(auth authenticator, log eventLog) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			token, ok := bearer(r.Header.Get("Authorization"))
			if !ok {
				response.Unauthorized(w)
				return
			}
			p, err := auth.Authenticate(r.Context(), token)
			if errors.Is(err, service.ErrUnauthenticated) {
				response.Unauthorized(w)
				return
			}
			if err != nil {
				log.Error(r.Context(), "auth.authenticate_failed", "authentication could not be checked", slog.String("error", err.Error()))
				response.Internal(w, RequestIDFrom(r.Context()))
				return
			}
			next.ServeHTTP(w, r.WithContext(WithPrincipal(r.Context(), p)))
		})
	}
}

func bearer(h string) (string, bool) {
	scheme, token, found := strings.Cut(h, " ")
	if !found || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	token = strings.TrimSpace(token)
	return token, token != ""
}

// Permissions guards routes with grantz.
type Permissions struct {
	authz *grantz.AuthorizerOf[uuid.UUID]
	log   eventLog
}

// NewPermissions wraps an authorizer.
func NewPermissions(authz *grantz.AuthorizerOf[uuid.UUID], log eventLog) *Permissions {
	return &Permissions{authz: authz, log: log}
}

// Require lets a request through only when its principal holds key.
func (p *Permissions) Require(key string) func(http.Handler) http.Handler {
	return p.authz.Middleware(key, p.writeError)
}

// writeError: no principal is 401, a missing permission is 403 and a security event, and
// a failure to resolve the grants is a logged 500. The request is refused in every case.
func (p *Permissions) writeError(w http.ResponseWriter, r *http.Request, err error) {
	ctx := r.Context()
	switch {
	case errors.Is(err, grantz.ErrNoUser):
		response.Unauthorized(w)
	case errors.Is(err, grantz.ErrDenied):
		attrs := []slog.Attr{slog.String("method", r.Method), slog.String("path", r.URL.Path)}
		if pr, ok := PrincipalFrom(ctx); ok {
			attrs = append(attrs, slog.String("user_id", pr.UserID.String()))
		}
		p.log.Security(ctx, "authz.denied", err.Error(), attrs...)
		response.Forbidden(w)
	default:
		p.log.Error(ctx, "authz.resolve_failed", "permissions could not be resolved", slog.String("error", err.Error()))
		response.Internal(w, RequestIDFrom(ctx))
	}
}

type checker interface {
	Check(ctx context.Context, name, key string) error
}

// RateLimit counts the request under the named limit, keyed by client address. A hit is
// a 429 with Retry-After and a security event; a store failure refuses the request.
func RateLimit(limits checker, name string, log eventLog) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := r.Context()
			ip := ClientIPFrom(ctx)
			err := limits.Check(ctx, name, ip)
			if err == nil {
				next.ServeHTTP(w, r)
				return
			}
			if ex, ok := errors.AsType[*ratelimit.Exceeded](err); ok {
				log.Security(ctx, "ratelimit.hit", "request limited", slog.String("limit", name), slog.String("ip", ip))
				response.TooManyRequests(w, ex.RetryAfter)
				return
			}
			log.Error(ctx, "ratelimit.check_failed", "rate limit could not be checked",
				slog.String("limit", name), slog.String("error", err.Error()))
			response.Internal(w, RequestIDFrom(ctx))
		})
	}
}
