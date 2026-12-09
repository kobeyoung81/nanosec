package api

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
)

// hDefinitions lists the newest published definition per workflow, which is what
// the workbench's "工作流" panel starts runs from.
func (s *server) hDefinitions(w http.ResponseWriter, r *http.Request) {
	org, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	rows, err := s.svc.Definitions(r.Context(), org)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"workflows": rows})
}

// hTasks is the cross-unit task overview. Filters: bu_id, state (comma list),
// assignee, overdue=1, limit, skip.
func (s *server) hTasks(w http.ResponseWriter, r *http.Request) {
	org, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	var states []string
	for _, part := range strings.Split(q.Get("state"), ",") {
		if part = strings.TrimSpace(part); part != "" {
			states = append(states, part)
		}
	}
	limit, _ := strconv.Atoi(q.Get("limit"))
	skip, _ := strconv.Atoi(q.Get("skip"))
	filter := store.TaskFilter{
		BUID: q.Get("bu_id"), States: states, Assignee: q.Get("assignee"),
		Overdue: q.Get("overdue") == "1", Q: q.Get("q"), Limit: limit, Skip: skip,
	}
	rows, err := s.svc.Tasks(r.Context(), org, filter)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	total, err := s.svc.TaskTotal(r.Context(), org, filter)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tasks": rows, "total": total})
}

// hStats is the overview's five-number strip: counts by task state, overdue,
// the last seven days, and what the instances are doing.
func (s *server) hStats(w http.ResponseWriter, r *http.Request) {
	org, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	stats, err := s.svc.Stats(r.Context(), org, r.URL.Query().Get("bu_id"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, stats)
}

// hBusinessDraftGet returns the unit's unpublished edit. No draft is a valid
// answer, so the body is {"draft": null} rather than 404.
func (s *server) hBusinessDraftGet(w http.ResponseWriter, r *http.Request) {
	org, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	id, ok := draftTarget(w, r)
	if !ok {
		return
	}
	d, err := s.svc.BusinessDraft(r.Context(), org, id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"draft": d})
}

// hBusinessDraftPut validates a spec and stores it as the draft. Publishing is
// the separate activate action; this handler never creates a version.
func (s *server) hBusinessDraftPut(w http.ResponseWriter, r *http.Request) {
	org, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	id, ok := draftTarget(w, r)
	if !ok {
		return
	}
	var body struct {
		Spec             json.RawMessage `json:"spec"`
		ExpectedChecksum string          `json:"expected_checksum"`
	}
	if err := decodeBody(r, &body); err != nil {
		writeServiceError(w, err)
		return
	}
	if len(body.Spec) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": "bad_request", "error": "spec is required"})
		return
	}
	d, err := s.svc.SaveBusinessDraft(r.Context(), org, id, body.Spec, body.ExpectedChecksum)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"draft": d})
}

// hBindingsDelete removes one role -> principal row.
func (s *server) hBindingsDelete(w http.ResponseWriter, r *http.Request) {
	org, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	id, ok := bindingsTarget(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	n, err := s.svc.DeleteBinding(r.Context(), org, id, q.Get("role"), q.Get("principal"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": n})
}

// draftTarget reads /business-units/{id}/draft.
func draftTarget(w http.ResponseWriter, r *http.Request) (string, bool) {
	seg := segments(r.URL.Path, "/api/v1/bu/business-units/")
	if len(seg) != 2 || seg[0] == "" || seg[1] != "draft" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": "bad_path"})
		return "", false
	}
	return seg[0], true
}
