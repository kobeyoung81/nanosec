package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/kobeyoung81/nanosec/nanoportal/server/internal/store"
)

// genesisManagedKeys are the four keys the channel feature introduces. The
// effective value is what a caller can act on: the catalog default, then every
// matching rule in order with the last one winning.
var channelPermissionKeys = []string{"agent_list", "agent_manage", "agent_message", "group_message"}

// permissionRule mirrors the wire shape of one rule (pattern, action).
type permissionRule struct {
	Pattern string `json:"pattern"`
	Action  string `json:"action"`
}

// effectiveAction applies last-match-wins over the rules; an empty pattern list
// leaves the catalog default in place.
func effectiveAction(catalogDefault string, rules []permissionRule, key string) string {
	action := catalogDefault
	if action == "" {
		action = "ask"
	}
	for _, rule := range rules {
		if rule.Pattern == key || rule.Pattern == "*" {
			if rule.Action != "" {
				action = rule.Action
			}
		}
	}
	return action
}

// internalEffectivePermissions answers the four keys' effective values for one
// agent and mode.
//
// The inputs are the two places that already own them: the catalog default comes
// from admin, the rule list from the bus's capability read (type baseline plus
// the agent's override). This endpoint only evaluates the last match.
func (server *Server) internalEffectivePermissions(w http.ResponseWriter, r *http.Request) {
	userID := strings.TrimSpace(r.URL.Query().Get("user_id"))
	if userID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "user_id is required"})
		return
	}
	agentID := r.PathValue("agentID")
	agent, err := server.store.GetAgent(agentID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}
	if agent == nil || agent.UserID != userID {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "agent not found"})
		return
	}
	typeID := strings.TrimSpace(r.URL.Query().Get("type_id"))
	if typeID == "" {
		typeID = agent.TypeID
	}
	if typeID == "" {
		typeID = defaultAgentTypeID
	}

	defaults, err := server.catalogDefaults(r)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "catalogue unavailable"})
		return
	}
	rules, err := server.capabilityRules(r, userID, agentID, typeID)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "capabilities unavailable"})
		return
	}

	out := make(map[string]string, len(channelPermissionKeys))
	for _, key := range channelPermissionKeys {
		out[key] = effectiveAction(defaults[key], rules, key)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"agent_id": agentID, "type_id": typeID, "effective": out,
	})
}

// agentEffectivePermissions answers the four keys for the agent's own mode. It is
// the same composition the internal endpoint performs, called from the detail
// view so a client can show "ask" vs "allow" without a second request.
func (server *Server) agentEffectivePermissions(r *http.Request, agent *store.AgentRecord) (map[string]string, error) {
	typeID := strings.TrimSpace(agent.TypeID)
	if typeID == "" {
		typeID = defaultAgentTypeID
	}
	defaults, err := server.catalogDefaults(r)
	if err != nil {
		return nil, err
	}
	rules, err := server.capabilityRules(r, agent.UserID, agent.ID, typeID)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(channelPermissionKeys))
	for _, key := range channelPermissionKeys {
		out[key] = effectiveAction(defaults[key], rules, key)
	}
	return out, nil
}

// catalogDefaults reads the key catalog's default action per key.
func (server *Server) catalogDefaults(r *http.Request) (map[string]string, error) {
	result := server.proxy.doUpstream(r.Context(), http.MethodGet, server.adminURL()+"/api/v1/permission-keys", "", nil)
	if result.err != nil {
		return nil, result.err
	}
	if result.status >= http.StatusMultipleChoices {
		return nil, fmt.Errorf("catalogue status %d", result.status)
	}
	var keys []struct {
		ID            string `json:"id"`
		DefaultAction string `json:"default_action"`
	}
	// admin answers {"keys": [...]}; the internal endpoint this replaces used to
	// answer a bare array. Accept both rather than make every caller care.
	if err := json.Unmarshal(result.body, &keys); err != nil {
		var wrapped struct {
			Keys []struct {
				ID            string `json:"id"`
				DefaultAction string `json:"default_action"`
			} `json:"keys"`
		}
		if err := json.Unmarshal(result.body, &wrapped); err != nil {
			return nil, err
		}
		keys = wrapped.Keys
	}
	out := make(map[string]string, len(keys))
	for _, key := range keys {
		out[key.ID] = key.DefaultAction
	}
	return out, nil
}

// capabilityRules reads the composed rule list for one agent and mode.
func (server *Server) capabilityRules(r *http.Request, userID, agentID, typeID string) ([]permissionRule, error) {
	target := server.busURL() + "/api/v1/user/capabilities/agents/" + url.PathEscape(agentID) +
		"?user_id=" + url.QueryEscape(userID) + "&type_id=" + url.QueryEscape(typeID)
	result := server.proxy.doUpstream(r.Context(), http.MethodGet, target, "", nil)
	if result.err != nil {
		return nil, result.err
	}
	if result.status >= http.StatusMultipleChoices {
		return nil, fmt.Errorf("capabilities status %d", result.status)
	}
	var payload struct {
		Permissions      []permissionRule `json:"permissions"`
		AgentPermissions []permissionRule `json:"agent_permissions"`
	}
	if err := json.Unmarshal(result.body, &payload); err != nil {
		return nil, err
	}
	return append(payload.Permissions, payload.AgentPermissions...), nil
}
