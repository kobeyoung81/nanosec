package agent

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/kobeyoung81/nanosec/nanoagent/internal/provider"
	"github.com/kobeyoung81/nanosec/nanoagent/internal/session"
	"github.com/kobeyoung81/nanosec/nanoagent/internal/tool"
	"github.com/kobeyoung81/nanosec/nanoprotocol"
)

func seedQueuedSession(t *testing.T, dir, sessionID string, messages []nanoprotocol.InboundMessage, pending bool) {
	t.Helper()
	st, err := session.NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	sess := st.GetOrCreate(sessionID)
	if pending {
		sess.SetMeta(pendingQuestionMetaKey, `{"id":"q1","questions":[{"question":"which?"}]}`)
	}
	if len(messages) > 0 {
		raw, err := json.Marshal(messages)
		if err != nil {
			t.Fatal(err)
		}
		sess.SetMeta(questionQueueMetaKey, string(raw))
	}
	if err := st.Save(sess); err != nil {
		t.Fatal(err)
	}
}

func queuedInbound(sessionID, content string) nanoprotocol.InboundMessage {
	return nanoprotocol.InboundMessage{
		UserID:    "u",
		AgentID:   "agent-1",
		SessionID: sessionID,
		Channel:   "web",
		ChatID:    "c1",
		SenderID:  "u",
		MessageID: "m-" + content,
		Content:   content,
		Timestamp: time.Now(),
	}
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func TestRecoverQueuedMessages_ReplaysOnce(t *testing.T) {
	dir := t.TempDir()
	seedQueuedSession(t, dir, "web:c1", []nanoprotocol.InboundMessage{queuedInbound("web:c1", "follow up")}, true)

	ag, store := newScheduledAgent(t, dir, tool.NewRegistry(), func(context.Context, provider.ChatRequest) (*provider.ChatResponse, error) {
		return &provider.ChatResponse{Content: "replayed"}, nil
	})
	mb := newMockBusClient()
	ag.busClient = mb

	if err := ag.RecoverQueuedMessages(context.Background()); err != nil {
		t.Fatalf("recover: %v", err)
	}
	waitFor(t, "one replayed completion", func() bool { return len(mb.completions) >= 1 })
	if got := mb.completions[0]; got.SessionID != "web:c1" || got.FullContent != "replayed" {
		t.Fatalf("completion = %+v", got)
	}
	sess := store.GetOrCreate("web:c1")
	if got := sess.GetMeta(questionQueueMetaKey); got != "" {
		t.Fatalf("_question_queue = %q, want empty", got)
	}
	if got := sess.GetMeta(pendingQuestionMetaKey); got != "" {
		t.Fatalf("_pending_question = %q, want empty", got)
	}
}

func TestRecoverQueuedMessages_SecondRestartNoop(t *testing.T) {
	dir := t.TempDir()
	seedQueuedSession(t, dir, "web:c1", []nanoprotocol.InboundMessage{queuedInbound("web:c1", "follow up")}, true)

	ag, _ := newScheduledAgent(t, dir, tool.NewRegistry(), func(context.Context, provider.ChatRequest) (*provider.ChatResponse, error) {
		return &provider.ChatResponse{Content: "replayed"}, nil
	})
	mb := newMockBusClient()
	ag.busClient = mb
	if err := ag.RecoverQueuedMessages(context.Background()); err != nil {
		t.Fatalf("first recover: %v", err)
	}
	waitFor(t, "one replayed completion", func() bool { return len(mb.completions) >= 1 })

	// A second process (fresh store) must find the queue already cleared.
	ag2, _ := newScheduledAgent(t, dir, tool.NewRegistry(), func(context.Context, provider.ChatRequest) (*provider.ChatResponse, error) {
		return &provider.ChatResponse{Content: "second"}, nil
	})
	mb2 := newMockBusClient()
	ag2.busClient = mb2
	if err := ag2.RecoverQueuedMessages(context.Background()); err != nil {
		t.Fatalf("second recover: %v", err)
	}
	time.Sleep(150 * time.Millisecond)
	if len(mb2.completions) != 0 {
		t.Fatalf("second restart replayed %d messages, want 0", len(mb2.completions))
	}
	if len(mb.completions) != 1 {
		t.Fatalf("first restart completions = %d, want 1", len(mb.completions))
	}
}

func TestRecoverQueuedMessages_AfterReconcileOnlyOneTurn(t *testing.T) {
	dir := t.TempDir()
	seedQueuedSession(t, dir, "web:c1", []nanoprotocol.InboundMessage{queuedInbound("web:c1", "follow up")}, true)
	ag, store := newScheduledAgent(t, dir, tool.NewRegistry(), func(context.Context, provider.ChatRequest) (*provider.ChatResponse, error) {
		return &provider.ChatResponse{Content: "once"}, nil
	})
	mb := newMockBusClient()
	ag.busClient = mb
	sess := store.GetOrCreate("web:c1")
	ag.reconcileSessionState(sess)
	waitFor(t, "one replayed completion", func() bool { return len(mb.completions) >= 1 })
	if err := ag.RecoverQueuedMessages(context.Background()); err != nil {
		t.Fatalf("recover after reconcile: %v", err)
	}
	time.Sleep(150 * time.Millisecond)
	if len(mb.completions) != 1 {
		t.Fatalf("completions = %d, want exactly 1 after reconcile + recovery", len(mb.completions))
	}
	if got := sess.GetMeta(questionQueueMetaKey); got != "" {
		t.Fatalf("_question_queue = %q, want empty", got)
	}
}

func TestRecoverQueuedMessages_BeforeReconcileOnlyOneTurn(t *testing.T) {
	dir := t.TempDir()
	seedQueuedSession(t, dir, "web:c1", []nanoprotocol.InboundMessage{queuedInbound("web:c1", "follow up")}, true)
	ag, store := newScheduledAgent(t, dir, tool.NewRegistry(), func(context.Context, provider.ChatRequest) (*provider.ChatResponse, error) {
		return &provider.ChatResponse{Content: "once"}, nil
	})
	mb := newMockBusClient()
	ag.busClient = mb
	if err := ag.RecoverQueuedMessages(context.Background()); err != nil {
		t.Fatalf("recover: %v", err)
	}
	waitFor(t, "one replayed completion", func() bool { return len(mb.completions) >= 1 })
	ag.reconcileSessionState(store.GetOrCreate("web:c1"))
	time.Sleep(150 * time.Millisecond)
	if len(mb.completions) != 1 {
		t.Fatalf("completions = %d, want exactly 1 after recovery + reconcile", len(mb.completions))
	}
}

// A recovery snapshot read before reconcile cleared the queue must not fall back
// to the disk copy: that fallback is how the same queued message could start a
// second turn.
func TestRecoverQueuedSession_StaleSnapshotDoesNotReplayTwice(t *testing.T) {
	dir := t.TempDir()
	seedQueuedSession(t, dir, "web:c1", []nanoprotocol.InboundMessage{queuedInbound("web:c1", "follow up")}, true)
	ag, store := newScheduledAgent(t, dir, tool.NewRegistry(), func(context.Context, provider.ChatRequest) (*provider.ChatResponse, error) {
		return &provider.ChatResponse{Content: "once"}, nil
	})
	mb := newMockBusClient()
	ag.busClient = mb
	snapshot, err := ag.sessions.QueuedSessions()
	if err != nil || len(snapshot) != 1 || len(snapshot[0].Messages) != 1 {
		t.Fatalf("snapshot = %+v, err=%v", snapshot, err)
	}
	ag.reconcileSessionState(store.GetOrCreate("web:c1"))
	waitFor(t, "one replayed completion", func() bool { return len(mb.completions) >= 1 })

	ag.recoverQueuedSession(context.Background(), snapshot[0])
	time.Sleep(150 * time.Millisecond)
	if len(mb.completions) != 1 {
		t.Fatalf("stale snapshot replayed a second turn: completions = %d", len(mb.completions))
	}
}

// Two callers racing for the same queue must claim the messages exactly once.
func TestTakeQueuedMessages_ConcurrentClaimDeliversOnce(t *testing.T) {
	ag, err := New(Config{UserID: "u", MaxIterations: 5, SessionDir: t.TempDir()}, newMockBusClient(), provider.NewMock(), tool.NewRegistry())
	if err != nil {
		t.Fatal(err)
	}
	sess := ag.sessions.GetOrCreate("web:race")
	raw, _ := json.Marshal([]nanoprotocol.InboundMessage{queuedInbound("web:race", "one")})
	for i := 0; i < 40; i++ {
		sess.SetMeta(pendingQuestionMetaKey, `{"id":"q1"}`)
		sess.SetMeta(questionQueueMetaKey, string(raw))
		start := make(chan struct{})
		results := make(chan int, 2)
		for n := 0; n < 2; n++ {
			go func() {
				<-start
				results <- len(ag.takeQueuedMessages(sess))
			}()
		}
		close(start)
		total := <-results + <-results
		if total != 1 {
			t.Fatalf("iteration %d: two callers claimed %d messages, want 1", i, total)
		}
	}
}

func TestRecoverQueuedMessages_NoQueueNoTurn(t *testing.T) {
	dir := t.TempDir()
	st, err := session.NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	sess := st.GetOrCreate("web:quiet")
	sess.AddMessage(provider.Message{Role: "user", Content: "hi"})
	if err := st.Save(sess); err != nil {
		t.Fatal(err)
	}
	st.Close()

	ag, store := newScheduledAgent(t, dir, tool.NewRegistry(), func(context.Context, provider.ChatRequest) (*provider.ChatResponse, error) {
		return &provider.ChatResponse{Content: "should not run"}, nil
	})
	mb := newMockBusClient()
	ag.busClient = mb
	if err := ag.RecoverQueuedMessages(context.Background()); err != nil {
		t.Fatalf("recover: %v", err)
	}
	time.Sleep(150 * time.Millisecond)
	if len(mb.completions) != 0 {
		t.Fatalf("no-queue recovery started %d turns", len(mb.completions))
	}
	if got := store.GetOrCreate("web:quiet").MessageCount(); got != 1 {
		t.Fatalf("message count = %d, want 1", got)
	}
}

func TestStop_DropsQueuedMessages(t *testing.T) {
	dir := t.TempDir()
	seedQueuedSession(t, dir, "web:c1", []nanoprotocol.InboundMessage{queuedInbound("web:c1", "queued")}, true)
	ag, store := newScheduledAgent(t, dir, tool.NewRegistry(), func(context.Context, provider.ChatRequest) (*provider.ChatResponse, error) {
		return &provider.ChatResponse{Content: "should not run"}, nil
	})
	mb := newMockBusClient()
	ag.busClient = mb
	ag.dropQueuedQuestionMessages("web:c1")
	sess := store.GetOrCreate("web:c1")
	if got := sess.GetMeta(questionQueueMetaKey); got != "" {
		t.Fatalf("_question_queue = %q after stop, want empty", got)
	}
	time.Sleep(100 * time.Millisecond)
	if len(mb.completions) != 0 {
		t.Fatalf("/stop started %d turns from the dropped queue", len(mb.completions))
	}
}

func TestReconcile_HandsQueuedMessagesToRecovery(t *testing.T) {
	dir := t.TempDir()
	seedQueuedSession(t, dir, "web:c1", []nanoprotocol.InboundMessage{queuedInbound("web:c1", "queued")}, true)
	ag, store := newScheduledAgent(t, dir, tool.NewRegistry(), func(context.Context, provider.ChatRequest) (*provider.ChatResponse, error) {
		return &provider.ChatResponse{Content: "replayed"}, nil
	})
	mb := newMockBusClient()
	ag.busClient = mb
	sess := store.GetOrCreate("web:c1")

	ag.reconcileSessionState(sess)
	waitFor(t, "reconcile to replay the queue", func() bool { return len(mb.completions) >= 1 })
	if got := sess.GetMeta(questionQueueMetaKey); got != "" {
		t.Fatalf("_question_queue = %q after reconcile, want empty", got)
	}
}
