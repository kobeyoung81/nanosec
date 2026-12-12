package api

import "net/http"

func (s *server) hTodoMembers(w http.ResponseWriter, r *http.Request) {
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
	rows, err := s.svc.TodoMembers(r.Context(), org, owner, bu)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"members": rows})
}

func (s *server) hTodoMemberAdd(w http.ResponseWriter, r *http.Request) {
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
	var body struct {
		Principal string `json:"principal"`
	}
	if err := decodeBody(r, &body); err != nil {
		writeServiceError(w, err)
		return
	}
	if err := s.svc.TodoAddMember(r.Context(), org, owner, bu, body.Principal); err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"principal": body.Principal})
}

func (s *server) hTodoMemberRemove(w http.ResponseWriter, r *http.Request) {
	org, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	seg := segments(r.URL.Path, "/api/v1/bu/todo-members/")
	if len(seg) != 1 || seg[0] == "" {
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
	if err := s.svc.TodoRemoveMember(r.Context(), org, owner, bu, seg[0]); err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"removed": seg[0]})
}

func (s *server) hTodoMemberTriage(w http.ResponseWriter, r *http.Request) {
	org, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	seg := segments(r.URL.Path, "/api/v1/bu/todo-members/")
	if len(seg) != 2 || seg[0] == "" || seg[1] != "triage" {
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
	on := true
	var body struct {
		On *bool `json:"on"`
	}
	if err := decodeBody(r, &body); err == nil && body.On != nil {
		on = *body.On
	}
	if err := s.svc.TodoSetTriage(r.Context(), org, owner, bu, seg[0], on); err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"principal": seg[0], "triage": on})
}
