package api_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/kobeyoung81/nanosec/nanoportal/server/internal/api"
	"github.com/kobeyoung81/nanosec/nanoportal/server/internal/store"
)

// Deleting a conversation no longer asks the workspace about unfinished goals
// (AC-7): the retirement removed the guard and its backend entirely, so the
// archive always takes the stop-then-archive path.
func TestArchiveSession_NoGoalGuard(t *testing.T) {
	env := newTestEnv(t, "user", api.Backends{})
	const id = "web:chat-1"
	if err := env.store.SaveSession(store.SessionRecord{
		ID: id, AccountID: "test-admin", AgentID: "agent-1", Channel: "web", ChatID: "chat-1", Status: "active",
	}); err != nil {
		t.Fatalf("seed session: %v", err)
	}
	rec := doRequest(t, env.handler, http.MethodDelete, "/api/user/v1/sessions/"+id, "", env.token)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body["status"] != "archived" {
		t.Fatalf("status = %v, want archived", body["status"])
	}
	if strings.Contains(rec.Body.String(), "goal") {
		t.Fatalf("archive response still mentions a goal: %s", rec.Body.String())
	}
	got, _ := env.store.GetSessionMeta(id)
	if got == nil || got.Status != "archived" {
		t.Fatalf("session not archived: %+v", got)
	}
}
