package api

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/kobeyoung81/nanosec/nanoportal/server/internal/auth"
	"github.com/kobeyoung81/nanosec/nanoportal/server/internal/store"
)

// agentPinsPayload is the wire shape of the sidebar's pinned list. Count is what
// the feed header shows; computing it here keeps the client from trusting a
// length it may have edited optimistically.
//
// Items carry {kind, id}: an agent and a channel share one pinned list, so an id
// alone no longer says which row to draw.
type agentPinsPayload struct {
	Items []store.AgentPin `json:"items"`
	Count int              `json:"count"`
}

type setAgentPinsRequest struct {
	Items []store.AgentPin `json:"items"`
}

// handleGetAgentPins returns the caller's pinned objects in display order.
func (server *Server) handleGetAgentPins(w http.ResponseWriter, r *http.Request) {
	identity := auth.FromContext(r.Context())

	items, err := server.store.ListAgentPins(identity.UserID)
	if err != nil {
		slog.Error("list agent pins", "user_id", identity.UserID, "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}
	if items == nil {
		items = []store.AgentPin{}
	}
	writeJSON(w, http.StatusOK, agentPinsPayload{Items: items, Count: len(items)})
}

// handleSetAgentPins replaces the pinned list. The user id comes from the
// verified identity, never from the body.
func (server *Server) handleSetAgentPins(w http.ResponseWriter, r *http.Request) {
	var req setAgentPinsRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}
	identity := auth.FromContext(r.Context())

	if err := server.store.SetAgentPins(identity.UserID, req.Items); err != nil {
		if errors.Is(err, store.ErrAgentPinInvalid) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		slog.Error("set agent pins", "user_id", identity.UserID, "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}
	items := req.Items
	if items == nil {
		items = []store.AgentPin{}
	}
	writeJSON(w, http.StatusOK, agentPinsPayload{Items: items, Count: len(items)})
}
