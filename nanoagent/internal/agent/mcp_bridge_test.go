package agent

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/kobeyoung81/nanosec/nanoprotocol"
)

// TestMcpBridgeInjectsAgentIdentity is the contract nanoartifacts relies on:
// every MCP request carries the agent's id, and the catalog's own headers are
// preserved alongside it. Without the header the library cannot attribute a
// publish; a test on the server side alone cannot prove the client sends it.
func TestMcpBridgeInjectsAgentIdentity(t *testing.T) {
	var (
		mu       sync.Mutex
		requests int
		agentIDs []string
		auths    []string
	)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requests++
		agentIDs = append(agentIDs, r.Header.Get("X-Nanowork-Agent-ID"))
		auths = append(auths, r.Header.Get("Authorization"))
		mu.Unlock()

		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if len(req.ID) == 0 {
			// Notification: no response body.
			w.WriteHeader(http.StatusAccepted)
			return
		}
		result := any(map[string]any{})
		switch req.Method {
		case "initialize":
			result = map[string]any{
				"protocolVersion": "2025-03-26",
				"capabilities":    map[string]any{"tools": map[string]any{}},
				"serverInfo":      map[string]any{"name": "fake", "version": "1"},
			}
		case "tools/list":
			result = map[string]any{"tools": []map[string]any{{"name": "artifact_publish"}}}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
	}))
	defer server.Close()

	bridge := NewMcpBridge("agent-42", "", "")
	tools := bridge.Sync(context.Background(), []nanoprotocol.McpServerDef{{
		ID:        "artifacts",
		Transport: "http",
		URL:       server.URL,
		Headers:   map[string]string{"Authorization": "Bearer shared"},
	}})
	if len(tools) != 1 {
		t.Fatalf("got %d tools, want 1", len(tools))
	}

	mu.Lock()
	defer mu.Unlock()
	if requests == 0 {
		t.Fatal("the server saw no requests")
	}
	for i, id := range agentIDs {
		if id != "agent-42" {
			t.Fatalf("request %d carried agent id %q", i, id)
		}
	}
	for i, auth := range auths {
		if auth != "Bearer shared" {
			t.Fatalf("request %d carried authorization %q", i, auth)
		}
	}
}

// A tool can be added to a running server without its URL changing. The bridge
// must ask again on every reconcile, otherwise a deployed tool never reaches a
// connected agent until it restarts.
func TestMcpBridgeRelistsToolsOnReconcile(t *testing.T) {
	var (
		mu      sync.Mutex
		listing int
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if len(req.ID) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		result := any(map[string]any{})
		switch req.Method {
		case "initialize":
			result = map[string]any{
				"protocolVersion": "2025-03-26",
				"capabilities":    map[string]any{"tools": map[string]any{}},
				"serverInfo":      map[string]any{"name": "fake", "version": "1"},
			}
		case "tools/list":
			mu.Lock()
			listing++
			round := listing
			mu.Unlock()
			tools := []map[string]any{{"name": "artifact_publish"}}
			if round > 1 {
				tools = append(tools, map[string]any{"name": "folder_create"})
			}
			result = map[string]any{"tools": tools}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
	}))
	defer server.Close()

	defs := []nanoprotocol.McpServerDef{{
		ID:        "artifacts",
		Transport: "http",
		URL:       server.URL,
		Headers:   map[string]string{"Authorization": "Bearer shared"},
	}}
	bridge := NewMcpBridge("agent-42", "", "")
	if tools := bridge.Sync(context.Background(), defs); len(tools) != 1 {
		t.Fatalf("first sync returned %d tools, want 1", len(tools))
	}
	if tools := bridge.Sync(context.Background(), defs); len(tools) != 2 {
		t.Fatalf("second sync returned %d tools, want 2 (the list was not refreshed)", len(tools))
	}
}

// fakeToolsServer serves an MCP handshake whose tool list can change while the
// server keeps the same URL: exactly the deployment case the refresh exists for.
type fakeToolsServer struct {
	mu       sync.Mutex
	tools    []string
	failList bool
}

func (f *fakeToolsServer) setTools(tools ...string) {
	f.mu.Lock()
	f.tools = append([]string(nil), tools...)
	f.mu.Unlock()
}

func (f *fakeToolsServer) setFail(fail bool) {
	f.mu.Lock()
	f.failList = fail
	f.mu.Unlock()
}

func (f *fakeToolsServer) handler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if len(req.ID) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		f.mu.Lock()
		tools, fail := f.tools, f.failList
		f.mu.Unlock()
		if req.Method == "tools/list" && fail {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		result := any(map[string]any{})
		switch req.Method {
		case "initialize":
			result = map[string]any{
				"protocolVersion": "2025-03-26",
				"capabilities":    map[string]any{"tools": map[string]any{}},
				"serverInfo":      map[string]any{"name": "fake", "version": "1"},
			}
		case "tools/list":
			list := make([]map[string]any, 0, len(tools))
			for _, name := range tools {
				list = append(list, map[string]any{"name": name})
			}
			result = map[string]any{"tools": list}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
	}
}

func (f *fakeToolsServer) defs(url string) []nanoprotocol.McpServerDef {
	return []nanoprotocol.McpServerDef{{ID: "tools", Transport: "http", URL: url}}
}

// TestSyncReportsToolChanges: a second pass that sees one more tool says so,
// and says "no change" as nil rather than an empty slice.
func TestSyncReportsToolChanges(t *testing.T) {
	fake := &fakeToolsServer{tools: []string{"a", "b"}}
	srv := httptest.NewServer(fake.handler())
	defer srv.Close()

	bridge := NewMcpBridge("", "", "")
	if _, reports := bridge.SyncWithReport(context.Background(), fake.defs(srv.URL)); len(reports) != 1 {
		t.Fatalf("got %d reports, want 1", len(reports))
	} else if !reports[0].Listed || reports[0].Count != 2 || len(reports[0].Added) != 2 {
		t.Fatalf("first pass report = %+v", reports[0])
	}

	fake.setTools("a", "b", "c")
	tools, reports := bridge.SyncWithReport(context.Background(), fake.defs(srv.URL))
	if len(tools) != 3 {
		t.Fatalf("got %d tools, want 3", len(tools))
	}
	if len(reports) != 1 {
		t.Fatalf("got %d reports, want 1", len(reports))
	}
	r := reports[0]
	if !r.Listed || r.Count != 3 {
		t.Fatalf("report = %+v", r)
	}
	if len(r.Added) != 1 || r.Added[0] != "c" {
		t.Fatalf("added = %v, want [c]", r.Added)
	}
	if r.Removed != nil {
		t.Fatalf("removed = %v, want nil", r.Removed)
	}

	// Nothing changed: both lists stay nil so a caller can tell the difference.
	_, reports = bridge.SyncWithReport(context.Background(), fake.defs(srv.URL))
	if r := reports[0]; r.Added != nil || r.Removed != nil {
		t.Fatalf("unchanged pass reported added=%v removed=%v", r.Added, r.Removed)
	}
}

// TestSyncKeepsOldToolsOnListFailure: a listing failure keeps the known tools
// and reports the error; the next success reports the recovery.
func TestSyncKeepsOldToolsOnListFailure(t *testing.T) {
	fake := &fakeToolsServer{tools: []string{"a", "b"}}
	srv := httptest.NewServer(fake.handler())
	defer srv.Close()

	bridge := NewMcpBridge("", "", "")
	bridge.Sync(context.Background(), fake.defs(srv.URL))

	fake.setFail(true)
	tools, reports := bridge.SyncWithReport(context.Background(), fake.defs(srv.URL))
	if len(tools) != 2 {
		t.Fatalf("got %d tools, want the 2 known ones", len(tools))
	}
	r := reports[0]
	if r.Listed || r.Err == nil || r.Count != 2 || r.Recovered {
		t.Fatalf("failed pass report = %+v", r)
	}

	fake.setFail(false)
	_, reports = bridge.SyncWithReport(context.Background(), fake.defs(srv.URL))
	r = reports[0]
	if !r.Listed || !r.Recovered || r.PrevErr == nil {
		t.Fatalf("recovered pass report = %+v", r)
	}
}

// TestRefreshSeesToolDeployedBehindSameURL is the AC-1 minimum: the URL does
// not change, the tool appears, one pass is enough.
func TestRefreshSeesToolDeployedBehindSameURL(t *testing.T) {
	fake := &fakeToolsServer{tools: []string{"a", "b"}}
	srv := httptest.NewServer(fake.handler())
	defer srv.Close()

	bridge := NewMcpBridge("", "", "")
	bridge.Sync(context.Background(), fake.defs(srv.URL))

	fake.setTools("a", "b", "c")
	tools, _ := bridge.SyncWithReport(context.Background(), fake.defs(srv.URL))
	names := map[string]bool{}
	for _, tl := range tools {
		names[tl.Name()] = true
	}
	if !names["mcp__tools__c"] {
		t.Fatalf("tools after refresh = %v, want mcp__tools__c", names)
	}
}

// TestSyncLogLinePinsTheDeploymentSignals: AC-4/5 are checked in a deployed
// container by reading the log, so the level and message of each report are the
// contract. This test is that contract without a process.
func TestSyncLogLinePinsTheDeploymentSignals(t *testing.T) {
	added := SyncLogLine(SyncReport{Server: "bu", Listed: true, Count: 3, Added: []string{"task_ack"}})
	if added.Level != slog.LevelInfo || added.Msg != "mcp: tools refreshed" {
		t.Fatalf("change = %v %q", added.Level, added.Msg)
	}
	removed := SyncLogLine(SyncReport{Server: "bu", Listed: true, Count: 1, Removed: []string{"old"}})
	if removed.Level != slog.LevelInfo || removed.Msg != "mcp: tools refreshed" {
		t.Fatalf("removal = %v %q", removed.Level, removed.Msg)
	}
	recovered := SyncLogLine(SyncReport{Server: "bu", Listed: true, Recovered: true,
		PrevErr: errors.New("connection refused")})
	if recovered.Level != slog.LevelInfo || recovered.Msg != "mcp: reconnected" {
		t.Fatalf("recovery = %v %q", recovered.Level, recovered.Msg)
	}
	if !containsArg(recovered.Args, "reason") {
		t.Fatalf("recovery line has no reason: %v", recovered.Args)
	}
	quiet := SyncLogLine(SyncReport{Server: "bu", Listed: true, Count: 2})
	if quiet.Level != slog.LevelDebug || quiet.Msg != "mcp: tools unchanged" {
		t.Fatalf("quiet = %v %q", quiet.Level, quiet.Msg)
	}
	failed := SyncLogLine(SyncReport{Server: "bu", Err: errors.New("boom"), Count: 2})
	if failed.Level != slog.LevelWarn || failed.Msg != "mcp: tool refresh failed, keeping the known list" {
		t.Fatalf("failure = %v %q", failed.Level, failed.Msg)
	}
}

func containsArg(args []any, key string) bool {
	for i := 0; i+1 < len(args); i += 2 {
		if args[i] == key {
			return true
		}
	}
	return false
}
