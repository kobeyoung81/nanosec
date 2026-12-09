package service

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"
)

// SetPortal gives the service the portal's internal address, which is where the
// account's agents live. Without it the deterministic ids are all we have.
func (s *Service) SetPortal(url, token string) {
	s.PortalURL = strings.TrimRight(url, "/")
	s.InternalToken = token
}

// AgentInfo is the one fact a pickup needs: which agent stands in the seat.
type AgentInfo struct {
	ID          string `json:"id"`
	UserID      string `json:"user_id"`
	DisplayName string `json:"display_name"`
	Kind        string `json:"kind"`
	TypeID      string `json:"type_id"`
}

// DefaultAgent resolves the agent a template should bind when the caller did not
// name one. The account's genesis agent wins, then the two deterministic ids the
// platform has used, then the first agent the portal lists.
func (s *Service) DefaultAgent(ctx context.Context, userID string) (string, error) {
	agents, err := s.listAgents(ctx, userID)
	if err == nil {
		for _, a := range agents {
			if a.Kind == "genesis" && a.ID != "" {
				return a.ID, nil
			}
		}
		for _, want := range []string{userID + "-nanosec", userID + "-default"} {
			for _, a := range agents {
				if a.ID == want {
					return a.ID, nil
				}
			}
		}
		if len(agents) > 0 && agents[0].ID != "" {
			return agents[0].ID, nil
		}
	}
	// The portal may be unreachable from a test process. The genesis id is a
	// convention the platform guarantees, so falling back to it is honest: the
	// install still binds an agent, and a missing one shows up as a failed
	// dispatch rather than a silent one.
	if userID != "" {
		return userID + "-nanosec", nil
	}
	return "", fmt.Errorf("%w: no agent for this account", ErrAgentRequired)
}

func (s *Service) listAgents(ctx context.Context, userID string) ([]AgentInfo, error) {
	if s.PortalURL == "" || userID == "" {
		return nil, fmt.Errorf("portal is not configured")
	}
	cctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, http.MethodGet,
		s.PortalURL+"/internal/v1/agents?user_id="+userID, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+s.InternalToken)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("portal answered %d", res.StatusCode)
	}
	var body struct {
		Agents []AgentInfo `json:"agents"`
	}
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		return nil, err
	}
	return body.Agents, nil
}

// OrgOfAgent answers "whose account does this agent act for". The MCP surface is
// called by an agent that carries no tenant header, so the server resolves the
// owner through the portal — never from a tool argument (a caller could name
// anyone).
func (s *Service) OrgOfAgent(ctx context.Context, agentID string) (string, error) {
	if agentID == "" {
		return "", fmt.Errorf("%w: no agent", ErrForbidden)
	}
	if s.PortalURL != "" {
		cctx, cancel := context.WithTimeout(ctx, 4*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(cctx, http.MethodGet,
			s.PortalURL+"/internal/v1/agents/"+agentID, nil)
		if err == nil {
			req.Header.Set("Authorization", "Bearer "+s.InternalToken)
			if res, derr := http.DefaultClient.Do(req); derr == nil {
				defer res.Body.Close()
				if res.StatusCode == http.StatusOK {
					// The portal answers {"agent": {...}} — one object, wrapped.
					// Decoding the body flat is how every agent without a
					// deterministic id (-nanosec / -default) lost its tenant and
					// every MCP call it made came back not_found.
					var body struct {
						Agent AgentInfo `json:"agent"`
					}
					if json.NewDecoder(res.Body).Decode(&body) == nil && body.Agent.UserID != "" {
						return "u:" + body.Agent.UserID, nil
					}
					slog.Warn("portal agent answer has no user_id", "agent", agentID)
				} else {
					slog.Warn("portal agent lookup failed", "agent", agentID, "status", res.StatusCode)
				}
			}
		}
	}
	// The genesis id carries the owner: <user_id>-nanosec.
	if strings.HasSuffix(agentID, "-nanosec") {
		return "u:" + strings.TrimSuffix(agentID, "-nanosec"), nil
	}
	if strings.HasSuffix(agentID, "-default") {
		return "u:" + strings.TrimSuffix(agentID, "-default"), nil
	}
	return "", fmt.Errorf("%w: cannot resolve the owner of %s", ErrForbidden, agentID)
}
