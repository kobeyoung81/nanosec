package api

import (
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/service"
)

// hSpecs is the definition library list: every definition in the organisation
// with its newest version and the units following it.
func (s *server) hSpecs(w http.ResponseWriter, r *http.Request) {
	org, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	rows, err := s.svc.ListSpecs(r.Context(), org)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"code": "list_failed", "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"specs": rows})
}

// hSpec is one definition with its versions and units.
func (s *server) hSpec(w http.ResponseWriter, r *http.Request) {
	org, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	id := pathParam(r.URL.Path, 4)
	sp, err := s.svc.GetSpec(r.Context(), org, id)
	if err != nil {
		writeSpecError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sp)
}

// hSpecVersion stores a new definition version. The body is either the raw
// *.bu.json or a multipart upload with a `file` field, so the import dialog can
// reuse the same request it already builds.
func (s *server) hSpecVersion(w http.ResponseWriter, r *http.Request) {
	org, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	raw, err := readDefinition(r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": "bad_body", "error": err.Error()})
		return
	}
	res, err := s.svc.ImportSpec(r.Context(), org, org, raw, service.ImportOptions{})
	if err != nil {
		writeSpecError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, res)
}

// hCreateUnit deploys one definition version as a new unit.
func (s *server) hCreateUnit(w http.ResponseWriter, r *http.Request) {
	org, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	var body struct {
		SpecID      string `json:"spec_id"`
		SpecVersion int    `json:"spec_version"`
		UnitID      string `json:"unit_id"`
		Name        string `json:"name"`
	}
	if err := decodeBody(r, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": "bad_body", "error": err.Error()})
		return
	}
	unit, err := s.svc.CreateUnitFromSpec(r.Context(), org, body.SpecID, body.SpecVersion, body.UnitID, body.Name, org)
	if err != nil {
		writeSpecError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"business_unit": unit})
}

// hUpgradeUnit moves one unit to another definition version.
func (s *server) hUpgradeUnit(w http.ResponseWriter, r *http.Request) {
	org, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	id := pathParam(r.URL.Path, 4)
	var body struct {
		SpecVersion int `json:"spec_version"`
	}
	if err := decodeBody(r, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": "bad_body", "error": err.Error()})
		return
	}
	unit, changed, err := s.svc.UpgradeUnit(r.Context(), org, id, body.SpecVersion, org)
	if err != nil {
		writeSpecError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"business_unit": unit, "changed": changed})
}

// readDefinition accepts a multipart upload or a raw JSON body.
func readDefinition(r *http.Request) ([]byte, error) {
	ct := r.Header.Get("Content-Type")
	if strings.HasPrefix(ct, "multipart/form-data") {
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
	return io.ReadAll(io.LimitReader(r.Body, 8<<20))
}

// writeSpecError keeps the definition library's failures distinguishable: a
// missing definition is 404, a name clash is 409, a bad request is 422.
func writeSpecError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, service.ErrSpecNotFound):
		writeJSON(w, http.StatusNotFound, map[string]any{"code": "spec_not_found", "error": err.Error()})
	case errors.Is(err, service.ErrSpecVersionNotFound):
		writeJSON(w, http.StatusNotFound, map[string]any{"code": "spec_version_not_found", "error": err.Error()})
	case errors.Is(err, service.ErrUnitExists):
		writeJSON(w, http.StatusConflict, map[string]any{"code": "unit_exists", "error": err.Error()})
	case errors.Is(err, service.ErrDraftPending):
		writeJSON(w, http.StatusConflict, map[string]any{"code": "draft_pending", "error": err.Error()})
	case errors.Is(err, service.ErrUnitIDInvalid):
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"code": "unit_id_invalid", "error": err.Error()})
	case errors.Is(err, service.ErrBadAction):
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"code": "bad_action", "error": err.Error()})
	case errors.Is(err, service.ErrConflict):
		writeJSON(w, http.StatusConflict, map[string]any{"code": "conflict", "error": err.Error()})
	case errors.Is(err, service.ErrBindingScope):
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"code": "binding_scope", "error": err.Error()})
	case errors.Is(err, service.ErrBindingInvalid):
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"code": "binding_invalid", "error": err.Error()})
	case errors.Is(err, service.ErrStaleDraft):
		writeJSON(w, http.StatusConflict, map[string]any{"code": "stale_draft", "error": err.Error()})
	case errors.Is(err, service.ErrInstanceRunning):
		writeJSON(w, http.StatusConflict, map[string]any{"code": "instance_running", "error": err.Error()})
	default:
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"code": "schema_invalid", "error": err.Error()})
	}
}

// hRenameUnit changes the unit's display name only. The definition's name and
// the unit's id are untouched.
func (s *server) hRenameUnit(w http.ResponseWriter, r *http.Request) {
	org, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	id := pathParam(r.URL.Path, 4)
	var body struct {
		Name string `json:"name"`
	}
	if err := decodeBody(r, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": "bad_body", "error": err.Error()})
		return
	}
	unit, err := s.svc.Rename(r.Context(), org, id, body.Name)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"business_unit": unit})
}
