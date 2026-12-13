package api

import (
	"net/http"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/service"
)

func (s *server) hTodoBatches(w http.ResponseWriter, r *http.Request) {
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
	rows, err := s.svc.TodoBatches(r.Context(), org, owner, bu)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"batches": rows})
}

func (s *server) hTodoBatchCreate(w http.ResponseWriter, r *http.Request) {
	org, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	var body struct {
		OrgID     string   `json:"org_id"`
		BUID      string   `json:"bu_id"`
		Name      string   `json:"name"`
		MemberIDs []string `json:"member_ids"`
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
	b, err := s.svc.TodoBatchCreate(r.Context(), org, owner, bu, body.Name, body.MemberIDs)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, b)
}

func (s *server) hTodoBatchGet(w http.ResponseWriter, r *http.Request) {
	org, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	seg := segments(r.URL.Path, "/api/v1/bu/todo-batches/")
	if len(seg) != 1 || seg[0] == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": "bad_path"})
		return
	}
	b, err := s.svc.TodoBatchGet(r.Context(), org, seg[0])
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, b)
}

func (s *server) hTodoBatchAction(w http.ResponseWriter, r *http.Request) {
	org, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	seg := segments(r.URL.Path, "/api/v1/bu/todo-batches/")
	if len(seg) != 2 || seg[0] == "" || seg[1] == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": "bad_path"})
		return
	}
	var body service.TodoBatchInput
	_ = decodeBody(r, &body)
	b, err := s.svc.TodoBatchAct(r.Context(), org, seg[0], service.BatchAction(seg[1]), body)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, b)
}
