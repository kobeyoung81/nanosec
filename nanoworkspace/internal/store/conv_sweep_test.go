package store

import (
	"context"
	"strings"
	"testing"
	"time"
)

// A turn with no process row for the whole window is dead: the marker is
// cleared, the private thread closes, and one system row says so.
func TestSweepStalePendingClearsADeadTurn(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	now := time.Now().UTC()

	ch := newChannel(t, st, "agent-a")
	topic := newTopic(t, st, ch.ID)
	old := now.Add(-20 * time.Minute)
	msg, err := st.AppendMessage(ctx, Message{
		ThreadID: topic.ID, AuthorKind: "human", AuthorID: "u1", Kind: "post",
		Content: "are you there?", CreatedAt: old,
	})
	if err != nil {
		t.Fatalf("append: %v", err)
	}
	if err := st.MarkDelivered(ctx, msg.ID, []string{"agent-a"}); err != nil {
		t.Fatalf("mark delivered: %v", err)
	}
	priv, err := st.OpenPrivateThread(ctx, topic.ID, "agent-a", msg.ID, "A")
	if err != nil {
		t.Fatalf("open private: %v", err)
	}

	rep, err := st.SweepStalePending(ctx, now, 15*time.Minute)
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if rep.StalePending != 1 || rep.ClosedThreads != 1 || rep.SystemRows != 1 {
		t.Fatalf("report = %+v, want 1/1/1", rep)
	}
	rows, _ := st.ListMessages(ctx, topic.ID, 50)
	if len(rows) != 2 {
		t.Fatalf("topic rows = %d, want the message and the note: %+v", len(rows), rows)
	}
	first, last := rows[0], rows[1]
	if len(first.PendingAgents) != 0 || !first.StaleNoted {
		t.Errorf("cleared row = %+v, want empty pending and stale_noted", first)
	}
	if last.Kind != "system" || last.AuthorKind != "system" {
		t.Errorf("note = %+v, want a system row", last)
	}
	if closed, _ := st.GetThread(ctx, priv.ID); closed.State != "closed" {
		t.Errorf("private thread state = %q, want closed", closed.State)
	}
}

// A fresh turn is left alone, and so is an old message whose turn is still
// writing process rows: goal rounds can run long.
func TestSweepStalePendingKeepsLiveTurns(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	now := time.Now().UTC()
	ch := newChannel(t, st, "agent-a", "agent-b")
	topic := newTopic(t, st, ch.ID)

	fresh, _ := st.AppendMessage(ctx, Message{
		ThreadID: topic.ID, AuthorKind: "human", AuthorID: "u1", Content: "fresh",
		CreatedAt: now.Add(-5 * time.Minute),
	})
	if err := st.MarkDelivered(ctx, fresh.ID, []string{"agent-a"}); err != nil {
		t.Fatalf("mark fresh: %v", err)
	}
	if _, err := st.OpenPrivateThread(ctx, topic.ID, "agent-a", fresh.ID, "A"); err != nil {
		t.Fatalf("open fresh: %v", err)
	}

	slow, _ := st.AppendMessage(ctx, Message{
		ThreadID: topic.ID, AuthorKind: "human", AuthorID: "u1", Content: "long round",
		CreatedAt: now.Add(-40 * time.Minute),
	})
	if err := st.MarkDelivered(ctx, slow.ID, []string{"agent-b"}); err != nil {
		t.Fatalf("mark slow: %v", err)
	}
	priv, err := st.OpenPrivateThread(ctx, topic.ID, "agent-b", slow.ID, "B")
	if err != nil {
		t.Fatalf("open slow: %v", err)
	}
	if _, err := st.AppendMessage(ctx, Message{
		ThreadID: priv.ID, AuthorKind: "agent", AuthorID: "agent-b", Kind: "thought",
		Content: "still working", CreatedAt: now.Add(-1 * time.Minute),
	}); err != nil {
		t.Fatalf("process row: %v", err)
	}

	rep, err := st.SweepStalePending(ctx, now, 15*time.Minute)
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if rep.StalePending != 0 || rep.SystemRows != 0 {
		t.Fatalf("report = %+v, want nothing cleared", rep)
	}
	rows, _ := st.ListMessages(ctx, topic.ID, 50)
	if len(rows) != 2 {
		t.Fatalf("topic rows = %d, want 2 (no note): %+v", len(rows), rows)
	}
	if th, _ := st.GetThread(ctx, priv.ID); th.State != "open" {
		t.Errorf("active private thread state = %q, want open", th.State)
	}
}

// A second pass changes nothing: the note is written once.
func TestSweepStalePendingIsIdempotent(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	now := time.Now().UTC()
	ch := newChannel(t, st, "agent-a")
	topic := newTopic(t, st, ch.ID)
	msg, _ := st.AppendMessage(ctx, Message{
		ThreadID: topic.ID, AuthorKind: "human", AuthorID: "u1", Content: "dead",
		CreatedAt: now.Add(-20 * time.Minute),
	})
	_ = st.MarkDelivered(ctx, msg.ID, []string{"agent-a"})
	_, _ = st.OpenPrivateThread(ctx, topic.ID, "agent-a", msg.ID, "A")

	if _, err := st.SweepStalePending(ctx, now, 15*time.Minute); err != nil {
		t.Fatalf("first sweep: %v", err)
	}
	rep, err := st.SweepStalePending(ctx, now, 15*time.Minute)
	if err != nil {
		t.Fatalf("second sweep: %v", err)
	}
	if rep.StalePending != 0 || rep.SystemRows != 0 {
		t.Fatalf("second report = %+v, want nothing", rep)
	}
	rows, _ := st.ListMessages(ctx, topic.ID, 50)
	if len(rows) != 2 {
		t.Fatalf("topic rows = %d, want exactly one note: %+v", len(rows), rows)
	}
}

// The dry run reports what would change and writes nothing.
func TestSweepStalePendingDryRunWritesNothing(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	now := time.Now().UTC()
	ch := newChannel(t, st, "agent-a")
	topic := newTopic(t, st, ch.ID)
	msg, _ := st.AppendMessage(ctx, Message{
		ThreadID: topic.ID, AuthorKind: "human", AuthorID: "u1", Content: "dead",
		CreatedAt: now.Add(-20 * time.Minute),
	})
	_ = st.MarkDelivered(ctx, msg.ID, []string{"agent-a"})
	priv, _ := st.OpenPrivateThread(ctx, topic.ID, "agent-a", msg.ID, "A")

	rep, err := st.CountStalePending(ctx, now, 15*time.Minute)
	if err != nil {
		t.Fatalf("count: %v", err)
	}
	if rep.StalePending != 1 || rep.ClosedThreads != 1 || rep.SystemRows != 1 {
		t.Fatalf("report = %+v, want 1/1/1", rep)
	}
	rows, _ := st.ListMessages(ctx, topic.ID, 50)
	if len(rows) != 1 {
		t.Errorf("dry run wrote a row: %+v", rows)
	}
	if th, _ := st.GetThread(ctx, priv.ID); th.State != "open" {
		t.Errorf("dry run closed the private thread: %q", th.State)
	}
}

// Tool output is the bulky half of a process row; the write path keeps the head
// and says how much it dropped, on a UTF-8 boundary.
func TestAppendProcessTruncatesToolResults(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	ch := newChannel(t, st, "agent-a")
	topic := newTopic(t, st, ch.ID)
	msg, _ := st.AppendMessage(ctx, Message{ThreadID: topic.ID, AuthorKind: "human", AuthorID: "u1", Content: "go"})
	if _, err := st.OpenPrivateThread(ctx, topic.ID, "agent-a", msg.ID, "A"); err != nil {
		t.Fatalf("open: %v", err)
	}
	session := "conv:" + topic.ID + ":agent-a:v1"
	big := strings.Repeat("工具输出很长的内容", 20)
	if err := st.AppendProcess(ctx, session, "agent-a", "tool_result", big, "A", 60); err != nil {
		t.Fatalf("append: %v", err)
	}
	if err := st.AppendProcess(ctx, session, "agent-a", "thought", big, "A", 60); err != nil {
		t.Fatalf("append thought: %v", err)
	}
	priv, err := st.OpenPrivateThreadFor(ctx, topic.ID, "agent-a")
	if err != nil {
		t.Fatalf("open again: %v", err)
	}
	rows, _ := st.ListMessages(ctx, priv.ID, 50)
	if len(rows) != 2 {
		t.Fatalf("rows = %d", len(rows))
	}
	for _, row := range rows {
		if row.Kind == "tool_result" {
			if !strings.HasSuffix(row.Content, "）") || !strings.Contains(row.Content, "已截断") {
				t.Errorf("tool_result was not marked: %q", row.Content)
			}
			if len(row.Content) > 60+40 {
				t.Errorf("tool_result = %d bytes, want the head plus the note", len(row.Content))
			}
		}
		if row.Kind == "thought" && row.Content != big {
			t.Errorf("thought was truncated")
		}
	}
}

// The retention pass deletes expired tool output and expired closed threads, and
// never touches a topic's ledger.
func TestSweepPrivateThreadsExpires(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	now := time.Now().UTC()
	ch := newChannel(t, st, "agent-a")
	topic := newTopic(t, st, ch.ID)
	if _, err := st.AppendMessage(ctx, Message{ThreadID: topic.ID, AuthorKind: "human", AuthorID: "u1", Content: "keep me", CreatedAt: now.Add(-40 * 24 * time.Hour)}); err != nil {
		t.Fatalf("topic row: %v", err)
	}

	anchor, _ := st.AppendMessage(ctx, Message{ThreadID: topic.ID, AuthorKind: "human", AuthorID: "u1", Content: "long ago", CreatedAt: now.Add(-40 * 24 * time.Hour)})
	priv, err := st.OpenPrivateThread(ctx, topic.ID, "agent-a", anchor.ID, "A")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if _, err := st.AppendMessage(ctx, Message{ThreadID: priv.ID, AuthorKind: "agent", AuthorID: "agent-a", Kind: "tool_result", Content: "old output", CreatedAt: now.Add(-8 * 24 * time.Hour)}); err != nil {
		t.Fatalf("old tool result: %v", err)
	}
	if _, err := st.AppendMessage(ctx, Message{ThreadID: priv.ID, AuthorKind: "agent", AuthorID: "agent-a", Kind: "thought", Content: "old thought", CreatedAt: now.Add(-8 * 24 * time.Hour)}); err != nil {
		t.Fatalf("old thought: %v", err)
	}
	if err := st.CloseThread(ctx, priv.ID); err != nil {
		t.Fatalf("close: %v", err)
	}
	closedAt := now.Add(-31 * 24 * time.Hour)
	if _, err := st.threads().UpdateOne(ctx, map[string]any{"_id": priv.ID}, map[string]any{"$set": map[string]any{"closed_at": closedAt}}); err != nil {
		t.Fatalf("backdate close: %v", err)
	}

	rep, err := st.SweepPrivateThreads(ctx, now, 7*24*time.Hour, 30*24*time.Hour)
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if rep.Threads != 1 || rep.ToolResults != 1 {
		t.Fatalf("report = %+v, want the old tool_result and the whole thread gone", rep)
	}
	if _, err := st.GetThread(ctx, priv.ID); err != ErrThreadNotFound {
		t.Errorf("private thread still exists: %v", err)
	}
	rows, _ := st.ListMessages(ctx, topic.ID, 50)
	if len(rows) != 2 {
		t.Errorf("topic rows = %d, want the 2 ledger rows untouched", len(rows))
	}
}

// A thread over the row cap is trimmed from its oldest tool output, not from the
// thought rows and not from the topic.
func TestSweepPrivateThreadsCapsRows(t *testing.T) {
	oldCap := privateThreadRowCap
	privateThreadRowCap = 5
	t.Cleanup(func() { privateThreadRowCap = oldCap })

	st := testStore(t)
	ctx := context.Background()
	now := time.Now().UTC()
	ch := newChannel(t, st, "agent-a")
	topic := newTopic(t, st, ch.ID)
	anchor, _ := st.AppendMessage(ctx, Message{ThreadID: topic.ID, AuthorKind: "human", AuthorID: "u1", Content: "go"})
	priv, err := st.OpenPrivateThread(ctx, topic.ID, "agent-a", anchor.ID, "A")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	for i := 0; i < 4; i++ {
		if _, err := st.AppendMessage(ctx, Message{ThreadID: priv.ID, AuthorKind: "agent", AuthorID: "agent-a", Kind: "tool_result", Content: "out", CreatedAt: now.Add(-time.Duration(i) * time.Minute)}); err != nil {
			t.Fatalf("tool result: %v", err)
		}
	}
	for i := 0; i < 4; i++ {
		if _, err := st.AppendMessage(ctx, Message{ThreadID: priv.ID, AuthorKind: "agent", AuthorID: "agent-a", Kind: "thought", Content: "think", CreatedAt: now.Add(-time.Duration(i) * time.Minute)}); err != nil {
			t.Fatalf("thought: %v", err)
		}
	}
	rep, err := st.SweepPrivateThreads(ctx, now, 7*24*time.Hour, 30*24*time.Hour)
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if rep.TrimmedRows != 3 {
		t.Fatalf("trimmed = %d, want 3 (8 rows down to the cap of 5)", rep.TrimmedRows)
	}
	rows, _ := st.ListMessages(ctx, priv.ID, 50)
	if len(rows) != 5 {
		t.Fatalf("rows = %d, want 5", len(rows))
	}
}
