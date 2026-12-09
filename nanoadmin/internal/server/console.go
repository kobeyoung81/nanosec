package server

import (
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/kobeyoung81/nanosec/nanoadmin/internal/store"
)

// The console's own namespace.
//
// nginx routes /api/admin/v1/ to this service, so every route below is served by
// the module that owns its data. The portal keeps the routes whose data is hers
// (users, containers, the overview, conversations, runtime, the runner fleet);
// nothing is proxied between modules to make a page work.
//
// Two routes have a console-specific shape rather than the internal one:
//
//   - configuration is a component summary plus a key→value map (the internal
//     read is an item list), and secrets are masked — the caller is a browser;
//   - audit and alert rules are plain arrays (the internal read wraps them) and
//     the portal used to unwrap them.
//
// The routes are registered under two prefixes with the same suffix: the
// console's historical /api/admin/v1/ and the target-state /api/v1/admin/.
// Every module answers at /api/v1/<module>/…, so a client can tell the owner
// from the path alone; the old prefix stays as an alias until no caller uses it.
func (s *Server) registerConsoleRoutes(mux *http.ServeMux, prefix string) {
	mux.HandleFunc("GET "+prefix+"/configs", s.consoleListConfigs)
	mux.HandleFunc("GET "+prefix+"/configs/{component}", s.consoleGetConfig)
	mux.HandleFunc("PUT "+prefix+"/configs/{component}/{key}", s.restSetConfig)

	mux.HandleFunc("GET "+prefix+"/audit", s.consoleListAudit)
	mux.HandleFunc("GET "+prefix+"/alert-rules", s.consoleListAlertRules)
	mux.HandleFunc("POST "+prefix+"/alert-rules", s.restUpsertAlertRule)
	mux.HandleFunc("DELETE "+prefix+"/alert-rules/{id}", s.restDeleteAlertRule)

	mux.HandleFunc("GET "+prefix+"/permission-keys", s.restListPermissionKeys)
	mux.HandleFunc("GET "+prefix+"/prompt-blocks", s.restGetPromptBlocks)
	mux.HandleFunc("PUT "+prefix+"/prompt-blocks", s.restSavePromptBlock)

	mux.HandleFunc("GET "+prefix+"/agent-types", s.restListAgentTypes)
	mux.HandleFunc("POST "+prefix+"/agent-types", s.restSaveAgentType)
	mux.HandleFunc("GET "+prefix+"/agent-types/prompt-status", s.restAgentTypePromptStatus)
	mux.HandleFunc("POST "+prefix+"/agent-types/effective-models", s.restEffectiveModels)
	mux.HandleFunc("GET "+prefix+"/agent-types/{id}", s.restGetAgentType)
	mux.HandleFunc("PUT "+prefix+"/agent-types/{id}", s.restSaveAgentType)
	mux.HandleFunc("PUT "+prefix+"/agent-types/{id}/capabilities", s.restSetTypeCapability)
	mux.HandleFunc("DELETE "+prefix+"/agent-types/{id}/capabilities", s.restDeleteTypeCapability)
	mux.HandleFunc("DELETE "+prefix+"/agent-types/{id}", s.restDeleteAgentType)
	mux.HandleFunc("POST "+prefix+"/agent-types/{id}/prompt/reset", s.restResetAgentTypePrompt)

	mux.HandleFunc("GET "+prefix+"/models", s.restListModelsAdmin)
	mux.HandleFunc("POST "+prefix+"/models/providers", s.restCreateProviderAdmin)
	mux.HandleFunc("POST "+prefix+"/models/providers/test", s.restTestProviderAdmin)
	mux.HandleFunc("PUT "+prefix+"/models/providers/{id}", s.restUpdateProviderAdmin)
	mux.HandleFunc("DELETE "+prefix+"/models/providers/{id}", s.restDeleteProviderAdmin)
	mux.HandleFunc("POST "+prefix+"/models/models", s.restCreateModelAdmin)
	mux.HandleFunc("POST "+prefix+"/models/test", s.restTestModelAdmin)
	mux.HandleFunc("PUT "+prefix+"/models/models/{id}", s.restUpdateModelAdmin)
	mux.HandleFunc("DELETE "+prefix+"/models/models/{id}", s.restDeleteModelAdmin)
	mux.HandleFunc("POST "+prefix+"/models/models/{id}/apply-to-agent-types", s.restApplyModelToBuiltInTypes)

	mux.HandleFunc("GET "+prefix+"/capabilities/builtin", s.restListBuiltin)
	mux.HandleFunc("PUT "+prefix+"/capabilities/builtin/{id}", s.restUpdateBuiltin)
	mux.HandleFunc("GET "+prefix+"/capabilities/mcp", s.restListMcpAdmin)
	mux.HandleFunc("POST "+prefix+"/capabilities/mcp", s.restCreateMcpAdmin)
	mux.HandleFunc("POST "+prefix+"/capabilities/mcp/test", s.restTestMcpAdmin)
	mux.HandleFunc("PUT "+prefix+"/capabilities/mcp/{id}", s.restUpdateMcpAdmin)
	mux.HandleFunc("PUT "+prefix+"/capabilities/mcp/{id}/state", s.restUpdateMcpState)
	mux.HandleFunc("DELETE "+prefix+"/capabilities/mcp/{id}", s.restDeleteMcpAdmin)
	mux.HandleFunc("GET "+prefix+"/capabilities/skills", s.restListSkillsAdmin)
	mux.HandleFunc("POST "+prefix+"/capabilities/skills", s.restCreateSkillAdmin)
	mux.HandleFunc("PUT "+prefix+"/capabilities/skills/{id}", s.restUpdateSkillAdmin)
	mux.HandleFunc("PUT "+prefix+"/capabilities/skills/{id}/state", s.restUpdateSkillState)
	mux.HandleFunc("DELETE "+prefix+"/capabilities/skills/{id}", s.restDeleteSkillAdmin)
}

// consoleListConfigs answers the configuration index: which components have
// values, and when each was last written.
func (s *Server) consoleListConfigs(w http.ResponseWriter, r *http.Request) {
	components, err := s.store.ListConfigComponents()
	if err != nil {
		slog.Error("list config components", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}
	type summary struct {
		ComponentType string `json:"component_type"`
		UpdatedAt     string `json:"updated_at"`
		Source        string `json:"source"`
	}
	out := make([]summary, 0, len(components))
	for _, component := range components {
		updated := ""
		if at, err := s.store.ConfigUpdatedAt(component); err == nil && !at.IsZero() {
			updated = at.UTC().Format(time.RFC3339)
		}
		out = append(out, summary{ComponentType: component, UpdatedAt: updated, Source: "nanoadmin"})
	}
	writeJSON(w, http.StatusOK, out)
}

// consoleGetConfig returns one component as the console edits it: one map of
// key→value, with secrets masked (the caller is a browser).
func (s *Server) consoleGetConfig(w http.ResponseWriter, r *http.Request) {
	component := r.PathValue("component")
	items, err := s.store.GetConfigItems(component)
	if err != nil {
		slog.Error("get config items", "component", component, "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}
	if len(items) == 0 {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "config not found"})
		return
	}
	config := make(map[string]any, len(items))
	for _, item := range maskItems(items) {
		config[item.Key] = item.Value
	}
	updated := ""
	if at, err := s.store.ConfigUpdatedAt(component); err == nil && !at.IsZero() {
		updated = at.UTC().Format(time.RFC3339)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"component_type": component,
		"updated_at":     updated,
		"config":         config,
	})
}

// consoleListAudit answers the console's array shape; the filters are the same
// ones the internal route takes.
func (s *Server) consoleListAudit(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	entries, err := s.catalog.ListAudit(store.AuditFilter{
		Limit:        limit,
		Action:       searchTerm(r, "action"),
		Actor:        searchTerm(r, "actor"),
		ResourceType: searchTerm(r, "resource_type"),
		Resource:     searchTerm(r, "resource"),
	})
	if err != nil {
		slog.Error("list audit", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}
	if entries == nil {
		entries = []store.AuditEntry{}
	}
	writeJSON(w, http.StatusOK, entries)
}

// consoleListAlertRules answers the array shape the console renders.
func (s *Server) consoleListAlertRules(w http.ResponseWriter, r *http.Request) {
	rules, err := s.store.ListAlertRules()
	if err != nil {
		slog.Error("list alert rules", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}
	if rules == nil {
		rules = []store.AlertRule{}
	}
	writeJSON(w, http.StatusOK, rules)
}
