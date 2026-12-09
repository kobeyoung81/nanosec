package agentadmin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// call is one request the client made, body included: the direct message is a
// body assertion, not a path one.
type call struct {
	Method string
	Path   string
	Body   map[string]any
}

// fakeWorkspace answers the conversation domain's direct-message endpoint.
func fakeWorkspace(t *testing.T) (*httptest.Server, *[]call) {
	t.Helper()
	var calls []call
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c := call{Method: r.Method, Path: r.URL.Path}
		if r.Method == http.MethodPost {
			_ = json.NewDecoder(r.Body).Decode(&c.Body)
		}
		calls = append(calls, c)
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost && r.URL.Path == "/internal/v1/conv/direct-messages" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"channel_id": "dm:user-1:agent-1:agent-2", "topic_id": "topic-42",
				"message_id": "m-1", "delivered": 1,
			})
			return
		}
		t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(srv.Close)
	return srv, &calls
}

// fakePortal answers this account's agent list; the management calls other than
// SendMessage use it, so the client is built with a real portal base.
func fakePortal(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[]`))
	}))
	t.Cleanup(srv.Close)
	return srv
}

// A message to another agent is one call to the conversation domain, naming
// both agents and the owner; the answer is the topic it landed in.
func TestSendMessageGoesThroughTheConversationDomain(t *testing.T) {
	ws, calls := fakeWorkspace(t)
	client := New(fakePortal(t).URL, ws.URL, "token", "agent-1")

	topic, err := client.SendMessage(context.Background(), "user-1", "agent-2", "ping")
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	if topic != "topic-42" {
		t.Fatalf("topic = %q, want topic-42", topic)
	}
	if len(*calls) != 1 {
		t.Fatalf("calls = %v, want one", *calls)
	}
	got := (*calls)[0]
	if got.Method != http.MethodPost || got.Path != "/internal/v1/conv/direct-messages" {
		t.Fatalf("call = %s %s", got.Method, got.Path)
	}
	want := map[string]string{
		"owner_id": "user-1", "from_agent_id": "agent-1", "to_agent_id": "agent-2", "content": "ping",
	}
	for key, value := range want {
		if got.Body[key] != value {
			t.Errorf("body[%q] = %v, want %q (body %v)", key, got.Body[key], value, got.Body)
		}
	}
}

// No workspace base means no place to send: say so instead of posting nowhere.
func TestSendMessageNeedsAWorkspace(t *testing.T) {
	client := New(fakePortal(t).URL, "", "token", "agent-1")
	if _, err := client.SendMessage(context.Background(), "user-1", "agent-2", "ping"); err == nil {
		t.Fatal("a client without a workspace base sent a message")
	}
}
