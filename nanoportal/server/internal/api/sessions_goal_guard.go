package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/kobeyoung81/nanosec/nanoportal/server/internal/store"
)

// The two questions a session archive asks before it removes a conversation.
//
// A conversation can own a long-running goal. That goal lives in the workspace
// module and is dispatched into the conversation's session: deleting the row
// while the goal runs would not stop it — the scheduler would keep posting
// rounds and the agent would recreate the very session the reader removed. So
// "delete" refuses while an unfinished goal is bound to the conversation, and
// only then archives and stops whatever turn is still running.

// goalActiveCode is the machine-readable refusal. The web client localizes on
// the code, never on the English sentence.
const goalActiveCode = "goal_active"

// unfinishedGoalStatuses returns the statuses of the conversation's goals that
// have not reached a terminal state.
func (server *Server) unfinishedGoalStatuses(ctx context.Context, rec *store.SessionRecord) ([]string, error) {
	if rec == nil {
		return nil, nil
	}
	base := strings.TrimRight(server.backends.WorkspaceURL, "/")
	if base == "" || rec.ChatID == "" || rec.AccountID == "" {
		return nil, nil
	}
	target := fmt.Sprintf("%s/api/v1/workspace/goals/by-session?session_key=%s&user_id=%s",
		base, url.QueryEscape(rec.ChatID), url.QueryEscape(rec.AccountID))
	reqCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	resp, err := server.proxy.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("workspace answered %s: %s", resp.Status, strings.TrimSpace(string(raw)))
	}
	var payload struct {
		Goals []struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		} `json:"goals"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(payload.Goals))
	for _, g := range payload.Goals {
		out = append(out, g.Status)
	}
	return out, nil
}

// postSessionStop tells the agent to abort the conversation's in-flight turn.
//
// It is the same `/stop` the composer's red button sends; the portal needs its
// own copy because deleting a conversation is a server-side action with no open
// socket. Best effort: a bus that cannot be reached only means the turn runs to
// its own end.
func (server *Server) postSessionStop(ctx context.Context, rec *store.SessionRecord) {
	if rec == nil || rec.ID == "" || rec.AccountID == "" {
		return
	}
	body, err := json.Marshal(map[string]any{
		"user_id":    rec.AccountID,
		"agent_id":   rec.AgentID,
		"session_id": rec.ID,
		"channel":    rec.Channel,
		"chat_id":    rec.ChatID,
		"sender_id":  "system",
		"content":    "/stop",
		"timestamp":  time.Now().UTC().Format(time.RFC3339Nano),
	})
	if err != nil {
		return
	}
	reqCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	target := server.busURL() + "/api/v1/inbound"
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := server.proxy.http.Do(req)
	if err != nil {
		slog.Warn("session archive: /stop not delivered", "session_id", rec.ID, "error", err)
		return
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= http.StatusBadRequest {
		slog.Warn("session archive: /stop refused", "session_id", rec.ID, "status", resp.Status)
	}
}
