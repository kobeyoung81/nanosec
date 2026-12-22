// Package bus posts inbound messages to the bus.
//
// The scheduler's only outbound call is this one: a scheduled run is a normal
// inbound message, so the bus, the agent and the conversation all keep working
// the way they already do. The workspace never talks to an agent directly.
package bus

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/kobeyoung81/nanosec/nanoprotocol"
)

// Client posts to the bus's REST surface with the platform's internal token.
type Client struct {
	baseURL string
	token   string
	http    *http.Client
}

// New builds a client. An empty base URL disables it (every call fails loudly
// rather than silently dropping a round).
func New(baseURL, token string) *Client {
	return &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		token:   token,
		http:    &http.Client{Timeout: 10 * time.Second},
	}
}

// PostInbound enqueues one message for an agent. The bus answers 202.
func (c *Client) PostInbound(ctx context.Context, msg nanoprotocol.InboundMessage) error {
	if c.baseURL == "" {
		return fmt.Errorf("bus url is not configured")
	}
	if msg.Timestamp.IsZero() {
		msg.Timestamp = time.Now().UTC()
	}
	body, err := json.Marshal(msg)
	if err != nil {
		return fmt.Errorf("encode inbound: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/v1/inbound", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("post inbound: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusAccepted {
		return fmt.Errorf("post inbound: bus answered %d", resp.StatusCode)
	}
	return nil
}

// EffectiveBuiltinTools reads one agent's resolved built-in tool capabilities
// from the bus (C-34: resolved without a type_id, i.e. against the agent's
// default mode type — the same view the capability page shows). A read that
// fails is an error, never "assume allowed".
func (c *Client) EffectiveBuiltinTools(ctx context.Context, userID, agentID string) (map[string]bool, error) {
	if c.baseURL == "" {
		return nil, fmt.Errorf("bus url is not configured")
	}
	endpoint := c.baseURL + "/api/v1/user/capabilities/agents/" + url.PathEscape(agentID) + "?user_id=" + url.QueryEscape(userID)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("read agent capabilities: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("bus answered %d for the agent capabilities", resp.StatusCode)
	}
	var payload struct {
		BuiltinTools []struct {
			ID        string `json:"id"`
			Effective bool   `json:"effective"`
		} `json:"builtin_tools"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, fmt.Errorf("decode agent capabilities: %w", err)
	}
	out := make(map[string]bool, len(payload.BuiltinTools))
	for _, t := range payload.BuiltinTools {
		out[t.ID] = t.Effective
	}
	return out, nil
}
