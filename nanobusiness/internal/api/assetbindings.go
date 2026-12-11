package api

import (
	"net/http"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
)

// hAssetBindingsGet lists a unit's default bindings. They are the starting
// point every new instance inherits; a run may override them.
func (s *server) hAssetBindingsGet(w http.ResponseWriter, r *http.Request) {
	org, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	id := pathParam(r.URL.Path, 4)
	rows, err := s.svc.AssetBindings(r.Context(), org, id)
	if err != nil {
		writeSpecError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"bindings": rows})
}

// hAssetBindingsPut upserts the rows it is given. Validation is the service's:
// an address that cannot be read, or a write target that is a remote URI, is a
// 422 rather than something an instance discovers at start.
func (s *server) hAssetBindingsPut(w http.ResponseWriter, r *http.Request) {
	org, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	id := pathParam(r.URL.Path, 4)
	var body struct {
		Bindings []spec.AssetBinding `json:"bindings"`
	}
	if err := decodeBody(r, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": "bad_body", "error": err.Error()})
		return
	}
	n, err := s.svc.SetAssetBindings(r.Context(), org, id, body.Bindings)
	if err != nil {
		writeSpecError(w, err)
		return
	}
	rows, _ := s.svc.AssetBindings(r.Context(), org, id)
	writeJSON(w, http.StatusOK, map[string]any{"stored": n, "bindings": rows})
}

// hAssetBindingsDelete removes one default binding. Deleting a binding that is
// already gone is success: the caller asked for a state, and that state holds.
func (s *server) hAssetBindingsDelete(w http.ResponseWriter, r *http.Request) {
	org, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	id, asset := pathParam(r.URL.Path, 4), pathParam(r.URL.Path, 6)
	removed, err := s.svc.DeleteAssetBinding(r.Context(), org, id, asset)
	if err != nil {
		writeSpecError(w, err)
		return
	}
	rows, _ := s.svc.AssetBindings(r.Context(), org, id)
	writeJSON(w, http.StatusOK, map[string]any{"removed": removed, "bindings": rows})
}
