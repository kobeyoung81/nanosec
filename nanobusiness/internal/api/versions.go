package api

import (
	"net/http"
	"strconv"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/service"
)

// hVersions lists a unit's versions, newest first: the definition page's 版本 tab.
func (s *server) hVersions(w http.ResponseWriter, r *http.Request) {
	org, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	id, ok := unitSubresource(w, r, "versions")
	if !ok {
		return
	}
	rows, err := s.svc.Versions(r.Context(), org, id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"versions": rows})
}

// hDiff compares two versions by number (?a=1&b=2, default: the last two).
func (s *server) hDiff(w http.ResponseWriter, r *http.Request) {
	org, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	id, ok := unitSubresource(w, r, "diff")
	if !ok {
		return
	}
	a, _ := strconv.Atoi(r.URL.Query().Get("a"))
	b, _ := strconv.Atoi(r.URL.Query().Get("b"))
	out, err := s.svc.Diff(r.Context(), org, id, a, b)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// unitSubresource matches /business-units/{id}/{name}.
func unitSubresource(w http.ResponseWriter, r *http.Request, name string) (string, bool) {
	seg := segments(r.URL.Path, "/api/v1/bu/business-units/")
	if len(seg) != 2 || seg[0] == "" || seg[1] != name {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": "bad_path"})
		return "", false
	}
	return seg[0], true
}

// DiffView is what the definition page's upgrade panel draws.
type DiffView = service.DiffView
