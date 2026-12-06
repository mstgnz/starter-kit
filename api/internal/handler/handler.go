package handler

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/mstgnz/starter-kit/api/internal/domain"
	"github.com/mstgnz/starter-kit/api/internal/middleware"
	"github.com/mstgnz/starter-kit/api/internal/platform/ratelimit"
	"github.com/mstgnz/starter-kit/api/internal/platform/response"
	"github.com/mstgnz/starter-kit/api/internal/service"
)

// eventLog keeps unexpected errors.
type eventLog interface {
	Error(ctx context.Context, event, msg string, attrs ...slog.Attr)
}

// errorSpec maps one service sentinel to a response. A spec with a field answers 422 and
// names that input field.
type errorSpec struct {
	err     error
	status  int
	code    string
	message string
	field   string
}

// writeError answers err: a rate-limit hit is a 429, a sentinel in specs its mapped
// response, and anything else a logged 500 under event (security.md §16).
func writeError(w http.ResponseWriter, r *http.Request, log eventLog, event string, specs []errorSpec, err error) {
	if ex, ok := errors.AsType[*ratelimit.Exceeded](err); ok {
		response.TooManyRequests(w, ex.RetryAfter)
		return
	}
	for _, s := range specs {
		if !errors.Is(err, s.err) {
			continue
		}
		if s.field != "" {
			response.ValidationError(w, []response.FieldError{{Field: s.field, LangCode: s.code, Message: s.message}})
			return
		}
		response.ErrorWithCode(w, s.status, s.code, s.message, nil)
		return
	}
	internalError(w, r, log, event, err)
}

func internalError(w http.ResponseWriter, r *http.Request, log eventLog, event string, err error) {
	log.Error(r.Context(), event, "unexpected error", slog.String("error", err.Error()))
	response.Internal(w, middleware.RequestIDFrom(r.Context()))
}

func invalidField(w http.ResponseWriter, field, code, message string) {
	response.ValidationError(w, []response.FieldError{{Field: field, LangCode: code, Message: message}})
}

// principal reads the caller Authn put in the context. Its absence means a route was
// mounted without Authn, so it answers 401 rather than act for nobody.
func principal(w http.ResponseWriter, r *http.Request) (service.Principal, bool) {
	p, ok := middleware.PrincipalFrom(r.Context())
	if !ok {
		response.Unauthorized(w)
	}
	return p, ok
}

type userDTO struct {
	ID              string     `json:"id"`
	Email           string     `json:"email"`
	Name            string     `json:"name"`
	Status          string     `json:"status"`
	IsSuperuser     bool       `json:"is_superuser"`
	EmailVerifiedAt *time.Time `json:"email_verified_at"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

// toUserDTO is the only shape a user leaves the API in: no hash, no token floor.
func toUserDTO(u domain.User) userDTO {
	return userDTO{
		ID: u.ID.String(), Email: u.Email, Name: u.Name, Status: string(u.Status),
		IsSuperuser: u.IsSuperuser, EmailVerifiedAt: u.EmailVerifiedAt,
		CreatedAt: u.CreatedAt, UpdatedAt: u.UpdatedAt,
	}
}
