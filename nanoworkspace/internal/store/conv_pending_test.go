package store

import (
	"context"
	"testing"
	"time"
)

// A completion whose private thread was already closed by a later message still
// has to take the marker off the anchor: that is the silent-turn case, where no
// new row exists to announce the end.
func TestCompleteTurnClearsPendingWithoutAnOpenThread(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	ch := newChannel(t, st, "agent-a", "agent-b")
	topic := newTopic(t, st, ch.ID)
	anchor, err := st.AppendMessage(ctx, Message{ThreadID: topic.ID, AuthorKind: "human", AuthorID: "u1", Content: "hello"})
	if err != nil {
		t.Fatalf("anchor: %v", err)
	}
	if err := st.MarkDelivered(ctx, anchor.ID, []string{"agent-a", "agent-b"}); err != nil {
		t.Fatalf("deliver: %v", err)
	}
	priv, err := st.OpenPrivateThread(ctx, topic.ID, "agent-a", anchor.ID, "A")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if err := st.CloseThread(ctx, priv.ID); err != nil {
		t.Fatalf("close: %v", err)
	}

	session := "conv:" + topic.ID + ":agent-a:v1"
	if err := st.CompleteTurn(ctx, session, "agent-a", "", "A", true, "", ""); err != nil {
		t.Fatalf("complete: %v", err)
	}
	pending, err := st.PendingAgents(ctx, topic.ID)
	if err != nil {
		t.Fatalf("pending: %v", err)
	}
	for _, id := range pending[anchor.ID] {
		if id == "agent-a" {
			t.Fatalf("agent-a is still pending: %v", pending[anchor.ID])
		}
	}
	if len(pending[anchor.ID]) != 1 || pending[anchor.ID][0] != "agent-b" {
		t.Fatalf("pending = %v, want only agent-b", pending[anchor.ID])
	}
}

// The poll's pending map is the authoritative view of who still owes an answer.
func TestPendingAgentsListsOnlyUnfinishedRows(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	ch := newChannel(t, st, "agent-a")
	topic := newTopic(t, st, ch.ID)
	first, _ := st.AppendMessage(ctx, Message{ThreadID: topic.ID, AuthorKind: "human", AuthorID: "u1", Content: "one"})
	second, _ := st.AppendMessage(ctx, Message{ThreadID: topic.ID, AuthorKind: "human", AuthorID: "u1", Content: "two", CreatedAt: time.Now().Add(time.Second)})
	if err := st.MarkDelivered(ctx, first.ID, []string{"agent-a"}); err != nil {
		t.Fatalf("deliver first: %v", err)
	}
	pending, err := st.PendingAgents(ctx, topic.ID)
	if err != nil {
		t.Fatalf("pending: %v", err)
	}
	if len(pending) != 1 || pending[first.ID][0] != "agent-a" {
		t.Fatalf("pending = %v", pending)
	}
	if _, ok := pending[second.ID]; ok {
		t.Fatalf("an undelivered message appeared: %v", pending)
	}
}
