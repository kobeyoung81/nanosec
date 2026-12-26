package hypervisor

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func listRequest(agentID, path, rootQuery string) *http.Request {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/files/"+agentID+"?path="+path+rootQuery, nil)
	req.SetPathValue("agentID", agentID)
	return req
}

func contentUserRequest(method, agentID, path, body string) *http.Request {
	req := httptest.NewRequest(method, "/api/v1/files/"+agentID+"/content?path="+url.QueryEscape(path)+"&root=user", strings.NewReader(body))
	req.SetPathValue("agentID", agentID)
	return req
}

func opUserRequest(method, agentID, op, from, to string) *http.Request {
	q := "path=" + url.QueryEscape(from) + "&root=user"
	if to != "" {
		q += "&to=" + url.QueryEscape(to)
	}
	req := httptest.NewRequest(method, "/api/v1/files/"+agentID+"/"+op+"?"+q, nil)
	req.SetPathValue("agentID", agentID)
	return req
}

func decodeEntries(t *testing.T, body string) []fsEntry {
	t.Helper()
	var payload struct {
		Entries []fsEntry `json:"entries"`
	}
	if err := json.Unmarshal([]byte(body), &payload); err != nil {
		t.Fatalf("decode entries: %v: %s", err, body)
	}
	return payload.Entries
}

func hasEntryNames(entries []fsEntry, names ...string) bool {
	have := map[string]bool{}
	for _, e := range entries {
		have[e.Name] = true
	}
	for _, n := range names {
		if !have[n] {
			return false
		}
	}
	return true
}

func TestFilesUserRootList(t *testing.T) {
	server := newTestServer(t)
	for _, dir := range []string{"agents/agent-1", "agents/agent-2", "sharedspace"} {
		if err := os.MkdirAll(filepath.Join(server.dataRoot, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(server.dataRoot, "agents", "agent-2", "marker-b.txt"), []byte("B-ONLY"), 0o644); err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	server.handleListFiles(rec, listRequest("agent-1", "", "&root=user"))
	if rec.Code != http.StatusOK {
		t.Fatalf("list root=user: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if entries := decodeEntries(t, rec.Body.String()); !hasEntryNames(entries, "agents", "sharedspace") {
		t.Fatalf("root listing missing agents/sharedspace: %s", rec.Body.String())
	}

	rec = httptest.NewRecorder()
	server.handleListFiles(rec, listRequest("agent-1", "agents", "&root=user"))
	if rec.Code != http.StatusOK {
		t.Fatalf("list agents: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	dirs := 0
	for _, e := range decodeEntries(t, rec.Body.String()) {
		if e.IsDir {
			dirs++
		}
	}
	if dirs < 2 {
		t.Fatalf("agents listing has %d dirs, want at least 2: %s", dirs, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	server.handleListFiles(rec, listRequest("agent-1", "agents/agent-2", "&root=user"))
	if rec.Code != http.StatusOK {
		t.Fatalf("list agent-2: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if entries := decodeEntries(t, rec.Body.String()); !hasEntryNames(entries, "marker-b.txt") {
		t.Fatalf("agents/agent-2 listing missing marker-b.txt: %s", rec.Body.String())
	}
}

func TestFilesUserRootContentAcrossAgents(t *testing.T) {
	server := newTestServer(t)
	for _, dir := range []string{"agents/agent-1", "agents/agent-2"} {
		if err := os.MkdirAll(filepath.Join(server.dataRoot, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(server.dataRoot, "agents", "agent-2", "marker-b.txt"), []byte("B-ONLY"), 0o644); err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	server.handleFileContent(rec, contentUserRequest(http.MethodGet, "agent-1", "agents/agent-2/marker-b.txt", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("read across agents: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if rec.Body.String() != "B-ONLY" {
		t.Fatalf("read across agents body = %q, want B-ONLY", rec.Body.String())
	}

	rec = httptest.NewRecorder()
	server.handleFileContent(rec, contentUserRequest(http.MethodPut, "agent-1", "agents/agent-2/marker-b.txt", "UPDATED"))
	if rec.Code != http.StatusOK {
		t.Fatalf("write across agents: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	data, err := os.ReadFile(filepath.Join(server.dataRoot, "agents", "agent-2", "marker-b.txt"))
	if err != nil || string(data) != "UPDATED" {
		t.Fatalf("disk content = %q (err %v), want UPDATED in agent-2", data, err)
	}
	if _, err := os.Stat(filepath.Join(server.dataRoot, "agents", "agent-1", "agents", "agent-2", "marker-b.txt")); err == nil {
		t.Fatal("write with root=user landed inside the agent-1 home")
	}
}

func TestFilesUserRootCRUD(t *testing.T) {
	server := newTestServer(t)
	base := filepath.Join(server.dataRoot, "agents", "agent-1")
	if err := os.MkdirAll(base, 0o755); err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	server.handleFileMkdir(rec, opUserRequest(http.MethodPost, "agent-1", "mkdir", "agents/agent-1/newdir", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("mkdir: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	server.handleFileContent(rec, contentUserRequest(http.MethodPut, "agent-1", "agents/agent-1/newdir/f.txt", "hello"))
	if rec.Code != http.StatusOK {
		t.Fatalf("put: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	server.handleFileRename(rec, opUserRequest(http.MethodPost, "agent-1", "rename", "agents/agent-1/newdir/f.txt", "agents/agent-1/newdir/g.txt"))
	if rec.Code != http.StatusOK {
		t.Fatalf("rename: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	server.handleFileCopy(rec, opUserRequest(http.MethodPost, "agent-1", "copy", "agents/agent-1/newdir/g.txt", "agents/agent-1/newdir/h.txt"))
	if rec.Code != http.StatusOK {
		t.Fatalf("copy: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	server.handleFileContent(rec, contentUserRequest(http.MethodDelete, "agent-1", "agents/agent-1/newdir/h.txt", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("delete: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	if _, err := os.Stat(filepath.Join(base, "newdir", "g.txt")); err != nil {
		t.Fatalf("g.txt missing after CRUD: %v", err)
	}
	if _, err := os.Stat(filepath.Join(base, "newdir", "h.txt")); !os.IsNotExist(err) {
		t.Fatalf("h.txt should be gone after delete, stat err = %v", err)
	}

	rec = httptest.NewRecorder()
	server.handleListFiles(rec, listRequest("agent-1", "agents/ghost", "&root=user"))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing dir: expected 404, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestFilesUserRootProtected(t *testing.T) {
	server := newTestServer(t)
	for _, dir := range []string{"agents/agent-1", "agents/agent-2/agent", "sharedspace"} {
		if err := os.MkdirAll(filepath.Join(server.dataRoot, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	homesPath := filepath.Join(server.dataRoot, "agents", ".homes.json")
	if err := os.WriteFile(homesPath, []byte("{\"homes\":{}}"), 0o644); err != nil {
		t.Fatal(err)
	}

	protected := []string{"agents", "sharedspace", "agents/agent-2", "agents/agent-2/agent", "agents/.homes.json"}
	for _, p := range protected {
		rec := httptest.NewRecorder()
		server.handleFileContent(rec, contentUserRequest(http.MethodDelete, "agent-1", p, ""))
		if rec.Code != http.StatusForbidden {
			t.Errorf("DELETE %s: expected 403, got %d: %s", p, rec.Code, rec.Body.String())
		}
		if _, err := os.Stat(filepath.Join(server.dataRoot, p)); err != nil {
			t.Errorf("DELETE %s removed the entry: %v", p, err)
		}

		rec = httptest.NewRecorder()
		server.handleFileRename(rec, opUserRequest(http.MethodPost, "agent-1", "rename", p, "agents/agent-1/moved"))
		if rec.Code != http.StatusForbidden {
			t.Errorf("rename %s: expected 403, got %d: %s", p, rec.Code, rec.Body.String())
		}
		if _, err := os.Stat(filepath.Join(server.dataRoot, p)); err != nil {
			t.Errorf("rename %s removed the entry: %v", p, err)
		}

		rec = httptest.NewRecorder()
		server.handleFileCopy(rec, opUserRequest(http.MethodPost, "agent-1", "copy", p, "agents/agent-1/copied"))
		if rec.Code != http.StatusForbidden {
			t.Errorf("copy %s: expected 403, got %d: %s", p, rec.Code, rec.Body.String())
		}
	}

	rec := httptest.NewRecorder()
	server.handleFileContent(rec, contentUserRequest(http.MethodPut, "agent-1", "agents/.homes.json", "{\"homes\":{\"x\":\"y\"}}"))
	if rec.Code != http.StatusForbidden {
		t.Errorf("PUT agents/.homes.json: expected 403, got %d: %s", rec.Code, rec.Body.String())
	}
	if data, err := os.ReadFile(homesPath); err != nil || string(data) != "{\"homes\":{}}" {
		t.Errorf("agents/.homes.json changed: %q (err %v)", data, err)
	}

	rec = httptest.NewRecorder()
	server.handleListFiles(rec, listRequest("agent-1", "../../etc", "&root=user"))
	if rec.Code != http.StatusForbidden {
		t.Errorf("escape listing: expected 403, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestFilesUnknownRootRejected(t *testing.T) {
	server := newTestServer(t)
	rec := httptest.NewRecorder()
	server.handleListFiles(rec, listRequest("agent-1", "", "&root=else"))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown root: expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestFilesDefaultRootUnchanged(t *testing.T) {
	server := newTestServer(t)
	home := filepath.Join(server.dataRoot, "agents", "agent-1")
	if err := os.MkdirAll(filepath.Join(home, "workspace"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(server.dataRoot, "sharedspace"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "notes.txt"), []byte("n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "workspace", "w.txt"), []byte("w"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(server.dataRoot, "sharedspace"), filepath.Join(home, "sharedspace")); err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	server.handleListFiles(rec, listRequest("agent-1", "", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("default list: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	entries := decodeEntries(t, rec.Body.String())
	if hasEntryNames(entries, "agents") {
		t.Fatalf("default root listing must not show the data root: %s", rec.Body.String())
	}
	if !hasEntryNames(entries, "notes.txt", "workspace") {
		t.Fatalf("default root listing missing agent home entries: %s", rec.Body.String())
	}

	rec = httptest.NewRecorder()
	server.handleListFiles(rec, listRequest("agent-1", "workspace", ""))
	if rec.Code != http.StatusOK || !hasEntryNames(decodeEntries(t, rec.Body.String()), "w.txt") {
		t.Fatalf("default path=workspace listing = %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	server.handleFileContent(rec, fileRequest(t, http.MethodDelete, "agent-1", "sharedspace", ""))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("default DELETE sharedspace: expected 403, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestTerminalKillAnyAgent(t *testing.T) {
	server := newTestServer(t)
	tm := NewTerminalManager(server.dataRoot)
	server.SetTerminalManager(tm)

	att, err := tm.Open("agent-1", 80, 24, "", false)
	if err != nil {
		t.Fatalf("open: %v", err)
	}

	kill := func(agentID, terminalID string) int {
		req := httptest.NewRequest(http.MethodDelete, "/api/v1/terminals/"+agentID+"/"+terminalID, nil)
		req.SetPathValue("agentID", agentID)
		req.SetPathValue("terminalID", terminalID)
		rec := httptest.NewRecorder()
		server.handleTerminalKill(rec, req)
		return rec.Code
	}

	if code := kill("agent-2", att.TerminalID); code != http.StatusOK {
		t.Fatalf("kill from another agent: expected 200, got %d", code)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, ok := tm.Get(att.TerminalID); !ok {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if _, ok := tm.Get(att.TerminalID); ok {
		t.Fatal("session still present after kill from another agent")
	}
	if code := kill("agent-2", "no-such-terminal"); code != http.StatusNotFound {
		t.Fatalf("kill unknown id: expected 404, got %d", code)
	}
}
