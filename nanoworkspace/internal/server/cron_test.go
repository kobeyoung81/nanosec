package server

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kobeyoung81/nanosec/nanoprotocol"
	"github.com/kobeyoung81/nanosec/nanoworkspace/internal/agents"
	"github.com/kobeyoung81/nanosec/nanoworkspace/internal/auth"
	"github.com/kobeyoung81/nanosec/nanoworkspace/internal/cron"
)

const cronInternalToken = "internal-token"

type stubCaps map[string]map[string]bool

func (c stubCaps) EffectiveBuiltinTools(_ context.Context, _, agentID string) (map[string]bool, error) {
	tools, ok := c[agentID]
	if !ok {
		return map[string]bool{}, nil
	}
	return tools, nil
}

type cronTestEnv struct {
	srv   *Server
	web   *httptest.Server
	repo  *cron.MemoryRepo
	key   *rsa.PrivateKey
	token string
	caps  stubCaps
}

func newCronTestEnv(t *testing.T, caps stubCaps) *cronTestEnv {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	jwks := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{
			"kty": "RSA", "kid": testKID,
			"n": base64.RawURLEncoding.EncodeToString(key.PublicKey.N.Bytes()),
			"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.PublicKey.E)).Bytes()),
		}}})
	}))
	t.Cleanup(jwks.Close)
	owners := map[string]string{
		"agent-a": "u1", "agent-b": "u1", "agent-c": "u1",
		"agent-x": "u2",
	}
	portal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/internal/v1/agents/") {
			id := strings.TrimPrefix(r.URL.Path, "/internal/v1/agents/")
			if owner, ok := owners[id]; ok {
				_, _ = fmt.Fprintf(w, `{"agent":{"id":%q,"user_id":%q}}`, id, owner)
				return
			}
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(portal.Close)

	srv := New(":0", auth.NewValidator(jwks.URL), agents.New(portal.URL, "tok"), nil, "")
	repo := cron.NewMemoryRepo()
	srv.SetCron(repo, cronInternalToken, nil, caps)
	web := httptest.NewServer(srv.srv.Handler)
	t.Cleanup(web.Close)
	return &cronTestEnv{srv: srv, web: web, repo: repo, key: key, token: mintToken(t, key, "u1", "user"), caps: caps}
}

func (e *cronTestEnv) do(t *testing.T, method, path, authHeader, agentHeader, body string) (*http.Response, map[string]any) {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, e.web.URL+path, reader)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	if authHeader != "" {
		req.Header.Set("Authorization", authHeader)
	}
	if agentHeader != "" {
		req.Header.Set("X-Nanowork-Agent-ID", agentHeader)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("do: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(resp.Body)
	out := map[string]any{}
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &out)
	}
	return resp, out
}

func (e *cronTestEnv) browser(t *testing.T, method, path, body string) (*http.Response, map[string]any) {
	return e.do(t, method, path, "Bearer "+e.token, "", body)
}

func (e *cronTestEnv) internal(t *testing.T, method, path, agentID, body string) (*http.Response, map[string]any) {
	return e.do(t, method, path, "Bearer "+cronInternalToken, agentID, body)
}

func makeTask(t *testing.T, repo *cron.MemoryRepo, userID, agentID, id, name string, enabled bool) *cron.Task {
	t.Helper()
	now := time.Now().UTC()
	every := int64(60_000)
	next := now.Add(time.Minute).UnixMilli()
	task := &cron.Task{
		ID: id, UserID: userID, AgentID: agentID, Name: name, Message: "do " + name,
		Channel: "web", ChatID: "task-" + id, Enabled: enabled,
		Schedule: cron.Schedule{Kind: cron.KindEvery, EveryMS: &every},
		State:    cron.State{NextRunAtMS: &next}, CreatedAt: now, UpdatedAt: now,
	}
	if err := repo.Create(context.Background(), task); err != nil {
		t.Fatalf("seed task: %v", err)
	}
	return task
}

func TestGoalRoutesRemoved(t *testing.T) {
	env := newCronTestEnv(t, stubCaps{})
	paths := []struct{ method, path string }{
		{http.MethodPost, "/api/v1/workspace/goals"},
		{http.MethodGet, "/api/v1/workspace/goals"},
		{http.MethodPost, "/api/v1/workspace/goals/drafts"},
		{http.MethodPost, "/api/v1/workspace/goals/g1/heartbeat"},
		{http.MethodPost, "/api/v1/workspace/goals/g1/report"},
		{http.MethodDelete, "/api/v1/workspace/goals/g1"},
		{http.MethodGet, "/api/user/v1/goals"},
		{http.MethodGet, "/api/user/v1/goals/cron"},
	}
	for _, p := range paths {
		resp, _ := env.browser(t, p.method, p.path, `{}`)
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			t.Errorf("%s %s = %d, want 404/405", p.method, p.path, resp.StatusCode)
		}
	}
	// The retired packages must not exist (AC-12).
	for _, dir := range []string{"goal", "engine"} {
		if _, err := os.Stat(filepath.Join("..", dir)); !os.IsNotExist(err) {
			t.Errorf("nanoworkspace/internal/%s still exists", dir)
		}
	}
}

func TestCronListAllAccountTasksAndIgnoresUnitParams(t *testing.T) {
	env := newCronTestEnv(t, stubCaps{})
	makeTask(t, env.repo, "u1", "agent-a", "cron-1", "one", true)
	makeTask(t, env.repo, "u1", "agent-b", "cron-2", "two", false)
	makeTask(t, env.repo, "u1", "agent-b", "cron-3", "three", true)
	makeTask(t, env.repo, "u2", "agent-x", "cron-4", "other", true)

	resp, body := env.browser(t, http.MethodGet, "/api/v1/workspace/cron/tasks", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d: %v", resp.StatusCode, body)
	}
	tasks, _ := body["tasks"].([]any)
	if len(tasks) != 3 {
		t.Fatalf("tasks = %d, want 3 (account only): %v", len(tasks), body)
	}
	names := map[string]bool{}
	for _, raw := range tasks {
		m := raw.(map[string]any)
		names[m["name"].(string)] = true
		if _, hasUser := m["user_id"]; hasUser {
			t.Error("browser view leaks user_id")
		}
	}
	for _, want := range []string{"one", "two", "three"} {
		if !names[want] {
			t.Errorf("missing task %q", want)
		}
	}

	resp2, body2 := env.browser(t, http.MethodGet, "/api/v1/workspace/cron/tasks?org_id=o&bu_id=b&agent_id=agent-a", "")
	if resp2.StatusCode != http.StatusOK {
		t.Fatalf("status with unit params = %d", resp2.StatusCode)
	}
	if got, _ := body2["tasks"].([]any); len(got) != 3 {
		t.Fatalf("unit params filtered tasks: %d", len(got))
	}
}

func TestCronCreatePersistsAndDefaultsEnabled(t *testing.T) {
	env := newCronTestEnv(t, stubCaps{})
	body := `{"name":"daily","message":"run it","agent_id":"agent-a","schedule":{"kind":"every","every_ms":60000}}`
	resp, out := env.browser(t, http.MethodPost, "/api/v1/workspace/cron/tasks", body)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("status = %d: %v", resp.StatusCode, out)
	}
	task := out["task"].(map[string]any)
	if task["enabled"] != true {
		t.Fatalf("enabled default = %v, want true", task["enabled"])
	}
	id := task["id"].(string)
	if id == "" || task["chat_id"] == "" || task["channel"] != "web" {
		t.Fatalf("task = %v", task)
	}
	if task["mode"] != "" {
		t.Fatalf("mode default = %v, want empty", task["mode"])
	}
	state := task["state"].(map[string]any)
	if state["next_run_at_ms"] == nil {
		t.Fatal("missing next_run_at_ms")
	}

	resp, got := env.browser(t, http.MethodGet, "/api/v1/workspace/cron/tasks/"+id, "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get = %d", resp.StatusCode)
	}
	gt := got["task"].(map[string]any)
	if gt["name"] != "daily" || gt["message"] != "run it" || gt["agent_id"] != "agent-a" {
		t.Fatalf("round trip = %v", gt)
	}

	resp, out = env.browser(t, http.MethodPost, "/api/v1/workspace/cron/tasks",
		`{"name":"paused","message":"m","agent_id":"agent-a","schedule":{"kind":"every","every_ms":60000},"enabled":false}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create disabled = %d", resp.StatusCode)
	}
	if out["task"].(map[string]any)["enabled"] != false {
		t.Fatalf("explicit enabled:false lost: %v", out["task"])
	}
}

func TestCronUpdateFiveFieldsPersisted(t *testing.T) {
	env := newCronTestEnv(t, stubCaps{})
	makeTask(t, env.repo, "u1", "agent-a", "cron-1", "old", true)
	time.Sleep(2 * time.Millisecond)
	patch := `{"name":"new","message":"msg2","schedule":{"kind":"cron","expr":"0 9 * * *"},"mode":"plan","agent_id":"agent-b"}`
	resp, out := env.browser(t, http.MethodPut, "/api/v1/workspace/cron/tasks/cron-1", patch)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d: %v", resp.StatusCode, out)
	}
	task := out["task"].(map[string]any)
	if task["name"] != "new" || task["message"] != "msg2" || task["mode"] != "plan" ||
		task["agent_id"] != "agent-b" || task["schedule"].(map[string]any)["kind"] != "cron" {
		t.Fatalf("patch not applied: %v", task)
	}
	resp, again := env.browser(t, http.MethodGet, "/api/v1/workspace/cron/tasks/cron-1", "")
	if resp.StatusCode != http.StatusOK || again["task"].(map[string]any)["name"] != "new" {
		t.Fatalf("re-read = %d %v", resp.StatusCode, again)
	}
	// Unknown field is refused.
	resp, out = env.browser(t, http.MethodPut, "/api/v1/workspace/cron/tasks/cron-1", `{"bogus":1}`)
	if resp.StatusCode != http.StatusBadRequest || out["code"] != cron.CodeBadParameter {
		t.Fatalf("unknown field = %d %v", resp.StatusCode, out)
	}
	// Empty update is refused.
	resp, out = env.browser(t, http.MethodPut, "/api/v1/workspace/cron/tasks/cron-1", `{}`)
	if resp.StatusCode != http.StatusBadRequest || out["code"] != cron.CodeBadParameter {
		t.Fatalf("empty update = %d %v", resp.StatusCode, out)
	}
}

func TestCronDisableEnableTogglesAndNext(t *testing.T) {
	env := newCronTestEnv(t, stubCaps{})
	makeTask(t, env.repo, "u1", "agent-a", "cron-1", "one", true)

	resp, out := env.browser(t, http.MethodPost, "/api/v1/workspace/cron/tasks/cron-1/disable", "")
	if resp.StatusCode != http.StatusOK || out["task"].(map[string]any)["enabled"] != false {
		t.Fatalf("disable = %d %v", resp.StatusCode, out)
	}
	// A disabled task is not delivered.
	poster := &recordingPoster{}
	sched := cron.NewScheduler(env.repo, poster, nil)
	sched.Now = func() time.Time { return time.Now().UTC().Add(2 * time.Minute) }
	if n, err := sched.Tick(context.Background()); err != nil || n != 0 {
		t.Fatalf("tick after disable = %d, %v", n, err)
	}

	resp, out = env.browser(t, http.MethodPost, "/api/v1/workspace/cron/tasks/cron-1/enable", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("enable = %d", resp.StatusCode)
	}
	task := out["task"].(map[string]any)
	next := task["state"].(map[string]any)["next_run_at_ms"]
	if task["enabled"] != true || next == nil || int64(next.(float64)) <= time.Now().UnixMilli() {
		t.Fatalf("enable state = %v", task)
	}
	// Idempotent: enabling again keeps it enabled.
	resp, _ = env.browser(t, http.MethodPost, "/api/v1/workspace/cron/tasks/cron-1/enable", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("second enable = %d", resp.StatusCode)
	}
}

type recordingPoster struct{ msgs int }

func (p *recordingPoster) PostInbound(context.Context, nanoprotocol.InboundMessage) error {
	p.msgs++
	return nil
}

func TestCronDeleteRemovesRow(t *testing.T) {
	env := newCronTestEnv(t, stubCaps{})
	makeTask(t, env.repo, "u1", "agent-a", "cron-1", "one", true)
	makeTask(t, env.repo, "u1", "agent-a", "cron-2", "two", true)

	resp, _ := env.browser(t, http.MethodDelete, "/api/v1/workspace/cron/tasks/cron-1", "")
	if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
		t.Fatalf("delete = %d", resp.StatusCode)
	}
	_, body := env.browser(t, http.MethodGet, "/api/v1/workspace/cron/tasks", "")
	if got, _ := body["tasks"].([]any); len(got) != 1 {
		t.Fatalf("tasks after delete = %d, want 1", len(got))
	}
	resp, out := env.browser(t, http.MethodGet, "/api/v1/workspace/cron/tasks/cron-1", "")
	if resp.StatusCode != http.StatusNotFound || out["code"] != cron.CodeNotFound {
		t.Fatalf("get deleted = %d %v", resp.StatusCode, out)
	}
}

func TestCronInvalidInputsRejected(t *testing.T) {
	env := newCronTestEnv(t, stubCaps{})
	makeTask(t, env.repo, "u1", "agent-a", "seed", "seed", true)
	atPast := time.Now().Add(-time.Hour).UnixMilli()
	cases := []struct {
		name string
		body string
		code string
	}{
		{"empty name", `{"name":" ","message":"m","agent_id":"agent-a","schedule":{"kind":"every","every_ms":60000}}`, cron.CodeNameRequired},
		{"empty message", `{"name":"n","message":"","agent_id":"agent-a","schedule":{"kind":"every","every_ms":60000}}`, cron.CodeMessageRequired},
		{"missing agent", `{"name":"n","message":"m","schedule":{"kind":"every","every_ms":60000}}`, cron.CodeAgentRequired},
		{"other account agent", `{"name":"n","message":"m","agent_id":"agent-x","schedule":{"kind":"every","every_ms":60000}}`, cron.CodeAgentInvalid},
		{"every_ms zero", `{"name":"n","message":"m","agent_id":"agent-a","schedule":{"kind":"every","every_ms":0}}`, cron.CodeScheduleInvalid},
		{"bad cron", `{"name":"n","message":"m","agent_id":"agent-a","schedule":{"kind":"cron","expr":"not a cron"}}`, cron.CodeScheduleInvalid},
		{"at in past", `{"name":"n","message":"m","agent_id":"agent-a","schedule":{"kind":"at","at_ms":` + fmt.Sprint(atPast) + `}}`, cron.CodeAtPast},
		{"bad mode", `{"name":"n","message":"m","agent_id":"agent-a","mode":"auto","schedule":{"kind":"every","every_ms":60000}}`, cron.CodeModeInvalid},
		{"six field cron", `{"name":"n","message":"m","agent_id":"agent-a","schedule":{"kind":"cron","expr":"0 0 9 * * *"}}`, cron.CodeScheduleInvalid},
	}
	for _, c := range cases {
		resp, out := env.browser(t, http.MethodPost, "/api/v1/workspace/cron/tasks", c.body)
		if resp.StatusCode != http.StatusBadRequest || out["code"] != c.code {
			t.Errorf("%s: status=%d code=%v want 400/%s", c.name, resp.StatusCode, out["code"], c.code)
		}
	}
	_, body := env.browser(t, http.MethodGet, "/api/v1/workspace/cron/tasks", "")
	if got, _ := body["tasks"].([]any); len(got) != 1 {
		t.Fatalf("invalid inputs changed the task count: %d", len(got))
	}

	// A valid control still lands (5-field cron, next computed).
	resp, out := env.browser(t, http.MethodPost, "/api/v1/workspace/cron/tasks",
		`{"name":"ok","message":"m","agent_id":"agent-a","schedule":{"kind":"cron","expr":"0 9 * * *"}}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("valid cron rejected: %d %v", resp.StatusCode, out)
	}
	task := out["task"].(map[string]any)
	sched := task["schedule"].(map[string]any)
	if sched["expr"] != "0 9 * * *" || task["state"].(map[string]any)["next_run_at_ms"] == nil {
		t.Fatalf("cron task = %v", task)
	}
}

func TestCronInternalSelfScopeAndBrowserRejected(t *testing.T) {
	env := newCronTestEnv(t, stubCaps{
		"agent-a": {"cron": true},
		"agent-b": {"cron": true},
	})
	makeTask(t, env.repo, "u1", "agent-a", "cron-a", "mine", true)
	makeTask(t, env.repo, "u1", "agent-b", "cron-b", "theirs", true)

	resp, out := env.internal(t, http.MethodGet, "/internal/v1/cron/tasks", "agent-a", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("self list = %d: %v", resp.StatusCode, out)
	}
	tasks, _ := out["tasks"].([]any)
	if len(tasks) != 1 || tasks[0].(map[string]any)["id"] != "cron-a" {
		t.Fatalf("self list = %v, want only cron-a", tasks)
	}
	// Another agent's task is a 404 on every write path, and B is unchanged.
	for _, c := range []struct{ method, path, body string }{
		{http.MethodPut, "/internal/v1/cron/tasks/cron-b", `{"name":"hacked"}`},
		{http.MethodPost, "/internal/v1/cron/tasks/cron-b/disable", ""},
		{http.MethodDelete, "/internal/v1/cron/tasks/cron-b", ""},
		{http.MethodGet, "/internal/v1/cron/tasks/cron-b", ""},
	} {
		resp, out := env.internal(t, c.method, c.path, "agent-a", c.body)
		if resp.StatusCode != http.StatusNotFound || out["code"] != cron.CodeNotFound {
			t.Errorf("%s %s = %d %v, want 404 cron_not_found", c.method, c.path, resp.StatusCode, out)
		}
	}
	b, _ := env.repo.Get(context.Background(), "u1", "cron-b")
	if b.Name != "theirs" || !b.Enabled {
		t.Fatalf("cron-b was changed: %+v", b)
	}
	// Self create forces agent_id to the caller.
	resp, out = env.internal(t, http.MethodPost, "/internal/v1/cron/tasks", "agent-a",
		`{"name":"n","message":"m","agent_id":"agent-b","schedule":{"kind":"every","every_ms":60000}}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("self create = %d %v", resp.StatusCode, out)
	}
	if out["task"].(map[string]any)["agent_id"] != "agent-a" {
		t.Fatalf("self create agent = %v", out["task"].(map[string]any)["agent_id"])
	}

	// A browser JWT (no internal token) with a forged agent header is refused.
	for _, path := range []string{"/internal/v1/cron/tasks", "/internal/v1/cron/admin/tasks"} {
		resp, out := env.do(t, http.MethodGet, path, "Bearer "+env.token, "agent-a", "")
		if resp.StatusCode != http.StatusForbidden || out["code"] != cron.CodeForbidden {
			t.Fatalf("browser JWT on %s = %d %v, want 403 cron_forbidden", path, resp.StatusCode, out)
		}
	}
}

func TestCronAdminScopeAndCapability(t *testing.T) {
	env := newCronTestEnv(t, stubCaps{
		"agent-a": {"cron": true},
		"agent-b": {"cron": true, "cron_admin": true},
		"agent-c": {"cron": true},
		"agent-x": {"cron_admin": true},
	})
	makeTask(t, env.repo, "u1", "agent-a", "cron-a", "a-task", true)
	makeTask(t, env.repo, "u1", "agent-b", "cron-b", "b-task", true)
	makeTask(t, env.repo, "u1", "agent-c", "cron-c", "c-task", true)
	makeTask(t, env.repo, "u2", "agent-x", "cron-x", "x-task", true)

	// Without cron_admin the admin surface is refused.
	resp, out := env.internal(t, http.MethodGet, "/internal/v1/cron/admin/tasks", "agent-c", "")
	if resp.StatusCode != http.StatusForbidden || out["code"] != cron.CodeForbidden {
		t.Fatalf("admin without capability = %d %v", resp.StatusCode, out)
	}
	// With it, the list is the account's tasks only.
	resp, out = env.internal(t, http.MethodGet, "/internal/v1/cron/admin/tasks", "agent-b", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("admin list = %d %v", resp.StatusCode, out)
	}
	if got, _ := out["tasks"].([]any); len(got) != 3 {
		t.Fatalf("admin list = %d tasks, want 3", len(got))
	}
	// An admin can edit another agent's task of the same account.
	resp, out = env.internal(t, http.MethodPut, "/internal/v1/cron/admin/tasks/cron-a", "agent-b", `{"name":"edited"}`)
	if resp.StatusCode != http.StatusOK || out["task"].(map[string]any)["name"] != "edited" {
		t.Fatalf("admin edit = %d %v", resp.StatusCode, out)
	}
	// Another account's task id is 404.
	resp, out = env.internal(t, http.MethodPut, "/internal/v1/cron/admin/tasks/cron-x", "agent-b", `{"name":"nope"}`)
	if resp.StatusCode != http.StatusNotFound || out["code"] != cron.CodeNotFound {
		t.Fatalf("cross-account admin edit = %d %v", resp.StatusCode, out)
	}
	// Admin create requires an agent_id of the account.
	resp, out = env.internal(t, http.MethodPost, "/internal/v1/cron/admin/tasks", "agent-b",
		`{"name":"n","message":"m","schedule":{"kind":"every","every_ms":60000}}`)
	if resp.StatusCode != http.StatusBadRequest || out["code"] != cron.CodeAgentRequired {
		t.Fatalf("admin create without agent = %d %v", resp.StatusCode, out)
	}
	// A browser JWT on the admin route is refused and changes nothing.
	resp, out = env.do(t, http.MethodDelete, "/internal/v1/cron/admin/tasks/cron-a", "Bearer "+env.token, "agent-b", "")
	if resp.StatusCode != http.StatusForbidden || out["code"] != cron.CodeForbidden {
		t.Fatalf("browser JWT admin = %d %v", resp.StatusCode, out)
	}
	if _, err := env.repo.Get(context.Background(), "u1", "cron-a"); err != nil {
		t.Fatalf("cron-a disappeared after a refused browser call: %v", err)
	}
}

func TestCronInternalRequiresCapabilityAndAgentHeader(t *testing.T) {
	env := newCronTestEnv(t, stubCaps{"agent-c": {"cron": false}})
	resp, out := env.internal(t, http.MethodGet, "/internal/v1/cron/tasks", "agent-c", "")
	if resp.StatusCode != http.StatusForbidden || out["code"] != cron.CodeForbidden {
		t.Fatalf("capability off = %d %v", resp.StatusCode, out)
	}
	resp, out = env.internal(t, http.MethodGet, "/internal/v1/cron/tasks", "", "")
	if resp.StatusCode != http.StatusForbidden || out["code"] != cron.CodeForbidden {
		t.Fatalf("missing agent header = %d %v", resp.StatusCode, out)
	}
}

// B1 regression: a one-shot task that already fired is disabled and keeps its
// past at_ms (T-12). The detail form saves the six writable fields back — the
// unchanged enabled:false and schedule must not re-check the clock rule, or
// the task could never be edited again.
func TestCronUpdateFiredAt(t *testing.T) {
	env := newCronTestEnv(t, stubCaps{})
	now := time.Now().UTC()
	past := now.Add(-time.Hour).UnixMilli()
	at := &cron.Task{
		ID: "cron-at", UserID: "u1", AgentID: "agent-a", Name: "fired one-shot",
		Message: "do it", Channel: "web", ChatID: "task-at", Mode: "",
		Enabled: false, Schedule: cron.Schedule{Kind: cron.KindAt, AtMS: &past},
		CreatedAt: now, UpdatedAt: now,
	}
	if err := env.repo.Create(context.Background(), at); err != nil {
		t.Fatalf("seed fired at task: %v", err)
	}
	body := fmt.Sprintf(
		`{"name":"renamed","message":"do it","agent_id":"agent-a","schedule":{"kind":"at","at_ms":%d},"mode":"","enabled":false}`,
		past)
	resp, out := env.browser(t, http.MethodPut, "/api/v1/workspace/cron/tasks/cron-at", body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("six-field save on a fired at task = %d: %v", resp.StatusCode, out)
	}
	task := out["task"].(map[string]any)
	if task["name"] != "renamed" || task["enabled"] != false {
		t.Fatalf("task = %v, want renamed and still disabled", task)
	}
	if _, hasNext := task["state"].(map[string]any)["next_run_at_ms"]; hasNext {
		t.Fatalf("fired at task gained a next run: %v", task["state"])
	}
	// Re-enabling the same past one-shot is still refused.
	enableBody := fmt.Sprintf(
		`{"name":"renamed","message":"do it","agent_id":"agent-a","schedule":{"kind":"at","at_ms":%d},"mode":"","enabled":true}`,
		past)
	resp, out = env.browser(t, http.MethodPut, "/api/v1/workspace/cron/tasks/cron-at", enableBody)
	if resp.StatusCode != http.StatusBadRequest || out["code"] != cron.CodeAtPast {
		t.Fatalf("re-enabling a past one-shot = %d %v, want 400 %s", resp.StatusCode, out, cron.CodeAtPast)
	}
}
