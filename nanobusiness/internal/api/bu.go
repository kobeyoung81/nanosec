package api

import (
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/service"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
)

// requireUser resolves the caller or writes 401. Every business route is behind
// it; the MCP surface uses its own agent header instead.
func (s *server) requireUser(w http.ResponseWriter, r *http.Request) (string, bool) {
	if !s.cfg.Enabled {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"code": "business_disabled", "error": "business module is disabled"})
		return "", false
	}
	if s.svc == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"code": "storage_unavailable"})
		return "", false
	}
	org, err := s.identity(r)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"code": "unauthenticated"})
		return "", false
	}
	return org, true
}

func (s *server) hImport(w http.ResponseWriter, r *http.Request) {
	org, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": "bad_form"})
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": "missing_file"})
		return
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, 8<<20))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": "unreadable_file"})
		return
	}
	opts := service.ImportOptions{CreateUnit: true}
	switch r.FormValue("create_unit") {
	case "false", "0", "no":
		opts.CreateUnit = false
	}
	opts.UnitID = r.FormValue("unit_id")
	opts.UnitName = r.FormValue("unit_name")
	res, err := s.svc.ImportSpec(r.Context(), org, org, raw, opts)
	if err != nil {
		writeSpecError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, res)
}

func (s *server) hValidate(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireUser(w, r); !ok {
		return
	}
	raw, err := readUpload(r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": "missing_file"})
		return
	}
	rep, err := spec.Validate(raw)
	if err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"code": "schema_invalid", "error": err.Error()})
		return
	}
	status := http.StatusOK
	if rep.Blocked() {
		status = http.StatusUnprocessableEntity
	}
	writeJSON(w, status, rep)
}

func (s *server) hList(w http.ResponseWriter, r *http.Request) {
	org, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	scope := r.URL.Query().Get("scope")
	rows, err := s.svc.ListScope(r.Context(), org, scope)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"code": "list_failed"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"business_units": rows})
}

func (s *server) hExport(w http.ResponseWriter, r *http.Request) {
	org, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	id := pathParam(r.URL.Path, 4)
	bundle, err := s.svc.Export(r.Context(), org, id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"code": "not_found"})
		return
	}
	writeJSON(w, http.StatusOK, bundle)
}

func (s *server) hAction(w http.ResponseWriter, r *http.Request) {
	org, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/v1/bu/business-units/"), "/")
	if len(parts) != 2 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": "bad_path"})
		return
	}
	id, action := parts[0], parts[1]
	var (
		bu  any
		err error
	)
	if action == "activate" {
		bu, err = s.svc.Activate(r.Context(), org, id, org)
	} else {
		bu, err = s.svc.Action(r.Context(), org, id, action)
	}
	switch {
	case errors.Is(err, service.ErrNotFound):
		writeJSON(w, http.StatusNotFound, map[string]any{"code": "not_found"})
	case errors.Is(err, service.ErrBadAction):
		writeJSON(w, http.StatusConflict, map[string]any{"code": "invalid_transition", "error": err.Error()})
	case errors.Is(err, service.ErrBlocked):
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"code": "check_failed", "error": err.Error()})
	case errors.Is(err, service.ErrBindingsMissing):
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"code": "bindings_missing", "error": err.Error()})
	case errors.Is(err, service.ErrSchemaInvalid):
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"code": "schema_invalid", "error": err.Error()})
	case err != nil:
		writeJSON(w, http.StatusInternalServerError, map[string]any{"code": "action_failed", "error": err.Error()})
	default:
		writeJSON(w, http.StatusOK, bu)
	}
}

func readUpload(r *http.Request) ([]byte, error) {
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		return nil, err
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return io.ReadAll(io.LimitReader(file, 8<<20))
}

// pathParam returns the n-th path segment (0-based) of a request path.
func pathParam(path string, n int) string {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if n < len(parts) {
		return parts[n]
	}
	return ""
}
