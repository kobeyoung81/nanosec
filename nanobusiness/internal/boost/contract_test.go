package boost

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/kobeyoung81/nanosec/nanoprotocol"
)

// TestContract pins the parts of the protocol this module depends on. If another
// team renames a field or moves the metadata, this fails before a container does.
func TestContract(t *testing.T) {
	t.Run("inbound keys", func(t *testing.T) {
		msg := BuildInbound(Dispatch{
			OrgID: "u:1", BUID: "bu", WorkflowID: "wf", TaskID: "abc123",
			AgentID: "a-1", OwnerID: "u:1", Content: "do it", ClaimToken: "tok",
			Deadline: time.Unix(1_700_000_000, 0),
		})
		raw, err := json.Marshal(msg)
		if err != nil {
			t.Fatal(err)
		}
		var got map[string]json.RawMessage
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Fatal(err)
		}
		for _, key := range []string{
			"user_id", "agent_id", "session_id", "channel", "chat_id",
			"sender_id", "content", "metadata", "timestamp",
		} {
			if _, ok := got[key]; !ok {
				t.Fatalf("InboundMessage lost the %q key: %s", key, raw)
			}
		}
	})

	t.Run("metadata bu block", func(t *testing.T) {
		msg := BuildInbound(Dispatch{WorkflowID: "wf", TaskID: "t", BUID: "bu"})
		bu, ok := msg.Metadata["bu"].(map[string]any)
		if !ok {
			t.Fatalf("metadata.bu is %T", msg.Metadata["bu"])
		}
		for _, key := range MetadataKeys {
			if _, ok := bu[key]; !ok {
				t.Fatalf("metadata.bu lost %q", key)
			}
		}
		if bu["claim_required"] != true {
			t.Fatalf("claim_required = %v", bu["claim_required"])
		}
	})

	t.Run("channel and session", func(t *testing.T) {
		msg := BuildInbound(Dispatch{WorkflowID: "wf", TaskID: "abc123"})
		if msg.Channel != "bu" {
			t.Fatalf("channel %q", msg.Channel)
		}
		if msg.ChatID != "abc123" || msg.SessionID != "bu:wf:abc123" {
			t.Fatalf("chat %q session %q", msg.ChatID, msg.SessionID)
		}
	})

	t.Run("session suffix is not mistaken for a version", func(t *testing.T) {
		// The agent's session parser splits on the last ":v<digits>". A hex task
		// id cannot look like that, but a definition id could; keep the check so
		// a future change to the format is noticed.
		id := SessionID("v2", "abc123")
		if id != "bu:v2:abc123" {
			t.Fatalf("session %q", id)
		}
	})

	t.Run("nanoprotocol still has the fields", func(t *testing.T) {
		var m nanoprotocol.InboundMessage
		m.Channel = "bu"
		m.Metadata = map[string]any{"bu": map[string]any{"task_id": "t"}}
		b, _ := json.Marshal(m)
		if len(b) == 0 {
			t.Fatal("marshal failed")
		}
	})
}
