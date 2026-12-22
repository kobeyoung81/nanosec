package api_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"testing"

	"github.com/kobeyoung81/nanosec/nanoportal/server/internal/api"
	"github.com/kobeyoung81/nanosec/nanoportal/server/internal/bustoken"
	"github.com/kobeyoung81/nanosec/nanoportal/server/internal/store"
)

func TestScheduledTaskMode(t *testing.T) {
	t.Setenv(bustoken.EnvVar, "shared-token")
	repo := stubRepo{values: map[string]string{"agent.default.scheduledTaskMode": "plan"}}
	env := newTestEnvWithRepo(t, "user", api.Backends{}, repo)
	env.store.withAgent(store.AgentRecord{ID: "agent-1", UserID: "alice", DisplayName: "A"})
	env.store.withAgent(store.AgentRecord{ID: "agent-2", UserID: "alice", DisplayName: "B",
		Settings: map[string]string{"scheduled_task_mode": "build"}})

	rec := doRequest(t, env.handler, http.MethodGet, "/internal/v1/agents/agent-1/scheduled-task-mode", "", "shared-token")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Mode   string `json:"mode"`
		Source string `json:"source"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if out.Mode != "plan" || out.Source != "platform" {
		t.Fatalf("mode/source = %s/%s, want plan/platform", out.Mode, out.Source)
	}

	rec = doRequest(t, env.handler, http.MethodGet, "/internal/v1/agents/agent-2/scheduled-task-mode", "", "shared-token")
	if rec.Code != http.StatusOK {
		t.Fatalf("agent setting status = %d", rec.Code)
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if out.Mode != "build" || out.Source != "agent" {
		t.Fatalf("agent setting = %s/%s, want build/agent", out.Mode, out.Source)
	}

	rec = doRequest(t, env.handler, http.MethodGet, "/internal/v1/agents/ghost/scheduled-task-mode", "", "shared-token")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing agent status = %d, want 404", rec.Code)
	}
}

func TestCronImportAgentsAcrossPagesAndAccounts(t *testing.T) {
	t.Setenv(bustoken.EnvVar, "shared-token")
	env := newTestEnv(t, "user", api.Backends{})
	for _, a := range []store.AgentRecord{
		{ID: "a-1", UserID: "alice", DisplayName: "1"},
		{ID: "a-2", UserID: "bob", DisplayName: "2"},
		{ID: "a-3", UserID: "alice", DisplayName: "3"},
		{ID: "a-4", UserID: "bob", DisplayName: "4"},
		{ID: "a-5", UserID: "alice", DisplayName: "5", Status: "deleted"},
	} {
		env.store.withAgent(a)
	}

	var ids []string
	var owners []string
	cursor := ""
	for page := 0; page < 10; page++ {
		path := "/internal/v1/cron/agents?limit=2"
		if cursor != "" {
			path += "&cursor=" + url.QueryEscape(cursor)
		}
		rec := doRequest(t, env.handler, http.MethodGet, path, "", "shared-token")
		if rec.Code != http.StatusOK {
			t.Fatalf("page %d status = %d: %s", page, rec.Code, rec.Body.String())
		}
		var out struct {
			Agents []struct {
				ID     string `json:"id"`
				UserID string `json:"user_id"`
			} `json:"agents"`
			NextCursor string `json:"next_cursor"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if len(out.Agents) > 2 {
			t.Fatalf("page %d returned %d agents, want <= 2", page, len(out.Agents))
		}
		for _, a := range out.Agents {
			ids = append(ids, a.ID)
			owners = append(owners, a.UserID)
		}
		cursor = out.NextCursor
		if cursor == "" {
			break
		}
	}
	want := []string{"a-1", "a-2", "a-3", "a-4"}
	if len(ids) != len(want) {
		t.Fatalf("ids = %v, want %v", ids, want)
	}
	for i := range want {
		if ids[i] != want[i] {
			t.Fatalf("ids = %v, want %v (ascending, no deleted)", ids, want)
		}
	}
	if owners[0] != "alice" || owners[1] != "bob" {
		t.Fatalf("owners = %v, want both accounts", owners)
	}
	if cursor != "" {
		t.Fatalf("loop did not reach the last page: cursor=%q", cursor)
	}

	// limit out of range is clamped, not an error.
	rec := doRequest(t, env.handler, http.MethodGet, "/internal/v1/cron/agents?limit=9999", "", "shared-token")
	if rec.Code != http.StatusOK {
		t.Fatalf("clamped limit status = %d", rec.Code)
	}
	var out struct {
		NextCursor string `json:"next_cursor"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if out.NextCursor != "" {
		t.Fatalf("one page under the 200 clamp should finish the list, next=%q", out.NextCursor)
	}
}

// The migration enumeration is internal-only: a browser token must not read it.
func TestCronImportAgentsRequiresInternalToken(t *testing.T) {
	t.Setenv(bustoken.EnvVar, "shared-token")
	env := newTestEnv(t, "user", api.Backends{})
	rec := doRequest(t, env.handler, http.MethodGet, "/internal/v1/cron/agents", "", env.token)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("browser token on internal route = %d, want 401", rec.Code)
	}
}
