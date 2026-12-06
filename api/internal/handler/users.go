package handler

import (
	"context"
	"net/http"
	"strconv"
	"uuid"

	"github.com/go-chi/chi/v5"

	"github.com/mstgnz/starter-kit/api/internal/domain"
	"github.com/mstgnz/starter-kit/api/internal/platform/response"
	"github.com/mstgnz/starter-kit/api/internal/service"
)

type userService interface {
	List(ctx context.Context, after *domain.UserID, limit int) (domain.UserPage, error)
	Get(ctx context.Context, id domain.UserID) (service.UserDetail, error)
	Invite(ctx context.Context, p service.Principal, email, name string) (domain.User, error)
	ResendInvite(ctx context.Context, p service.Principal, id domain.UserID) error
	Update(ctx context.Context, p service.Principal, id domain.UserID, name *string, status *domain.UserStatus) (domain.User, error)
	SetRoles(ctx context.Context, p service.Principal, id domain.UserID, keys []string) ([]string, error)
	Roles(ctx context.Context) ([]domain.Role, error)
}

// Users serves staff account management.
type Users struct {
	users userService
	log   eventLog
}

// NewUsers builds the user management handlers.
func NewUsers(users userService, log eventLog) *Users {
	return &Users{users: users, log: log}
}

var userErrors = []errorSpec{
	{err: service.ErrUserNotFound, status: http.StatusNotFound, code: CodeUserNotFound, message: "user not found"},
	{err: service.ErrEmailTaken, status: http.StatusConflict, code: CodeEmailTaken, message: "this email is already in use"},
	{err: service.ErrInvalidEmail, code: CodeInvalidEmail, message: "email is not a valid address", field: "email"},
	{err: service.ErrInvalidName, code: CodeInvalidName, message: "name must be 1 to 200 characters", field: "name"},
	{err: service.ErrInvalidStatus, code: CodeInvalidStatus, message: "status must be active or disabled", field: "status"},
	{err: service.ErrCannotTargetSelf, status: http.StatusForbidden, code: CodeCannotTargetSelf, message: "you cannot change your own status or roles"},
	{err: service.ErrTargetAbove, status: http.StatusForbidden, code: CodeTargetAbove, message: "this account has more access than yours"},
	{err: service.ErrCannotActivateInvited, status: http.StatusConflict, code: CodeCannotActivateInvited, message: "an invited account becomes active when its password is set"},
	{err: service.ErrNotInvited, status: http.StatusConflict, code: CodeNotInvited, message: "this account is not waiting for an invitation"},
	{err: service.ErrInviteAlreadyInFlight, status: http.StatusConflict, code: CodeInviteInFlight, message: "an invitation is being sent, try again shortly"},
	{err: service.ErrUnknownRole, code: CodeUnknownRole, message: "one of the roles does not exist", field: "roles"},
	{err: service.ErrRoleAboveCaller, status: http.StatusForbidden, code: CodeRoleAboveCaller, message: "you cannot grant a role with permissions you do not hold"},
}

func (h *Users) handleUserError(w http.ResponseWriter, r *http.Request, err error) {
	writeError(w, r, h.log, "users.error.unknown", userErrors, err)
}

// userID reads the {id} path parameter. A malformed id is answered like an unknown one.
func userID(w http.ResponseWriter, r *http.Request) (domain.UserID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		response.ErrorWithCode(w, http.StatusNotFound, CodeUserNotFound, "user not found", nil)
		return domain.UserID{}, false
	}
	return id, true
}

// List returns one page of users: ?after=<id>&limit=<1..100>.
func (h *Users) List(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var after *domain.UserID
	if v := q.Get("after"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			invalidField(w, "after", CodeInvalidCursor, "after must be a user id")
			return
		}
		after = &id
	}
	limit := 0
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > service.MaxPageSize {
			invalidField(w, "limit", CodeInvalidLimit, "limit must be between 1 and 100")
			return
		}
		limit = n
	}
	page, err := h.users.List(r.Context(), after, limit)
	if err != nil {
		h.handleUserError(w, r, err)
		return
	}
	out := userPageDTO{Items: make([]userDTO, 0, len(page.Users))}
	for _, u := range page.Users {
		out.Items = append(out.Items, toUserDTO(u))
	}
	if page.Next != nil {
		next := page.Next.String()
		out.Pagination.NextCursor = &next
	}
	response.Success(w, http.StatusOK, out)
}

// userPageDTO is a keyset page in the shape of the kit panel layer guide: the items, and
// the cursor to pass as ?after= for the next page, null on the last one.
type userPageDTO struct {
	Items      []userDTO `json:"items"`
	Pagination struct {
		NextCursor *string `json:"next_cursor"`
	} `json:"pagination"`
}

type userDetailDTO struct {
	User  userDTO  `json:"user"`
	Roles []string `json:"roles"`
}

// Get returns one user with its role keys.
func (h *Users) Get(w http.ResponseWriter, r *http.Request) {
	id, ok := userID(w, r)
	if !ok {
		return
	}
	d, err := h.users.Get(r.Context(), id)
	if err != nil {
		h.handleUserError(w, r, err)
		return
	}
	response.Success(w, http.StatusOK, userDetailDTO{User: toUserDTO(d.User), Roles: d.Roles})
}

// Invite creates an invited account and mails its set-password link.
func (h *Users) Invite(w http.ResponseWriter, r *http.Request) {
	p, ok := principal(w, r)
	if !ok {
		return
	}
	var req struct {
		Email string `json:"email"`
		Name  string `json:"name"`
	}
	if err := response.ReadJSON(w, r, &req); err != nil {
		response.BadBody(w, err)
		return
	}
	u, err := h.users.Invite(r.Context(), p, req.Email, req.Name)
	if err != nil {
		h.handleUserError(w, r, err)
		return
	}
	response.Success(w, http.StatusCreated, toUserDTO(u))
}

// ResendInvite mails a new link to an account that is still invited.
func (h *Users) ResendInvite(w http.ResponseWriter, r *http.Request) {
	p, ok := principal(w, r)
	if !ok {
		return
	}
	id, ok := userID(w, r)
	if !ok {
		return
	}
	if err := h.users.ResendInvite(r.Context(), p, id); err != nil {
		h.handleUserError(w, r, err)
		return
	}
	response.Success(w, http.StatusAccepted, nil)
}

// Update renames a user or moves it between active and disabled.
func (h *Users) Update(w http.ResponseWriter, r *http.Request) {
	p, ok := principal(w, r)
	if !ok {
		return
	}
	id, ok := userID(w, r)
	if !ok {
		return
	}
	var req struct {
		Name   *string `json:"name"`
		Status *string `json:"status"`
	}
	if err := response.ReadJSON(w, r, &req); err != nil {
		response.BadBody(w, err)
		return
	}
	var status *domain.UserStatus
	if req.Status != nil {
		s := domain.UserStatus(*req.Status)
		status = &s
	}
	u, err := h.users.Update(r.Context(), p, id, req.Name, status)
	if err != nil {
		h.handleUserError(w, r, err)
		return
	}
	response.Success(w, http.StatusOK, toUserDTO(u))
}

// SetRoles replaces a user's roles with the listed keys; an empty list removes them all.
func (h *Users) SetRoles(w http.ResponseWriter, r *http.Request) {
	p, ok := principal(w, r)
	if !ok {
		return
	}
	id, ok := userID(w, r)
	if !ok {
		return
	}
	var req struct {
		Roles []string `json:"roles"`
	}
	if err := response.ReadJSON(w, r, &req); err != nil {
		response.BadBody(w, err)
		return
	}
	if req.Roles == nil {
		invalidField(w, "roles", CodeInvalidRoles, "roles must be a list, empty to remove every role")
		return
	}
	keys, err := h.users.SetRoles(r.Context(), p, id, req.Roles)
	if err != nil {
		h.handleUserError(w, r, err)
		return
	}
	response.Success(w, http.StatusOK, struct {
		Roles []string `json:"roles"`
	}{keys})
}

type roleDTO struct {
	Key         string   `json:"key"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Permissions []string `json:"permissions"`
}

// Roles lists the active roles for the assignment screen.
func (h *Users) Roles(w http.ResponseWriter, r *http.Request) {
	roles, err := h.users.Roles(r.Context())
	if err != nil {
		h.handleUserError(w, r, err)
		return
	}
	out := make([]roleDTO, 0, len(roles))
	for _, ro := range roles {
		out = append(out, roleDTO{Key: ro.Key, Name: ro.Name, Description: ro.Description, Permissions: ro.Permissions})
	}
	response.Success(w, http.StatusOK, out)
}
