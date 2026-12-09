package api

import (
	"log/slog"
	"net/http"
	"os"
	"strings"
)

// uiPath is the namespace this module's front end answers on.
const uiPath = "/plugins/business/"

// registerUIRoutes serves the built front end from dir. A missing directory is
// not an error: the module still answers its API, and the shell reports the page
// as unavailable.
func (s *server) registerUIRoutes(mux *http.ServeMux, dir string) {
	if dir == "" {
		return
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		slog.Info("no business front end in this image", "dir", dir)
		return
	}
	files := http.StripPrefix(uiPath, http.FileServer(http.Dir(dir)))
	mux.Handle("GET "+uiPath, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/") {
			http.NotFound(w, r)
			return
		}
		if strings.Contains(r.URL.Path, "/assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		files.ServeHTTP(w, r)
	}))
	slog.Info("serving the business front end", "dir", dir)
}
