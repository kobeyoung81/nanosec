package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/buildinfo"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/config"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/metrics"
)

func newTestHandler(enabled bool) http.Handler {
	cfg := config.Defaults()
	cfg.Enabled = enabled
	return New(cfg, metrics.New())
}

func TestHealthz(t *testing.T) {
	rec := httptest.NewRecorder()
	newTestHandler(true).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["build"] != buildinfo.ID() {
		t.Fatalf("healthz build = %v, want %q", body["build"], buildinfo.ID())
	}
	if body["status"] != "ok" || body["ok"] != true || body["service"] != "nanobusiness" {
		t.Fatalf("body %v", body)
	}
}

func TestMetricsExposeAllFamilies(t *testing.T) {
	rec := httptest.NewRecorder()
	newTestHandler(true).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/plain") {
		t.Fatalf("content type %q", ct)
	}
	for _, name := range []string{
		"business_events_applied_total",
		"business_tasks_total",
		"business_http_requests_total",
	} {
		if !strings.Contains(rec.Body.String(), name) {
			t.Fatalf("missing %s", name)
		}
	}
}

func TestBusinessRoutesAreGatedByTheSwitch(t *testing.T) {
	rec := httptest.NewRecorder()
	newTestHandler(false).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/bu/business-units", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("disabled: status %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "business_disabled") {
		t.Fatalf("disabled: body %s", rec.Body.String())
	}

	// Enabled but without a database: the route is live and says so, which is a
	// different answer from the 503 the switch gives.
	rec = httptest.NewRecorder()
	newTestHandler(true).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/bu/business-units", nil))
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "storage_unavailable") {
		t.Fatalf("enabled: status %d body %s", rec.Code, rec.Body.String())
	}
}

func TestRequestsAreCounted(t *testing.T) {
	reg := metrics.New()
	cfg := config.Defaults()
	h := New(cfg, reg)
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/healthz", nil))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/healthz", nil))

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if !strings.Contains(rec.Body.String(), `business_http_requests_total{method="GET",route="/healthz",status="OK"} 2`) {
		t.Fatalf("counter did not move: %s", rec.Body.String())
	}
}
