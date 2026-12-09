// Package workspaceclient calls nanoworkspace's internal conversation API.
//
// The conversation domain moved there in 2026-12: the bus keeps the pipe
// (inbound queue, agent socket, outbound stream) and forwards an agent's turn to
// the module that owns the ledger. Two calls, both fire-and-forget from the
// bus's point of view: a failed forward is logged, not retried, because the
// agent's own session already holds the answer.
package workspaceclient

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// Client is a minimal HTTP client for the workspace's internal endpoints.
type Client struct {
	baseURL string
	token   string
	http    *http.Client
}

// New returns a client. An empty base URL leaves it disabled.
func New(baseURL, token string) *Client {
	return &Client{
		baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		token:   token,
		http:    &http.Client{Timeout: 10 * time.Second},
	}
}

// Enabled reports whether a workspace URL was configured.
func (c *Client) Enabled() bool { return c != nil && c.baseURL != "" }

// Process forwards one thinking/tool row into the agent's private thread. A
// business-unit session has no channel, so it carries the owner the task was
// dispatched for; the workspace hangs its rows on a task thread instead.
func (c *Client) Process(ctx context.Context, sessionID, userID, agentID, kind, content string) error {
	body := map[string]any{
		"session_id": sessionID, "agent_id": agentID, "kind": kind, "content": content,
	}
	if userID != "" {
		body["user_id"] = userID
	}
	return c.post(ctx, "/internal/v1/conv/process", body)
}

// Complete forwards the end of a turn: the answer, silence or an error.
func (c *Client) Complete(ctx context.Context, body map[string]any) error {
	return c.post(ctx, "/internal/v1/conv/complete", body)
}

// CompleteTask is the same for a business-unit task, whose answer belongs to a
// task thread rather than a topic.
func (c *Client) CompleteTask(ctx context.Context, body map[string]any) error {
	return c.post(ctx, "/internal/v1/conv/task-complete", body)
}

func (c *Client) post(ctx context.Context, path string, body any) error {
	if !c.Enabled() {
		return fmt.Errorf("the workspace is not configured")
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+path, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("post %s: %w", path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 400 {
		return fmt.Errorf("post %s: %d", path, resp.StatusCode)
	}
	return nil
}
