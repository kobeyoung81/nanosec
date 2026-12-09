package api_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/kobeyoung81/nanosec/nanoportal/server/internal/store"
)

// Step 5: the list carries kind/super/session_count, and the detail carries the
// four keys' effective action. The count is conversations, not stored segments.
func TestMeAgentsFields(t *testing.T) {
	up, srv := newSuperUpstream(t, map[string][]map[string]string{
		"build": {{"pattern": "agent_manage", "action": "allow"}},
	})
	env := superEnv(t, up, srv)
	for _, rec := range []store.SessionRecord{
		{ID: "s1", AgentID: "a-1", ChatID: "c1", Status: "active"},
		{ID: "s2", AgentID: "a-1", ChatID: "c1", Status: "active"},
		{ID: "s3", AgentID: "a-1", ChatID: "c2", Status: "active"},
	} {
		rec := rec
		env.store.records[rec.ID] = &rec
	}

	rec := doRequest(t, env.handler, http.MethodGet, "/api/user/v1/me/agents", "", env.token)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	var agents []struct {
		ID           string `json:"id"`
		Kind         string `json:"kind"`
		Super        bool   `json:"super"`
		SessionCount int    `json:"session_count"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &agents); err != nil {
		t.Fatal(err)
	}

	byID := map[string]struct {
		ID           string `json:"id"`
		Kind         string `json:"kind"`
		Super        bool   `json:"super"`
		SessionCount int    `json:"session_count"`
	}{}
	for _, a := range agents {
		byID[a.ID] = a
	}
	ordinary, ok := byID["a-1"]
	if !ok {
		t.Fatalf("a-1 missing from the list: %+v", agents)
	}
	if ordinary.SessionCount != 2 {
		t.Fatalf("a-1 session_count = %d, want 2 (two chat ids, three segments)", ordinary.SessionCount)
	}
	genesis, ok := byID["g-1"]
	if !ok {
		t.Fatalf("g-1 missing from the list: %+v", agents)
	}
	if genesis.Kind != store.GenesisKind {
		t.Fatalf("g-1 kind = %q, want %q", genesis.Kind, store.GenesisKind)
	}
	if genesis.SessionCount != 0 {
		t.Fatalf("g-1 session_count = %d, want 0", genesis.SessionCount)
	}

	// The detail carries the composed action; the list deliberately does not.
	rec = doRequest(t, env.handler, http.MethodGet, "/api/user/v1/agents/a-1", "", env.token)
	if rec.Code != http.StatusOK {
		t.Fatalf("detail status = %d: %s", rec.Code, rec.Body.String())
	}
	var detail struct {
		Permissions map[string]string `json:"permissions"`
		SessionCount int              `json:"session_count"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	if detail.Permissions["agent_manage"] != "allow" {
		t.Fatalf("permissions = %v, want agent_manage=allow", detail.Permissions)
	}
}
