// Package agentadmin is the runtime's client for the management surface an agent
// uses on its own account (协作设计 §5.2–§5.4).
//
// The routes live on the portal — the rows are its — and are guarded by the
// platform's internal token plus the X-Nanowork-Agent-ID header. A message to
// another agent goes through the workspace, which owns the conversation domain:
// the private channel, its topic and the delivery.
package agentadmin

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Agent is one row as the portal answers it.
type Agent struct {
	ID          string `json:"id"`
	DisplayName string `json:"display_name"`
	TypeID      string `json:"type_id"`
	Status      string `json:"status"`
	Kind        string `json:"kind,omitempty"`
	Super       bool   `json:"super,omitempty"`
}

// CreateInput and UpdateInput are the writable fields; nil means "leave alone"
// for the update.
type CreateInput struct {
	DisplayName string `json:"display_name"`
	TypeID      string `json:"type_id,omitempty"`
	GroupID     string `json:"group_id,omitempty"`
	Description string `json:"description,omitempty"`
}

type UpdateInput struct {
	DisplayName *string `json:"display_name,omitempty"`
	Description *string `json:"description,omitempty"`
	GroupID     *string `json:"group_id,omitempty"`
}

// Client calls the portal's agent-caller routes and the workspace's conversation
// domain.
type Client struct {
	portalURL    string
	workspaceURL string
	token        string
	agentID      string
	http         *http.Client
}

func New(portalURL, workspaceURL, token, agentID string) *Client {
	return &Client{
		portalURL:    strings.TrimRight(portalURL, "/"),
		workspaceURL: strings.TrimRight(workspaceURL, "/"),
		token:        token,
		agentID:      agentID,
		http:         &http.Client{Timeout: 20 * time.Second},
	}
}

// Enabled reports whether the client has somewhere to call.
func (c *Client) Enabled() bool { return c != nil && c.portalURL != "" && c.agentID != "" }

func (c *Client) do(ctx context.Context, base, method, path string, body any, out any) error {
	if !c.Enabled() {
		return fmt.Errorf("the agent management surface is not configured")
	}
	var reader io.Reader
	if body != nil {
		payload, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, base+path, reader)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	req.Header.Set("X-Nanowork-Agent-ID", c.agentID)

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("%s %s: %w", method, path, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode >= http.StatusBadRequest {
		var payload struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(raw, &payload)
		message := payload.Error
		if message == "" {
			message = strings.TrimSpace(string(raw))
		}
		return fmt.Errorf("%s %s: %d %s", method, path, resp.StatusCode, message)
	}
	if out != nil && len(raw) > 0 {
		return json.Unmarshal(raw, out)
	}
	return nil
}

// List answers the caller's account.
func (c *Client) List(ctx context.Context) ([]Agent, error) {
	var out []Agent
	if err := c.do(ctx, c.portalURL, http.MethodGet, "/internal/v1/agent-callers/agents", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// Get answers one agent of the account.
func (c *Client) Get(ctx context.Context, id string) (*Agent, error) {
	var out Agent
	if err := c.do(ctx, c.portalURL, http.MethodGet,
		"/internal/v1/agent-callers/agents/"+url.PathEscape(id), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Create adds an agent to the caller's account and answers its id.
func (c *Client) Create(ctx context.Context, in CreateInput) (string, error) {
	var out struct {
		ID string `json:"id"`
	}
	if err := c.do(ctx, c.portalURL, http.MethodPost, "/internal/v1/agent-callers/agents", in, &out); err != nil {
		return "", err
	}
	return out.ID, nil
}

// Update changes an agent's writable fields.
func (c *Client) Update(ctx context.Context, id string, in UpdateInput) error {
	return c.do(ctx, c.portalURL, http.MethodPut,
		"/internal/v1/agent-callers/agents/"+url.PathEscape(id), in, nil)
}

// Delete tombstones an agent of the account.
func (c *Client) Delete(ctx context.Context, id string) error {
	return c.do(ctx, c.portalURL, http.MethodDelete,
		"/internal/v1/agent-callers/agents/"+url.PathEscape(id), nil, nil)
}

// SendMessage posts one message to another agent of the same account. The
// workspace owns the conversation domain, so it opens (or reuses) the pair's
// private channel and its topic, and delivers the message to the target.
func (c *Client) SendMessage(ctx context.Context, ownerID, to, content string) (string, error) {
	if !c.Enabled() || c.workspaceURL == "" {
		return "", fmt.Errorf("the message surface is not configured")
	}
	var out struct {
		TopicID string `json:"topic_id"`
	}
	body := map[string]string{
		"owner_id":      ownerID,
		"from_agent_id": c.agentID,
		"to_agent_id":   to,
		"content":       content,
	}
	if err := c.do(ctx, c.workspaceURL, http.MethodPost, "/internal/v1/conv/direct-messages", body, &out); err != nil {
		return "", err
	}
	if out.TopicID == "" {
		return "", fmt.Errorf("the workspace answered without a topic id")
	}
	return out.TopicID, nil
}
