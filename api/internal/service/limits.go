package service

import (
	"context"
	"time"

	"github.com/mstgnz/starter-kit/api/internal/platform/ratelimit"
)

// Rate limit names. The IP limits are applied per route by the router; the keyed ones by
// the services, which know the email, the family, the caller or the invited address
// (security.md §8).
const (
	LimitLoginIP       = "login_ip"
	LimitLoginEmail    = "login_email"
	LimitRefreshIP     = "refresh_ip"
	LimitRefreshFamily = "refresh_family"
	LimitLogoutIP      = "logout_ip"
	LimitForgotIP      = "forgot_ip"
	LimitForgotEmail   = "forgot_email"
	LimitCompleteIP    = "complete_ip"
	LimitPasswordIP    = "password_ip"
	LimitPasswordUser  = "password_user"
	LimitInviteIP      = "invite_ip"
	LimitInviteUser    = "invite_user"   // keyed by the caller
	LimitInviteTarget  = "invite_target" // keyed by the invited address
)

// RateLimits is the one table of limits.
var RateLimits = map[string]ratelimit.Limit{
	LimitLoginIP:       {Burst: 10, Per: time.Minute},
	LimitLoginEmail:    {Burst: 5, Per: 15 * time.Minute},
	LimitRefreshIP:     {Burst: 30, Per: time.Minute},
	LimitRefreshFamily: {Burst: 10, Per: time.Minute},
	LimitLogoutIP:      {Burst: 30, Per: time.Minute},
	LimitForgotIP:      {Burst: 5, Per: 15 * time.Minute},
	LimitForgotEmail:   {Burst: 3, Per: time.Hour},
	LimitCompleteIP:    {Burst: 10, Per: 15 * time.Minute},
	LimitPasswordIP:    {Burst: 5, Per: 15 * time.Minute},
	LimitPasswordUser:  {Burst: 5, Per: 15 * time.Minute},
	LimitInviteIP:      {Burst: 30, Per: time.Hour},
	LimitInviteUser:    {Burst: 30, Per: time.Hour},
	LimitInviteTarget:  {Burst: 3, Per: time.Hour},
}

// limiter counts one event under a named limit. A hit is a *ratelimit.Exceeded.
type limiter interface {
	Check(ctx context.Context, name, key string) error
}
