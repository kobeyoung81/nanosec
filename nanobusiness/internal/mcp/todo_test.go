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
