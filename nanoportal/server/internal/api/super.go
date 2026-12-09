package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/kobeyoung81/nanosec/nanoportal/server/internal/auth"
	"github.com/kobeyoung81/nanosec/nanoportal/server/internal/model"
	"github.com/kobeyoung81/nanosec/nanoportal/server/internal/store"
)

// super is a grant, not a kind (协作设计 §4.4): promoting an agent means writing
// the same three allowance rules genesis is born with, and clearing them means
// going back to the type's belt. The flag on the agent row is for display only.
//
// These paths exist because a user has to be able to promote an agent of their
// own; the rules themselves still live in the bus's per-(agent, mode) rows, so
// the runtime reads them without knowing this endpoint exists.

// superRules are genesisRules under the name this feature uses. The list is
// shared on purpose: two lists that must stay equal are two lists that drift.
var superRules = genesisRules

// superModes are the mode override documents a promotion writes. build is where
// the management belt lives; the agent's own type is included when it differs so
// a plan-typed agent can still be promoted without gaining anything in build.
func superModes(agent *store.AgentRecord) []string {
	modes := []string{"build"}
	if typ := strings.TrimSpace(agent.TypeID); typ != "" && typ != "build" {
		modes = append(modes, typ)
	}
	return modes
}

func (server *Server) handleGrantSuper(w http.ResponseWriter, r *http.Request) {
	agent, userID, ok := server.superTarget(w, r)
	if !ok {
		return
	}
	ctx := r.Context()

	var written []string
	for _, mode := range superModes(agent) {
		existing, err := server.readAgentOverrides(ctx, userID, agent.ID, mode)
		if err != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "capabilities unavailable"})
			return
		}
		// The bus replaces the whole list, so the merge happens here: a promotion
		// must not clear a rule the user already set (plan §2, hard constraint).
		rules := mergeRules(existing, superRules)
		if err := server.writeAgentOverrides(ctx, userID, agent.ID, mode, rules); err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
			return
		}
		written = append(written, mode)
	}

	if err := server.store.SetAgentSuper(agent.ID, true); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}
	server.recordAudit(r, model.AuditEntry{
		ActorID:      userID,
		ActorRole:    auth.FromContext(ctx).Role,
		Action:       "agent.super.grant",
		ResourceType: "agent",
		ResourceID:   agent.ID,
		IP:           clientIP(r),
		Detail:       map[string]any{"modes": written},
	})
	writeJSON(w, http.StatusOK, map[string]any{"agent_id": agent.ID, "status": "super", "modes": written})
}

func (server *Server) handleRevokeSuper(w http.ResponseWriter, r *http.Request) {
	agent, userID, ok := server.superTarget(w, r)
	if !ok {
		return
	}
	ctx := r.Context()

	patterns := make([]string, 0, len(superRules))
	for _, rule := range superRules {
		patterns = append(patterns, rule["pattern"])
	}
	var written []string
	for _, mode := range superModes(agent) {
		existing, err := server.readAgentOverrides(ctx, userID, agent.ID, mode)
		if err != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "capabilities unavailable"})
			return
		}
		rules := withoutPatterns(existing, patterns)
		if err := server.writeAgentOverrides(ctx, userID, agent.ID, mode, rules); err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
			return
		}
		written = append(written, mode)
	}

	if err := server.store.SetAgentSuper(agent.ID, false); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}
	server.recordAudit(r, model.AuditEntry{
		ActorID:      userID,
		ActorRole:    auth.FromContext(ctx).Role,
		Action:       "agent.super.revoke",
		ResourceType: "agent",
		ResourceID:   agent.ID,
		IP:           clientIP(r),
		Detail:       map[string]any{"modes": written},
	})
	writeJSON(w, http.StatusOK, map[string]any{"agent_id": agent.ID, "status": "belt", "modes": written})
}

// superTarget resolves the agent the caller is promoting. Only the owner may do
// it, and the account's built-in agent is refused: genesis already holds the
// grant and cannot be demoted (协作设计 §4.4).
func (server *Server) superTarget(w http.ResponseWriter, r *http.Request) (*store.AgentRecord, string, bool) {
	identity := auth.FromContext(r.Context())
	userID := identity.UserID
	if userID == "" || userID == "anonymous" {
		http.Error(w, "authentication required", http.StatusUnauthorized)
		return nil, "", false
	}
	agent, err := server.store.GetAgent(r.PathValue("agentID"))
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "agent directory unavailable"})
		return nil, "", false
	}
	if agent == nil || agent.UserID != userID || agent.Status == "deleted" {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "agent not found"})
		return nil, "", false
	}
	if agent.Kind == store.GenesisKind {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "the built-in agent is already super"})
		return nil, "", false
	}
	return agent, userID, true
}

// readAgentOverrides returns only the agent's own override list. The response's
// "permissions" is the composed belt and must not be written back: doing so
// would copy the type's rules into the agent's document.
func (server *Server) readAgentOverrides(ctx context.Context, userID, agentID, typeID string) ([]permissionRule, error) {
	target := server.busURL() + "/api/v1/user/capabilities/agents/" + url.PathEscape(agentID) +
		"?user_id=" + url.QueryEscape(userID) + "&type_id=" + url.QueryEscape(typeID)
	result := server.proxy.doUpstream(ctx, http.MethodGet, target, "", nil)
	if result.err != nil {
		return nil, result.err
	}
	if result.status >= http.StatusMultipleChoices {
		return nil, fmt.Errorf("capabilities status %d", result.status)
	}
	var payload struct {
		AgentPermissions []permissionRule `json:"agent_permissions"`
	}
	if err := json.Unmarshal(result.body, &payload); err != nil {
		return nil, err
	}
	return payload.AgentPermissions, nil
}

func (server *Server) writeAgentOverrides(ctx context.Context, userID, agentID, typeID string, rules []permissionRule) error {
	body, err := json.Marshal(map[string]any{"type_id": typeID, "permissions": rules})
	if err != nil {
		return err
	}
	target := server.busURL() + "/api/v1/user/capabilities/agents/" + url.PathEscape(agentID) +
		"/permissions?user_id=" + url.QueryEscape(userID)
	result := server.proxy.doUpstream(ctx, http.MethodPut, target, "application/json", body)
	if result.err != nil {
		return result.err
	}
	if result.status >= http.StatusMultipleChoices {
		return fmt.Errorf("status %d: %s", result.status, strings.TrimSpace(string(result.body)))
	}
	return nil
}

// mergeRules adds or overrides the given patterns in place of the existing list.
func mergeRules(existing []permissionRule, add []map[string]string) []permissionRule {
	out := append([]permissionRule{}, existing...)
	for _, rule := range add {
		found := false
		for i := range out {
			if out[i].Pattern == rule["pattern"] {
				out[i].Action = rule["action"]
				found = true
				break
			}
		}
		if !found {
			out = append(out, permissionRule{Pattern: rule["pattern"], Action: rule["action"]})
		}
	}
	return out
}

// withoutPatterns drops the given patterns and keeps every other rule.
func withoutPatterns(existing []permissionRule, patterns []string) []permissionRule {
	drop := make(map[string]bool, len(patterns))
	for _, p := range patterns {
		drop[p] = true
	}
	out := make([]permissionRule, 0, len(existing))
	for _, rule := range existing {
		if !drop[rule.Pattern] {
			out = append(out, rule)
		}
	}
	return out
}
