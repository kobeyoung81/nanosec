package server

import (
	"context"
	"log/slog"
)

// forwardConvProcess sends one thinking/tool row to the conversation domain.
// Failure is logged: the agent's own session still holds the turn.
//
// The domain owns the ledger now, so this is the only conversation write left on
// this side: an inbound message carries a turn in, and its process rows go out
// to the topic's private thread. A bu task has no topic; its rows land on the
// task's own thread, which is why the user id travels with them.
func (s *Server) forwardConvProcess(ctx context.Context, sessionID, userID, agentID, kind, content string) {
	if s.workspace == nil || !s.workspace.Enabled() {
		return
	}
	switch kind {
	case "thought", "tool_use", "tool_result":
	default:
		return
	}
	if err := s.workspace.Process(ctx, sessionID, userID, agentID, kind, content); err != nil {
		slog.Warn("forward conv process row", "session", sessionID, "kind", kind, "error", err)
	}
}
