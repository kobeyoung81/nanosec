// Package api is the module's HTTP surface.
//
// Today it answers two things: /healthz (is the process up) and /metrics (the
// seven families). The business routes exist as a placeholder so the disabled
// switch and the error shape are settled before the handlers are written: a
// caller that reaches /api/v1/bu/ while the module is off gets the same
// business_disabled code it will get later, not a 404 that looks like a typo.
package api

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/buildinfo"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/config"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/metrics"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/service"
)

const serviceName = "nanobusiness"

type server struct {
	cfg     config.Config
	reg     *metrics.Registry
	tickets *ticketStore
	svc     *service.Service
	keys    *jwks
	// readAsset is the one call the task-asset route makes; a test swaps it
	// so the handler's answer is pinned without a database.
	readAsset assetReader
	// identityFn replaces the JWT check in unit tests; nil verifies the token.
	identityFn func(*http.Request) (string, error)
}

// New builds the handler. route labels are coarse on purpose: the metric counts
// the surface, the access log carries the path.
func New(cfg config.Config, reg *metrics.Registry) http.Handler {
	return NewWithService(cfg, reg, nil, "")
}

// registerTodo mounts the three backlog prefixes. It is its own method so a
// handler test can build the surface without the rest of the router.
func (s *server) registerTodo(mux *http.ServeMux) {
	for _, prefix := range todoRoutePrefixes {
		mux.HandleFunc(prefix, s.todoDispatch)
		mux.HandleFunc(prefix+"/", s.todoDispatch)
	}
}

// NewWithService is New plus the storage-backed service and the JWKS endpoint.
func NewWithService(cfg config.Config, reg *metrics.Registry, svc *service.Service, jwksURL string) http.Handler {
	s := &server{cfg: cfg, reg: reg, tickets: newTicketStore(cfg.StreamTicketTTL), svc: svc}
	if svc != nil {
		s.readAsset = svc.AssetGet
	}
	if jwksURL != "" {
		s.keys = newJWKS(jwksURL)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", s.healthz)
	mux.HandleFunc("/metrics", s.metricsHandler)
	mux.HandleFunc("POST /internal/v1/bu/turn-reports", s.hTurnReport)
	s.registerBusiness(mux)
	s.registerTodo(mux)
	s.registerUIRoutes(mux, cfg.UIDir)
	// The catch-all keeps unknown business paths inside the module's error
	// shape instead of a bare 404 from the mux.
	mux.HandleFunc("/api/v1/bu/", s.business)
	return s.counted(mux)
}

func (s *server) counted(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		s.reg.Add("business_http_requests_total", map[string]string{
			"route":  routeLabel(r.URL.Path),
			"method": r.Method,
			"status": http.StatusText(rec.status),
		}, 1)
	})
}

func routeLabel(path string) string {
	switch {
	case path == "/healthz":
		return "/healthz"
	case path == "/metrics":
		return "/metrics"
	case strings.HasPrefix(path, "/api/v1/bu/"):
		return "/api/v1/bu"
	default:
		return "other"
	}
}

func (s *server) healthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":  "ok",
		"ok":      true,
		"service": serviceName,
		"enabled": s.cfg.Enabled,
		"build":   buildinfo.ID(),
	})
}

func (s *server) metricsHandler(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	_, _ = s.reg.WriteTo(w)
}

// business is the placeholder for the nineteen routes. It returns the settled
// error shapes: 503 when the switch is off, 501 until a handler lands.
func (s *server) business(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.Enabled {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{
			"error": "business module is disabled",
			"code":  "business_disabled",
		})
		return
	}
	if rt, ok := matchPath(r.URL.Path, r.Method); ok {
		w.Header().Set("Allow", rt.Method)
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{
			"error": "method not allowed", "code": "method_not_allowed", "allow": rt.Method,
		})
		return
	}
	writeJSON(w, http.StatusNotImplemented, map[string]any{
		"error": "not implemented yet",
		"code":  "not_implemented",
		"path":  r.URL.Path,
	})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

type statusRecorder struct {
	http.ResponseWriter
	status int
	wrote  bool
}

func (r *statusRecorder) WriteHeader(status int) {
	if r.wrote {
		return
	}
	r.status = status
	r.wrote = true
	r.ResponseWriter.WriteHeader(status)
}

func (r *statusRecorder) Write(p []byte) (int, error) {
	if !r.wrote {
		r.WriteHeader(http.StatusOK)
	}
	return r.ResponseWriter.Write(p)
}
