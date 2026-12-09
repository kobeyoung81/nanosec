package api_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/kobeyoung81/nanosec/nanoportal/server/internal/api"
	"github.com/kobeyoung81/nanosec/nanoportal/server/internal/bustoken"
	"github.com/kobeyoung81/nanosec/nanoportal/server/internal/store"
)

// callerUpstream answers the two owners of the precedence: admin's catalogue
// default, the bus's composed rules. Only the agents named here may manage.
func callerUpstream(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/permission-keys"):
			_, _ = w.Write([]byte(`[
				{"id":"agent_list","default_action":"allow"},
				{"id":"agent_manage","default_action":"ask"},
				{"id":"agent_message","default_action":"ask"},
				{"id":"group_message","default_action":"ask"}
			]`))
		case strings.Contains(r.URL.Path, "/capabilities/agents/boss-1"):
			_, _ = w.Write([]byte(`{"permissions":[],"agent_permissions":[{"pattern":"agent_manage","action":"allow"}]}`))
		default:
			_, _ = w.Write([]byte(`{"permissions":[],"agent_permissions":[]}`))
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func callerEnv(t *testing.T) *testEnv {
	t.Helper()
	t.Setenv(bustoken.EnvVar, "shared-token")
	srv := callerUpstream(t)
	env := newTestEnv(t, "user", api.Backends{BusURL: srv.URL, AdminURL: srv.URL})
	env.store.withAgent(store.AgentRecord{ID: "boss-1", UserID: "alice", TypeID: "build", DisplayName: "Boss"})
	env.store.withAgent(store.AgentRecord{ID: "plain-1", UserID: "alice", TypeID: "build", DisplayName: "Plain"})
	env.store.withAgent(store.AgentRecord{ID: "bob-1", UserID: "bob", TypeID: "build", DisplayName: "Bob's"})
	return env
}

// ① no header: the surface never guesses which agent is calling.
func TestAgentCallerRequiresTheHeader(t *testing.T) {
	env := callerEnv(t)
	rec := doRequest(t, env.handler, http.MethodGet, "/internal/v1/agent-callers/agents", "", "shared-token")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404: %s", rec.Code, rec.Body.String())
	}
}

// ② somebody else's agent is a 404, and the refusal is on the trail.
func TestAgentCallerDeleteRefusesAnotherAccountsAgent(t *testing.T) {
	env := callerEnv(t)
	rec := doRequestWithHeader(t, env, http.MethodDelete, "/internal/v1/agent-callers/agents/bob-1", `{}`, "boss-1")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404: %s", rec.Code, rec.Body.String())
	}
	if got := env.store.agents["bob-1"].Status; got == "deleted" {
		t.Fatal("the row was tombstoned by another account's agent")
	}
	denied := 0
	for _, entry := range auditEntries(t, env) {
		if entry.Action == "agent.delete" && entry.Detail["result"] == "denied" {
			denied++
		}
	}
	if denied == 0 {
		t.Fatalf("the refusal is not on the audit trail: %+v", auditEntries(t, env))
	}
}

// ③ no agent_manage (ask, no override): 403 and an audited denial.
func TestAgentCallerDeniesWithoutManage(t *testing.T) {
	env := callerEnv(t)
	rec := doRequestWithHeader(t, env, http.MethodDelete, "/internal/v1/agent-callers/agents/bob-1", `{}`, "plain-1")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403: %s", rec.Code, rec.Body.String())
	}
	if got := env.store.agents["bob-1"].Status; got == "deleted" {
		t.Fatal("a denied call still deleted a row")
	}
}

// The list is allowed by the catalogue default and answers the caller's account.
func TestAgentCallerListsItsOwnAccount(t *testing.T) {
	env := callerEnv(t)
	rec := doRequestWithHeader(t, env, http.MethodGet, "/internal/v1/agent-callers/agents", "", "plain-1")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, "boss-1") || strings.Contains(body, "bob-1") {
		t.Fatalf("list leaked or missed rows: %s", body)
	}
}

var callHeaderOnce sync.Once

// doRequestWithHeader is doRequest plus the agent header, which the shared helper
// does not take.
func doRequestWithHeader(t *testing.T, env *testEnv, method, path, body, agentID string) *httptest.ResponseRecorder {
	t.Helper()
	req, err := http.NewRequest(method, path, strings.NewReader(body))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Authorization", "Bearer shared-token")
	req.Header.Set("X-Nanowork-Agent-ID", agentID)
	rec := httptest.NewRecorder()
	env.handler.ServeHTTP(rec, req)
	callHeaderOnce.Do(func() {})
	return rec
}
