package mcp

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/service"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
)

func TestTools_TheActionsCardList(t *testing.T) {
	want := []struct {
		name     string
		required []string
	}{
		{"todo_close", []string{"todo_id", "reason"}},
		{"todo_reopen", []string{"todo_id", "reason"}},
		{"todo_confirm_triage", []string{"todo_id"}},
		{"todo_schedule", []string{"todo_id"}},
		{"todo_defer", []string{"todo_id", "reason", "review_condition"}},
		{"todo_decline", []string{"todo_id", "reason"}},
		{"todo_merge", []string{"todo_id", "target_number"}},
		{"todo_transfer", []string{"todo_id", "target_unit", "reason"}},
		{"todo_batch_add", []string{"todo_id", "batch_id"}},
		{"batch_create", []string{"bu_id", "name"}},
		{"batch_start", []string{"batch_id", "workflow_id"}},
		{"task_redispatch", []string{"task_id"}},
		{"task_reassign", []string{"task_id", "to_seat", "reason"}},
		{"task_raise_limit", []string{"task_id", "reason"}},
		{"task_resume", []string{"task_id"}},
		{"task_unstall", []string{"task_id", "reason"}},
		{"task_stop", []string{"task_id", "reason"}},
		{"instance_upgrade", []string{"instance_id", "reason"}},
		{"action_record_list", nil},
	}
	got := ActionTools()
	if len(got) != len(want) {
		t.Fatalf("want %d tools, got %d: %v", len(want), len(got), toolNames(got))
	}
	for i, w := range want {
		tool := got[i]
		if tool.Name != w.name {
			t.Fatalf("tool %d is %s, want %s", i, tool.Name, w.name)
		}
		if tool.Description == "" || tool.InputSchema == nil {
			t.Fatalf("%s has no description or schema", tool.Name)
		}
		req, _ := tool.InputSchema["required"].([]string)
		if len(req) != len(w.required) {
			t.Fatalf("%s required = %v, want %v", tool.Name, req, w.required)
		}
		for j := range req {
			if req[j] != w.required[j] {
				t.Fatalf("%s required[%d] = %s, want %s", tool.Name, j, req[j], w.required[j])
			}
		}
	}
}

// postActionTool posts one tools/call to /mcp/actions and returns text and the
// error flag.
func postActionTool(t *testing.T, h http.Handler, name string, args map[string]any, org string) (string, bool) {
	t.Helper()
	payload, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": 7, "method": "tools/call",
		"params": map[string]any{"name": name, "arguments": args},
	})
	req := httptest.NewRequest(http.MethodPost, "/mcp/actions", strings.NewReader(string(payload)))
	req.Header.Set("X-Nanowork-Agent-ID", "a-1")
	if org != "" {
		req.Header.Set("X-Nanowork-Org-ID", org)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("%s: %d %s", name, rec.Code, rec.Body.String())
	}
	var body struct {
		Result struct {
			IsError bool `json:"isError"`
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Result.Content) == 0 {
		return "", body.Result.IsError
	}
	return body.Result.Content[0].Text, body.Result.IsError
}

func TestActions_UnknownTool(t *testing.T) {
	s := &rpcServer{svc: &service.Service{}}
	got := s.callActions(t.Context(), "a-1", "u:a", []byte(`{"name":"no_such_tool","arguments":{}}`))
	if got["isError"] != true {
		t.Fatalf("unknown tool must be an error: %v", got)
	}
	body, _ := json.Marshal(got)
	if !strings.Contains(string(body), "unknown tool on this endpoint") {
		t.Fatalf("body = %s", body)
	}
}

func TestActions_OrgHeaderRequired(t *testing.T) {
	h := Handler(&service.Service{})
	ids := map[string]map[string]any{
		"todo_close": {"todo_id": "td_1", "reason": "r"}, "todo_confirm_triage": {"todo_id": "td_1"},
		"batch_create": {"bu_id": "bu1", "name": "n"}, "batch_start": {"batch_id": "tb_1", "workflow_id": "wf"},
		"task_redispatch": {"task_id": "t1"}, "task_stop": {"task_id": "t1", "reason": "r"},
		"instance_upgrade": {"instance_id": "wf_1", "reason": "r"}, "action_record_list": {},
	}
	for name, args := range ids {
		text, isErr := postActionTool(t, h, name, args, "")
		if !isErr || !strings.Contains(text, "org_required") {
			t.Fatalf("%s without org: isErr=%v text=%q", name, isErr, text)
		}
	}
}

// §3.1: a missing object id is a bridge-level parameter error; it never has an
// object to write a record against.
func TestActions_MissingObjectIDIsBadArguments(t *testing.T) {
	h := Handler(&service.Service{})
	idArg := map[string]string{
		"todo_close": "todo_id", "todo_reopen": "todo_id", "todo_confirm_triage": "todo_id",
		"todo_schedule": "todo_id", "todo_defer": "todo_id", "todo_decline": "todo_id",
		"todo_merge": "todo_id", "todo_transfer": "todo_id", "todo_batch_add": "todo_id",
		"batch_create": "bu_id", "batch_start": "batch_id",
		"task_redispatch": "task_id", "task_reassign": "task_id", "task_raise_limit": "task_id",
		"task_resume": "task_id", "task_unstall": "task_id", "task_stop": "task_id", "instance_upgrade": "instance_id",
	}
	for name, arg := range idArg {
		text, isErr := postActionTool(t, h, name, map[string]any{}, "u:a")
		if !isErr || !strings.Contains(text, "bad arguments: "+arg+" is required") {
			t.Fatalf("%s without %s: isErr=%v text=%q", name, arg, isErr, text)
		}
	}
}

// Every action tool reaches the service with its arguments intact.
func TestActions_ReachesTheService(t *testing.T) {
	svc := (&service.Service{}).WithPort(store.NewMemPort())
	h := Handler(svc)
	cases := []struct {
		name string
		args map[string]any
		want string
	}{
		{"todo_close", map[string]any{"todo_id": "td_1", "reason": "r"}, "storage_unavailable"},
		{"todo_reopen", map[string]any{"todo_id": "td_1", "reason": "r"}, "storage_unavailable"},
		{"todo_confirm_triage", map[string]any{"todo_id": "td_1"}, "storage_unavailable"},
		{"todo_schedule", map[string]any{"todo_id": "td_1"}, "storage_unavailable"},
		{"todo_defer", map[string]any{"todo_id": "td_1", "reason": "r", "review_condition": "c"}, "storage_unavailable"},
		{"todo_decline", map[string]any{"todo_id": "td_1", "reason": "r"}, "storage_unavailable"},
		{"todo_merge", map[string]any{"todo_id": "td_1", "target_number": 2}, "storage_unavailable"},
		{"todo_transfer", map[string]any{"todo_id": "td_1", "target_unit": "u:b/bu2", "reason": "r"}, "storage_unavailable"},
		{"todo_batch_add", map[string]any{"todo_id": "td_1", "batch_id": "tb_1"}, "storage_unavailable"},
		{"batch_create", map[string]any{"bu_id": "bu1", "name": "n"}, "storage_unavailable"},
		{"batch_start", map[string]any{"batch_id": "tb_1", "workflow_id": "wf"}, "storage_unavailable"},
		{"task_redispatch", map[string]any{"task_id": "t1"}, "not_found"},
		{"task_reassign", map[string]any{"task_id": "t1", "to_seat": "r", "reason": "why"}, "not_found"},
		{"task_raise_limit", map[string]any{"task_id": "t1", "reason": "why"}, "not_found"},
		{"task_resume", map[string]any{"task_id": "t1"}, "not_found"},
		{"task_unstall", map[string]any{"task_id": "t1", "reason": "why"}, "not_found"},
		{"task_stop", map[string]any{"task_id": "t1", "reason": "why"}, "not_found"},
		{"instance_upgrade", map[string]any{"instance_id": "wf_1", "reason": "why"}, "not_found"},
		{"action_record_list", map[string]any{"object_type": "todo"}, "storage_unavailable"},
	}
	for _, c := range cases {
		text, isErr := postActionTool(t, h, c.name, c.args, "u:a")
		if !isErr || !strings.Contains(text, c.want) {
			t.Fatalf("%s: isErr=%v text=%q, want %q", c.name, isErr, text, c.want)
		}
	}
	// action_record_list rejects an unknown result value at the bridge.
	text, isErr := postActionTool(t, h, "action_record_list", map[string]any{"result": "maybe"}, "u:a")
	if !isErr || !strings.Contains(text, "bad_parameter") {
		t.Fatalf("bad result filter: isErr=%v text=%q", isErr, text)
	}
}

// AC-20: the action tools are not reachable through callExecution, and the two
// name sets are disjoint.
func TestActions_DoesNotTouchExecutionSwitch(t *testing.T) {
	src, err := os.ReadFile("call.go")
	if err != nil {
		t.Fatal(err)
	}
	text := string(src)
	exec := switchCasesIn(t, text, "callExecution")
	auth := switchCasesIn(t, text, "callAuthoring")
	for _, tool := range ActionTools() {
		if exec[tool.Name] {
			t.Fatalf("callExecution handles the action tool %s", tool.Name)
		}
		if auth[tool.Name] {
			t.Fatalf("callAuthoring handles the action tool %s", tool.Name)
		}
	}
	execNames := map[string]bool{}
	for _, name := range names() {
		execNames[name] = true
	}
	for _, tool := range ActionTools() {
		if execNames[tool.Name] {
			t.Fatalf("%s appears on both /mcp and /mcp/actions", tool.Name)
		}
	}
}

// AC-22: the action surface is a grant, not a change to the execution list.
func TestActions_DefaultOffIsCatalogNotLogic(t *testing.T) {
	all := map[string]bool{}
	for _, tool := range append(Tools(), AuthoringTools()...) {
		all[tool.Name] = true
	}
	for _, tool := range ActionTools() {
		if all[tool.Name] {
			t.Fatalf("%s exists on another surface", tool.Name)
		}
	}
}

// AC-23: cancelling an instance is already workflow_cancel; the action surface
// adds no duplicate capability.
func TestActions_NoDuplicateCapability(t *testing.T) {
	count := 0
	for _, tool := range append(append(Tools(), AuthoringTools()...), ActionTools()...) {
		if strings.Contains(tool.Name, "cancel") {
			count++
			if tool.Name != "workflow_cancel" {
				t.Fatalf("unexpected cancel tool %s", tool.Name)
			}
		}
	}
	if count != 1 {
		t.Fatalf("cancel-family tools = %d, want 1 (workflow_cancel)", count)
	}
	for _, tool := range ActionTools() {
		if strings.Contains(tool.Name, "cancel") {
			t.Fatalf("action surface repeats the cancel capability as %s", tool.Name)
		}
	}
}
