package dispatch

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestPostInbound pins the shape the bus expects: path, bearer token and the
// metadata the agent reads its mode and task id from.
func TestPostInbound(t *testing.T) {
	var gotMessage Message
	var gotPath, gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAuth = r.URL.Path, r.Header.Get("Authorization")
		_ = json.NewDecoder(r.Body).Decode(&gotMessage)
		w.WriteHeader(http.StatusAccepted)
	}))
	defer srv.Close()

	p := New(srv.URL, "tok")
	err := p.PostInbound(context.Background(), Message{
		UserID: "u1", AgentID: "a1", SessionID: "bu:wf:T1", Channel: "bu", ChatID: "wf:T1",
		Content:  "brief",
		Metadata: map[string]any{"source": "bu", "agent_mode": "build"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "/api/v1/inbound" {
		t.Fatalf("path = %q", gotPath)
	}
	if gotAuth != "Bearer tok" {
		t.Fatalf("auth = %q", gotAuth)
	}
	if gotMessage.AgentID != "a1" || gotMessage.ChatID != "wf:T1" || gotMessage.Channel != "bu" {
		t.Fatalf("message = %+v", gotMessage)
	}
	if gotMessage.Metadata["agent_mode"] != "build" || gotMessage.Metadata["source"] != "bu" {
		t.Fatalf("metadata = %+v", gotMessage.Metadata)
	}
}

func TestPostInboundReportsStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":"nope"}`))
	}))
	defer srv.Close()
	if err := New(srv.URL, "").PostInbound(context.Background(), Message{AgentID: "a"}); err == nil {
		t.Fatalf("want an error for a 500")
	}
}

func TestNewWithoutURLIsNil(t *testing.T) {
	if New("", "tok") != nil {
		t.Fatalf("an empty URL must disable dispatch")
	}
	var p *Poster
	if err := p.PostInbound(context.Background(), Message{}); err == nil {
		t.Fatalf("a nil poster must refuse")
	}
}
