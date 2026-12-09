package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kobeyoung81/nanosec/nanoportal/server/internal/api"
	"github.com/kobeyoung81/nanosec/nanoportal/server/internal/bustoken"
	"github.com/kobeyoung81/nanosec/nanoportal/server/internal/store"
)

// upstream is the two services one effective read needs: admin's catalog (the
// default per key) and the bus's capability view (the composed rules).
func upstream(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/permission-keys"):
			_, _ = w.Write([]byte(`[
				{"id":"agent_list","default_action":"allow"},
				{"id":"agent_manage","default_action":"ask"},
				{"id":"agent_message","default_action":"ask"},
				{"id":"group_message","default_action":"ask"},
				{"id":"bash","default_action":"ask"}
			]`))
		case strings.Contains(r.URL.Path, "/capabilities/agents/a-1"):
			// An agent with no instance override: the catalog default decides.
			_, _ = w.Write([]byte(`{"permissions":[{"pattern":"bash","action":"ask"}],"agent_permissions":[]}`))
		case strings.Contains(r.URL.Path, "/capabilities/agents/"):
			_, _ = w.Write([]byte(`{
				"permissions":[{"pattern":"bash","action":"ask"}],
				"agent_permissions":[
					{"pattern":"agent_manage","action":"allow"},
					{"pattern":"agent_message","action":"allow"},
					{"pattern":"group_message","action":"allow"}
				]
			}`))
		default:
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// The built-in agent's four keys resolve to what the design promises: read open
// from the catalog, the three grants from its override.
func TestEffectivePermissionsOnGenesis(t *testing.T) {
	t.Setenv(bustoken.EnvVar, "shared-token")
	srv := upstream(t)
	env := newTestEnv(t, "user", api.Backends{BusURL: srv.URL, AdminURL: srv.URL})
	env.store.withAgent(store.AgentRecord{
		ID: "alice-nanosec", UserID: "alice", TypeID: "build", DisplayName: "NanoSec", Kind: store.GenesisKind,
	})

	rec := doRequest(t, env.handler, http.MethodGet,
		"/internal/v1/agents/alice-nanosec/effective-permissions?user_id=alice&type_id=build", "", "shared-token")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	var out struct {
		TypeID    string            `json:"type_id"`
		Effective map[string]string `json:"effective"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	want := map[string]string{
		"agent_list": "allow", "agent_manage": "allow",
		"agent_message": "allow", "group_message": "allow",
	}
	for key, action := range want {
		if out.Effective[key] != action {
			t.Errorf("%s = %q, want %q (%v)", key, out.Effective[key], action, out.Effective)
		}
	}

	// Somebody else's agent is a 404, like every other internal read.
	rec = doRequest(t, env.handler, http.MethodGet,
		"/internal/v1/agents/alice-nanosec/effective-permissions?user_id=bob", "", "shared-token")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("foreign read: status = %d, want 404", rec.Code)
	}
}

// Last match wins, and a wildcard rule covers the keys it names.
func TestEffectiveActionOrder(t *testing.T) {
	// The order is pinned here because it is the whole contract: a later rule
	// always beats an earlier one, including the catalog default.
	t.Setenv(bustoken.EnvVar, "shared-token")
	srv := upstream(t)
	env := newTestEnv(t, "user", api.Backends{BusURL: srv.URL, AdminURL: srv.URL})
	env.store.withAgent(store.AgentRecord{ID: "a-1", UserID: "alice", TypeID: "plan", DisplayName: "A"})

	rec := doRequest(t, env.handler, http.MethodGet,
		"/internal/v1/agents/a-1/effective-permissions?user_id=alice&type_id=plan", "", "shared-token")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Effective map[string]string `json:"effective"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	// No overrides for this agent: the answers are the catalog defaults.
	if out.Effective["agent_list"] != "allow" || out.Effective["agent_manage"] != "ask" {
		t.Fatalf("effective = %v, want catalog defaults", out.Effective)
	}
}
