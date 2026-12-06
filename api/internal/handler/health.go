package handler

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/mstgnz/starter-kit/api/internal/platform/response"
)

// readyTimeout bounds the database ping of /readyz.
const readyTimeout = 2 * time.Second

type pinger interface {
	Ping(ctx context.Context) error
}

// Health serves the liveness and readiness probes. Both are public and data-free.
type Health struct {
	db     pinger
	commit string
	log    *slog.Logger
}

// NewHealth builds the probes; commit is the build's git commit.
func NewHealth(db pinger, commit string, log *slog.Logger) *Health {
	return &Health{db: db, commit: commit, log: log}
}

// Live answers while the process is up and touches nothing else.
func (h *Health) Live(w http.ResponseWriter, _ *http.Request) {
	response.Success(w, http.StatusOK, map[string]string{"status": "ok", "commit": h.commit})
}

// Ready pings the database.
func (h *Health) Ready(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), readyTimeout)
	defer cancel()
	if err := h.db.Ping(ctx); err != nil {
		// Probes run every few seconds; a stdout line is enough, a kept row per probe is not.
		h.log.Warn("readiness check failed", "error", err)
		response.ErrorWithCode(w, http.StatusServiceUnavailable, response.CodeNotReady, "database unavailable", nil)
		return
	}
	response.Success(w, http.StatusOK, map[string]string{"status": "ready"})
}
