package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/config"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/metrics"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/service"
)

// A backlog route without a token answers 401: it is behind the same wall as
// every other business route and never hints that a row exists.
func TestTodoRoutes_RequireUser(t *testing.T) {
	h := NewWithService(config.Defaults(), metrics.New(), &service.Service{}, "")
	for _, path := range []string{
		"/api/v1/bu/todos/units",
		"/api/v1/bu/todos?bu_id=bu1",
		"/api/v1/bu/todos/stats?bu_id=bu1",
		"/api/v1/bu/todos/tn_1",
		"/api/v1/bu/todos/tn_1/history",
		"/api/v1/bu/todo-members?bu_id=bu1",
		"/api/v1/bu/todo-batches?bu_id=bu1",
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s answered %d, want 401", path, rec.Code)
		}
	}
}

// AC-47: the register has no write entrance, so DELETE is 405, not a handler.
func TestTodoHistory_DeleteIs405(t *testing.T) {
	h := New(config.Defaults(), metrics.New())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/api/v1/bu/todos/tn_1/history", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("DELETE history answered %d, want 405", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "method_not_allowed") {
		t.Fatalf("body = %s", rec.Body.String())
	}
}

func TestTodoErrors_MapCodes(t *testing.T) {
	cases := []struct {
		code   string
		status int
	}{
		{service.CodeTodoNotFound, http.StatusNotFound},
		{service.CodeTodoNotOwner, http.StatusForbidden},
		{service.CodeAgentNotAllowed, http.StatusForbidden},
		{service.CodeTodoStateChanged, http.StatusConflict},
		{service.CodeTodoIllegal, http.StatusConflict},
		{service.CodeTodoField, http.StatusUnprocessableEntity},
		{service.CodeTodoReason, http.StatusUnprocessableEntity},
		{service.CodeTodoBatch, http.StatusConflict},
		{service.CodeTodoTransfer, http.StatusConflict},
		{service.CodeTodoMember, http.StatusUnprocessableEntity},
		{"storage_unavailable", http.StatusServiceUnavailable},
	}
	for _, c := range cases {
		rec := httptest.NewRecorder()
		writeServiceError(rec, &service.Problem{Code: c.code, Text: "x", Params: map[string]any{"field": "title"}})
		if rec.Code != c.status {
			t.Fatalf("%s = %d, want %d", c.code, rec.Code, c.status)
		}
		var body struct {
			Code   string         `json:"code"`
			Params map[string]any `json:"params"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if body.Code != c.code || body.Params["field"] != "title" {
			t.Fatalf("%s body = %+v", c.code, body)
		}
	}
}

// B2: the history route is two segments; the handler must read the id from that
// shape. It used the one-segment parser and answered bad_path for every read.
func TestTodoPathParsers(t *testing.T) {
	req := func(path string) *http.Request {
		return httptest.NewRequest(http.MethodGet, path, nil)
	}
	cases := []struct {
		name   string
		parse  func(*http.Request) (string, bool)
		path   string
		want   string
		wantOK bool
	}{
		{"get one", todoIDFrom, "/api/v1/bu/todos/td_1", "td_1", true},
		{"get refuses history", todoIDFrom, "/api/v1/bu/todos/td_1/history", "", false},
		{"get refuses the literal units", todoIDFrom, "/api/v1/bu/todos/units", "", false},
		{"history", todoHistoryIDFrom, "/api/v1/bu/todos/td_1/history", "td_1", true},
		{"history refuses one segment", todoHistoryIDFrom, "/api/v1/bu/todos/td_1", "", false},
		{"history refuses another tail", todoHistoryIDFrom, "/api/v1/bu/todos/td_1/schedule", "", false},
		{"action", func(r *http.Request) (string, bool) { id, a, ok := todoActionFrom(r); return id, ok && a == "schedule" }, "/api/v1/bu/todos/td_1/schedule", "td_1", true},
		{"action refuses history", func(r *http.Request) (string, bool) { id, _, ok := todoActionFrom(r); return id, ok }, "/api/v1/bu/todos/td_1/history", "", false},
	}
	for _, c := range cases {
		got, ok := c.parse(req(c.path))
		if ok != c.wantOK || (ok && got != c.want) {
			t.Fatalf("%s: %s -> (%q,%v), want (%q,%v)", c.name, c.path, got, ok, c.want, c.wantOK)
		}
	}
}

// handlerSurface builds the backlog routes with a fixed caller and a service
// that has no storage. A handler that parsed the path correctly reaches the
// service and answers storage_unavailable; one that did not answers bad_path.
// This is what the route-table test could not see (review B2).
func handlerSurface(t *testing.T) http.Handler {
	t.Helper()
	s := &server{
		cfg: config.Defaults(), reg: metrics.New(), svc: &service.Service{},
		identityFn: func(*http.Request) (string, error) { return "u:a", nil },
	}
	mux := http.NewServeMux()
	s.registerTodo(mux)
	return mux
}

func TestTodoHistory_ReachesTheService(t *testing.T) {
	h := handlerSurface(t)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/bu/todos/td_1/history", nil))
	if rec.Code == http.StatusBadRequest {
		t.Fatalf("history answered bad_path for a well-formed path: %s", rec.Body.String())
	}
	var body struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if body.Code != "storage_unavailable" {
		t.Fatalf("history did not reach the service: %d %s", rec.Code, rec.Body.String())
	}
}

// The three new codes map to 422; everything else keeps its status.
func TestTodoErrors_MapTheEditCodes(t *testing.T) {
	for _, code := range []string{
		service.CodeTodoRevRequired, service.CodeTodoFieldNotEdit, service.CodeTodoPriority,
	} {
		rec := httptest.NewRecorder()
		writeServiceError(rec, &service.Problem{Code: code, Text: "x", Params: map[string]any{"fields": []string{"status"}}})
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("%s = %d, want 422", code, rec.Code)
		}
	}
}

// The list route parses priority/sort itself; an unknown value is the caller's
// mistake (400), while a well-formed one reaches the service (which has no
// storage here, so 503).
func TestTodoList_PriorityAndSortQuery(t *testing.T) {
	h := handlerSurface(t)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/bu/todos?bu_id=bu1&priority=urgent", nil))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "bad_parameter") {
		t.Fatalf("unknown priority = %d %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/bu/todos?bu_id=bu1&sort=priority_desc", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown sort = %d %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/bu/todos?bu_id=bu1&priority=P1,unset&sort=priority", nil))
	var body struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if body.Code != "storage_unavailable" {
		t.Fatalf("a valid priority/sort did not reach the service: %d %s", rec.Code, rec.Body.String())
	}
}

// An edit body is decoded as a raw map so the service can name every refused
// key; without rev the answer is the settled 422, not a generic 400.
func TestTodoEdit_RequiresRevAtTheHTTPLayer(t *testing.T) {
	h := handlerSurface(t)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPatch, "/api/v1/bu/todos/td_1", strings.NewReader(`{"title":"after"}`))
	req.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(rec, req)
	var body struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if body.Code != service.CodeTodoRevRequired {
		t.Fatalf("PATCH without rev = %d %s", rec.Code, rec.Body.String())
	}
}
