package api

import "net/http"

// hRoleRename renames a role id in the draft and moves its bindings. It is a
// server-side action: the panel's local JSON would otherwise fight the rename,
// which is why the form disables it while there are unsaved edits.
func (s *server) hRoleRename(w http.ResponseWriter, r *http.Request) {
	org, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	id, role := pathParam(r.URL.Path, 4), pathParam(r.URL.Path, 6)
	var body struct {
		To               string `json:"to"`
		ExpectedChecksum string `json:"expected_checksum"`
	}
	if err := decodeBody(r, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": "bad_body", "error": err.Error()})
		return
	}
	d, err := s.svc.RenameRole(r.Context(), org, id, role, body.To, body.ExpectedChecksum)
	if err != nil {
		writeSpecError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}
