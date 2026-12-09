package api

import (
	"net/http"
	"strings"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/service"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/templates"
)

// hTemplates lists the shipped lab templates. They are read-only: the only way to
// use one is to install a copy.
func (s *server) hTemplates(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireUser(w, r); !ok {
		return
	}
	rows, err := templates.Catalog()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"code": "catalog_unavailable", "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"templates": rows})
}

// hTemplateInstall copies one template into the caller's organisation. The agent
// chosen for agent roles defaults to the account's deterministic default agent.
func (s *server) hTemplateInstall(w http.ResponseWriter, r *http.Request) {
	org, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	seg := segments(r.URL.Path, "/api/v1/bu/templates/")
	if len(seg) != 2 || seg[0] == "" || seg[1] != "install" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": "bad_path"})
		return
	}
	var body struct {
		AgentID string `json:"agent_id"`
	}
	if r.Body != nil && r.ContentLength != 0 {
		if err := decodeBody(r, &body); err != nil {
			writeServiceError(w, err)
			return
		}
	}
	user := strings.TrimPrefix(org, "u:")
	if body.AgentID == "" {
		agent, err := s.svc.DefaultAgent(r.Context(), user)
		if err != nil {
			writeServiceError(w, err)
			return
		}
		body.AgentID = agent
	}
	res, err := s.svc.InstallTemplate(r.Context(), org, seg[0], body.AgentID, org)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, res)
}

func (s *server) hBindingsGet(w http.ResponseWriter, r *http.Request) {
	org, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	id, ok := bindingsTarget(w, r)
	if !ok {
		return
	}
	rows, err := s.svc.Bindings(r.Context(), org, id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"bindings": rows})
}

func (s *server) hBindingsSet(w http.ResponseWriter, r *http.Request) {
	org, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	id, ok := bindingsTarget(w, r)
	if !ok {
		return
	}
	var body struct {
		Bindings []service.Binding `json:"bindings"`
	}
	if err := decodeBody(r, &body); err != nil {
		writeServiceError(w, err)
		return
	}
	n, err := s.svc.SetBindings(r.Context(), org, id, body.Bindings)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	rows, err := s.svc.Bindings(r.Context(), org, id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"bound": n, "bindings": rows})
}

func bindingsTarget(w http.ResponseWriter, r *http.Request) (string, bool) {
	seg := segments(r.URL.Path, "/api/v1/bu/business-units/")
	if len(seg) != 2 || seg[0] == "" || seg[1] != "bindings" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": "bad_path"})
		return "", false
	}
	return seg[0], true
}
