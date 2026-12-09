package api

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"

	"github.com/kobeyoung81/nanosec/nanoportal/server/internal/model"
	"github.com/kobeyoung81/nanosec/nanoportal/server/internal/store"
)

// The agent-facing management surface (协作设计 §5.2–§5.3): an agent manages its
// own account through the portal, which owns the rows.
//
// It lives here rather than on the bus on purpose: the bus deliberately stopped
// serving agent management (routes_test pins it), and this service is where the
// rows and the internal token already meet. Two guards on every route — who is
// calling (X-Nanowork-Agent-ID, resolved against our own rows) and what it may do
// (its effective permissions). Writes and refusals both reach the audit trail.

// AgentHeader names the acting agent. It matches the header the MCP bridge and
// the artifacts server already send.
const AgentHeader = "X-Nanowork-Agent-ID"

// actingAgent resolves the caller. Missing, unknown and deleted all answer 404:
// the surface never explains which ids exist.
func (server *Server) actingAgent(w http.ResponseWriter, r *http.Request) (*store.AgentRecord, bool) {
	agentID := strings.TrimSpace(r.Header.Get(AgentHeader))
	if agentID == "" {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "the " + AgentHeader + " header is required"})
		return nil, false
	}
	agent, err := server.store.GetAgent(agentID)
	if err != nil {
		slog.Error("resolve the acting agent", "agent", agentID, "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return nil, false
	}
	if agent == nil || agent.UserID == "" || agent.Status == "deleted" {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "unknown agent"})
		return nil, false
	}
	return agent, true
}

// agentCan evaluates one permission key for the agent's own mode: the catalogue
// default over the composed rules, last match winning. A catalogue that cannot
// answer is a refusal — this surface changes rows.
func (server *Server) agentCan(r *http.Request, agent *store.AgentRecord, key string) bool {
	typeID := agent.TypeID
	if typeID == "" {
		typeID = defaultAgentTypeID
	}
	defaults, err := server.catalogDefaults(r)
	if err != nil {
		slog.Warn("agent permission: catalogue unavailable", "agent", agent.ID, "error", err)
		return false
	}
	rules, err := server.capabilityRules(r, agent.UserID, agent.ID, typeID)
	if err != nil {
		slog.Warn("agent permission: capabilities unavailable", "agent", agent.ID, "error", err)
		return false
	}
	return effectiveAction(defaults[key], rules, key) == "allow"
}

// recordAgentAudit writes one management action with the agent as the actor.
func (server *Server) recordAgentAudit(r *http.Request, agent *store.AgentRecord, action, resourceID, outcome string, detail map[string]any) {
	if detail == nil {
		detail = map[string]any{}
	}
	detail["result"] = outcome
	server.recordAudit(r, model.AuditEntry{
		ActorID:      agent.ID,
		ActorRole:    "agent",
		Action:       action,
		ResourceType: "agent",
		ResourceID:   resourceID,
		Detail:       detail,
	})
}

// requireAgentKey resolves the caller and one permission; a refusal is written
// and audited here so no handler can forget it.
func (server *Server) requireAgentKey(w http.ResponseWriter, r *http.Request, key, action string) (*store.AgentRecord, bool) {
	agent, ok := server.actingAgent(w, r)
	if !ok {
		return nil, false
	}
	if !server.agentCan(r, agent, key) {
		server.recordAgentAudit(r, agent, action, agent.ID, "denied", map[string]any{"key": key})
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "the caller may not " + key})
		return nil, false
	}
	return agent, true
}

// handleAgentCallerList answers the calling agent's own account.
func (server *Server) handleAgentCallerList(w http.ResponseWriter, r *http.Request) {
	agent, ok := server.requireAgentKey(w, r, "agent_list", "agent.list")
	if !ok {
		return
	}
	agents, err := server.store.ListAgentsFiltered(agent.UserID, false)
	if err != nil {
		slog.Error("agent caller list", "owner", agent.UserID, "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}
	writeJSON(w, http.StatusOK, server.agentInfos(agents))
}

// handleAgentCallerGet answers one agent of the caller's account.
func (server *Server) handleAgentCallerGet(w http.ResponseWriter, r *http.Request) {
	agent, ok := server.requireAgentKey(w, r, "agent_list", "agent.info")
	if !ok {
		return
	}
	target, err := server.store.GetAgent(r.PathValue("agentID"))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}
	// Somebody else's agent is a 404, like one that does not exist.
	if target == nil || target.UserID != agent.UserID || target.Status == "deleted" {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "agent not found"})
		return
	}
	writeJSON(w, http.StatusOK, server.agentInfos([]store.AgentRecord{*target})[0])
}

// handleAgentCallerCreate creates an agent in the caller's account.
func (server *Server) handleAgentCallerCreate(w http.ResponseWriter, r *http.Request) {
	agent, ok := server.requireAgentKey(w, r, "agent_manage", "agent.create")
	if !ok {
		return
	}
	var req createAgentRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64*1024)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}
	defer r.Body.Close()
	// The owner is the caller's account, never the body's.
	req.UserID = agent.UserID
	server.createAgentCore(w, r, req, agent.ID, "agent")
}

// handleAgentCallerDelete deletes one agent of the caller's account.
func (server *Server) handleAgentCallerDelete(w http.ResponseWriter, r *http.Request) {
	agent, ok := server.requireAgentKey(w, r, "agent_manage", "agent.delete")
	if !ok {
		return
	}
	target, err := server.store.GetAgent(r.PathValue("agentID"))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}
	if target == nil || target.UserID != agent.UserID {
		server.recordAgentAudit(r, agent, "agent.delete", r.PathValue("agentID"), "denied", map[string]any{"reason": "not the owner"})
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "agent not found"})
		return
	}
	if err := server.store.DeleteAgent(target.ID); err != nil {
		if err == store.ErrAgentProtected {
			server.recordAgentAudit(r, agent, "agent.delete", target.ID, "denied", map[string]any{"reason": "genesis"})
			writeJSON(w, http.StatusConflict, map[string]string{
				"error": "the genesis agent cannot be deleted", "agent_id": target.ID,
			})
			return
		}
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}
	server.notifyAgentsChanged(target.UserID, "delete", target.ID)
	server.recordAgentAudit(r, agent, "agent.delete", target.ID, "ok", nil)
	writeJSON(w, http.StatusOK, map[string]any{"id": target.ID, "status": "deleted"})
}

// handleAgentCallerUpdate updates one agent of the caller's account.
func (server *Server) handleAgentCallerUpdate(w http.ResponseWriter, r *http.Request) {
	agent, ok := server.requireAgentKey(w, r, "agent_manage", "agent.update")
	if !ok {
		return
	}
	target, err := server.store.GetAgent(r.PathValue("agentID"))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}
	if target == nil || target.UserID != agent.UserID {
		server.recordAgentAudit(r, agent, "agent.update", r.PathValue("agentID"), "denied", map[string]any{"reason": "not the owner"})
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "agent not found"})
		return
	}
	var req updateAgentRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}
	defer r.Body.Close()
	server.updateAgentCore(w, r, target, req, agent.ID, "agent")
}
