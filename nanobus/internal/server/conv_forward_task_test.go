package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/kobeyoung81/nanosec/nanobus/internal/workspaceclient"
)

// The bu channel is a task, not a chat: its process rows must reach the
// workspace with the owner that dispatched the task, because the thread has no
// channel to hang under.
func TestOutboundChunkForwardsBuProcessWithUserID(t *testing.T) {
	var mu sync.Mutex
	var gotPath string
	var gotBody map[string]any
	ws := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		gotPath = r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		mu.Unlock()
		w.WriteHeader(http.StatusAccepted)
	}))
	defer ws.Close()

	s := wireServer(t)
	s.workspace = workspaceclient.New(ws.URL, "token")
	ts := httptest.NewServer(restMux(t, s))
	defer ts.Close()

	body := `{"message_id":"m1","agent_id":"architect-1","user_id":"u-1","channel":"bu","chat_id":"wf_1:R1","session_id":"bu:wf_1:wf_1:R1","kind":"tool_use","content":"{}"}`
	resp, err := http.Post(ts.URL+"/api/v1/outbound/chunk", "application/json", bytes.NewReader([]byte(body)))
	if err != nil {
		t.Fatalf("post chunk: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("status = %d, want 202", resp.StatusCode)
	}

	mu.Lock()
	defer mu.Unlock()
	if gotPath != "/internal/v1/conv/process" {
		t.Fatalf("forwarded to %q, want /internal/v1/conv/process", gotPath)
	}
	if gotBody["user_id"] != "u-1" {
		t.Fatalf("user_id = %v, want u-1", gotBody["user_id"])
	}
	if gotBody["session_id"] != "bu:wf_1:wf_1:R1" {
		t.Fatalf("session_id = %v", gotBody["session_id"])
	}
}

// A web turn keeps its old path: no process rows are forwarded for a channel
// that has no private thread.
func TestOutboundChunkDoesNotForwardWebProcess(t *testing.T) {
	called := false
	ws := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusAccepted)
	}))
	defer ws.Close()

	s := wireServer(t)
	s.workspace = workspaceclient.New(ws.URL, "token")
	ts := httptest.NewServer(restMux(t, s))
	defer ts.Close()

	body := `{"message_id":"m1","agent_id":"a1","user_id":"u1","channel":"web","chat_id":"c1","session_id":"web:c1:v1","kind":"thought","content":"hmm"}`
	resp, err := http.Post(ts.URL+"/api/v1/outbound/chunk", "application/json", bytes.NewReader([]byte(body)))
	if err != nil {
		t.Fatalf("post chunk: %v", err)
	}
	resp.Body.Close()
	if called {
		t.Fatal("a web chunk was forwarded to the conversation domain")
	}
}

// A bu task's answer is written to the task thread, not dropped with the stream.
func TestOutboundCompleteForwardsBuResult(t *testing.T) {
	var mu sync.Mutex
	var gotPath string
	var gotBody map[string]any
	ws := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		gotPath = r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		mu.Unlock()
		w.WriteHeader(http.StatusAccepted)
	}))
	defer ws.Close()

	s := wireServer(t)
	s.workspace = workspaceclient.New(ws.URL, "token")
	ts := httptest.NewServer(restMux(t, s))
	defer ts.Close()

	body := `{"message_id":"m1","agent_id":"architect-1","user_id":"u-1","channel":"bu","chat_id":"wf_1:R1","session_id":"bu:wf_1:wf_1:R1","full_content":"done"}`
	resp, err := http.Post(ts.URL+"/api/v1/outbound/complete", "application/json", bytes.NewReader([]byte(body)))
	if err != nil {
		t.Fatalf("post complete: %v", err)
	}
	resp.Body.Close()

	mu.Lock()
	defer mu.Unlock()
	if gotPath != "/internal/v1/conv/task-complete" {
		t.Fatalf("forwarded to %q, want /internal/v1/conv/task-complete", gotPath)
	}
	if gotBody["content"] != "done" {
		t.Fatalf("content = %v", gotBody["content"])
	}
}
