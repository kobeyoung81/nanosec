package api_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/kobeyoung81/nanosec/nanoportal/server/internal/api"
	"github.com/kobeyoung81/nanosec/nanoportal/server/internal/bustoken"
	"github.com/kobeyoung81/nanosec/nanoportal/server/internal/store"
)

// The design hangs the built-in agent on GET /me — the one request every signed-in
// page makes. It has to be detached (the answer must not wait for an insert) and
// idempotent, so this test waits for the write instead of expecting it inline.
func TestEnsureGenesisOnMe(t *testing.T) {
	env := newTestEnv(t, "user", api.Backends{})

	rec := doRequest(t, env.handler, http.MethodGet, "/api/user/v1/me", "", env.token)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}

	deadline := time.Now().Add(2 * time.Second)
	for {
		if _, ok := env.store.agents["test-admin-nanosec"]; ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("GET /me never created the account's genesis agent")
		}
		time.Sleep(20 * time.Millisecond)
	}

	// A second call must not create a second one.
	doRequest(t, env.handler, http.MethodGet, "/api/user/v1/me", "", env.token)
	time.Sleep(100 * time.Millisecond)
	genesis := 0
	for _, agent := range env.store.agents {
		if agent.Kind == store.GenesisKind {
			genesis++
		}
	}
	if genesis != 1 {
		t.Fatalf("genesis agents = %d, want 1", genesis)
	}
}

// The repair path for accounts that predate the feature: idempotent, reports
// whether the call created anything.
func TestGenesisBackfill(t *testing.T) {
	t.Setenv(bustoken.EnvVar, "shared-token")
	env := newTestEnv(t, "user", api.Backends{})

	call := func() (string, bool) {
		rec := doRequest(t, env.handler, http.MethodPost,
			"/internal/v1/genesis/backfill?user_id=alice", `{}`, "shared-token")
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
		}
		var out struct {
			AgentID string `json:"agent_id"`
			Created bool   `json:"created"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode: %v", err)
		}
		return out.AgentID, out.Created
	}

	id, created := call()
	if !created || id != "alice-nanosec" {
		t.Fatalf("first backfill = (%q, %v), want (alice-nanosec, true)", id, created)
	}
	id2, createdAgain := call()
	if createdAgain || id2 != id {
		t.Fatalf("second backfill = (%q, %v), want (%q, false)", id2, createdAgain, id)
	}
	genesis := 0
	for _, agent := range env.store.agents {
		if agent.Kind == store.GenesisKind {
			genesis++
		}
	}
	if genesis != 1 {
		t.Fatalf("genesis agents = %d, want 1", genesis)
	}

	// A missing user id is a client error, not a silent success.
	rec := doRequest(t, env.handler, http.MethodPost, "/internal/v1/genesis/backfill", `{}`, "shared-token")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("no user id: status = %d, want 400", rec.Code)
	}
}
