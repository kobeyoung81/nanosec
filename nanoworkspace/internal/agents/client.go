// Package agents asks the portal who owns an agent.
//
// The workspace serves file and git requests by agent id, and the portal owns
// the agent rows. Rather than reading another module's collection, the question
// is one internal HTTP call — the same shape every other cross-module lookup in
// this platform uses.
package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Client calls the portal's internal agent endpoint.
type Client struct {
	baseURL string
	token   string
	http    *http.Client
}

// New returns a client. An empty base URL leaves it disabled and every call
// fails loudly.
func New(baseURL, token string) *Client {
	return &Client{
		baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		token:   token,
		http:    &http.Client{Timeout: 10 * time.Second},
	}
}

// Enabled reports whether a portal URL was configured.
func (c *Client) Enabled() bool { return c != nil && c.baseURL != "" }

// Owner returns the user id an agent belongs to. found=false means the portal
// does not know that id (a deleted agent or a stale tab).
func (c *Client) Owner(ctx context.Context, agentID string) (owner string, found bool, err error) {
	if !c.Enabled() {
		return "", false, fmt.Errorf("the portal is not configured")
	}
	endpoint := c.baseURL + "/internal/v1/agents/" + url.PathEscape(agentID)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", false, err
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return "", false, fmt.Errorf("ask portal for the agent: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusNotFound {
		return "", false, nil
	}
	if resp.StatusCode != http.StatusOK {
		return "", false, fmt.Errorf("portal answered %d for the agent", resp.StatusCode)
	}
	var payload struct {
		Agent struct {
			ID     string `json:"id"`
			UserID string `json:"user_id"`
		} `json:"agent"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return "", false, fmt.Errorf("decode portal agent: %w", err)
	}
	if payload.Agent.UserID == "" {
		return "", false, fmt.Errorf("portal returned an agent without an owner")
	}
	return payload.Agent.UserID, true, nil
}

// Names resolves display names for a set of agent ids through the portal's
// profile endpoint. The conversation domain snapshots names at write time, so
// this is only called on the write path — reads never join another module.
func (c *Client) Names(ctx context.Context, ids []string) (map[string]string, error) {
	if !c.Enabled() || len(ids) == 0 {
		return map[string]string{}, nil
	}
	endpoint := c.baseURL + "/internal/v1/profiles?ids=" + url.QueryEscape(strings.Join(ids, ","))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("ask portal for agent names: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("portal profiles: %d", resp.StatusCode)
	}
	var out struct {
		Profiles map[string]string `json:"profiles"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("decode profiles: %w", err)
	}
	names := make(map[string]string, len(out.Profiles))
	for id, name := range out.Profiles {
		if name != "" {
			names[id] = name
		}
	}
	return names, nil
}

// ScheduledTaskMode returns the mode a scheduled task runs in for one agent
// when the task itself follows the agent's setting (C-08): the agent's own
// scheduled_task_mode, then the platform default, then build.
func (c *Client) ScheduledTaskMode(ctx context.Context, agentID string) (string, error) {
	if !c.Enabled() {
		return "", fmt.Errorf("the portal is not configured")
	}
	endpoint := c.baseURL + "/internal/v1/agents/" + url.PathEscape(agentID) + "/scheduled-task-mode"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", err
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("ask portal for the scheduled task mode: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("portal answered %d for the scheduled task mode", resp.StatusCode)
	}
	var payload struct {
		Mode string `json:"mode"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return "", fmt.Errorf("decode scheduled task mode: %w", err)
	}
	if payload.Mode != "build" && payload.Mode != "plan" {
		return "", fmt.Errorf("portal returned an unusable mode %q", payload.Mode)
	}
	return payload.Mode, nil
}

// CronAgentRef is one row of the migration enumeration: an agent id and its
// owning account (C-18).
type CronAgentRef struct {
	ID     string `json:"id"`
	UserID string `json:"user_id"`
}

// CronImportAgents walks the portal's cursor-paginated agent enumeration: one
// page per call, id ascending, deleted agents excluded. next_cursor is empty on
// the last page.
func (c *Client) CronImportAgents(ctx context.Context, cursor string, limit int) ([]CronAgentRef, string, error) {
	if !c.Enabled() {
		return nil, "", fmt.Errorf("the portal is not configured")
	}
	q := url.Values{}
	q.Set("limit", fmt.Sprintf("%d", limit))
	if cursor != "" {
		q.Set("cursor", cursor)
	}
	endpoint := c.baseURL + "/internal/v1/cron/agents?" + q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, "", err
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("ask portal for the cron import agents: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("portal answered %d for the cron import enumeration", resp.StatusCode)
	}
	var payload struct {
		Agents     []CronAgentRef `json:"agents"`
		NextCursor string         `json:"next_cursor"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, "", fmt.Errorf("decode cron import agents: %w", err)
	}
	return payload.Agents, payload.NextCursor, nil
}
