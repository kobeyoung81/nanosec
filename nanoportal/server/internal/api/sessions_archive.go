package api

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/kobeyoung81/nanosec/nanoportal/server/internal/store"
)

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
