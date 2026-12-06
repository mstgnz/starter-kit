// Package router mounts every route with its middleware. Public routes are a named list
// with the reason each one needs no token; a walking test holds the router to it.
package router

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	chimw "github.com/go-chi/chi/v5/middleware"

	"github.com/mstgnz/starter-kit/api/internal/domain"
	"github.com/mstgnz/starter-kit/api/internal/handler"
	"github.com/mstgnz/starter-kit/api/internal/middleware"
	"github.com/mstgnz/starter-kit/api/internal/platform/clientip"
	"github.com/mstgnz/starter-kit/api/internal/platform/response"
	"github.com/mstgnz/starter-kit/api/internal/service"
)

// Route names one method and pattern.
type Route struct {
	Method  string
	Pattern string
	Reason  string
}

// PublicRoutes answer without an access token.
var PublicRoutes = []Route{
	{http.MethodGet, "/healthz", "liveness probe, data-free"},
	{http.MethodGet, "/readyz", "readiness probe, pings the database, data-free"},
	{http.MethodPost, "/v1/auth/login", "credential exchange"},
	{http.MethodPost, "/v1/auth/refresh", "the refresh token is the credential"},
	{http.MethodPost, "/v1/auth/logout", "the refresh token is the credential"},
	{http.MethodPost, "/v1/auth/password/forgot", "always 202, the mail leaves off the request path"},
	{http.MethodPost, "/v1/auth/password/complete", "the invite or reset token is the credential"},
}

// MailRoutes send an email. Each carries an IP rate limit ahead of its handler and of any
// permission check (a staff route authenticates first), and its service a keyed one
// (security.md §8).
var MailRoutes = []Route{
	{http.MethodPost, "/v1/auth/password/forgot", "reset link"},
	{http.MethodPost, "/v1/users", "invitation link"},
	{http.MethodPost, "/v1/users/{id}/invite", "new invitation link"},
}

// SelfServiceRoutes need a token but no permission: they act on the caller only.
var SelfServiceRoutes = []Route{
	{http.MethodGet, "/v1/me", "the caller's own account and permissions"},
	{http.MethodPost, "/v1/me/password", "the caller's own password"},
}

type eventLog interface {
	Error(ctx context.Context, event, msg string, attrs ...slog.Attr)
	Security(ctx context.Context, event, msg string, attrs ...slog.Attr)
}

type checker interface {
	Check(ctx context.Context, name, key string) error
}

type authenticator interface {
	Authenticate(ctx context.Context, token string) (service.Principal, error)
}

// Deps is everything the router mounts.
type Deps struct {
	Auth        *handler.Auth
	Me          *handler.Me
	Users       *handler.Users
	Health      *handler.Health
	Authn       authenticator
	Permissions *middleware.Permissions
	Limits      checker
	Log         eventLog
	Slog        *slog.Logger
	ClientIP    clientip.Resolver
	Production  bool
}

// New builds the handler. Order is load-bearing: RequestLogger sits outside Recoverer so
// a panic's 500 is still logged, and PanicLogger sits inside Recoverer so it sees the
// panic before Recoverer swallows it (security.md §16).
func New(d Deps) http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(middleware.ClientIP(d.ClientIP))
	r.Use(middleware.RequestLogger(d.Slog))
	r.Use(middleware.SecurityHeaders(d.Production))
	r.Use(chimw.Recoverer)
	r.Use(middleware.PanicLogger(d.Log))

	r.NotFound(func(w http.ResponseWriter, _ *http.Request) {
		response.ErrorWithCode(w, http.StatusNotFound, response.CodeNotFound, "not found", nil)
	})
	r.MethodNotAllowed(func(w http.ResponseWriter, _ *http.Request) {
		response.ErrorWithCode(w, http.StatusMethodNotAllowed, response.CodeMethodNotAllowed, "method not allowed", nil)
	})

	limit := func(name string) func(http.Handler) http.Handler {
		return middleware.RateLimit(d.Limits, name, d.Log)
	}
	perm := d.Permissions.Require

	r.Get("/healthz", d.Health.Live)
	r.Get("/readyz", d.Health.Ready)

	r.Route("/v1", func(r chi.Router) {
		r.Route("/auth", func(r chi.Router) {
			r.With(limit(service.LimitLoginIP)).Post("/login", d.Auth.Login)
			r.With(limit(service.LimitRefreshIP)).Post("/refresh", d.Auth.Refresh)
			r.With(limit(service.LimitLogoutIP)).Post("/logout", d.Auth.Logout)
			r.With(limit(service.LimitForgotIP)).Post("/password/forgot", d.Auth.ForgotPassword)
			r.With(limit(service.LimitCompleteIP)).Post("/password/complete", d.Auth.CompletePassword)
		})

		r.Group(func(r chi.Router) {
			r.Use(middleware.Authn(d.Authn, d.Log))

			r.Get("/me", d.Me.Get)
			r.With(limit(service.LimitPasswordIP)).Post("/me/password", d.Me.ChangePassword)

			r.With(perm(domain.PermUsersRead)).Get("/users", d.Users.List)
			r.With(limit(service.LimitInviteIP), perm(domain.PermUsersInvite)).Post("/users", d.Users.Invite)
			r.With(perm(domain.PermUsersRead)).Get("/users/{id}", d.Users.Get)
			r.With(perm(domain.PermUsersUpdate)).Patch("/users/{id}", d.Users.Update)
			r.With(limit(service.LimitInviteIP), perm(domain.PermUsersInvite)).Post("/users/{id}/invite", d.Users.ResendInvite)
			r.With(perm(domain.PermUsersAssignRoles)).Put("/users/{id}/roles", d.Users.SetRoles)
			r.With(perm(domain.PermRolesRead)).Get("/roles", d.Users.Roles)
		})
	})
	return r
}
