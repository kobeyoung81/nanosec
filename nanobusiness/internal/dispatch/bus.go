// Package dispatch posts one inbound message per task to the agent that owns the
// seat. It is deliberately tiny: the bus already has the queue, the push and the
// retry, so the engine only needs a correctly shaped POST.
package dispatch

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Message is the subset of nanoprotocol.InboundMessage the dispatch needs.
type Message struct {
	UserID    string         `json:"user_id"`
	AgentID   string         `json:"agent_id"`
	SessionID string         `json:"session_id"`
	Channel   string         `json:"channel"`
	ChatID    string         `json:"chat_id"`
	SenderID  string         `json:"sender_id,omitempty"`
	MessageID string         `json:"message_id,omitempty"`
	Content   string         `json:"content"`
	Metadata  map[string]any `json:"metadata,omitempty"`
	Timestamp time.Time      `json:"timestamp"`
}

// Poster is the bus client.
type Poster struct {
	URL   string
	Token string
	HTTP  *http.Client
}

// New builds a poster; an empty URL yields nil so callers can disable dispatch.
func New(url, token string) *Poster {
	if strings.TrimSpace(url) == "" {
		return nil
	}
	return &Poster{URL: strings.TrimRight(url, "/"), Token: token, HTTP: &http.Client{Timeout: 5 * time.Second}}
}

// PostInbound puts one message on the agent's queue.
func (p *Poster) PostInbound(ctx context.Context, m Message) error {
	if p == nil {
		return fmt.Errorf("dispatch is not configured")
	}
	if m.Timestamp.IsZero() {
		m.Timestamp = time.Now().UTC()
	}
	body, err := json.Marshal(m)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.URL+"/api/v1/inbound", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if p.Token != "" {
		req.Header.Set("Authorization", "Bearer "+p.Token)
	}
	res, err := p.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		snippet, _ := io.ReadAll(io.LimitReader(res.Body, 200))
		return fmt.Errorf("bus answered %d: %s", res.StatusCode, strings.TrimSpace(string(snippet)))
	}
	return nil
}
