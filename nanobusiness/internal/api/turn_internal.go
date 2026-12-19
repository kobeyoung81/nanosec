package api

import (
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/service"
)

// hTurnReport is the internal endpoint the agent runtime posts turn lifecycle
// events to. It is not part of the public Routes() table: only the internal
// bearer token opens it, and an unconfigured token refuses every request.
func (s *server) hTurnReport(w http.ResponseWriter, r *http.Request) {
	if !s.internalAuthorized(r) {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"code": "unauthorized"})
		return
	}
	if s.svc == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"code": "storage_unavailable", "error": "service is not configured"})
		return
	}
	var report service.TurnReport
	if err := json.NewDecoder(r.Body).Decode(&report); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": "bad_request", "error": "invalid JSON body"})
		return
	}
	result, err := s.svc.ReportTurn(r.Context(), report)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// internalAuthorized checks the shared bearer token in constant time. A token
// that is not configured denies everything instead of skipping the check.
func (s *server) internalAuthorized(r *http.Request) bool {
	expected := strings.TrimSpace(s.cfg.InternalToken)
	if expected == "" {
		return false
	}
	raw := strings.TrimSpace(r.Header.Get("Authorization"))
	const prefix = "Bearer "
	if !strings.HasPrefix(raw, prefix) {
		return false
	}
	provided := strings.TrimSpace(strings.TrimPrefix(raw, prefix))
	return subtle.ConstantTimeCompare([]byte(provided), []byte(expected)) == 1
}
