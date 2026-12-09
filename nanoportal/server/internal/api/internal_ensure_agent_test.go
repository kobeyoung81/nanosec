package api_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/kobeyoung81/nanosec/nanoportal/server/internal/api"
	"github.com/kobeyoung81/nanosec/nanoportal/server/internal/bustoken"
	"github.com/kobeyoung81/nanosec/nanoportal/server/internal/store"
)

// The onboarding path asks the portal to make sure a brand-new account has its
// built-in agent. It is idempotent, and it reports whether it created anything so
// the caller can tell a no-op from a first creation.
func TestInternalEnsureAgentCreatesThenReuses(t *testing.T) {
	t.Setenv(bustoken.EnvVar, "shared-token")
	env := newTestEnv(t, "user", api.Backends{})

	rec := doRequest(t, env.handler, http.MethodPost, "/internal/v1/users/alice/agents/ensure", `{}`, "shared-token")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (%s)", rec.Code, rec.Body.String())
	}
	var first struct {
		AgentID string `json:"agent_id"`
		Created bool   `json:"created"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &first); err != nil {
		t.Fatalf("decode: %v (%s)", err, rec.Body.String())
	}
	if first.AgentID != "alice-nanosec" || !first.Created {
		t.Fatalf("first ensure = %+v, want alice-nanosec created", first)
	}

	rec = doRequest(t, env.handler, http.MethodPost, "/internal/v1/users/alice/agents/ensure", `{}`, "shared-token")
	var second struct {
		AgentID string `json:"agent_id"`
		Created bool   `json:"created"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &second); err != nil {
		t.Fatalf("decode: %v (%s)", err, rec.Body.String())
	}
	if second.AgentID != first.AgentID || second.Created {
		t.Fatalf("second ensure = %+v, want the same agent and created=false", second)
	}

	// The row really exists in the store the handlers write to.
	got, err := env.store.GetAgent(first.AgentID)
	if err != nil || got == nil {
		t.Fatalf("get agent: %v %v", got, err)
	}
	if got.UserID != "alice" || got.Status == "deleted" {
		t.Fatalf("agent = %+v", got)
	}
}

// The built-in agent is part of the account, not a replacement for what the user
// made: an account that already has agents still gets its NanoSec, and the ones
// it made stay where they are.
func TestInternalEnsureAgentAddsBesideExistingAgents(t *testing.T) {
	t.Setenv(bustoken.EnvVar, "shared-token")
	env := newTestEnv(t, "user", api.Backends{})
	env.store.withAgent(store.AgentRecord{ID: "mine", UserID: "alice", TypeID: "plan", Status: "ready"})

	rec := doRequest(t, env.handler, http.MethodPost, "/internal/v1/users/alice/agents/ensure", `{}`, "shared-token")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (%s)", rec.Code, rec.Body.String())
	}
	var out struct {
		AgentID string `json:"agent_id"`
		Created bool   `json:"created"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if out.AgentID != "alice-nanosec" || !out.Created {
		t.Fatalf("ensure = %+v, want (alice-nanosec, true)", out)
	}
	if _, kept := env.store.agents["mine"]; !kept {
		t.Fatal("the account's own agent was removed")
	}
}

// The route is internal: it needs the shared token, not a user token.
func TestInternalEnsureAgentRequiresTheSharedToken(t *testing.T) {
	t.Setenv(bustoken.EnvVar, "shared-token")
	env := newTestEnv(t, "admin", api.Backends{})

	// A real user JWT is not enough.
	rec := doRequest(t, env.handler, http.MethodPost, "/internal/v1/users/alice/agents/ensure", `{}`, env.token)
	if rec.Code == http.StatusOK {
		t.Fatalf("a user token was accepted for an internal call (%s)", rec.Body.String())
	}
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
}
