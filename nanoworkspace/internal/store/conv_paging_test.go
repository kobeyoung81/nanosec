package store

import (
	"context"
	"testing"
	"time"
)

// The channel reads the newest page first, pages backwards with before_seq and
// polls forwards with after_seq. All three share the {thread_id, seq} index, so
// this test pins the direction (which the old ascending read got backwards).
func TestMessagePagingDirections(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	ch := newChannel(t, st, "agent-a")
	topic := newTopic(t, st, ch.ID)
	base := time.Now().UTC()
	for i := 1; i <= 120; i++ {
		if _, err := st.AppendMessage(ctx, Message{
			ThreadID: topic.ID, AuthorKind: "human", AuthorID: "u1",
			Content: "m", CreatedAt: base.Add(time.Duration(i) * time.Millisecond),
		}); err != nil {
			t.Fatalf("append %d: %v", i, err)
		}
	}

	recent, err := st.ListRecentMessages(ctx, topic.ID, 50)
	if err != nil {
		t.Fatalf("recent: %v", err)
	}
	if len(recent) != 50 || recent[0].Seq != 71 || recent[49].Seq != 120 {
		t.Fatalf("recent = %d..%d (%d rows), want 71..120", recent[0].Seq, recent[len(recent)-1].Seq, len(recent))
	}

	older, err := st.ListMessagesBefore(ctx, topic.ID, 71, 50)
	if err != nil {
		t.Fatalf("before: %v", err)
	}
	if len(older) != 50 || older[0].Seq != 21 || older[49].Seq != 70 {
		t.Fatalf("before = %d..%d, want 21..70", older[0].Seq, older[len(older)-1].Seq)
	}

	newer, err := st.ListMessagesAfter(ctx, topic.ID, 100, 50)
	if err != nil {
		t.Fatalf("after: %v", err)
	}
	if len(newer) != 20 || newer[0].Seq != 101 || newer[19].Seq != 120 {
		t.Fatalf("after = %d..%d, want 101..120", newer[0].Seq, newer[len(newer)-1].Seq)
	}

	empty, err := st.ListMessagesAfter(ctx, topic.ID, 120, 50)
	if err != nil || len(empty) != 0 {
		t.Fatalf("after the newest = %v, %v, want empty", empty, err)
	}
}

// The sidebar's expand reads the roster and the newest topic in two queries for
// every channel at once, not two per channel.
func TestChannelsCanBeExpandedInBulk(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	first := newChannel(t, st, "agent-a")
	second := newChannel(t, st, "agent-b", "agent-c")
	// newChannel creates a fresh channel each time; give them distinct names so
	// the assertions can tell them apart.
	first.Name = "first"
	second.Name = "second"
	if _, err := st.channels().UpdateOne(ctx, map[string]any{"_id": first.ID}, map[string]any{"$set": map[string]any{"name": "first"}}); err != nil {
		t.Fatalf("name first: %v", err)
	}
	if _, err := st.channels().UpdateOne(ctx, map[string]any{"_id": second.ID}, map[string]any{"$set": map[string]any{"name": "second"}}); err != nil {
		t.Fatalf("name second: %v", err)
	}
	older := &Thread{ChannelID: first.ID, Title: "older", State: "open", CreatedAt: time.Now().UTC().Add(-time.Hour)}
	newer := &Thread{ChannelID: first.ID, Title: "newer", State: "open", CreatedAt: time.Now().UTC()}
	for _, th := range []*Thread{older, newer, {ChannelID: second.ID, Title: "second topic", State: "open"}} {
		if err := st.CreateThread(ctx, th); err != nil {
			t.Fatalf("thread: %v", err)
		}
	}

	ids := []string{first.ID, second.ID}
	members, err := st.ListMembersFor(ctx, ids)
	if err != nil {
		t.Fatalf("members: %v", err)
	}
	if len(members[first.ID]) != 2 || len(members[second.ID]) != 3 {
		t.Fatalf("members = %d/%d, want 2/3", len(members[first.ID]), len(members[second.ID]))
	}
	topics, err := st.LatestTopics(ctx, ids)
	if err != nil {
		t.Fatalf("topics: %v", err)
	}
	if topics[first.ID] == nil || topics[first.ID].ID != newer.ID {
		t.Fatalf("newest topic = %+v, want %q", topics[first.ID], newer.ID)
	}
	if topics[second.ID] == nil || topics[second.ID].ChannelID != second.ID {
		t.Fatalf("second channel's topic = %+v", topics[second.ID])
	}
}
