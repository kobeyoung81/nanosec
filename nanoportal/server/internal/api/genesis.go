package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"time"
)

// genesisRules are what the account's built-in agent may do from its first turn.
//
// They are per-(agent, mode) overrides rather than a wider type, because the
// ability to manage the account is a grant, not a kind of agent (协作设计 §4.3).
// agent_list is deliberately absent: it is already `allow` in the catalog, and a
// rule that repeats the default would only look like a decision.
var genesisRules = []map[string]string{
	{"pattern": "agent_manage", "action": "allow"},
	{"pattern": "agent_message", "action": "allow"},
	{"pattern": "group_message", "action": "allow"},
}

// genesisModes are the two session modes the built-in agent may switch between;
// each keeps its own rule set, so both have to be written.
var genesisModes = []string{"build", "plan"}

// ensureGenesis creates the account's built-in agent and, when this call is the
// one that created it, writes its starting permissions.
//
// A permission write that fails is not allowed to fail the caller: the agent
// exists and works with the type's belt. What must not happen is a half-written
// set — an agent holding one of the three would behave in a way nobody chose.
func (server *Server) ensureGenesis(userID string) (string, bool, error) {
	agentID, created, err := server.store.EnsureGenesisAgent(userID)
	if err != nil || !created {
		return agentID, created, err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := server.writeGenesisPermissions(ctx, userID, agentID); err != nil {
		slog.Warn("grant the genesis agent's permissions", "user_id", userID, "error", err)
		if clearErr := server.writeGenesisPermissions(ctx, userID, agentID, true); clearErr != nil {
			slog.Warn("roll the genesis agent's permissions back", "user_id", userID, "error", clearErr)
		}
	}
	return agentID, true, nil
}

// writeGenesisPermissions PUTs the rule set for both modes (or an empty set,
// which is the rollback: "no overrides" is what every reader falls back to).
func (server *Server) writeGenesisPermissions(ctx context.Context, userID, agentID string, rollback ...bool) error {
	rules := genesisRules
	if len(rollback) > 0 && rollback[0] {
		rules = []map[string]string{}
	}
	for _, mode := range genesisModes {
		body, err := json.Marshal(map[string]any{"type_id": mode, "permissions": rules})
		if err != nil {
			return err
		}
		target := server.busURL() + "/api/v1/user/capabilities/agents/" + url.PathEscape(agentID) +
			"/permissions?user_id=" + url.QueryEscape(userID)
		result := server.proxy.doUpstream(ctx, http.MethodPut, target, "application/json", body)
		if result.err != nil {
			return fmt.Errorf("%s: %w", mode, result.err)
		}
		if result.status >= http.StatusMultipleChoices {
			return fmt.Errorf("%s: status %d: %s", mode, result.status, string(result.body))
		}
	}
	return nil
}
