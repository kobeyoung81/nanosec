package agent

import (
	"context"
	"encoding/json"
	"log/slog"

	"github.com/kobeyoung81/nanosec/nanoagent/internal/session"
	"github.com/kobeyoung81/nanosec/nanoprotocol"
)

// RecoverQueuedMessages is the startup recovery: sessions that still hold
// messages behind a pending question (the old process died before answering it)
// have the prompt marker and the queue cleared and saved FIRST, then each queued
// message is replayed. Clearing before scheduling is what makes a second
// restart a no-op and guarantees each message is delivered once.
func (a *Agent) RecoverQueuedMessages(ctx context.Context) error {
	if a == nil || a.sessions == nil {
		return nil
	}
	queued, err := a.sessions.QueuedSessions()
	if err != nil {
		return err
	}
	for _, q := range queued {
		a.recoverQueuedSession(ctx, q)
	}
	return nil
}

// recoverQueuedSession claims one session's queue through the same locked entry
// reconcile uses. A snapshot that another path already consumed returns empty
// and is dropped; the disk copy is never used as a fallback.
func (a *Agent) recoverQueuedSession(ctx context.Context, q session.QueuedSession) {
	sess := a.sessions.GetOrCreate(q.SessionID)
	msgs := a.takeQueuedMessages(sess)
	if len(msgs) == 0 {
		return
	}
	slog.Info("recovering queued messages after restart", "session", q.SessionID, "queued", len(msgs))
	a.scheduleQueuedMessages(ctx, msgs)
}

// takeQueuedMessages clears `_pending_question` and `_question_queue` on the
// session, saves it, and returns the decoded messages. A session with neither
// is left untouched. Reading and clearing share queueMu so startup recovery and
// reconcile cannot both take the same queue.
func (a *Agent) takeQueuedMessages(sess *session.Session) []nanoprotocol.InboundMessage {
	if sess == nil {
		return nil
	}
	a.queueMu.Lock()
	defer a.queueMu.Unlock()
	raw := sess.GetMeta(questionQueueMetaKey)
	pending := sess.GetMeta(pendingQuestionMetaKey)
	if raw == "" && pending == "" {
		return nil
	}
	var msgs []nanoprotocol.InboundMessage
	if raw != "" {
		_ = json.Unmarshal([]byte(raw), &msgs)
	}
	if pending != "" {
		sess.SetMeta(pendingQuestionMetaKey, "")
	}
	if raw != "" {
		sess.SetMeta(questionQueueMetaKey, "")
	}
	if err := a.sessions.Save(sess); err != nil {
		slog.Warn("recover queued: save failed", "session", sess.ID, "error", err)
	}
	return msgs
}

func (a *Agent) scheduleQueuedMessages(ctx context.Context, msgs []nanoprotocol.InboundMessage) {
	for i := range msgs {
		m := msgs[i]
		go a.processMessageSerialized(ctx, &m)
	}
}
