package agent

// Reconciling prompts that outlived their process.
//
// A blocking prompt has two halves. The waiter — the thing an answer resolves —
// lives in this process (question.Broker). The marker that renders the card
// lives in session metadata, which is durable. A container rebuilt while a
// prompt was on screen therefore leaves the durable half behind and loses the
// other: the card stays on screen, every answer arrives at a waiter that no
// longer exists, and because the marker is never cleared the card comes back
// after each attempt.
//
// The first time this process touches a session, a marker with no waiter is
// stale by definition — this process never issued it. Clearing it there is what
// turns a permanent stuck card into a one-line "the question expired" and lets
// the conversation move on.

import (
	"encoding/json"
	"log/slog"
	"strings"

	"github.com/kobeyoung81/nanosec/nanoprotocol"
	"github.com/kobeyoung81/nanosec/nanoagent/internal/session"
)

const (
	pendingQuestionMetaKey = "_pending_question"
	pendingApprovalMetaKey = "_pending_approval"
	questionQueueMetaKey   = "_question_queue"
)

// reconcileSessionState clears prompts this process cannot resolve and pushes
// the session's true running state back to the store. It runs once per session
// per process: later calls are no-ops, so a live prompt (whose waiter exists)
// is never touched.
func (a *Agent) reconcileSessionState(sess *session.Session) {
	if sess == nil {
		return
	}
	if _, seen := a.reconciled.Load(sess.ID); seen {
		return
	}
	a.reconciled.Store(sess.ID, struct{}{})

	cleared := a.clearStaleQuestion(sess) + a.clearStaleApproval(sess)

	// The DB snapshot carries turn_running from the process that died. This
	// process holds no turn for the session, so the stored value is wrong
	// whenever it says true. Saving here rewrites the JSONL and enqueues a
	// snapshot; only sessions that are actually used get this far.
	if err := a.sessions.Save(sess); err != nil {
		slog.Warn("reconcile session state: save failed", "session", sess.ID, "error", err)
	}

	if queued := countQueuedMessages(sess); queued > 0 {
		slog.Warn("messages queued behind a prompt that no longer exists",
			"session", sess.ID, "queued", queued)
		a.emitStatusTo(messageRefOfSession(sess.ID), "question_queue_pending", "waiting")
	}

	if cleared > 0 {
		slog.Info("stale pending cleared", "session", sess.ID, "cleared", cleared)
	}
}

// clearStaleQuestion returns 1 when a pending-question marker had no waiter and
// was cleared.
func (a *Agent) clearStaleQuestion(sess *session.Session) int {
	raw := sess.GetMeta(pendingQuestionMetaKey)
	if raw == "" {
		return 0
	}
	var req struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal([]byte(raw), &req); err != nil || req.ID == "" {
		// An unparseable marker cannot be resolved either: no id means no
		// waiter can be found, so keeping it only keeps the card.
		sess.SetMeta(pendingQuestionMetaKey, "")
		a.emitStatusTo(messageRefOfSession(sess.ID), "question_expired", "unreadable")
		return 1
	}
	if a.questions != nil && a.questions.HasWaiter(req.ID) {
		return 0
	}
	sess.SetMeta(pendingQuestionMetaKey, "")
	a.emitStatusTo(messageRefOfSession(sess.ID), "question_expired", req.ID)
	return 1
}

// clearStaleApproval is the same rule for permission prompts.
func (a *Agent) clearStaleApproval(sess *session.Session) int {
	raw := sess.GetMeta(pendingApprovalMetaKey)
	if raw == "" {
		return 0
	}
	var approval struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal([]byte(raw), &approval); err != nil || approval.ID == "" {
		sess.SetMeta(pendingApprovalMetaKey, "")
		a.emitStatusTo(messageRefOfSession(sess.ID), "approval_expired", "unreadable")
		return 1
	}
	if a.questions != nil && a.questions.HasWaiter(approval.ID) {
		return 0
	}
	sess.SetMeta(pendingApprovalMetaKey, "")
	a.emitStatusTo(messageRefOfSession(sess.ID), "approval_expired", approval.ID)
	return 1
}

// countQueuedMessages reports how many messages were held while a prompt was
// pending. They are deliberately not replayed here: after a restart their turns
// may no longer be wanted, and starting a burst of unrequested turns is worse
// than telling the user they exist.
func countQueuedMessages(sess *session.Session) int {
	raw := sess.GetMeta(questionQueueMetaKey)
	if raw == "" {
		return 0
	}
	var queue []json.RawMessage
	if err := json.Unmarshal([]byte(raw), &queue); err != nil {
		return 0
	}
	return len(queue)
}

// messageRefOfSession rebuilds the chat a status chunk must target from a
// session id ("channel:chatID" or "channel:chatID:vN").
func messageRefOfSession(sessionID string) *messageRef {
	base, _ := session.ParseSessionKey(sessionID)
	parts := strings.SplitN(base, ":", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return nil
	}
	return &messageRef{channel: parts[0], chatID: parts[1], sessionID: sessionID}
}

// expirePendingQuestion clears the marker an answer was meant for when no
// waiter can receive it. The id is checked against the marker: a late answer to
// an older question must not clear the prompt that is on screen now.
func (a *Agent) expirePendingQuestion(msg *nanoprotocol.InboundMessage, id string) {
	sess := a.sessions.GetOrCreate(msg.SessionID)
	raw := sess.GetMeta(pendingQuestionMetaKey)
	if raw == "" {
		return
	}
	var req struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal([]byte(raw), &req); err == nil && req.ID != "" && req.ID != id {
		return
	}
	sess.SetMeta(pendingQuestionMetaKey, "")
	if err := a.sessions.Save(sess); err != nil {
		slog.Warn("expire question: save failed", "session", sess.ID, "error", err)
	}
	slog.Warn("answer for a question that has no waiter",
		"session", sess.ID, "question_id", id)
	a.emitStatusTo(messageRefOf(msg), "question_expired", id)
}

// expirePendingApproval is the same for permission prompts.
func (a *Agent) expirePendingApproval(msg *nanoprotocol.InboundMessage, id string) {
	sess := a.sessions.GetOrCreate(msg.SessionID)
	raw := sess.GetMeta(pendingApprovalMetaKey)
	if raw == "" {
		return
	}
	var approval struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal([]byte(raw), &approval); err == nil && approval.ID != "" && approval.ID != id {
		return
	}
	sess.SetMeta(pendingApprovalMetaKey, "")
	if err := a.sessions.Save(sess); err != nil {
		slog.Warn("expire approval: save failed", "session", sess.ID, "error", err)
	}
	slog.Warn("decision for an approval that has no waiter",
		"session", sess.ID, "approval_id", id)
	a.emitStatusTo(messageRefOf(msg), "approval_expired", id)
}

// PrepareStop clears the prompts this process is waiting on, so the next
// process does not start with a card whose waiter is gone. It is best effort:
// a container removed with SIGKILL never gets here, which is why the startup
// reconcile exists as well.
func (a *Agent) PrepareStop() {
	cleared := 0
	a.sessions.ForEach(func(sess *session.Session) bool {
		changed := false
		if sess.GetMeta(pendingQuestionMetaKey) != "" {
			sess.SetMeta(pendingQuestionMetaKey, "")
			changed = true
		}
		if sess.GetMeta(pendingApprovalMetaKey) != "" {
			sess.SetMeta(pendingApprovalMetaKey, "")
			changed = true
		}
		if changed {
			cleared++
			if err := a.sessions.Save(sess); err != nil {
				slog.Warn("prepare stop: save failed", "session", sess.ID, "error", err)
			}
		}
		return true
	})
	a.sessions.SyncNow()
	if cleared > 0 {
		slog.Info("cleared pending prompts before stop", "sessions", cleared)
	}
}
