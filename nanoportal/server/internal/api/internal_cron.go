package api

import (
	"log/slog"
	"net/http"
	"strconv"
	"strings"
)

// internalScheduledTaskMode answers the workspace module's question "which mode
// does a scheduled task run in for this agent when the task follows the agent's
// setting" (C-08). It reuses the same rule the agent form displays: the agent's
// own setting, then the platform default, then build.
func (server *Server) internalScheduledTaskMode(w http.ResponseWriter, r *http.Request) {
	agentID := r.PathValue("agentID")
	agent, err := server.store.GetAgent(agentID)
	if err != nil {
		slog.Error("get agent for scheduled task mode", "agent_id", agentID, "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}
	if agent == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "agent not found"})
		return
	}
	configSuffix := userReadableAgentSettings["scheduled_task_mode"]
	platform, err := server.repo.GetConfigValues(r.Context(), "agent", platformDefaultKeys(agentID, configSuffix))
	if err != nil {
		// The setting still has a usable default; a config read failure must not
		// break a scheduler tick.
		platform = map[string]string{}
	}
	effective, source := resolveTaskMode(agent.Settings["scheduled_task_mode"], platform, agentID)
	writeJSON(w, http.StatusOK, map[string]any{"mode": effective, "source": source})
}

// internalCronAgents is the cursor-paginated enumeration the agent/cron.json
// migration walks (C-18): every non-deleted agent, id ascending, one page per
// call. next_cursor is empty on the last page.
func (server *Server) internalCronAgents(w http.ResponseWriter, r *http.Request) {
	cursor := strings.TrimSpace(r.URL.Query().Get("cursor"))
	limit := 100
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil {
			limit = n
		}
	}
	if limit < 1 {
		limit = 1
	}
	if limit > 200 {
		limit = 200
	}
	refs, next, err := server.store.ListAgentsCursor(cursor, limit)
	if err != nil {
		slog.Error("list agents for cron import", "cursor", cursor, "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}
	out := make([]map[string]string, 0, len(refs))
	for _, a := range refs {
		out = append(out, map[string]string{"id": a.ID, "user_id": a.UserID})
	}
	writeJSON(w, http.StatusOK, map[string]any{"agents": out, "next_cursor": next})
}
