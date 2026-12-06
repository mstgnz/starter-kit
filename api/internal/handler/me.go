package handler

import (
	"context"
	"net/http"

	"github.com/mstgnz/starter-kit/api/internal/domain"
	"github.com/mstgnz/starter-kit/api/internal/platform/response"
	"github.com/mstgnz/starter-kit/api/internal/service"
)

type meService interface {
	Me(ctx context.Context, p service.Principal) (domain.User, []string, error)
}

type passwordChanger interface {
	ChangePassword(ctx context.Context, p service.Principal, current, next string) error
}

// Me serves the caller's own account.
type Me struct {
	users     meService
	passwords passwordChanger
	log       eventLog
}

// NewMe builds the self-service handlers.
func NewMe(users meService, passwords passwordChanger, log eventLog) *Me {
	return &Me{users: users, passwords: passwords, log: log}
}

var meErrors = []errorSpec{
	{err: service.ErrUserNotFound, status: http.StatusUnauthorized, code: response.CodeUnauthorized, message: "authentication required"},
	{err: service.ErrWeakPassword, code: CodeWeakPassword, message: "password must be 12 to 72 bytes", field: "new_password"},
	{err: service.ErrWrongPassword, code: CodeWrongPassword, message: "current password is wrong", field: "current_password"},
	{err: service.ErrPasswordChanged, status: http.StatusConflict, code: CodePasswordChanged, message: "the password was changed meanwhile, sign in again"},
}

func (h *Me) handleMeError(w http.ResponseWriter, r *http.Request, err error) {
	writeError(w, r, h.log, "me.error.unknown", meErrors, err)
}

// Get returns the caller and every permission they hold.
func (h *Me) Get(w http.ResponseWriter, r *http.Request) {
	p, ok := principal(w, r)
	if !ok {
		return
	}
	u, perms, err := h.users.Me(r.Context(), p)
	if err != nil {
		h.handleMeError(w, r, err)
		return
	}
	response.Success(w, http.StatusOK, struct {
		User        userDTO  `json:"user"`
		Permissions []string `json:"permissions"`
	}{toUserDTO(u), perms})
}

// ChangePassword replaces the caller's password. Every session ends, this one included.
func (h *Me) ChangePassword(w http.ResponseWriter, r *http.Request) {
	p, ok := principal(w, r)
	if !ok {
		return
	}
	var req struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if err := response.ReadJSON(w, r, &req); err != nil {
		response.BadBody(w, err)
		return
	}
	if err := h.passwords.ChangePassword(r.Context(), p, req.CurrentPassword, req.NewPassword); err != nil {
		h.handleMeError(w, r, err)
		return
	}
	response.Success(w, http.StatusOK, nil)
}
