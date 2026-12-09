package mcp

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/service"
)

// BlobURIPrefix is what the upload answers with and what a tool schema's
// x-mcp-file argument carries back in. It is a scheme, not a path: the runtime
// keeps the URI so a retried call can tell "already uploaded" from "a workspace
// path".
const BlobURIPrefix = "bu-blob://"

// BlobHandler serves the two endpoints a file argument needs: accept the bytes
// the runtime read from an agent's workspace, and hand them back by handle.
//
// This is the same mechanism nanoartifacts uses for html_file: the document
// never travels through tool arguments, so a long delivery cannot be cut off by
// an upstream stream limit.
func BlobHandler(svc *service.Service) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /mcp/blobs", func(w http.ResponseWriter, r *http.Request) {
		if svc == nil {
			writeBlobJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "storage_unavailable"})
			return
		}
		if r.Header.Get("X-Nanowork-Agent-ID") == "" {
			writeBlobJSON(w, http.StatusUnauthorized, map[string]any{"error": "missing agent identity"})
			return
		}
		// Refuse on the declared length before reading: a caller that says it is
		// sending 300 KiB should get 413 without the server buffering it.
		if r.ContentLength > service.MaxBlobBytes {
			writeBlobJSON(w, http.StatusRequestEntityTooLarge, map[string]any{
				"error": "body too large", "limit": service.MaxBlobBytes,
			})
			return
		}
		body := http.MaxBytesReader(w, r.Body, service.MaxBlobBytes)
		content, err := io.ReadAll(body)
		if err != nil {
			var tooBig *http.MaxBytesError
			if errors.As(err, &tooBig) {
				writeBlobJSON(w, http.StatusRequestEntityTooLarge, map[string]any{
					"error": "body too large", "limit": service.MaxBlobBytes,
				})
				return
			}
			writeBlobJSON(w, http.StatusBadRequest, map[string]any{"error": "cannot read the upload"})
			return
		}
		id, err := svc.PutBlob(r.Context(), content, r.Header.Get("Content-Type"))
		if err != nil {
			writeBlobJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		writeBlobJSON(w, http.StatusCreated, map[string]any{
			"blob_id": id, "uri": BlobURIPrefix + id, "size_bytes": len(content),
		})
	})
	mux.HandleFunc("GET /mcp/blobs/{id}", func(w http.ResponseWriter, r *http.Request) {
		if svc == nil {
			writeBlobJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "storage_unavailable"})
			return
		}
		if r.Header.Get("X-Nanowork-Agent-ID") == "" {
			writeBlobJSON(w, http.StatusUnauthorized, map[string]any{"error": "missing agent identity"})
			return
		}
		content, media, err := svc.GetBlob(r.Context(), r.PathValue("id"))
		if err != nil {
			writeBlobJSON(w, http.StatusNotFound, map[string]any{"error": "unknown blob"})
			return
		}
		if media != "" {
			w.Header().Set("Content-Type", media)
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(content)
	})
	return mux
}

// blobID accepts either the URI the upload answered with or the bare hash, so a
// caller that stores the handle and one that keeps the whole URI both work.
func blobID(value string) string {
	value = strings.TrimSpace(value)
	return strings.TrimPrefix(value, BlobURIPrefix)
}

// contentHash is the ledger's own hash of an inline body. It is not used by the
// blob path (the handle already is a hash) but keeps the two shapes comparable
// in logs and tests.
func contentHash(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func writeBlobJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
