package engine

import (
	"context"
	"log/slog"
	"time"

	"github.com/kobeyoung81/nanosec/nanoprotocol"
	"github.com/kobeyoung81/nanosec/nanoworkspace/internal/goal"
	"github.com/kobeyoung81/nanosec/nanoworkspace/internal/store"
)

// CancelGrace is how long a goal may stay in cancelling before the host finishes
// the stop by itself. The agent is asked first (the round in flight sees the
// stop), but a container that died mid-round never answers.
const CancelGrace = 60 * time.Second

// Sweep finishes stops nobody acknowledged.
func (e *Engine) Sweep(ctx context.Context) error {
	now := e.Now().UTC()
	overdue, err := e.Store.OverdueCancellations(ctx, now.Add(-CancelGrace), 100)
	if err != nil {
		return err
	}
	for _, g := range overdue {
		// A cancellation the agent never acknowledged is usually a turn that is
		// still running (its /stop was lost, or it was already queued behind
		// another turn). Ask again before the state change: the stop that
		// arrived with the cancel is the only other one, and the sweeper is the
		// last chance to reach a live turn.
		e.stopGoalSession(ctx, g)
		summary := &store.Round{N: g.Round, Verdict: "interrupted", At: now}
		out := store.Outcome{
			From:          []goal.Status{goal.Cancelling},
			ExpectRound:   -1,
			Status:        goal.Cancelled,
			StatusReason:  "已停止（60 秒内未收到应答，由平台收尾）",
			ClearSchedule: true,
			Summary:       summary,
		}
		if err := e.Store.ApplyOutcome(ctx, g.UserID, g.ID, out, now); err != nil {
			slog.Warn("sweep cancellation failed", "goal", g.ID, "error", err)
			continue
		}
		slog.Info("goal cancelled by sweeper", "goal", g.ID)
	}
	return nil
}

// stopGoalSession posts the /stop the agent's poll loop turns into a cancelled
// turn. Best effort: a bus that cannot be reached only means the state change
// (the caller's next line) is what finishes the cancellation.
func (e *Engine) stopGoalSession(ctx context.Context, g *store.Goal) {
	if e.Bus == nil || g == nil {
		return
	}
	sessionID := goal.DispatchSessionID(g.SessionKey, g.Channel)
	if sessionID == "" {
		return
	}
	err := e.Bus.PostInbound(ctx, nanoprotocol.InboundMessage{
		UserID:    g.UserID,
		AgentID:   g.AgentID,
		SessionID: sessionID,
		Channel:   g.Channel,
		ChatID:    g.ChatID,
		SenderID:  "goal",
		Content:   "/stop",
		Timestamp: e.Now().UTC(),
	})
	if err != nil {
		slog.Warn("sweep: /stop not delivered", "goal", g.ID, "session", sessionID, "error", err)
	}
}
