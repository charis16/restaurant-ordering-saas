package health

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"
)

// Pinger reports whether a backing dependency (such as the database) is reachable.
type Pinger interface {
	Ping(ctx context.Context) error
}

// Handler exposes liveness and readiness endpoints.
type Handler struct {
	db     Pinger
	logger *slog.Logger
}

// NewHandler constructs a Handler with its dependencies injected.
func NewHandler(db Pinger, logger *slog.Logger) *Handler {
	return &Handler{db: db, logger: logger}
}

// Live reports process liveness and never touches the database.
func (h *Handler) Live(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, statusResponse{Status: "ok"})
}

// Ready reports readiness, including database connectivity.
func (h *Handler) Ready(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()

	if err := h.db.Ping(ctx); err != nil {
		h.logger.WarnContext(ctx, "readiness check failed", "error", err)
		writeJSON(w, http.StatusServiceUnavailable, statusResponse{
			Status: "unavailable",
			Checks: map[string]string{"database": "down"},
		})
		return
	}

	writeJSON(w, http.StatusOK, statusResponse{
		Status: "ok",
		Checks: map[string]string{"database": "ok"},
	})
}

type statusResponse struct {
	Status string            `json:"status"`
	Checks map[string]string `json:"checks,omitempty"`
}

func writeJSON(w http.ResponseWriter, code int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(payload)
}
