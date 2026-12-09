package api_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/kobeyoung81/nanosec/nanoportal/server/internal/api"
	"github.com/kobeyoung81/nanosec/nanoportal/server/internal/store"
)

// A brand-new account's first look at its agents must already carry the built-in
// one: the sidebar is the first thing a signup sees, and an empty list there
// reads as "the product is broken", not "wait a moment".
func TestMeAgentsEnsuresTheGenesisAgent(t *testing.T) {
	env := newTestEnv(t, "user", api.Backends{})

	rec := doRequest(t, env.handler, http.MethodGet, "/api/user/v1/me/agents", "", env.token)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	var agents []struct {
		ID          string `json:"id"`
		Kind        string `json:"kind"`
		TypeID      string `json:"type_id"`
		DisplayName string `json:"display_name"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &agents); err != nil {
		t.Fatalf("decode: %v (%s)", err, rec.Body.String())
	}
	if len(agents) != 1 {
		t.Fatalf("agents = %d, want exactly the genesis one", len(agents))
	}
	got := agents[0]
	if got.Kind != "genesis" || got.TypeID != "build" || got.DisplayName != "NanoSec" {
		t.Fatalf("genesis = %+v, want kind=genesis type=build name=NanoSec", got)
	}

	// A second read answers the same row and creates nothing new.
	rec = doRequest(t, env.handler, http.MethodGet, "/api/user/v1/me/agents", "", env.token)
	if err := json.Unmarshal(rec.Body.Bytes(), &agents); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(agents) != 1 || agents[0].ID != got.ID {
		t.Fatalf("agents after a second read = %+v, want the same single genesis", agents)
	}
}

// The protection reaches the HTTP surface as 409 with the reason, which is what
// the console reads to hide the delete entry.
func TestDeleteGenesisAnswers409(t *testing.T) {
	env := newTestEnv(t, "user", api.Backends{})
	env.store.withAgent(store.AgentRecord{
		ID: "test-admin-nanosec", UserID: "test-admin", TypeID: "build",
		DisplayName: "NanoSec", Kind: store.GenesisKind,
	})

	rec := doRequest(t, env.handler, http.MethodDelete, "/api/user/v1/agents/test-admin-nanosec", "", env.token)
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409: %s", rec.Code, rec.Body.String())
	}
	if got := env.store.agents["test-admin-nanosec"]; got.Status == "deleted" {
		t.Fatal("the genesis agent was tombstoned despite the 409")
	}
}
