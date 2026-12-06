package handler

import (
	"context"
	"net/http"
	"time"

	"github.com/mstgnz/starter-kit/api/internal/middleware"
	"github.com/mstgnz/starter-kit/api/internal/platform/response"
	"github.com/mstgnz/starter-kit/api/internal/service"
)

type authService interface {
	Login(ctx context.Context, email, password, ip string) (service.Session, error)
	Refresh(ctx context.Context, raw, ip string) (service.Session, error)
	Logout(ctx context.Context, raw string) error
}

type resetService interface {
	RequestReset(ctx context.Context, email, ip string)
	CompleteToken(ctx context.Context, raw, password, ip string) error
}

// Auth serves the public credential routes.
type Auth struct {
	auth  authService
	reset resetService
	log   eventLog
}

// NewAuth builds the auth handlers.
func NewAuth(auth authService, reset resetService, log eventLog) *Auth {
	return &Auth{auth: auth, reset: reset, log: log}
}

var authErrors = []errorSpec{
	{err: service.ErrInvalidCredentials, status: http.StatusUnauthorized, code: CodeInvalidCredentials, message: "email or password is wrong"},
	{err: service.ErrInvalidRefresh, status: http.StatusUnauthorized, code: CodeInvalidRefresh, message: "session expired, sign in again"},
	{err: service.ErrWeakPassword, code: CodeWeakPassword, message: "password must be 12 to 72 bytes", field: "password"},
	{err: service.ErrInvalidToken, status: http.StatusBadRequest, code: CodeInvalidToken, message: "the link is invalid or has expired"},
}

func (h *Auth) handleAuthError(w http.ResponseWriter, r *http.Request, err error) {
	writeError(w, r, h.log, "auth.error.unknown", authErrors, err)
}

type sessionDTO struct {
	AccessToken      string    `json:"access_token"`
	AccessExpiresAt  time.Time `json:"access_expires_at"`
	RefreshToken     string    `json:"refresh_token"`
	RefreshExpiresAt time.Time `json:"refresh_expires_at"`
	User             userDTO   `json:"user"`
}

func toSessionDTO(s service.Session) sessionDTO {
	return sessionDTO{
		AccessToken: s.AccessToken, AccessExpiresAt: s.AccessExpiresAt,
		RefreshToken: s.RefreshToken, RefreshExpiresAt: s.RefreshExpiresAt,
		User: toUserDTO(s.User),
	}
}

// Login exchanges an email and password for a session.
func (h *Auth) Login(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := response.ReadJSON(w, r, &req); err != nil {
		response.BadBody(w, err)
		return
	}
	sess, err := h.auth.Login(r.Context(), req.Email, req.Password, middleware.ClientIPFrom(r.Context()))
	if err != nil {
		h.handleAuthError(w, r, err)
		return
	}
	response.Success(w, http.StatusOK, toSessionDTO(sess))
}

type refreshRequest struct {
	RefreshToken string `json:"refresh_token"`
}

// Refresh rotates a refresh token into a new session.
func (h *Auth) Refresh(w http.ResponseWriter, r *http.Request) {
	var req refreshRequest
	if err := response.ReadJSON(w, r, &req); err != nil {
		response.BadBody(w, err)
		return
	}
	sess, err := h.auth.Refresh(r.Context(), req.RefreshToken, middleware.ClientIPFrom(r.Context()))
	if err != nil {
		h.handleAuthError(w, r, err)
		return
	}
	response.Success(w, http.StatusOK, toSessionDTO(sess))
}

// Logout ends the family of the presented refresh token. It answers the same for a token
// it does not know.
func (h *Auth) Logout(w http.ResponseWriter, r *http.Request) {
	var req refreshRequest
	if err := response.ReadJSON(w, r, &req); err != nil {
		response.BadBody(w, err)
		return
	}
	if err := h.auth.Logout(r.Context(), req.RefreshToken); err != nil {
		h.handleAuthError(w, r, err)
		return
	}
	response.Success(w, http.StatusOK, nil)
}

// ForgotPassword always answers 202; the mail, if any, leaves off the request path.
func (h *Auth) ForgotPassword(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email string `json:"email"`
	}
	if err := response.ReadJSON(w, r, &req); err != nil {
		response.BadBody(w, err)
		return
	}
	h.reset.RequestReset(r.Context(), req.Email, middleware.ClientIPFrom(r.Context()))
	response.Success(w, http.StatusAccepted, nil)
}

// CompletePassword sets a password from an invite or reset link.
func (h *Auth) CompletePassword(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token    string `json:"token"`
		Password string `json:"password"`
	}
	if err := response.ReadJSON(w, r, &req); err != nil {
		response.BadBody(w, err)
		return
	}
	if err := h.reset.CompleteToken(r.Context(), req.Token, req.Password, middleware.ClientIPFrom(r.Context())); err != nil {
		h.handleAuthError(w, r, err)
		return
	}
	response.Success(w, http.StatusOK, nil)
}
