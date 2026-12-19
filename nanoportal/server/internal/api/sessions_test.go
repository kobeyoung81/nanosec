package api_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/kobeyoung81/nanosec/nanoportal/server/internal/api"
	"github.com/kobeyoung81/nanosec/nanoportal/server/internal/repository"
	"github.com/kobeyoung81/nanosec/nanoportal/server/internal/store"
)

func sessionsEnv(t *testing.T) *testEnv {
	t.Helper()
	st := newFakeStore()
	st.withAgent(store.AgentRecord{ID: "agent-1", UserID: "test-admin", TypeID: "build"})
	st.records["web:waiting"] = &store.SessionRecord{
		ID: "web:waiting", AgentID: "agent-1", AccountID: "test-admin",
		Channel: "web", ChatID: "waiting", Status: "active",
		Meta: `{"_pending_question":"{\"id\":\"q1\",\"questions\":[{\"question\":\"which?\"}]}","_question_queue":"[{\"content\":\"a\"},{\"content\":\"b\"}]"}`,
	}
	st.records["web:idle"] = &store.SessionRecord{
		ID: "web:idle", AgentID: "agent-1", AccountID: "test-admin",
		Channel: "web", ChatID: "idle", Status: "active",
		Meta: `{"_pending_question":"","_question_queue":""}`,
	}
	st.records["web:badqueue"] = &store.SessionRecord{
		ID: "web:badqueue", AgentID: "agent-1", AccountID: "test-admin",
		Channel: "web", ChatID: "badqueue", Status: "active",
		Meta: `{"_pending_question":"","_question_queue":"not-json"}`,
	}
	return newTestEnvWithStore(t, "user", api.Backends{}, repository.NewSampleRepository(), st)
}

type sessionsAnswer struct {
	Sessions []struct {
		ID             string `json:"id"`
		AwaitingAnswer bool   `json:"awaiting_answer"`
		QueuedMessages int    `json:"queued_messages"`
	} `json:"sessions"`
}

func TestHandleAgentSessions_ReportsWaitingAndQueued(t *testing.T) {
	env := sessionsEnv(t)
	rec := doRequest(t, env.handler, http.MethodGet, "/api/user/v1/agents/agent-1/sessions", "", env.token)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}
	var body sessionsAnswer
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	byID := map[string]struct {
		awaiting bool
		queued   int
	}{}
	for _, s := range body.Sessions {
		byID[s.ID] = struct {
			awaiting bool
			queued   int
		}{s.AwaitingAnswer, s.QueuedMessages}
	}
	if got := byID["web:waiting"]; !got.awaiting || got.queued != 2 {
		t.Fatalf("waiting session = %+v, want awaiting=true queued=2", got)
	}
	if got := byID["web:idle"]; got.awaiting || got.queued != 0 {
		t.Fatalf("idle session = %+v, want awaiting=false queued=0", got)
	}
	if got := byID["web:badqueue"]; got.awaiting || got.queued != 0 {
		t.Fatalf("bad queue session = %+v, want queued=0", got)
	}
}

func TestHandleAgentSessions_IdleHasNoWaiting(t *testing.T) {
	env := sessionsEnv(t)
	rec := doRequest(t, env.handler, http.MethodGet, "/api/user/v1/agents/agent-1/sessions", "", env.token)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	var body sessionsAnswer
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	for _, s := range body.Sessions {
		if s.ID != "web:idle" {
			continue
		}
		if s.AwaitingAnswer || s.QueuedMessages != 0 {
			t.Fatalf("idle row = %+v", s)
		}
		return
	}
	t.Fatal("idle session missing from the list")
}
