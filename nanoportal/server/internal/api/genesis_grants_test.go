package api_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/kobeyoung81/nanosec/nanoportal/server/internal/api"
	"github.com/kobeyoung81/nanosec/nanoportal/server/internal/bustoken"
	"github.com/kobeyoung81/nanosec/nanoportal/server/internal/store"
)

// recordedPut is one permission write the portal sent to the bus.
type recordedPut struct {
	Path    string
	TypeID  string
	Rules   []map[string]string
	Applied []string
}

// busStub answers the permission writes (and anything else) and keeps what it saw.
func busStub(t *testing.T, status int) (*httptest.Server, func() []recordedPut) {
	t.Helper()
	var mu sync.Mutex
	var seen []recordedPut
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if r.Method == http.MethodPut && strings.HasSuffix(r.URL.Path, "/permissions") {
			var payload struct {
				TypeID      string              `json:"type_id"`
				Permissions []map[string]string `json:"permissions"`
			}
			_ = json.Unmarshal(body, &payload)
			mu.Lock()
			seen = append(seen, recordedPut{Path: r.URL.Path + "?" + r.URL.RawQuery, TypeID: payload.TypeID, Rules: payload.Permissions})
			mu.Unlock()
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(srv.Close)
	return srv, func() []recordedPut {
		mu.Lock()
		defer mu.Unlock()
		out := make([]recordedPut, len(seen))
		copy(out, seen)
		return out
	}
}

// A freshly created built-in agent starts with the three grants the design gives
// it, written for both session modes.
func TestGenesisGrantsStartupPermissions(t *testing.T) {
	t.Setenv(bustoken.EnvVar, "shared-token")
	srv, seen := busStub(t, http.StatusOK)
	env := newTestEnv(t, "user", api.Backends{BusURL: srv.URL})

	rec := doRequest(t, env.handler, http.MethodPost, "/internal/v1/genesis/backfill?user_id=alice", `{}`, "shared-token")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}

	writes := seen()
	if len(writes) != 2 {
		t.Fatalf("permission writes = %d, want 2 (build + plan): %+v", len(writes), writes)
	}
	modes := map[string]recordedPut{}
	for _, w := range writes {
		modes[w.TypeID] = w
		if !strings.Contains(w.Path, "user_id=alice") {
			t.Errorf("write %q did not carry the owner", w.Path)
		}
		if len(w.Rules) != 3 {
			t.Fatalf("%s: rules = %v, want three", w.TypeID, w.Rules)
		}
		for _, rule := range w.Rules {
			if rule["action"] != "allow" {
				t.Errorf("%s: %v is not allow", w.TypeID, rule)
			}
		}
	}
	for _, mode := range []string{"build", "plan"} {
		if _, ok := modes[mode]; !ok {
			t.Errorf("mode %q was never written", mode)
		}
	}

	// A second ensure creates nothing, so it writes nothing.
	doRequest(t, env.handler, http.MethodPost, "/internal/v1/genesis/backfill?user_id=alice", `{}`, "shared-token")
	if again := seen(); len(again) != 2 {
		t.Fatalf("permission writes after a second ensure = %d, want still 2", len(again))
	}
}

// When the grant cannot be written, the agent must survive and no half-written
// rule set may stay behind: the rollback empties both modes.
func TestGenesisSurvivesAFailedGrant(t *testing.T) {
	t.Setenv(bustoken.EnvVar, "shared-token")
	srv, seen := busStub(t, http.StatusInternalServerError)
	env := newTestEnv(t, "user", api.Backends{BusURL: srv.URL})

	rec := doRequest(t, env.handler, http.MethodPost, "/internal/v1/genesis/backfill?user_id=alice", `{}`, "shared-token")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: the agent still exists — %s", rec.Code, rec.Body.String())
	}
	if _, ok := env.store.agents["alice-nanosec"]; !ok {
		t.Fatal("the genesis agent was lost because the grant failed")
	}

	writes := seen()
	if len(writes) < 2 {
		t.Fatalf("writes = %d, want the failed grant at least", len(writes))
	}
	// The first write failed, so the rollback is the next thing sent — with an
	// empty rule set.
	rollback := writes[len(writes)-1]
	if len(rollback.Rules) != 0 {
		t.Fatalf("rollback rules = %v, want empty", rollback.Rules)
	}
	_ = store.GenesisKind
}
