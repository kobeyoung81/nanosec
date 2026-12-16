package mcp

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/buildinfo"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
)

func TestTools_TheExecutionCardList(t *testing.T) {
	want := []string{
		"business_unit_list", "business_unit_get",
		"business_unit_role_bindings", "business_unit_asset_bindings", "business_unit_unbind_assets",
		"workflow_list", "workflow_start", "workflow_cancel", "task_list", "task_get",
		"task_ack", "asset_put", "asset_get", "task_submit",
		"todo_list", "todo_get", "todo_add", "todo_edit", "todo_suggest", "todo_candidate", "todo_decide",
	}
	got := names()
	if len(got) != len(want) {
		t.Fatalf("want %d tools, got %d: %v", len(want), len(got), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("tool %d is %s, want %s", i, got[i], want[i])
		}
	}
	for _, tool := range Tools() {
		if tool.Description == "" || tool.InputSchema == nil {
			t.Fatalf("%s has no description or schema", tool.Name)
		}
	}
}

func TestTools_TheAuthoringCardList(t *testing.T) {
	want := []string{
		"business_unit_import",
		"business_unit_spec_get", "business_unit_draft_put", "business_unit_spec_patch",
		"business_unit_check", "business_unit_activate", "business_unit_create",
		"business_unit_upgrade", "business_unit_rename", "business_unit_export",
		"business_unit_publish_spec", "business_unit_bind_roles", "business_unit_unbind_roles", "business_unit_bind_assets",
	}
	got := toolNames(AuthoringTools())
	if len(got) != len(want) {
		t.Fatalf("want %d tools, got %d: %v", len(want), len(got), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("tool %d is %s, want %s", i, got[i], want[i])
		}
	}
	for _, tool := range AuthoringTools() {
		if tool.Description == "" || tool.InputSchema == nil {
			t.Fatalf("%s has no description or schema", tool.Name)
		}
	}
}

// The surfaces must not overlap: a name on two endpoints would make the grant
// that protects the editing or action tools meaningless.
func TestTools_TheTwoSurfacesAreDisjoint(t *testing.T) {
	seen := map[string]string{}
	for surface, list := range map[string][]Tool{
		"/mcp": Tools(), "/mcp/authoring": AuthoringTools(), "/mcp/actions": ActionTools(),
	} {
		for _, name := range toolNames(list) {
			if prev, ok := seen[name]; ok {
				t.Fatalf("%s appears on both %s and %s", name, prev, surface)
			}
			seen[name] = surface
		}
	}
}

func TestTools_FullNameRule(t *testing.T) {
	if got := FullName(ServerID, "task_claim"); got != "mcp__mcp_bu__task_claim" {
		t.Fatalf("execution full name %q", got)
	}
	if got := FullName(AuthoringServerID, "business_unit_spec_get"); got != "mcp__mcp_bu-authoring__business_unit_spec_get" {
		t.Fatalf("authoring full name %q", got)
	}
	if got := FullName(ActionsServerID, "todo_close"); got != "mcp__mcp_bu-actions__todo_close" {
		t.Fatalf("actions full name %q", got)
	}
	if ServerID != "mcp:bu" || AuthoringServerID != "mcp:bu-authoring" || ActionsServerID != "mcp:bu-actions" {
		t.Fatalf("catalogue ids drifted: %q %q %q", ServerID, AuthoringServerID, ActionsServerID)
	}
	for _, tool := range append(append(Tools(), AuthoringTools()...), ActionTools()...) {
		if strings.HasPrefix(tool.Name, "bu_") || strings.HasPrefix(tool.Name, "mcp_") {
			t.Fatalf("%s repeats the server prefix", tool.Name)
		}
	}
	if sanitize("mcp__mcp:bu__task.claim") != "mcp__mcp_bu__task_claim" {
		t.Fatalf("sanitize rule drifted: %q", sanitize("mcp__mcp:bu__task.claim"))
	}
}

func listTools(t *testing.T, path string) []Tool {
	t.Helper()
	h := Handler(nil)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`))
	req.Header.Set("X-Nanowork-Agent-ID", "a-1")
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("%s tools/list: %d %s", path, rec.Code, rec.Body.String())
	}
	var body struct {
		Result struct {
			Tools []Tool `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	return body.Result.Tools
}

func TestTools_EachEndpointServesItsOwnList(t *testing.T) {
	exec := listTools(t, "/mcp")
	authoring := listTools(t, "/mcp/authoring")
	actions := listTools(t, "/mcp/actions")
	if len(exec) != 21 {
		t.Fatalf("/mcp returned %d tools", len(exec))
	}
	if len(authoring) != 14 {
		t.Fatalf("/mcp/authoring returned %d tools", len(authoring))
	}

	if len(actions) != 19 {
		t.Fatalf("/mcp/actions returned %d tools", len(actions))
	}
	if exec[0].Name != "business_unit_list" {
		t.Fatalf("/mcp served the wrong list: %s", exec[0].Name)
	}
	if authoring[0].Name != "business_unit_import" {
		t.Fatalf("/mcp/authoring served the wrong list: %s", authoring[0].Name)
	}
	if actions[0].Name != "todo_close" {
		t.Fatalf("/mcp/actions served the wrong list: %s", actions[0].Name)
	}
}

func TestTools_InitializeNamesTheServer(t *testing.T) {
	h := Handler(nil)
	for path, want := range map[string]string{
		"/mcp":           "nanobusiness",
		"/mcp/authoring": "nanobusiness-authoring",
		"/mcp/actions":   "nanobusiness-actions",
	} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize"}`))
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), want) {
			t.Fatalf("%s initialize: %d %s", path, rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), ProtocolVersion) {
			t.Fatalf("%s initialize lacks the protocol version", path)
		}
	}
}

func TestTools_AgentHeaderIsRequiredForCalls(t *testing.T) {
	for _, path := range []string{"/mcp", "/mcp/authoring", "/mcp/actions"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, path,
			strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"task_list"}}`))
		Handler(nil).ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s answered %d, want 401", path, rec.Code)
		}
	}
}

// The admin probe has no agent header: initialize and tools/list must answer it,
// while a tool call must still refuse.
func TestInitializeWithoutAgentHeader(t *testing.T) {
	h := Handler(nil)
	for _, path := range []string{"/mcp", "/mcp/authoring", "/mcp/actions"} {
		for _, method := range []string{"initialize", "tools/list"} {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, path,
				strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"`+method+`"}`)))
			if rec.Code != http.StatusOK {
				t.Fatalf("%s %s answered %d without an agent header", path, method, rec.Code)
			}
		}
	}
}

// A tool from the other surface must not be callable through this one.
func TestCallAuthoring_RejectsExecutionTools(t *testing.T) {
	s := &rpcServer{}
	got := s.callAuthoring(t.Context(), "a-1", "u:1", []byte(`{"name":"task_claim","arguments":{}}`))
	if got["isError"] != true {
		t.Fatalf("task_claim must not exist on the authoring endpoint: %v", got)
	}
	got = s.callExecution(t.Context(), "a-1", "u:1", []byte(`{"name":"business_unit_spec_get","arguments":{}}`))
	if got["isError"] != true {
		t.Fatalf("business_unit_spec_get must not exist on the execution endpoint: %v", got)
	}
}

// The wire shape names the asset once, as the map key. The service validates the
// binding by its own field, so the key has to reach it.
func TestFillBindingAssets(t *testing.T) {
	got := fillBindingAssets(map[string]spec.AssetBinding{
		"release-request": {Read: &spec.Locator{Type: "inline", Text: "x"}},
		"named":           {Asset: "kept"},
	})
	if got["release-request"].Asset != "release-request" {
		t.Fatalf("key not copied: %+v", got["release-request"])
	}
	if got["named"].Asset != "kept" {
		t.Fatalf("an explicit asset was overwritten: %+v", got["named"])
	}
	if fillBindingAssets(nil) != nil {
		t.Fatal("nil in, nil out")
	}
}

// The import tool is the only way into a fresh organisation: create() needs a
// library entry and draft_put() needs a unit, so without this one a new tenant
// cannot get its first unit through MCP at all.
func TestTools_ImportIsTheEntryPoint(t *testing.T) {
	var found bool
	for _, tool := range AuthoringTools() {
		if tool.Name != "business_unit_import" {
			continue
		}
		found = true
		req, _ := tool.InputSchema["required"].([]string)
		if len(req) != 1 || req[0] != "definition" {
			t.Fatalf("import must require definition, got %v", req)
		}
		props, _ := tool.InputSchema["properties"].(map[string]any)
		for _, key := range []string{"unit_id", "name", "create_unit"} {
			if _, ok := props[key]; !ok {
				t.Fatalf("import is missing the %s argument", key)
			}
		}
	}
	if !found {
		t.Fatal("business_unit_import is not on the authoring surface")
	}
	for _, tool := range Tools() {
		if tool.Name == "business_unit_import" {
			t.Fatal("import must not be on the execution surface")
		}
	}
}

// The build id is the deployment's self-proof: the console reads /healthz and an
// agent reads initialize, and the two must agree with `nanobusiness version`.
func TestInitializeCarriesTheBuildID(t *testing.T) {
	h := Handler(nil)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(
		`{"jsonrpc":"2.0","id":1,"method":"initialize"}`))
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("initialize: %d %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Result struct {
			ServerInfo struct {
				Version string `json:"version"`
			} `json:"serverInfo"`
		} `json:"result"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Result.ServerInfo.Version != buildinfo.ID() {
		t.Fatalf("initialize version = %q, want %q", body.Result.ServerInfo.Version, buildinfo.ID())
	}
}

// The list and the dispatch must be the same set. A tool that is listed but not
// handled is invisible until an agent calls it: tools/list answers, tools/call
// says "unknown tool on this endpoint". The switch is the only place that knows,
// so the test reads it — a name added to one side only fails here.
func TestTools_EveryListedToolIsHandledByItsEndpoint(t *testing.T) {
	src, err := os.ReadFile("call.go")
	if err != nil {
		t.Fatal(err)
	}
	text := string(src)
	for _, tc := range []struct {
		fn    string
		tools []Tool
	}{
		{"callExecution", Tools()},
		{"callAuthoring", AuthoringTools()},
		{"callActions", ActionTools()},
	} {
		handled := switchCasesIn(t, text, tc.fn)
		for _, tool := range tc.tools {
			if !handled[tool.Name] {
				t.Fatalf("%s lists %q but does not handle it", tc.fn, tool.Name)
			}
		}
		for name := range handled {
			found := false
			for _, tool := range tc.tools {
				if tool.Name == name {
					found = true
					break
				}
			}
			if !found {
				t.Fatalf("%s handles %q but no list carries it", tc.fn, name)
			}
		}
	}
}

// switchCasesIn collects the `case "..."` labels of one function.
func switchCasesIn(t *testing.T, src, fn string) map[string]bool {
	t.Helper()
	start := strings.Index(src, "func (s *rpcServer) "+fn+"(")
	if start < 0 {
		t.Fatalf("%s not found", fn)
	}
	rest := src[start+1:]
	if next := strings.Index(rest, "\nfunc "); next >= 0 {
		rest = rest[:next]
	}
	out := map[string]bool{}
	for _, line := range strings.Split(rest, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "case \"") {
			continue
		}
		name := strings.TrimSuffix(strings.TrimPrefix(line, "case \""), "\":")
		out[name] = true
	}
	return out
}

// AC-12: the tool answer carries both sides, the missing one as null. The stored
// row uses omitempty, so returning it verbatim drops the key; bindingRows is the
// projection the tools marshal, and this pins its JSON.
func TestAssetBindingRows_AlwaysCarryBothSides(t *testing.T) {
	read := &spec.Locator{Type: "uri", URI: "https://example.test/prd.md"}
	write := &spec.Locator{Type: "uri", URI: "https://example.test/out.md", MediaType: "text/markdown"}
	out := bindingRows([]spec.AssetBinding{
		{Asset: "read-only", Read: read},
		{Asset: "write-only", Write: write},
		{Asset: "both", Read: read, Write: write},
	})
	body, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	var rows []map[string]json.RawMessage
	if err := json.Unmarshal(body, &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 {
		t.Fatalf("rows = %d", len(rows))
	}
	if _, ok := rows[0]["write"]; !ok {
		t.Fatalf("read-only binding dropped the write key: %s", body)
	}
	if string(rows[0]["write"]) != "null" {
		t.Fatalf("read-only binding's write = %s, want null", rows[0]["write"])
	}
	if _, ok := rows[1]["read"]; !ok || string(rows[1]["read"]) != "null" {
		t.Fatalf("write-only binding's read = %s, want null", rows[1]["read"])
	}
	if string(rows[2]["read"]) == "null" || string(rows[2]["write"]) == "null" {
		t.Fatalf("both sides were nulled: %s", body)
	}
}
