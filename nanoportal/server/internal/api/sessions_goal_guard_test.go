package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/kobeyoung81/nanosec/nanoportal/server/internal/api"
	"github.com/kobeyoung81/nanosec/nanoportal/server/internal/repository"
	"github.com/kobeyoung81/nanosec/nanoportal/server/internal/store"
)

// goalsServer is the workspace's answer to "does this conversation still own an
// unfinished goal".
type goalsServer struct {
	statuses []string
}

func (g *goalsServer) start(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/goals/by-session") {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.URL.Query().Get("session_key") == "" || r.URL.Query().Get("user_id") == "" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		goals := make([]map[string]string, 0, len(g.statuses))
		for i, status := range g.statuses {
			goals = append(goals, map[string]string{"id": "g-" + string(rune('a'+i)), "status": status})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"goals": goals})
	}))
	t.Cleanup(srv.Close)
	return srv
}

// busServer records the inbound messages the portal posts.
type busServer struct {
	mu   sync.Mutex
	body []map[string]any
}

func (b *busServer) start(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/inbound" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		var payload map[string]any
		_ = json.NewDecoder(r.Body).Decode(&payload)
		b.mu.Lock()
		b.body = append(b.body, payload)
		b.mu.Unlock()
		w.WriteHeader(http.StatusAccepted)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func (b *busServer) content() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]string, 0, len(b.body))
	for _, payload := range b.body {
		out = append(out, payload["content"].(string))
	}
	return out
}

func archiveEnv(t *testing.T, goalStatuses []string) (*testEnv, *busServer, *fakeStore) {
	t.Helper()
	t.Setenv("NANOSEC_BUS_INTERNAL_TOKEN", "shared-token")
	goals := &goalsServer{statuses: goalStatuses}
	bus := &busServer{}
	st := newFakeStore()
	st.records["web:chat-1:v2"] = &store.SessionRecord{
		ID: "web:chat-1:v2", AgentID: "agent-1", AccountID: "test-admin",
		Channel: "web", ChatID: "chat-1", Status: "active",
	}
	env := newTestEnvWithStore(t, "user", api.Backends{
		BusURL:       bus.start(t).URL,
		WorkspaceURL: goals.start(t).URL,
	}, repository.NewSampleRepository(), st)
	return env, bus, st
}

// Deleting a conversation that still owns an unfinished goal is refused: the
// goal would keep dispatching rounds into it and the agent would recreate the
// session the reader just removed.
func TestArchiveSession_RefusedWhileAGoalIsUnfinished(t *testing.T) {
	env, bus, st := archiveEnv(t, []string{"running"})
	rec := doRequest(t, env.handler, http.MethodDelete, "/api/user/v1/sessions/web:chat-1:v2", "", env.token)
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409 (body %s)", rec.Code, rec.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body["code"] != "goal_active" || body["error"] != "goal_active" {
		t.Fatalf("body = %v, want code goal_active", body)
	}
	if got := st.records["web:chat-1:v2"].Status; got == "archived" {
		t.Fatal("the session was archived despite the refusal")
	}
	if sent := bus.content(); len(sent) != 0 {
		t.Fatalf("bus got %v, want nothing (nothing was stopped)", sent)
	}
}

// Without an unfinished goal the delete proceeds, and the in-flight turn is
// stopped first: a running turn has no idea its conversation went away.
func TestArchiveSession_StopsTheTurnThenArchives(t *testing.T) {
	env, bus, st := archiveEnv(t, nil)
	rec := doRequest(t, env.handler, http.MethodDelete, "/api/user/v1/sessions/web:chat-1:v2", "", env.token)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	if got := st.records["web:chat-1:v2"].Status; got != "archived" {
		t.Fatalf("session status = %q, want archived", got)
	}
	sent := bus.content()
	if len(sent) != 1 || sent[0] != "/stop" {
		t.Fatalf("bus got %v, want one /stop", sent)
	}
}

// A workspace that cannot answer must not block the delete: the dependency being
// down is not the reader's problem.
func TestArchiveSession_WorkspaceDownStillArchives(t *testing.T) {
	t.Setenv("NANOSEC_BUS_INTERNAL_TOKEN", "shared-token")
	bus := &busServer{}
	st := newFakeStore()
	st.records["web:chat-2:v1"] = &store.SessionRecord{
		ID: "web:chat-2:v1", AgentID: "agent-1", AccountID: "test-admin",
		Channel: "web", ChatID: "chat-2", Status: "active",
	}
	env := newTestEnvWithStore(t, "user", api.Backends{
		BusURL: bus.start(t).URL,
		// A closed listener: the workspace is unreachable.
		WorkspaceURL: "http://127.0.0.1:1",
	}, repository.NewSampleRepository(), st)
	rec := doRequest(t, env.handler, http.MethodDelete, "/api/user/v1/sessions/web:chat-2:v1", "", env.token)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	if got := st.records["web:chat-2:v1"].Status; got != "archived" {
		t.Fatalf("session status = %q, want archived", got)
	}
}
