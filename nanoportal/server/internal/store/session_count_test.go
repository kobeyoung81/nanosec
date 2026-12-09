package store

import "testing"

// TestCountSessionsByAgent pins the unit the sidebar shows: a session is one
// chat_id. Two segments of the same conversation count once, a second chat_id
// counts again, an archived row is not a conversation, and another account's
// agents are not in the answer.
func TestCountSessionsByAgent(t *testing.T) {
	st := testStore(t)
	withTier(st, "pro")
	for _, a := range []AgentRecord{
		{ID: "a-1", UserID: "user-1", TypeID: "build"},
		{ID: "a-2", UserID: "user-1", TypeID: "build"},
		{ID: "b-1", UserID: "user-2", TypeID: "build"},
	} {
		if err := st.CreateAgent(a); err != nil {
			t.Fatalf("create %s: %v", a.ID, err)
		}
	}
	for _, rec := range []SessionRecord{
		{ID: "s1", AgentID: "a-1", AccountID: "user-1", ChatID: "c1", Channel: "web"},
		{ID: "s2", AgentID: "a-1", AccountID: "user-1", ChatID: "c1", Channel: "web"},
		{ID: "s3", AgentID: "a-1", AccountID: "user-1", ChatID: "c2", Channel: "web"},
		{ID: "s4", AgentID: "a-1", AccountID: "user-1", ChatID: "c3", Channel: "web", Status: "archived"},
		{ID: "s5", AgentID: "b-1", AccountID: "user-2", ChatID: "c9", Channel: "web"},
	} {
		if err := st.SaveSession(rec); err != nil {
			t.Fatalf("save %s: %v", rec.ID, err)
		}
	}

	got, err := st.CountSessionsByAgent("user-1")
	if err != nil {
		t.Fatalf("count: %v", err)
	}
	if got["a-1"] != 2 {
		t.Fatalf("a-1 = %d, want 2 (c1 twice as one, c2 once, archived excluded)", got["a-1"])
	}
	if got["a-2"] != 0 {
		t.Fatalf("a-2 = %d, want 0", got["a-2"])
	}
	if _, ok := got["b-1"]; ok {
		t.Fatalf("another account's agent leaked in: %+v", got)
	}
}
