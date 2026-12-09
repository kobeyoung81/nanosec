package store

import (
	"context"
	"errors"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// Pins are the sidebar's per-account order. What matters: the order survives a
// reload, an object the caller does not own is refused (it would be invisible
// state otherwise), and "never pinned" reads the same as "pinned nothing".
func TestAgentPinsRoundTrip(t *testing.T) {
	st := testStore(t)
	withTier(st, "free")
	for _, id := range []string{"a1", "a2", "a3"} {
		if err := st.CreateAgent(AgentRecord{ID: id, UserID: "user-1", TypeID: "build", DisplayName: id}); err != nil {
			t.Fatalf("create %s: %v", id, err)
		}
	}
	if err := st.CreateAgent(AgentRecord{ID: "b1", UserID: "user-2", TypeID: "build", DisplayName: "b1"}); err != nil {
		t.Fatalf("create b1: %v", err)
	}

	pins, err := st.ListAgentPins("user-1")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if pins == nil || len(pins) != 0 {
		t.Fatalf("pins before any write = %#v, want empty non-nil", pins)
	}

	// One list holds both kinds: an agent and a channel, in the user's order.
	if err := st.SetAgentPins("user-1", []AgentPin{
		{Kind: "channel", ID: "t-9"},
		{Kind: "agent", ID: "a3"},
		{Kind: "agent", ID: "a1"},
	}); err != nil {
		t.Fatalf("set: %v", err)
	}
	pins, err = st.ListAgentPins("user-1")
	if err != nil {
		t.Fatalf("list after set: %v", err)
	}
	want := []AgentPin{{Kind: "channel", ID: "t-9"}, {Kind: "agent", ID: "a3"}, {Kind: "agent", ID: "a1"}}
	if len(pins) != len(want) {
		t.Fatalf("pins = %#v, want %#v", pins, want)
	}
	for i := range want {
		if pins[i] != want[i] {
			t.Fatalf("pins = %#v, want %#v", pins, want)
		}
	}

	// A write replaces the list; it does not append.
	if err := st.SetAgentPins("user-1", []AgentPin{{Kind: "agent", ID: "a2"}}); err != nil {
		t.Fatalf("set again: %v", err)
	}
	if pins, _ := st.ListAgentPins("user-1"); len(pins) != 1 || pins[0].ID != "a2" {
		t.Fatalf("pins after replace = %#v, want [a2]", pins)
	}

	// Another account is untouched.
	if pins, _ := st.ListAgentPins("user-2"); len(pins) != 0 {
		t.Fatalf("user-2 pins = %#v, want empty", pins)
	}

	// An empty list clears the document, and reading it still answers [].
	if err := st.SetAgentPins("user-1", nil); err != nil {
		t.Fatalf("clear: %v", err)
	}
	if pins, err := st.ListAgentPins("user-1"); err != nil || pins == nil || len(pins) != 0 {
		t.Fatalf("pins after clear = %#v (err %v), want empty non-nil", pins, err)
	}
}

// A pin names an object the caller can see: someone else's agent, a repeated
// pair, an unknown kind or an empty id must be refused, and the stored list must
// not change.
func TestAgentPinsRejectsForeignAndRepeated(t *testing.T) {
	st := testStore(t)
	withTier(st, "free")
	for _, id := range []string{"a1", "a2"} {
		if err := st.CreateAgent(AgentRecord{ID: id, UserID: "user-1", TypeID: "build", DisplayName: id}); err != nil {
			t.Fatalf("create %s: %v", id, err)
		}
	}
	if err := st.CreateAgent(AgentRecord{ID: "b1", UserID: "user-2", TypeID: "build", DisplayName: "b1"}); err != nil {
		t.Fatalf("create b1: %v", err)
	}
	if err := st.SetAgentPins("user-1", []AgentPin{{Kind: "agent", ID: "a1"}}); err != nil {
		t.Fatalf("seed pins: %v", err)
	}

	cases := map[string][]AgentPin{
		"another user's agent": {{Kind: "agent", ID: "a1"}, {Kind: "agent", ID: "b1"}},
		"repeated pair":        {{Kind: "agent", ID: "a1"}, {Kind: "agent", ID: "a1"}},
		"same id, other kind":  {{Kind: "agent", ID: "a1"}, {Kind: "channel", ID: "a1"}, {Kind: "channel", ID: "a1"}},
		"unknown kind":         {{Kind: "group", ID: "g1"}},
		"empty id":             {{Kind: "agent", ID: ""}},
	}
	for name, pins := range cases {
		if err := st.SetAgentPins("user-1", pins); !errors.Is(err, ErrAgentPinInvalid) {
			t.Fatalf("%s: err = %v, want ErrAgentPinInvalid", name, err)
		}
	}

	// Refusals write nothing.
	pins, err := st.ListAgentPins("user-1")
	if err != nil || len(pins) != 1 || pins[0] != (AgentPin{Kind: "agent", ID: "a1"}) {
		t.Fatalf("pins = %#v (err %v), want the seeded [a1]", pins, err)
	}
}

// Rows written before channels could be pinned hold bare agent ids. They are
// read as agent pins, and the next write stores the object form.
func TestAgentPinsReadsLegacyStringIDs(t *testing.T) {
	st := testStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5_000_000_000)
	defer cancel()
	if _, err := st.DB().Collection(agentPinsCollection).InsertOne(ctx, bson.D{
		{Key: "_id", Value: "user-legacy"},
		{Key: "items", Value: bson.A{"a1", "a2"}},
	}); err != nil {
		t.Fatalf("seed legacy row: %v", err)
	}

	pins, err := st.ListAgentPins("user-legacy")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(pins) != 2 || pins[0] != (AgentPin{Kind: "agent", ID: "a1"}) || pins[1] != (AgentPin{Kind: "agent", ID: "a2"}) {
		t.Fatalf("legacy pins = %#v, want [agent:a1 agent:a2]", pins)
	}
}
