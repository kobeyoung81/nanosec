package store

import (
	"context"
	"testing"
	"time"
)

// The sidebar row is one channel; the dot must consider every topic in it, not
// only the newest one.
func TestUnreadChannelsAggregatesEveryTopic(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	now := time.Now().UTC()
	ch := newChannel(t, st, "agent-a")
	first := newTopic(t, st, ch.ID)
	second := newTopic(t, st, ch.ID)
	if _, err := st.AppendMessage(ctx, Message{ThreadID: first.ID, AuthorKind: "human", AuthorID: "u1", Content: "one"}); err != nil {
		t.Fatalf("first: %v", err)
	}
	if _, err := st.AppendMessage(ctx, Message{ThreadID: second.ID, AuthorKind: "human", AuthorID: "u1", Content: "two"}); err != nil {
		t.Fatalf("second: %v", err)
	}

	unread, err := st.UnreadChannels(ctx, "u1", []string{ch.ID})
	if err != nil {
		t.Fatalf("unread: %v", err)
	}
	if !unread[ch.ID] {
		t.Fatal("a channel with an unread topic was reported read")
	}

	if err := st.MarkRead(ctx, "u1", first.ID, 1, now); err != nil {
		t.Fatalf("mark first: %v", err)
	}
	unread, _ = st.UnreadChannels(ctx, "u1", []string{ch.ID})
	if !unread[ch.ID] {
		t.Fatal("reading one topic cleared the whole channel")
	}
	if err := st.MarkRead(ctx, "u1", second.ID, 1, now); err != nil {
		t.Fatalf("mark second: %v", err)
	}
	unread, _ = st.UnreadChannels(ctx, "u1", []string{ch.ID})
	if unread[ch.ID] {
		t.Fatal("reading every topic left the channel unread")
	}
}
