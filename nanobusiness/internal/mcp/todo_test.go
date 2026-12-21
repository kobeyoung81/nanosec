package mcp

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/service"
)

// callTodoTool posts one tools/call and returns the text and error flag.
func callTodoTool(t *testing.T, h http.Handler, name string, args map[string]any, org string) (string, bool) {
	t.Helper()
	payload, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": 3, "method": "tools/call",
		"params": map[string]any{"name": name, "arguments": args},
	})
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(string(payload)))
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

// AC-13: the six decision actions answer agent_not_allowed, not "unknown tool"
// and not "not found" — the entry exists precisely so the refusal is a
// permission answer.
func TestTodoDecide_AgentDenied(t *testing.T) {
	h := Handler(&service.Service{})
	for _, action := range []string{"schedule", "defer", "decline", "merge", "transfer", "batch"} {
		text, isErr := callTodoTool(t, h, "todo_decide", map[string]any{"todo_id": "tn_1", "action": action}, "u:a")
		if !isErr || !strings.Contains(text, "agent_not_allowed") {
			t.Fatalf("%s: isErr=%v text=%q", action, isErr, text)
		}
	}
	text, isErr := callTodoTool(t, h, "todo_decide", map[string]any{"todo_id": "tn_1", "action": "archive"}, "u:a")
	if !isErr || !strings.Contains(text, "bad_parameter") {
		t.Fatalf("an action outside the six must be a parameter error: %q", text)
	}
}

func TestTodoTools_OrgHeaderRequired(t *testing.T) {
	h := Handler(&service.Service{})
	for _, name := range []string{"todo_list", "todo_get", "todo_add", "todo_suggest", "todo_candidate"} {
		text, isErr := callTodoTool(t, h, name, map[string]any{"bu_id": "bu1", "todo_id": "tn_1"}, "")
		if !isErr || !strings.Contains(text, "org_required") {
			t.Fatalf("%s without org: isErr=%v text=%q", name, isErr, text)
		}
	}
}

// The tool reaches the service: with no storage the answer is the service's own
// storage_unavailable, not a tool-level "unknown".
func TestTodoAdd_ReachesTheService(t *testing.T) {
	h := Handler(&service.Service{})
	text, isErr := callTodoTool(t, h, "todo_add", map[string]any{"bu_id": "bu1", "title": "x", "problem": "y"}, "u:a")
	if !isErr || !strings.Contains(text, "storage_unavailable") {
		t.Fatalf("text=%q isErr=%v", text, isErr)
	}
}

// The edit tool reaches the service with its body intact; with no storage the
// answer is storage_unavailable and not "unknown tool" (FR-2).
func TestTodoEdit_ReachesTheService(t *testing.T) {
	h := Handler(&service.Service{})
	text, isErr := callTodoTool(t, h, "todo_edit",
		map[string]any{"todo_id": "tn_1", "rev": 3, "title": "after"}, "u:a")
	if !isErr || !strings.Contains(text, "storage_unavailable") {
		t.Fatalf("text=%q isErr=%v", text, isErr)
	}
}

// An agent cannot slip a non-editable field past the bridge: the service, which
// sees the raw map, names it (FR-6).
func TestTodoEdit_RejectsForeignKey(t *testing.T) {
	h := Handler(&service.Service{})
	text, isErr := callTodoTool(t, h, "todo_edit",
		map[string]any{"todo_id": "tn_1", "rev": 3, "status": "done"}, "u:a")
	// The bridge renders code: text; the field list travels in the Problem's
	// params and the HTTP route renders it (AC-3).
	if !isErr || !strings.Contains(text, "todo_field_not_editable") {
		t.Fatalf("text=%q isErr=%v", text, isErr)
	}
}

// todo_list forwards priority and sort; an unknown value is a parameter error,
// not a silent default (FR-10).
func TestTodoList_PriorityArgument(t *testing.T) {
	h := Handler(&service.Service{})
	text, isErr := callTodoTool(t, h, "todo_list",
		map[string]any{"bu_id": "bu1", "priority": "urgent"}, "u:a")
	if !isErr || !strings.Contains(text, "bad_parameter") {
		t.Fatalf("unknown priority: text=%q isErr=%v", text, isErr)
	}
	text, isErr = callTodoTool(t, h, "todo_list",
		map[string]any{"bu_id": "bu1", "priority": "P1,unset", "sort": "priority"}, "u:a")
	if !isErr || !strings.Contains(text, "storage_unavailable") {
		t.Fatalf("valid priority/sort: text=%q isErr=%v", text, isErr)
	}
}

// AC-18: state=reviewed is accepted by todo_list and reaches the service (no
// bad_parameter refusal); with no storage the service's own answer comes back.
func TestTodoList_StateReviewedAccepted(t *testing.T) {
	h := Handler(&service.Service{})
	for _, state := range []string{"done", "reviewed"} {
		text, isErr := callTodoTool(t, h, "todo_list", map[string]any{"bu_id": "bu1", "state": state}, "u:a")
		if !isErr || !strings.Contains(text, "storage_unavailable") {
			t.Fatalf("state=%s: isErr=%v text=%q", state, isErr, text)
		}
		if strings.Contains(text, "bad_parameter") {
			t.Fatalf("state=%s was refused as a parameter: %q", state, text)
		}
	}
}

// L-04: the todo_list description tells an agent the default view hides
// finished rows and that a state reads them back.
func TestTodoList_DescriptionNamesTheDefaultHiding(t *testing.T) {
	for _, tool := range Tools() {
		if tool.Name != "todo_list" {
			continue
		}
		for _, want := range []string{"view=default", "done", "reviewed", "state=done"} {
			if !strings.Contains(tool.Description, want) {
				t.Fatalf("todo_list description lacks %q: %s", want, tool.Description)
			}
		}
		return
	}
	t.Fatal("todo_list tool not found")
}
