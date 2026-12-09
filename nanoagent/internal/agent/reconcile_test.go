package agent

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/kobeyoung81/nanosec/nanoprotocol"
	"github.com/kobeyoung81/nanosec/nanoagent/internal/provider"
	"github.com/kobeyoung81/nanosec/nanoagent/internal/question"
	"github.com/kobeyoung81/nanosec/nanoagent/internal/session"
)

func newReconcileAgent(t *testing.T) (*Agent, *mockBusClient, *session.Store) {
	t.Helper()
	store, err := session.NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("session store: %v", err)
	}
	bus := &mockBusClient{}
	a := &Agent{sessions: store, questions: question.NewBroker(), busClient: bus}
	return a, bus, store
}

func setPendingQuestion(t *testing.T, sess *session.Session, id string) {
	t.Helper()
	payload, _ := json.Marshal(map[string]any{
		"id":        id,
		"questions": []map[string]string{{"question": "which one?"}},
	})
	sess.SetMeta(pendingQuestionMetaKey, string(payload))
}

func setPendingApproval(t *testing.T, sess *session.Session, id string) {
	t.Helper()
	payload, _ := json.Marshal(nanoprotocol.PermissionApproval{ID: id, Tool: "bash"})
	sess.SetMeta(pendingApprovalMetaKey, string(payload))
}

func statusEvents(bus *mockBusClient) []string {
	out := []string{}
	for _, c := range bus.chunks {
		if c.Kind != nanoprotocol.ChunkKindStatus {
			continue
		}
		var payload struct {
			Event string `json:"event"`
		}
		if json.Unmarshal([]byte(c.Content), &payload) == nil {
			out = append(out, payload.Event)
		}
	}
	return out
}

// waitForWaiter polls until the broker has a waiter registered, so the test
// does not race the goroutine that registers it.
func waitForWaiter(t *testing.T, b *question.Broker, id string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if b.HasWaiter(id) {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("waiter %q was never registered", id)
}

// A prompt whose waiter is gone is stale: the process that asked no longer
// exists, so nothing can resolve it. Clearing it is what lets the card go away.
func TestReconcile_ClearsStaleQuestion(t *testing.T) {
	a, bus, store := newReconcileAgent(t)
	sess := store.GetOrCreate("web:chat1")
	setPendingQuestion(t, sess, "q-gone")

	a.reconcileSessionState(sess)

	if got := sess.GetMeta(pendingQuestionMetaKey); got != "" {
		t.Fatalf("pending question = %q, want cleared", got)
	}
	if events := statusEvents(bus); len(events) != 1 || events[0] != "question_expired" {
		t.Fatalf("status events = %v, want [question_expired]", events)
	}
}

// A prompt this process is actually waiting on must survive the check.
func TestReconcile_KeepsLiveQuestion(t *testing.T) {
	a, _, store := newReconcileAgent(t)
	sess := store.GetOrCreate("web:chat2")
	setPendingQuestion(t, sess, "q-live")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _, _ = a.questions.Wait(ctx, "q-live", sess.ID) }()
	waitForWaiter(t, a.questions, "q-live")

	a.reconcileSessionState(sess)

	if got := sess.GetMeta(pendingQuestionMetaKey); got == "" {
		t.Fatal("pending question was cleared while a waiter existed")
	}
}

func TestReconcile_ClearsStaleApproval(t *testing.T) {
	a, bus, store := newReconcileAgent(t)
	sess := store.GetOrCreate("web:chat3")
	setPendingApproval(t, sess, "a-gone")

	a.reconcileSessionState(sess)

	if got := sess.GetMeta(pendingApprovalMetaKey); got != "" {
		t.Fatalf("pending approval = %q, want cleared", got)
	}
	if events := statusEvents(bus); len(events) != 1 || events[0] != "approval_expired" {
		t.Fatalf("status events = %v, want [approval_expired]", events)
	}
}

// The check runs once per session per process: a prompt issued after it must
// never be cleared by a later call.
func TestReconcile_RunsOncePerSession(t *testing.T) {
	a, bus, store := newReconcileAgent(t)
	sess := store.GetOrCreate("web:chat4")

	a.reconcileSessionState(sess)

	setPendingQuestion(t, sess, "q-new")
	a.reconcileSessionState(sess)

	if got := sess.GetMeta(pendingQuestionMetaKey); got == "" {
		t.Fatal("a prompt issued after the first check was cleared")
	}
	if events := statusEvents(bus); len(events) != 0 {
		t.Fatalf("status events = %v, want none", events)
	}
}

// A late answer to an older question must not clear the prompt on screen now.
func TestExpirePendingQuestion_KeepsDifferentID(t *testing.T) {
	a, _, store := newReconcileAgent(t)
	sess := store.GetOrCreate("web:chat5")
	setPendingQuestion(t, sess, "q-current")

	msg := &nanoprotocol.InboundMessage{SessionID: sess.ID, Channel: "web", ChatID: "chat5"}
	a.expirePendingQuestion(msg, "q-old")

	if got := sess.GetMeta(pendingQuestionMetaKey); got == "" {
		t.Fatal("the current prompt was cleared by a late answer to another question")
	}
}

func TestExpirePendingQuestion_ClearsMatchingID(t *testing.T) {
	a, bus, store := newReconcileAgent(t)
	sess := store.GetOrCreate("web:chat6")
	setPendingQuestion(t, sess, "q-current")

	msg := &nanoprotocol.InboundMessage{SessionID: sess.ID, Channel: "web", ChatID: "chat6"}
	a.expirePendingQuestion(msg, "q-current")

	if got := sess.GetMeta(pendingQuestionMetaKey); got != "" {
		t.Fatalf("pending question = %q, want cleared", got)
	}
	if events := statusEvents(bus); len(events) != 1 || events[0] != "question_expired" {
		t.Fatalf("status events = %v, want [question_expired]", events)
	}
}

type snapshotRecorder struct {
	snaps []session.SessionSnapshot
}

func (r *snapshotRecorder) SyncSession(snap session.SessionSnapshot) (int, error) {
	r.snaps = append(r.snaps, snap)
	return 0, nil
}

// The snapshot written on reconcile must say the turn is not running: the
// process that owned it is gone.
func TestReconcile_PersistsNotRunning(t *testing.T) {
	a, _, store := newReconcileAgent(t)
	rec := &snapshotRecorder{}
	store.SetSyncer("agent-1", rec)
	sess := store.GetOrCreate("web:chat7")
	sess.AddMessage(provider.Message{Role: "user", Content: "hi"})

	a.reconcileSessionState(sess)
	store.SyncNow()

	if len(rec.snaps) == 0 {
		t.Fatal("reconcile did not enqueue a snapshot")
	}
	last := rec.snaps[len(rec.snaps)-1]
	if last.TurnRunning {
		t.Fatal("snapshot says the turn is still running after reconcile")
	}
}

// A graceful stop clears what the process was waiting on, so the next process
// starts clean even before its own reconcile runs.
func TestPrepareStop_ClearsCachedPrompts(t *testing.T) {
	a, _, store := newReconcileAgent(t)
	one := store.GetOrCreate("web:stop1")
	setPendingQuestion(t, one, "q-stop")
	two := store.GetOrCreate("web:stop2")
	setPendingApproval(t, two, "a-stop")

	a.PrepareStop()

	if got := one.GetMeta(pendingQuestionMetaKey); got != "" {
		t.Fatalf("pending question = %q, want cleared", got)
	}
	if got := two.GetMeta(pendingApprovalMetaKey); got != "" {
		t.Fatalf("pending approval = %q, want cleared", got)
	}
}
