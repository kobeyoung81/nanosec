package tool

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeCronAPI records every call the cron tools make.
type fakeCronAPI struct {
	tasks     []CronTask
	created   []CronCreate
	updated   []CronUpdate
	updateIDs []string
	removed   []string
	toggled   map[string]bool
	channel   string
}

func (f *fakeCronAPI) SetChannel(ch string) { f.channel = ch }

func (f *fakeCronAPI) List(context.Context) ([]CronTask, error) { return f.tasks, nil }

func (f *fakeCronAPI) Get(_ context.Context, id string) (*CronTask, error) {
	for i := range f.tasks {
		if f.tasks[i].ID == id {
			return &f.tasks[i], nil
		}
	}
	return nil, errors.New("cron_not_found")
}

func (f *fakeCronAPI) Create(_ context.Context, in CronCreate) (*CronTask, error) {
	f.created = append(f.created, in)
	task := CronTask{ID: "cron-abc", Name: in.Name, Message: in.Message, AgentID: in.AgentID,
		Schedule: in.Schedule, Mode: in.Mode, Enabled: true, Channel: "web", ChatID: "task-1"}
	f.tasks = append(f.tasks, task)
	return &task, nil
}

func (f *fakeCronAPI) Update(_ context.Context, id string, patch CronUpdate) (*CronTask, error) {
	f.updateIDs = append(f.updateIDs, id)
	f.updated = append(f.updated, patch)
	return &CronTask{ID: id, Name: "updated", Enabled: true}, nil
}

func (f *fakeCronAPI) Remove(_ context.Context, id string) error {
	f.removed = append(f.removed, id)
	return nil
}

func (f *fakeCronAPI) SetEnabled(_ context.Context, id string, enabled bool) (*CronTask, error) {
	if f.toggled == nil {
		f.toggled = map[string]bool{}
	}
	f.toggled[id] = enabled
	return &CronTask{ID: id, Name: "task", Enabled: enabled}, nil
}

func TestCronToolSevenActions(t *testing.T) {
	api := &fakeCronAPI{tasks: []CronTask{{ID: "cron-1", Name: "daily", Enabled: true,
		Schedule: CronSchedule{Kind: "cron", Expr: "0 9 * * *"}}}}
	tl := NewCronTool(api)
	ctx := context.Background()

	out, err := tl.Execute(ctx, map[string]any{"action": "list"})
	if err != nil || !strings.Contains(out, "cron-1") || !strings.Contains(out, "daily") || !strings.Contains(out, "0 9 * * *") {
		t.Fatalf("list = %q, %v", out, err)
	}
	if _, err := tl.Execute(ctx, map[string]any{"action": "get", "task_id": "cron-1"}); err != nil {
		t.Fatalf("get: %v", err)
	}
	out, err = tl.Execute(ctx, map[string]any{
		"action": "add", "message": "run the report", "every_seconds": float64(60), "mode": "follow",
	})
	if err != nil || !strings.Contains(out, "cron-abc") {
		t.Fatalf("add = %q, %v", out, err)
	}
	if _, err := tl.Execute(ctx, map[string]any{"action": "update", "task_id": "cron-1", "name": "renamed"}); err != nil {
		t.Fatalf("update: %v", err)
	}
	if _, err := tl.Execute(ctx, map[string]any{"action": "remove", "task_id": "cron-1"}); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if _, err := tl.Execute(ctx, map[string]any{"action": "enable", "task_id": "cron-1"}); err != nil {
		t.Fatalf("enable: %v", err)
	}
	if _, err := tl.Execute(ctx, map[string]any{"action": "disable", "task_id": "cron-1"}); err != nil {
		t.Fatalf("disable: %v", err)
	}
	if len(api.created) != 1 || len(api.updated) != 1 || len(api.removed) != 1 || len(api.updateIDs) != 1 {
		t.Fatalf("calls: created=%d updated=%d removed=%d", len(api.created), len(api.updated), len(api.removed))
	}
	if api.toggled["cron-1"] != false {
		t.Fatalf("toggle = %v", api.toggled)
	}
	if got, err := tl.Execute(ctx, map[string]any{"action": "bogus"}); err == nil {
		t.Fatalf("unknown action accepted: %q", got)
	}
}

func TestCronToolFollowModeMapsToEmpty(t *testing.T) {
	api := &fakeCronAPI{}
	tl := NewCronTool(api)
	ctx := context.Background()
	if _, err := tl.Execute(ctx, map[string]any{
		"action": "add", "message": "x", "every_seconds": float64(30), "mode": "follow",
	}); err != nil {
		t.Fatalf("add: %v", err)
	}
	if api.created[0].Mode != "" {
		t.Fatalf("follow mode sent as %q, want empty", api.created[0].Mode)
	}
	if _, err := tl.Execute(ctx, map[string]any{
		"action": "add", "message": "x", "every_seconds": float64(30), "mode": "plan",
	}); err != nil {
		t.Fatalf("add plan: %v", err)
	}
	if api.created[1].Mode != "plan" {
		t.Fatalf("plan mode sent as %q", api.created[1].Mode)
	}
	if _, err := tl.Execute(ctx, map[string]any{"action": "update", "task_id": "t1", "mode": "follow"}); err != nil {
		t.Fatalf("update mode: %v", err)
	}
	if api.updated[0].Mode == nil || *api.updated[0].Mode != "" {
		t.Fatalf("update follow mode = %v, want empty", api.updated[0].Mode)
	}
	if _, err := tl.Execute(ctx, map[string]any{"action": "add", "message": "x", "every_seconds": float64(30), "mode": "bogus"}); err == nil {
		t.Fatal("unknown mode accepted")
	}
}

func TestCronAdminRequiresAgentIDAndCarriesIt(t *testing.T) {
	api := &fakeCronAPI{}
	admin := NewCronAdminTool(api)
	ctx := context.Background()
	if _, err := admin.Execute(ctx, map[string]any{
		"action": "add", "message": "x", "every_seconds": float64(60),
	}); err == nil {
		t.Fatal("cron_admin add without agent_id accepted")
	}
	if _, err := admin.Execute(ctx, map[string]any{
		"action": "add", "message": "x", "every_seconds": float64(60), "agent_id": "agent-9",
	}); err != nil {
		t.Fatalf("cron_admin add: %v", err)
	}
	if api.created[0].AgentID != "agent-9" {
		t.Fatalf("agent_id = %q", api.created[0].AgentID)
	}
	props := admin.Parameters().Properties
	if _, ok := props["agent_id"]; !ok {
		t.Fatal("cron_admin schema lacks agent_id")
	}
	if _, ok := NewCronTool(api).Parameters().Properties["agent_id"]; ok {
		t.Fatal("self cron schema must not accept agent_id")
	}
	if admin.Name() != "cron_admin" || NewCronTool(api).Name() != "cron" {
		t.Fatal("unexpected tool names")
	}
}

func TestCronToolRejectsBadScheduleAndEmptyUpdate(t *testing.T) {
	tl := NewCronTool(&fakeCronAPI{})
	ctx := context.Background()
	if _, err := tl.Execute(ctx, map[string]any{"action": "add", "message": "x"}); err == nil {
		t.Fatal("add without a schedule accepted")
	}
	if _, err := tl.Execute(ctx, map[string]any{"action": "add", "message": "x", "at": "not-a-time"}); err == nil {
		t.Fatal("add with a malformed at accepted")
	}
	if _, err := tl.Execute(ctx, map[string]any{"action": "update", "task_id": "cron-1"}); err == nil {
		t.Fatal("update without fields accepted")
	}
	if _, err := tl.Execute(ctx, map[string]any{"action": "remove"}); err == nil {
		t.Fatal("remove without task_id accepted")
	}
}

func TestCronPlatformClientPathsHeadersAndMode(t *testing.T) {
	type seenReq struct {
		method, path, agent, channel, auth, body string
	}
	var seen []seenReq
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		buf := make([]byte, r.ContentLength)
		_, _ = r.Body.Read(buf)
		seen = append(seen, seenReq{r.Method, r.URL.Path, r.Header.Get("X-Nanowork-Agent-ID"),
			r.Header.Get("X-Nanowork-Channel"), r.Header.Get("Authorization"), string(buf)})
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/tasks"):
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"task":{"id":"cron-1","name":"n","agent_id":"agent-a","enabled":true}}`))
		case r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		default:
			_, _ = w.Write([]byte(`{"task":{"id":"cron-1","name":"n","agent_id":"agent-a","enabled":true}}`))
		}
	}))
	defer srv.Close()

	client := NewCronPlatformClient(srv.URL, "tok", "agent-a")
	tl := NewCronTool(client)
	tl.SetContext("cli", "chat-1")
	if _, err := tl.Execute(context.Background(), map[string]any{
		"action": "add", "name": "n", "message": "m", "every_seconds": float64(60), "mode": "follow",
	}); err != nil {
		t.Fatalf("add: %v", err)
	}
	if _, err := tl.Execute(context.Background(), map[string]any{"action": "remove", "task_id": "cron-1"}); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if len(seen) != 2 {
		t.Fatalf("requests = %d, want 2", len(seen))
	}
	if seen[0].path != "/internal/v1/cron/tasks" || seen[0].agent != "agent-a" || seen[0].channel != "cli" || seen[0].auth != "Bearer tok" {
		t.Fatalf("create request = %+v", seen[0])
	}
	var body map[string]any
	if err := json.Unmarshal([]byte(seen[0].body), &body); err != nil {
		t.Fatalf("decode create body: %v", err)
	}
	if v, ok := body["mode"]; !ok || v != "" {
		t.Fatalf("follow mode body = %v (present=%v), want empty", v, ok)
	}
	if _, leaked := body["agent_id"]; leaked {
		t.Fatalf("self create sent agent_id: %s", seen[0].body)
	}

	adminClient := NewCronPlatformClient(srv.URL, "tok", "agent-c")
	adminClient.Admin = true
	admin := NewCronAdminTool(adminClient)
	if _, err := admin.Execute(context.Background(), map[string]any{
		"action": "add", "message": "m", "every_seconds": float64(60), "agent_id": "agent-b",
	}); err != nil {
		t.Fatalf("admin add: %v", err)
	}
	if seen[2].path != "/internal/v1/cron/admin/tasks" {
		t.Fatalf("admin path = %q", seen[2].path)
	}
}

func TestCronToolDoesNotWriteContainerFile(t *testing.T) {
	home := t.TempDir()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.Method {
		case http.MethodPost:
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"task":{"id":"cron-1","name":"t","agent_id":"a","enabled":true,"channel":"web","chat_id":"task-1"}}`))
		default:
			_, _ = w.Write([]byte(`{"tasks":[{"id":"cron-1","name":"t","agent_id":"a","enabled":true}]}`))
		}
	}))
	defer srv.Close()

	client := NewCronPlatformClient(srv.URL, "tok", "a")
	tl := NewCronTool(client)
	if _, err := tl.Execute(context.Background(), map[string]any{
		"action": "add", "message": "do it", "every_seconds": float64(60),
	}); err != nil {
		t.Fatalf("add: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, "agent", "cron.json")); !os.IsNotExist(err) {
		t.Fatalf("agent/cron.json was created: %v", err)
	}
	out, err := tl.Execute(context.Background(), map[string]any{"action": "list"})
	if err != nil || !strings.Contains(out, "cron-1") {
		t.Fatalf("platform list = %q, %v", out, err)
	}
}
