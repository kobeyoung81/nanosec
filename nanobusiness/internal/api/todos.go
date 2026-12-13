package api

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/service"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/todo"
)

// todoStatusOf is the one place a backlog code becomes an HTTP status. The
// browser switches on the code; the status is for everything that cannot.
func todoStatusOf(code string) int {
	switch code {
	case service.CodeTodoNotFound:
		return http.StatusNotFound
	case service.CodeTodoNotOwner, service.CodeAgentNotAllowed:
		return http.StatusForbidden
	case service.CodeTodoStateChanged, service.CodeTodoIllegal,
		service.CodeTodoBatch, service.CodeTodoTransfer, "bindings_missing":
		return http.StatusConflict
	case service.CodeTodoField, service.CodeTodoReason, service.CodeTodoMember,
		service.CodeTodoRevRequired, service.CodeTodoFieldNotEdit, service.CodeTodoPriority:
		return http.StatusUnprocessableEntity
	case "bad_parameter":
		return http.StatusBadRequest
	case "storage_unavailable":
		return http.StatusServiceUnavailable
	}
	return http.StatusInternalServerError
}

func unitFrom(r *http.Request) (org, bu string) {
	q := r.URL.Query()
	return q.Get("org_id"), q.Get("bu_id")
}

func multi(v []string) []string {
	out := []string{}
	for _, item := range v {
		for _, piece := range strings.Split(item, ",") {
			if s := strings.TrimSpace(piece); s != "" {
				out = append(out, s)
			}
		}
	}
	return out
}

func intQuery(r *http.Request, name string) int {
	n, _ := strconv.Atoi(r.URL.Query().Get(name))
	return n
}

func (s *server) hTodoUnits(w http.ResponseWriter, r *http.Request) {
	org, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	rows, err := s.svc.TodoUnits(r.Context(), org)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	// "Home" is a question about the caller's account, which the JWT answers even
	// when the service only knows a principal (an agent token).
	for i := range rows {
		rows[i].Home = rows[i].OrgID == org
	}
	writeJSON(w, http.StatusOK, map[string]any{"units": rows})
}

func (s *server) hTodoList(w http.ResponseWriter, r *http.Request) {
	org, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	owner, bu := unitFrom(r)
	if owner == "" {
		owner = org
	}
	if bu == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": "missing_ids"})
		return
	}
	priority, err := todo.ParsePriorityFilter(multi(q["priority"]))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": "bad_parameter", "error": "priority must be P0..P3 or unset"})
		return
	}
	sortMode, ok := todo.ParseSort(q.Get("sort"))
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": "bad_parameter", "error": "sort must be empty or priority"})
		return
	}
	f := todo.Filter{
		OrgID: owner, BUID: bu, View: todo.View(q.Get("view")),
		Status: multi(q["state"]), Type: multi(q["type"]), Source: multi(q["source"]),
		Assignee: multi(q["assignee"]), Priority: priority, Keyword: q.Get("q"),
		Archived: todo.ArchivedMode(q.Get("archived")),
		Page:     intQuery(r, "page"), Limit: intQuery(r, "limit"),
	}
	page, err := s.svc.TodoList(r.Context(), org, owner, bu, f, sortMode)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (s *server) hTodoCreate(w http.ResponseWriter, r *http.Request) {
	org, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	var body struct {
		service.TodoInput
		OrgID string `json:"org_id"`
		BUID  string `json:"bu_id"`
	}
	if err := decodeBody(r, &body); err != nil {
		writeServiceError(w, err)
		return
	}
	owner, bu := body.OrgID, body.BUID
	if owner == "" {
		owner, bu = unitFrom(r)
	}
	if owner == "" {
		owner = org
	}
	if bu == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": "missing_ids"})
		return
	}
	view, err := s.svc.TodoCreate(r.Context(), org, owner, bu, body.TodoInput)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, view)
}

func (s *server) hTodoGet(w http.ResponseWriter, r *http.Request) {
	org, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	id, ok := todoIDFrom(r)
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": "bad_path"})
		return
	}
	view, err := s.svc.TodoGet(r.Context(), org, id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *server) hTodoEdit(w http.ResponseWriter, r *http.Request) {
	org, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	id, ok := todoIDFrom(r)
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": "bad_path"})
		return
	}
	var body map[string]any
	if err := decodeBody(r, &body); err != nil {
		writeServiceError(w, err)
		return
	}
	view, err := s.svc.TodoEdit(r.Context(), org, id, body)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *server) hTodoDelete(w http.ResponseWriter, r *http.Request) {
	org, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	id, ok := todoIDFrom(r)
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": "bad_path"})
		return
	}
	if err := s.svc.TodoDelete(r.Context(), org, id); err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": id})
}

func (s *server) hTodoAction(w http.ResponseWriter, r *http.Request) {
	org, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	id, action, ok := todoActionFrom(r)
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": "bad_path"})
		return
	}
	var body service.TodoActionInput
	_ = decodeBody(r, &body)
	view, err := s.svc.TodoAct(r.Context(), org, id, todo.Action(action), body)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *server) hTodoByNumber(w http.ResponseWriter, r *http.Request) {
	org, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	seg := segments(r.URL.Path, "/api/v1/bu/todos/")
	if len(seg) != 2 || seg[0] != "by-number" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": "bad_path"})
		return
	}
	number, err := strconv.Atoi(seg[1])
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": "bad_path"})
		return
	}
	owner, bu := unitFrom(r)
	if owner == "" {
		owner = org
	}
	if bu == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": "missing_ids"})
		return
	}
	view, err := s.svc.TodoGetByNumber(r.Context(), org, owner, bu, number)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *server) hTodoHistory(w http.ResponseWriter, r *http.Request) {
	org, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	id, ok := todoHistoryIDFrom(r)
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": "bad_path"})
		return
	}
	rows, err := s.svc.TodoHistory(r.Context(), org, id, r.URL.Query().Get("ref"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"changes": rows})
}

func (s *server) hTodoStats(w http.ResponseWriter, r *http.Request) {
	org, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	owner, bu := unitFrom(r)
	if owner == "" {
		owner = org
	}
	if bu == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": "missing_ids"})
		return
	}
	stats, err := s.svc.TodoStats(r.Context(), org, owner, bu)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, stats)
}

// todoIDFrom reads /api/v1/bu/todos/{id}, refusing the literal segments that
// belong to their own routes.
func todoIDFrom(r *http.Request) (string, bool) {
	seg := segments(r.URL.Path, "/api/v1/bu/todos/")
	if len(seg) != 1 || seg[0] == "" {
		return "", false
	}
	switch seg[0] {
	case "units", "stats", "by-number":
		return "", false
	}
	return seg[0], true
}

// todoHistoryIDFrom reads /api/v1/bu/todos/{id}/history. It is its own parser
// because todoIDFrom reads exactly one segment, and reusing it made every
// history read answer bad_path (the review's B2).
func todoHistoryIDFrom(r *http.Request) (string, bool) {
	seg := segments(r.URL.Path, "/api/v1/bu/todos/")
	if len(seg) != 2 || seg[0] == "" || seg[1] != "history" {
		return "", false
	}
	return seg[0], true
}

// todoActionFrom reads /api/v1/bu/todos/{id}/{action}.
func todoActionFrom(r *http.Request) (string, string, bool) {
	seg := segments(r.URL.Path, "/api/v1/bu/todos/")
	if len(seg) != 2 || seg[0] == "" || seg[1] == "" || seg[1] == "history" {
		return "", "", false
	}
	return seg[0], seg[1], true
}
