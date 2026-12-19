package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/config"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/metrics"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/service"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
)

func TestTurnReportInternal(t *testing.T) {
	now := time.Date(2026, 12, 19, 8, 0, 0, 0, time.UTC)
	port := store.NewMemPort()
	st := store.New(port).WithClock(func() time.Time { return now })
	if err := st.CreateWorkflow(&store.Workflow{ID: "wf_1", OrgID: "u:1", BUID: "bu", WorkflowID: "flow", State: "running", StartedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateTask(&store.Task{ID: "wf_1:T1", WorkflowID: "wf_1", OrgID: "u:1", BUID: "bu", Key: "T1", State: store.TaskReady, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Assign("wf_1:T1", "agent:a", 5*time.Minute, "dispatch-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Ack("wf_1:T1", "agent:a", 15*time.Minute); err != nil {
		t.Fatal(err)
	}
	svc := (&service.Service{Now: func() time.Time { return now }}).WithPort(port)
	svc.WorkLease = 15 * time.Minute

	cfg := config.Defaults()
	cfg.InternalToken = "s3cret"
	h := NewWithService(cfg, metrics.New(), svc, "")

	body := map[string]any{
		"org_id": "u:1", "workflow_id": "wf_1", "task_id": "wf_1:T1",
		"agent_id": "a", "dispatch_id": "dispatch-1", "turn_id": "turn-1",
		"event": "heartbeat", "at": now.Format(time.RFC3339),
	}
	raw, _ := json.Marshal(body)

	post := func(token string, payload []byte) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/internal/v1/bu/turn-reports", bytes.NewReader(payload))
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		h.ServeHTTP(rec, req)
		return rec
	}

	if rec := post("", raw); rec.Code != http.StatusUnauthorized {
		t.Fatalf("no token: status %d, want 401", rec.Code)
	}
	if rec := post("wrong", raw); rec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong token: status %d, want 401", rec.Code)
	}
	rec := post("s3cret", raw)
	if rec.Code != http.StatusOK {
		t.Fatalf("valid report: status %d body %s", rec.Code, rec.Body.String())
	}
	var result service.TurnReportResult
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if !result.Applied {
		t.Fatalf("result = %+v, want applied", result)
	}

	if rec := post("s3cret", []byte("{bad")); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad JSON: status %d, want 400", rec.Code)
	}
	body["event"] = "bogus"
	raw, _ = json.Marshal(body)
	if rec := post("s3cret", raw); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad event: status %d, want 400", rec.Code)
	}

	// The endpoint is internal: it is not in the public route table.
	if _, ok := matchPath("/internal/v1/bu/turn-reports", http.MethodPost); ok {
		t.Fatal("internal turn-reports endpoint leaked into Routes()")
	}
	// Wrong method is 405, not a 404 typo.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/internal/v1/bu/turn-reports", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET turn-reports: status %d, want 405", rec.Code)
	}
}

func TestTurnReportInternal_UnconfiguredTokenDenies(t *testing.T) {
	cfg := config.Defaults()
	cfg.InternalToken = ""
	h := NewWithService(cfg, metrics.New(), (&service.Service{}).WithPort(store.NewMemPort()), "")
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/internal/v1/bu/turn-reports", bytes.NewReader([]byte(`{}`)))
	req.Header.Set("Authorization", "Bearer ")
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unconfigured token: status %d, want 401", rec.Code)
	}
}
