package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/config"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/metrics"
)

// TestRoutes walks the card's surface: every route must exist under its method,
// and the wrong method must be 405 rather than 404.
func TestRoutes(t *testing.T) {
	all := Routes()
	if len(all) != 65 {
		t.Fatalf("want 65 routes, got %d", len(all))
	}
	h := New(config.Defaults(), metrics.New())

	seen := map[string]bool{}
	for _, rt := range all {
		key := rt.Method + " " + rt.Path
		if seen[key] {
			t.Fatalf("route declared twice: %s", key)
		}
		seen[key] = true

		path := strings.NewReplacer("{id}", "x", "{bu}", "x", "{role}", "R1", "{action}", "claim", "{kind}", "control", "{asset}", "gate-report").Replace(rt.Path)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(rt.Method, path, nil))
		if rec.Code == http.StatusNotFound || rec.Code == http.StatusMethodNotAllowed {
			t.Fatalf("%s answered %d", key, rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
			t.Fatalf("%s content type %q", key, ct)
		}
	}

	// A wrong method on a declared path is 405, not 404: the route exists.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/api/v1/bu/inbox", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("DELETE inbox answered %d, want 405", rec.Code)
	}
}

func TestMatchPath_SpecificBeatsWildcard(t *testing.T) {
	cases := []struct {
		path, method, want string
	}{
		{"/api/v1/bu/business-units/x/draft", "GET", "bu.draft.get"},
		{"/api/v1/bu/business-units/x/draft", "PUT", "bu.draft.put"},
		{"/api/v1/bu/business-units/x/bindings", "DELETE", "bu.bindings.delete"},
		{"/api/v1/bu/business-units/x/activate", "POST", "bu.action"},
		{"/api/v1/bu/todos/stats", "GET", "todo.stats"},
		{"/api/v1/bu/todos/units", "GET", "todo.units"},
		{"/api/v1/bu/todos/by-number/7", "GET", "todo.by_number"},
		{"/api/v1/bu/todos/td_1", "GET", "todo.get"},
		{"/api/v1/bu/todos/td_1/history", "GET", "todo.history"},
		{"/api/v1/bu/todos/td_1/schedule", "POST", "todo.action"},
		{"/api/v1/bu/todo-members/x/triage", "POST", "todo.members.triage"},
		{"/api/v1/bu/todo-batches/x/start", "POST", "todo.batches.action"},
	}
	for _, c := range cases {
		rt, ok := matchPath(c.path, c.method)
		if !ok || rt.Name != c.want {
			t.Fatalf("%s %s matched %q, want %q", c.method, c.path, rt.Name, c.want)
		}
	}
	// A wrong method must still resolve the specific path, not the wildcard.
	rt, ok := matchPath("/api/v1/bu/business-units/x/draft", "POST")
	if !ok || rt.Path != "/api/v1/bu/business-units/{id}/draft" {
		t.Fatalf("POST draft matched %q, want the draft path", rt.Path)
	}
}

func TestRoutes_PrefixIsTheCard(t *testing.T) {
	for _, rt := range Routes() {
		if !strings.HasPrefix(rt.Path, "/api/v1/bu/") {
			t.Fatalf("%s escapes the prefix", rt.Path)
		}
	}
	streams := Streams()
	if len(streams) != 2 {
		t.Fatalf("want 2 stream routes, got %d", len(streams))
	}
}
