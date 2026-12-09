package server

import (
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"

	"github.com/kobeyoung81/nanosec/nanoadmin/internal/store"
)

// searchTermLimit bounds one free-text condition. A fragment long enough to
// matter is far shorter than this; the cap keeps a pasted document from becoming
// a pattern.
const searchTermLimit = 128

// searchTerm reads one filter parameter: trimmed, and capped in runes so a
// multi-byte fragment is never cut mid-character.
func searchTerm(r *http.Request, key string) string {
	value := strings.TrimSpace(r.URL.Query().Get(key))
	if runes := []rune(value); len(runes) > searchTermLimit {
		return strings.TrimSpace(string(runes[:searchTermLimit]))
	}
	return value
}

// clientIP extracts the client IP, honoring X-Forwarded-For.
func clientIP(r *http.Request) string {
	if forwarded := r.Header.Get("X-Forwarded-For"); forwarded != "" {
		if ip, _, err := net.SplitHostPort(forwarded); err == nil {
			return ip
		}
		return forwarded
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// restListAudit returns recent trail entries, filtered by the console's
// controls. The display names behind the ids are resolved here, once per page.
func (s *Server) restListAudit(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	entries, err := s.catalog.ListAudit(store.AuditFilter{
		Limit:        limit,
		Action:       searchTerm(r, "action"),
		Actor:        searchTerm(r, "actor"),
		ResourceType: searchTerm(r, "resource_type"),
		Resource:     searchTerm(r, "resource"),
	})
	if err != nil {
		slog.Error("list audit", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}
	if entries == nil {
		entries = []store.AuditEntry{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": entries})
}

// internalRecordAudit appends one entry to the trail.
//
// The bus and the portal both post here: an administrator's action is recorded
// where the action happens, and this service owns the collection — the id and
// the timestamp are its. The body carries who did what, not when.
func (s *Server) internalRecordAudit(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ActorID      string         `json:"actor_id"`
		ActorRole    string         `json:"actor_role"`
		Action       string         `json:"action"`
		ResourceType string         `json:"resource_type"`
		ResourceID   string         `json:"resource_id"`
		Detail       map[string]any `json:"detail,omitempty"`
		IP           string         `json:"ip"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid body"})
		return
	}
	if body.Action == "" || body.ResourceType == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "action and resource_type are required"})
		return
	}
	if body.ActorID == "" {
		body.ActorID = "system"
	}
	if body.ActorRole == "" {
		body.ActorRole = "service"
	}
	if body.IP == "" {
		body.IP = clientIP(r)
	}

	if err := s.catalog.RecordAudit(store.AuditEntry{
		ActorID: body.ActorID, ActorRole: body.ActorRole, Action: body.Action,
		ResourceType: body.ResourceType, ResourceID: body.ResourceID,
		Detail: body.Detail, IP: body.IP,
	}); err != nil {
		slog.Error("record audit", "action", body.Action, "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"status": "recorded"})
}
