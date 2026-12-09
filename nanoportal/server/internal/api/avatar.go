package api

import (
	"context"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strconv"

	"github.com/kobeyoung81/nanosec/nanoportal/server/internal/auth"
	"github.com/kobeyoung81/nanosec/nanoportal/server/internal/model"
	"github.com/kobeyoung81/nanosec/nanoportal/server/internal/repository"
	"github.com/kobeyoung81/nanosec/nanoportal/server/internal/store"
)

var avatarHashPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)

// handleUploadAvatar takes one multipart `file`, crops and resizes it to the two
// sizes the UI asks for, stores the result by content hash, and points the
// caller's avatar at it. The old blob is left alone: other identities may use it,
// and an orphan costs a few kilobytes.
func (server *Server) handleUploadAvatar(w http.ResponseWriter, r *http.Request) {
	identity := auth.FromContext(r.Context())
	if err := r.ParseMultipartForm(maxAvatarBytes); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "expected a multipart file"})
		return
	}
	avatar, ok := server.readAvatarUpload(w, r)
	if !ok {
		return
	}
	if err := server.repo.SetUserAvatar(r.Context(), identity.UserID, avatar); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"avatar": avatar, "src": "/avatars/u/" + avatar.Hash + ".png"})
}

// handleAvatarBlob serves an uploaded portrait. It is deliberately public: the
// browser loads it through <img>, which carries no Authorization header, and the
// URL is a content hash, so nothing can be enumerated. Immutable because the hash
// changes with the bytes.
func (server *Server) handleAvatarBlob(w http.ResponseWriter, r *http.Request) {
	file := r.PathValue("file")
	hash := file[:len(file)-len(".png")]
	if !avatarHashPattern.MatchString(hash) {
		http.NotFound(w, r)
		return
	}
	size := 256
	if r.URL.Query().Get("size") == "64" {
		size = 64
	}
	blob, err := server.store.AvatarBlob(hash, size)
	if err != nil {
		writeError(w, err)
		return
	}
	if blob == nil || len(blob.PNG256) == 0 {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	w.Header().Set("Content-Length", strconv.Itoa(len(blob.PNG256)))
	_, _ = w.Write(blob.PNG256)
}

// handleUploadAgentAvatar is the same pipeline for one agent, owner-checked: an
// agent's portrait belongs to whoever owns the agent.
func (server *Server) handleUploadAgentAvatar(w http.ResponseWriter, r *http.Request) {
	identity := auth.FromContext(r.Context())
	agentID := r.PathValue("agentID")
	existing, err := server.store.GetAgent(agentID)
	if err != nil || existing == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "agent not found"})
		return
	}
	if !identity.CanManageUsers() && existing.UserID != identity.UserID {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "not the agent owner"})
		return
	}
	avatar, ok := server.readAvatarUpload(w, r)
	if !ok {
		return
	}
	if err := server.store.SetAgentAvatar(agentID, avatar); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"avatar": avatar, "src": "/avatars/u/" + avatar.Hash + ".png"})
}

// readAvatarUpload parses, crops, stores and returns the avatar the caller
// posted; it writes the response itself when the upload is unusable.
func (server *Server) readAvatarUpload(w http.ResponseWriter, r *http.Request) (*model.Avatar, bool) {
	if err := r.ParseMultipartForm(maxAvatarBytes); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "expected a multipart file"})
		return nil, false
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "file is required"})
		return nil, false
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, maxAvatarBytes+1))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "unreadable file"})
		return nil, false
	}
	if len(raw) > maxAvatarBytes {
		writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "image is larger than 2 MB"})
		return nil, false
	}
	png256, png64, width, height, err := processAvatar(raw)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return nil, false
	}
	hash := avatarHash(png256)
	if err := server.store.PutAvatarBlob(store.AvatarBlob{
		ID: hash, PNG256: png256, PNG64: png64, Width: width, Height: height,
	}); err != nil {
		writeError(w, err)
		return nil, false
	}
	return &model.Avatar{Kind: "upload", Hash: hash}, true
}

// sweepAvatars drops portraits no identity points at. It walks the two owners of
// an avatar (accounts through the identity module, agents from the portal's own
// store) and keeps everything they reference; a hash still in use is never
// deleted, and the walk is bounded rather than clever.
func sweepAvatars(ctx context.Context, repo repository.Repository, st PortalStore) (map[string]any, error) {
	keep := map[string]bool{}
	users, err := repo.ListUsers(ctx, true)
	if err != nil {
		return nil, err
	}
	for _, u := range users {
		if u.Avatar != nil && u.Avatar.Hash != "" {
			keep[u.Avatar.Hash] = true
		}
	}
	hashes, err := st.AgentAvatarHashes()
	if err != nil {
		return nil, err
	}
	for _, h := range hashes {
		keep[h] = true
	}
	list := make([]string, 0, len(keep))
	for h := range keep {
		list = append(list, h)
	}
	before, err := st.AvatarBlobCount()
	if err != nil {
		return nil, err
	}
	removed, err := st.DeleteAvatarBlobsExcept(list)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"accounts": len(users), "referenced": len(list),
		"before": before, "removed": removed, "kept": before - removed,
	}, nil
}

// handleSweepAvatars is the manual trigger; StartAvatarSweeper calls the same
// function on a timer.
func (server *Server) handleSweepAvatars(w http.ResponseWriter, r *http.Request) {
	identity := auth.FromContext(r.Context())
	if !identity.CanManageUsers() {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "admin only"})
		return
	}
	result, err := sweepAvatars(r.Context(), server.repo, server.store)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// handleClearAvatar drops the caller's avatar back to the deterministic fallback.
func (server *Server) handleClearAvatar(w http.ResponseWriter, r *http.Request) {
	identity := auth.FromContext(r.Context())
	if err := server.repo.SetUserAvatar(r.Context(), identity.UserID, nil); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

var _ = errors.Is
