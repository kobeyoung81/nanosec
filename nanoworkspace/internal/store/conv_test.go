package store

import (
	"context"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// newChannel creates a group channel owned by u1 with the given agent members.
func newChannel(t *testing.T, st *Store, agents ...string) *Channel {
	t.Helper()
	ctx := context.Background()
	ch := &Channel{OwnerID: "u1", Kind: "group", Name: "team"}
	if err := st.CreateChannel(ctx, ch); err != nil {
		t.Fatalf("create channel: %v", err)
	}
	if err := st.AddMember(ctx, Member{ChannelID: ch.ID, MemberKind: "human", MemberID: "u1", Role: "owner", DisplayName: "Ada"}); err != nil {
		t.Fatalf("add owner: %v", err)
	}
	for _, a := range agents {
		if err := st.AddMember(ctx, Member{ChannelID: ch.ID, MemberKind: "agent", MemberID: a, DisplayName: a}); err != nil {
			t.Fatalf("add agent %s: %v", a, err)
		}
	}
	return ch
}

// newTopic creates one topic inside the channel.
func newTopic(t *testing.T, st *Store, channelID string) *Thread {
	t.Helper()
	th := &Thread{ChannelID: channelID, Title: "release"}
	if err := st.CreateThread(context.Background(), th); err != nil {
		t.Fatalf("create thread: %v", err)
	}
	return th
}

// The queue-shaped part: channels hold members, threads belong to a channel, and
// messages take a monotonic seq from the thread.
func TestConvChannelThreadAndSequence(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	ch := newChannel(t, st, "agent-a")
	topic := newTopic(t, st, ch.ID)

	members, err := st.ListMembers(ctx, ch.ID)
	if err != nil || len(members) != 2 {
		t.Fatalf("members = %+v, %v", members, err)
	}
	// A duplicate member is a no-op, not a second row.
	if err := st.AddMember(ctx, Member{ChannelID: ch.ID, MemberKind: "agent", MemberID: "agent-a"}); err != nil {
		t.Fatalf("duplicate add: %v", err)
	}
	if members, _ := st.ListMembers(ctx, ch.ID); len(members) != 2 {
		t.Fatalf("members after duplicate = %d, want 2", len(members))
	}

	var seqs []int64
	for i := 0; i < 3; i++ {
		msg, err := st.AppendMessage(ctx, Message{ThreadID: topic.ID, AuthorKind: "human", AuthorID: "u1", Content: "hi"})
		if err != nil {
			t.Fatalf("append %d: %v", i, err)
		}
		seqs = append(seqs, msg.Seq)
	}
	if seqs[0] != 1 || seqs[1] != 2 || seqs[2] != 3 {
		t.Fatalf("seqs = %v, want 1,2,3", seqs)
	}
	if _, err := st.AppendMessage(ctx, Message{ThreadID: "ghost", Content: "x"}); err != ErrThreadNotFound {
		t.Fatalf("append to a missing thread = %v, want ErrThreadNotFound", err)
	}
	if err := st.CloseThread(ctx, topic.ID); err != nil {
		t.Fatalf("close: %v", err)
	}
	if th, _ := st.GetThread(ctx, topic.ID); th.State != "closed" {
		t.Fatalf("state = %q, want closed", th.State)
	}
}

// A private thread is keyed by (topic, agent, anchor): the second open for the
// same anchor reuses the row, so there is never a second workspace for one turn.
func TestPrivateThreadIsUniquePerAnchor(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	ch := newChannel(t, st, "agent-a")
	topic := newTopic(t, st, ch.ID)

	first, err := st.OpenPrivateThread(ctx, topic.ID, "agent-a", "msg-1", "agent-a")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if first.ID != PrivateThreadID(topic.ID, "agent-a", "msg-1") {
		t.Fatalf("id = %q", first.ID)
	}
	again, err := st.OpenPrivateThread(ctx, topic.ID, "agent-a", "msg-1", "agent-a")
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if again.ID != first.ID || again.State != "open" {
		t.Fatalf("second open = %+v", again)
	}
	if n, _ := st.threads().CountDocuments(ctx, bson.D{}); n != 2 {
		t.Fatalf("threads = %d, want 2 (topic + one private)", n)
	}

	// Delivery of the next message closes the stale workspace first.
	if closed, err := st.CloseOpenPrivateThreads(ctx, topic.ID, "agent-a"); err != nil || closed != 1 {
		t.Fatalf("close open = %d, %v", closed, err)
	}
	if _, err := st.OpenPrivateThreadFor(ctx, topic.ID, "agent-a"); err != ErrThreadNotFound {
		t.Fatalf("open after close = %v, want ErrThreadNotFound", err)
	}
}

// The turn's process rows land in the private thread, not in the topic.
func TestAppendProcessGoesToThePrivateThread(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	ch := newChannel(t, st, "agent-a")
	topic := newTopic(t, st, ch.ID)
	priv, err := st.OpenPrivateThread(ctx, topic.ID, "agent-a", "msg-1", "agent-a")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	session := "conv:" + topic.ID + ":agent-a:v1"
	if err := st.AppendProcess(ctx, session, "agent-a", "thought", "let me read the file", "agent-a", 0); err != nil {
		t.Fatalf("process: %v", err)
	}
	rows, err := st.ListMessages(ctx, priv.ID, 10)
	if err != nil || len(rows) != 1 {
		t.Fatalf("private rows = %+v, %v", rows, err)
	}
	if rows[0].Kind != "thought" {
		t.Fatalf("kind = %q", rows[0].Kind)
	}
	if topicRows, _ := st.ListMessages(ctx, topic.ID, 10); len(topicRows) != 0 {
		t.Fatalf("the topic must stay empty, got %+v", topicRows)
	}
}

// A turn ends with one answer in the topic, the agent out of pending_agents and
// the private thread closed. Silence writes nothing; an error writes a system row.
func TestCompleteTurn(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	ch := newChannel(t, st, "agent-a", "agent-b")
	topic := newTopic(t, st, ch.ID)
	session := "conv:" + topic.ID + ":agent-a:v1"

	msg, err := st.AppendMessage(ctx, Message{ThreadID: topic.ID, AuthorKind: "human", AuthorID: "u1", Content: "go"})
	if err != nil {
		t.Fatalf("append: %v", err)
	}
	if err := st.MarkDelivered(ctx, msg.ID, []string{"agent-a", "agent-b"}); err != nil {
		t.Fatalf("mark: %v", err)
	}
	if _, err := st.OpenPrivateThread(ctx, topic.ID, "agent-a", msg.ID, "agent-a"); err != nil {
		t.Fatalf("open: %v", err)
	}
	if err := st.CompleteTurn(ctx, session, "agent-a", "done", "agent-a", false, "", ""); err != nil {
		t.Fatalf("complete: %v", err)
	}

	rows, _ := st.ListMessages(ctx, topic.ID, 10)
	if len(rows) != 2 || rows[1].AuthorKind != "agent" || rows[1].Content != "done" {
		t.Fatalf("topic rows = %+v", rows)
	}
	var anchor Message
	if err := st.messages().FindOne(ctx, map[string]any{"_id": msg.ID}).Decode(&anchor); err != nil {
		t.Fatalf("reload anchor: %v", err)
	}
	if len(anchor.PendingAgents) != 1 || anchor.PendingAgents[0] != "agent-b" {
		t.Fatalf("pending = %v, want [agent-b]", anchor.PendingAgents)
	}
	if priv, _ := st.GetThread(ctx, PrivateThreadID(topic.ID, "agent-a", msg.ID)); priv.State != "closed" {
		t.Fatalf("private state = %q", priv.State)
	}

	// Silent: no row, but the row stops waiting.
	sessionB := "conv:" + topic.ID + ":agent-b:v1"
	if _, err := st.OpenPrivateThread(ctx, topic.ID, "agent-b", msg.ID, "agent-b"); err != nil {
		t.Fatalf("open b: %v", err)
	}
	if err := st.CompleteTurn(ctx, sessionB, "agent-b", "", "agent-b", true, "", ""); err != nil {
		t.Fatalf("silent: %v", err)
	}
	if rows, _ := st.ListMessages(ctx, topic.ID, 10); len(rows) != 2 {
		t.Fatalf("silent wrote a row: %+v", rows)
	}

	// Error: one system row.
	msg2, _ := st.AppendMessage(ctx, Message{ThreadID: topic.ID, AuthorKind: "human", AuthorID: "u1", Content: "again"})
	if _, err := st.OpenPrivateThread(ctx, topic.ID, "agent-a", msg2.ID, "agent-a"); err != nil {
		t.Fatalf("open: %v", err)
	}
	if err := st.CompleteTurn(ctx, session, "agent-a", "", "agent-a", false, "rate_limited", "429"); err != nil {
		t.Fatalf("error complete: %v", err)
	}
	rows, _ = st.ListMessages(ctx, topic.ID, 10)
	last := rows[len(rows)-1]
	if last.Kind != "system" || last.AuthorKind != "system" {
		t.Fatalf("error row = %+v", last)
	}
}
