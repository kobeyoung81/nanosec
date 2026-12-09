package store

import (
	"context"
	"testing"
)

// One pair of agents has one direct channel, whatever order the callers name
// them in. The id is deterministic so two concurrent calls cannot create two.
func TestEnsureDirectChannelIsOnePerPair(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()

	first, err := st.EnsureDirectChannel(ctx, "u1", "agent-b", "agent-a", "B", "A")
	if err != nil {
		t.Fatalf("ensure: %v", err)
	}
	if want := DirectChannelID("u1", "agent-a", "agent-b"); first.ID != want {
		t.Fatalf("id = %q, want %q", first.ID, want)
	}
	if first.Kind != "private" || first.OwnerID != "u1" {
		t.Fatalf("channel = %+v, want a private channel of u1", first)
	}

	members, err := st.ListMembers(ctx, first.ID)
	if err != nil {
		t.Fatalf("members: %v", err)
	}
	if len(members) != 2 {
		t.Fatalf("members = %d, want 2: %+v", len(members), members)
	}
	seen := map[string]string{}
	for _, m := range members {
		if m.MemberKind != "agent" {
			t.Errorf("member %s kind = %q, want agent", m.MemberID, m.MemberKind)
		}
		seen[m.MemberID] = m.DisplayName
	}
	if seen["agent-a"] != "A" || seen["agent-b"] != "B" {
		t.Errorf("names = %v, want the snapshots A and B", seen)
	}

	again, err := st.EnsureDirectChannel(ctx, "u1", "agent-a", "agent-b", "A", "B")
	if err != nil {
		t.Fatalf("ensure again: %v", err)
	}
	if again.ID != first.ID {
		t.Fatalf("second call made a new channel: %q != %q", again.ID, first.ID)
	}
	members, _ = st.ListMembers(ctx, again.ID)
	if len(members) != 2 {
		t.Fatalf("members after a second call = %d, want 2 (add is idempotent)", len(members))
	}

	if _, err := st.EnsureDirectChannel(ctx, "u1", "agent-a", "agent-a", "A", "A"); err == nil {
		t.Fatal("a channel with itself was accepted")
	}
}

// TopicFromSessionKey is what lets a goal find its topic: the base key and a
// dispatched (versioned) key name the same topic.
func TestTopicFromSessionKey(t *testing.T) {
	cases := []struct {
		key   string
		topic string
		ok    bool
	}{
		{"conv:t1:agent-a", "t1", true},
		{"conv:t1:agent-a:v1", "t1", true},
		{"conv:t1:agent-a:v12", "t1", true},
		{"web:chat-1", "", false},
		{"thread:t1:agent-a:v1", "", false},
		{"conv::agent-a", "", false},
		{"conv:t1", "", false},
	}
	for _, c := range cases {
		topic, ok := TopicFromSessionKey(c.key)
		if ok != c.ok || topic != c.topic {
			t.Errorf("TopicFromSessionKey(%q) = (%q, %v), want (%q, %v)", c.key, topic, ok, c.topic, c.ok)
		}
	}
}

// A private channel is only an agent-to-agent DM when nobody else is in it.
func TestIsAgentDirectChannel(t *testing.T) {
	agent := func(id string) Member { return Member{MemberKind: "agent", MemberID: id} }
	human := Member{MemberKind: "human", MemberID: "u1"}
	cases := []struct {
		name    string
		kind    string
		members []Member
		want    bool
	}{
		{"two agents", "private", []Member{agent("a"), agent("b")}, true},
		{"a person is in it", "private", []Member{human, agent("a")}, false},
		{"a group of two agents", "group", []Member{agent("a"), agent("b")}, false},
		{"one agent", "private", []Member{agent("a")}, false},
		{"three agents", "private", []Member{agent("a"), agent("b"), agent("c")}, false},
	}
	for _, c := range cases {
		if got := IsAgentDirectChannel(c.kind, c.members); got != c.want {
			t.Errorf("%s: IsAgentDirectChannel = %v, want %v", c.name, got, c.want)
		}
	}
}
