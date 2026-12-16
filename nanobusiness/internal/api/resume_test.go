package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/config"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/metrics"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/service"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
)

// The resume action is wired like redispatch: an unknown action is bad_action,
// a known one reaches the service (and reports not_found for a task nobody has).
func TestTaskAction_ResumeReachesTheService(t *testing.T) {
	svc := (&service.Service{}).WithPort(store.NewMemPort())
	s := &server{
		cfg: config.Defaults(), reg: metrics.New(), svc: svc,
		identityFn: func(*http.Request) (string, error) { return "u:1", nil },
	}
	h := NewWithService(config.Defaults(), metrics.New(), svc, "")
	_ = h

	for _, c := range []struct {
		action string
		status int
		code   string
	}{
		{"resume", http.StatusNotFound, "not_found"},
		{"no_such_action", http.StatusBadRequest, "bad_action"},
	} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/bu/tasks/wf_1:T1/"+c.action, nil)
		s.hTaskAction(rec, req)
		if rec.Code != c.status {
			t.Fatalf("%s: status %d, want %d (%s)", c.action, rec.Code, c.status, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), `"code":"`+c.code+`"`) {
			t.Fatalf("%s: body %s, want code %s", c.action, rec.Body.String(), c.code)
		}
	}
}

func TestWriteServiceError_ResumeExhaustedIs409(t *testing.T) {
	rec := httptest.NewRecorder()
	writeServiceError(rec, service.ErrResumeExhausted)
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409", rec.Code)
	}
	var body struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Code != "resume_exhausted" {
		t.Fatalf("code = %q, want resume_exhausted", body.Code)
	}
}
