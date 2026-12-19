package session

import (
	"encoding/json"
	"testing"

	"github.com/kobeyoung81/nanosec/nanoagent/internal/provider"
	"github.com/kobeyoung81/nanosec/nanoprotocol"
)

func TestQueuedSessions(t *testing.T) {
	dir := t.TempDir()
	st, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	queued := st.GetOrCreate("web:q1")
	queued.SetMeta("_pending_question", `{"id":"q1"}`)
	raw, _ := json.Marshal([]nanoprotocol.InboundMessage{{SessionID: "web:q1", Content: "one"}, {SessionID: "web:q1", Content: "two"}})
	queued.SetMeta("_question_queue", string(raw))
	if err := st.Save(queued); err != nil {
		t.Fatal(err)
	}

	plain := st.GetOrCreate("web:p1")
	plain.AddMessage(provider.Message{Role: "user", Content: "hi"})
	if err := st.Save(plain); err != nil {
		t.Fatal(err)
	}

	bad := st.GetOrCreate("web:b1")
	bad.SetMeta("_question_queue", "not-json")
	if err := st.Save(bad); err != nil {
		t.Fatal(err)
	}

	ids, err := st.SessionIDs()
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 3 {
		t.Fatalf("ids = %v", ids)
	}
	got, err := st.QueuedSessions()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].SessionID != "web:q1" || len(got[0].Messages) != 2 {
		t.Fatalf("queued sessions = %+v", got)
	}
	if got[0].Messages[0].Content != "one" || got[0].Messages[1].Content != "two" {
		t.Fatalf("messages = %+v", got[0].Messages)
	}
}
