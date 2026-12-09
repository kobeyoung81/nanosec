package api_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/kobeyoung81/nanosec/nanoportal/server/internal/api"
	"github.com/kobeyoung81/nanosec/nanoportal/server/internal/bustoken"
	"github.com/kobeyoung81/nanosec/nanoportal/server/internal/store"
)

// The bus deletes on behalf of an account. A row that belongs to somebody else
// must answer 404 — the id must not become a way to probe what exists.
func TestInternalDeleteAgentRefusesAnotherAccountsAgent(t *testing.T) {
	t.Setenv(bustoken.EnvVar, "shared-token")
	env := newTestEnv(t, "user", api.Backends{})
	env.store.withAgent(store.AgentRecord{ID: "alice-1", UserID: "alice", DisplayName: "A"})

	rec := doRequest(t, env.handler, http.MethodDelete, "/internal/v1/agents/alice-1?user_id=bob", `{}`, "shared-token")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404: %s", rec.Code, rec.Body.String())
	}
	if got := env.store.agents["alice-1"].Status; got == "deleted" {
		t.Fatal("the row was tombstoned by a request from another account")
	}
}

// The account's built-in agent cannot be deleted from this path either: the guard
// lives in storage, and the handler maps it to 409.
func TestInternalDeleteGenesisAnswers409(t *testing.T) {
	t.Setenv(bustoken.EnvVar, "shared-token")
	env := newTestEnv(t, "user", api.Backends{})
	env.store.withAgent(store.AgentRecord{
		ID: "alice-nanosec", UserID: "alice", DisplayName: "NanoSec", Kind: store.GenesisKind,
	})

	rec := doRequest(t, env.handler, http.MethodDelete, "/internal/v1/agents/alice-nanosec?user_id=alice", `{}`, "shared-token")
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409: %s", rec.Code, rec.Body.String())
	}
	if got := env.store.agents["alice-nanosec"].Status; got == "deleted" {
		t.Fatal("the genesis agent was tombstoned despite the 409")
	}
}

// A name card asks for a batch; ids that no longer exist are skipped rather than
// failing the whole request.
func TestInternalProfilesAnswersTheBatch(t *testing.T) {
	t.Setenv(bustoken.EnvVar, "shared-token")
	env := newTestEnv(t, "user", api.Backends{})
	ids := make([]string, 0, 7)
	for i := 0; i < 7; i++ {
		id := fmt.Sprintf("a-%d", i)
		env.store.withAgent(store.AgentRecord{ID: id, UserID: "alice", DisplayName: fmt.Sprintf("名字 %d", i)})
		ids = append(ids, id)
	}

	path := "/internal/v1/profiles?ids=" + joinIDs(ids) + ",gone-1"
	rec := doRequest(t, env.handler, http.MethodGet, path, "", "shared-token")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Profiles map[string]string `json:"profiles"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(out.Profiles) != 7 {
		t.Fatalf("profiles = %d, want 7 (the unknown id is skipped): %v", len(out.Profiles), out.Profiles)
	}
	if out.Profiles["a-3"] != "名字 3" {
		t.Fatalf("a-3 = %q", out.Profiles["a-3"])
	}
}

func joinIDs(ids []string) string {
	out := ""
	for i, id := range ids {
		if i > 0 {
			out += ","
		}
		out += id
	}
	return out
}

// The internal update path refuses another account's row and updates its own.
func TestInternalUpdateAgentOwnership(t *testing.T) {
	t.Setenv(bustoken.EnvVar, "shared-token")
	env := newTestEnv(t, "user", api.Backends{})
	env.store.withAgent(store.AgentRecord{ID: "alice-1", UserID: "alice", TypeID: "build", DisplayName: "Before"})

	rec := doRequest(t, env.handler, http.MethodPut, "/internal/v1/agents/alice-1?user_id=bob",
		`{"display_name":"After"}`, "shared-token")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("foreign update: status = %d, want 404", rec.Code)
	}
	if got := env.store.agents["alice-1"].DisplayName; got != "Before" {
		t.Fatalf("the row changed: %q", got)
	}

	rec = doRequest(t, env.handler, http.MethodPut, "/internal/v1/agents/alice-1?user_id=alice",
		`{"display_name":"After"}`, "shared-token")
	if rec.Code != http.StatusOK {
		t.Fatalf("own update: status = %d: %s", rec.Code, rec.Body.String())
	}
	if got := env.store.agents["alice-1"].DisplayName; got != "After" {
		t.Fatalf("display name = %q, want After", got)
	}
}
