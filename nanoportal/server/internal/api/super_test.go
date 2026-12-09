package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/kobeyoung81/nanosec/nanoportal/server/internal/api"
	"github.com/kobeyoung81/nanosec/nanoportal/server/internal/bustoken"
	"github.com/kobeyoung81/nanosec/nanoportal/server/internal/store"
)

// superUpstream is the bus's override document: one list per (agent, mode).
// It records every PUT so a test can see exactly what was written back, which is
// the whole risk of this endpoint — the bus replaces the list instead of merging.
type superUpstream struct {
	mu     sync.Mutex
	byMode map[string][]map[string]string
	writes []map[string]any
}

func newSuperUpstream(t *testing.T, initial map[string][]map[string]string) (*superUpstream, *httptest.Server) {
	t.Helper()
	up := &superUpstream{byMode: initial}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		mode := r.URL.Query().Get("type_id")
		if mode == "" {
			mode = "build"
		}
		up.mu.Lock()
		defer up.mu.Unlock()
		switch {
		case strings.HasSuffix(r.URL.Path, "/permission-keys"):
			_, _ = w.Write([]byte(`[
				{"id":"agent_list","default_action":"allow"},
				{"id":"agent_manage","default_action":"ask"},
				{"id":"agent_message","default_action":"ask"},
				{"id":"group_message","default_action":"ask"}
			]`))
		case r.Method == http.MethodPut && strings.HasSuffix(r.URL.Path, "/permissions"):
			var body struct {
				TypeID      string              `json:"type_id"`
				Permissions []map[string]string `json:"permissions"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body.TypeID != "" {
				mode = body.TypeID
			}
			up.byMode[mode] = body.Permissions
			up.writes = append(up.writes, map[string]any{"mode": mode, "count": len(body.Permissions)})
			_, _ = w.Write([]byte(`{"status":"updated"}`))
		case strings.Contains(r.URL.Path, "/capabilities/agents/"):
			rules := up.byMode[mode]
			if rules == nil {
				rules = []map[string]string{}
			}
			payload, _ := json.Marshal(map[string]any{
				"permissions":       []map[string]string{{"pattern": "bash", "action": "ask"}},
				"agent_permissions": rules,
			})
			_, _ = w.Write(payload)
		default:
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	t.Cleanup(srv.Close)
	return up, srv
}

func superEnv(t *testing.T, up *superUpstream, srv *httptest.Server) *testEnv {
	t.Helper()
	t.Setenv(bustoken.EnvVar, "shared-token")
	env := newTestEnv(t, "user", api.Backends{BusURL: srv.URL, AdminURL: srv.URL})
	env.store.withAgent(store.AgentRecord{ID: "a-1", UserID: "test-admin", TypeID: "build", DisplayName: "Ordinary"})
	env.store.withAgent(store.AgentRecord{ID: "g-1", UserID: "test-admin", TypeID: "build", DisplayName: "NanoSec", Kind: store.GenesisKind})
	env.store.withAgent(store.AgentRecord{ID: "bob-1", UserID: "bob", TypeID: "build", DisplayName: "Bob's"})
	return env
}

// A promotion writes the three grants and leaves every rule the user already set
// alone. This is the merge the bus's replace semantics makes mandatory.
func TestSuperGrantKeepsOtherRules(t *testing.T) {
	up, srv := newSuperUpstream(t, map[string][]map[string]string{
		"build": {{"pattern": "read", "action": "deny"}},
	})
	env := superEnv(t, up, srv)

	rec := doRequest(t, env.handler, http.MethodPut, "/api/user/v1/agents/a-1/super", "", env.token)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}

	want := map[string]string{
		"read": "deny", "agent_manage": "allow", "agent_message": "allow", "group_message": "allow",
	}
	got := rulesByPattern(up.byMode["build"])
	if len(got) != len(want) {
		t.Fatalf("rules = %v, want %v", got, want)
	}
	for pattern, action := range want {
		if got[pattern] != action {
			t.Fatalf("%s = %q, want %q (all: %v)", pattern, got[pattern], action, got)
		}
	}
	if !env.store.agents["a-1"].Super {
		t.Fatal("the super flag was not written on the agent row")
	}

	// What the runtime actually reads: the composed rules must now answer allow.
	rec = doRequest(t, env.handler, http.MethodGet,
		"/internal/v1/agents/a-1/effective-permissions?user_id=test-admin&type_id=build", "", "shared-token")
	if rec.Code != http.StatusOK {
		t.Fatalf("effective status = %d: %s", rec.Code, rec.Body.String())
	}
	var effective struct {
		Effective map[string]string `json:"effective"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &effective); err != nil {
		t.Fatal(err)
	}
	if effective.Effective["agent_manage"] != "allow" {
		t.Fatalf("agent_manage = %q, want allow (all: %v)", effective.Effective["agent_manage"], effective.Effective)
	}
}

// Revoking removes exactly the three grants and keeps the rest.
func TestSuperRevokeRestoresTheBelt(t *testing.T) {
	up, srv := newSuperUpstream(t, map[string][]map[string]string{
		"build": {
			{"pattern": "read", "action": "deny"},
			{"pattern": "agent_manage", "action": "allow"},
			{"pattern": "agent_message", "action": "allow"},
			{"pattern": "group_message", "action": "allow"},
		},
	})
	env := superEnv(t, up, srv)
	env.store.agents["a-1"] = func() store.AgentRecord { a := env.store.agents["a-1"]; a.Super = true; return a }()

	rec := doRequest(t, env.handler, http.MethodDelete, "/api/user/v1/agents/a-1/super", "", env.token)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	got := rulesByPattern(up.byMode["build"])
	if len(got) != 1 || got["read"] != "deny" {
		t.Fatalf("rules = %v, want only read=deny", got)
	}
	if env.store.agents["a-1"].Super {
		t.Fatal("the super flag was not cleared")
	}

	rec = doRequest(t, env.handler, http.MethodGet,
		"/internal/v1/agents/a-1/effective-permissions?user_id=test-admin&type_id=build", "", "shared-token")
	var effective struct {
		Effective map[string]string `json:"effective"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &effective); err != nil {
		t.Fatal(err)
	}
	if effective.Effective["agent_manage"] != "ask" {
		t.Fatalf("agent_manage = %q, want the catalog default ask", effective.Effective["agent_manage"])
	}
}

func TestSuperRefusesGenesis(t *testing.T) {
	up, srv := newSuperUpstream(t, nil)
	env := superEnv(t, up, srv)

	rec := doRequest(t, env.handler, http.MethodPut, "/api/user/v1/agents/g-1/super", "", env.token)
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409: %s", rec.Code, rec.Body.String())
	}
	if len(up.writes) != 0 {
		t.Fatalf("a refused promotion still wrote %d override list(s)", len(up.writes))
	}
}

func TestSuperRefusesAnotherAccount(t *testing.T) {
	up, srv := newSuperUpstream(t, nil)
	env := superEnv(t, up, srv)

	rec := doRequest(t, env.handler, http.MethodPut, "/api/user/v1/agents/bob-1/super", "", env.token)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404: %s", rec.Code, rec.Body.String())
	}
}

func rulesByPattern(rules []map[string]string) map[string]string {
	out := make(map[string]string, len(rules))
	for _, rule := range rules {
		out[rule["pattern"]] = rule["action"]
	}
	return out
}
