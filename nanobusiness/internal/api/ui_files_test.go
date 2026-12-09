package api

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/config"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/metrics"
)

func TestUIRoutes(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"plugin.json":     `{"contract":1,"plugin":"business"}`,
		"remoteEntry.js":  "export {}",
		"assets/index.js": "console.log(1)",
	}
	for name, body := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cfg := config.Defaults()
	cfg.UIDir = dir
	h := New(cfg, metrics.New())

	cases := []struct {
		path, cache string
		status      int
	}{
		{"/plugins/business/plugin.json", "no-cache", http.StatusOK},
		{"/plugins/business/remoteEntry.js", "no-cache", http.StatusOK},
		{"/plugins/business/assets/index.js", "public, max-age=31536000, immutable", http.StatusOK},
		{"/plugins/business/", "", http.StatusNotFound},
	}
	for _, c := range cases {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, c.path, nil))
		if rec.Code != c.status {
			t.Fatalf("%s = %d, want %d", c.path, rec.Code, c.status)
		}
		if c.cache != "" && rec.Header().Get("Cache-Control") != c.cache {
			t.Fatalf("%s cache = %q, want %q", c.path, rec.Header().Get("Cache-Control"), c.cache)
		}
	}
}

func TestUIRoutes_MissingDirIsNotFatal(t *testing.T) {
	cfg := config.Defaults()
	cfg.UIDir = filepath.Join(t.TempDir(), "nope")
	rec := httptest.NewRecorder()
	New(cfg, metrics.New()).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("healthz = %d after a missing UI dir", rec.Code)
	}
}
