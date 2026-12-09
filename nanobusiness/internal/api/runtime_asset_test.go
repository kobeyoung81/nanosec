package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/config"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/metrics"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/service"
)

func TestTaskAssetPath(t *testing.T) {
	cases := []struct {
		name, path    string
		taskID, asset string
		ok            bool
	}{
		{"one asset", "/api/v1/bu/tasks/t-1/assets/gate-report", "t-1", "gate-report", true},
		{"missing asset", "/api/v1/bu/tasks/t-1/assets/", "", "", false},
		{"not an asset path", "/api/v1/bu/tasks/t-1/claim", "", "", false},
		{"extra segment", "/api/v1/bu/tasks/t-1/assets/gate-report/raw", "", "", false},
	}
	for _, c := range cases {
		taskID, asset, ok := taskAssetPath(c.path)
		if ok != c.ok || taskID != c.taskID || asset != c.asset {
			t.Fatalf("%s: got (%q,%q,%v), want (%q,%q,%v)", c.name, taskID, asset, ok, c.taskID, c.asset, c.ok)
		}
	}
}

func TestTaskAssetRejectsAPathWithoutAnAsset(t *testing.T) {
	s := &server{cfg: config.Defaults(), reg: metrics.New()}
	rec := httptest.NewRecorder()
	s.taskAsset(rec, httptest.NewRequest(http.MethodGet, "/api/v1/bu/tasks/t-1/assets/", nil), "u:1")
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "bad_path") {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}
}

func TestTaskAssetAnswersAccessWithoutAVerdict(t *testing.T) {
	cases := []struct {
		name     string
		view     *service.AssetContent
		err      error
		wantCode int
		wantRev  int
		wantText string
	}{
		{
			name: "a produced revision carries its text",
			view: &service.AssetContent{
				Asset: "gate-report", Revision: 2, MediaType: "application/json",
				Access: map[string]any{"kind": "text", "text": `{"exit_code":0}`},
			},
			wantCode: http.StatusOK, wantRev: 2, wantText: `{"exit_code":0}`,
		},
		{
			name:     "no revision and no binding is 404",
			err:      service.ErrNotFound,
			wantCode: http.StatusNotFound,
		},
		{
			name: "a binding with an empty body is still an answer",
			view: &service.AssetContent{
				Asset: "gate-report", Revision: 0,
				Access: map[string]any{"kind": "text", "text": ""},
			},
			wantCode: http.StatusOK, wantRev: 0, wantText: "",
		},
		{
			name:     "an asset outside the task is 403",
			err:      service.ErrForbidden,
			wantCode: http.StatusForbidden,
		},
	}
	for _, c := range cases {
		var gotOrg, gotTask, gotAsset string
		s := &server{cfg: config.Defaults(), reg: metrics.New()}
		s.readAsset = func(_ context.Context, org, taskID, asset string) (*service.AssetContent, error) {
			gotOrg, gotTask, gotAsset = org, taskID, asset
			return c.view, c.err
		}
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/bu/tasks/t-1/assets/gate-report", nil)
		s.writeTaskAsset(rec, req, "u:1", "t-1", "gate-report")

		if rec.Code != c.wantCode {
			t.Fatalf("%s: status %d, want %d (%s)", c.name, rec.Code, c.wantCode, rec.Body.String())
		}
		if gotOrg != "u:1" || gotTask != "t-1" || gotAsset != "gate-report" {
			t.Fatalf("%s: reader got (%q,%q,%q)", c.name, gotOrg, gotTask, gotAsset)
		}
		if c.wantCode != http.StatusOK {
			continue
		}
		var body map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		for key := range body {
			switch key {
			case "asset", "revision", "media_type", "access":
			default:
				t.Fatalf("%s: unexpected field %q", c.name, key)
			}
		}
		_, hasMedia := body["media_type"]
		if hasMedia != (c.view.MediaType != "") {
			t.Fatalf("%s: media_type present=%v", c.name, hasMedia)
		}
		if body["asset"] != "gate-report" || body["revision"] != float64(c.wantRev) {
			t.Fatalf("%s: body %v", c.name, body)
		}
		if _, ok := body["exit_code"]; ok {
			t.Fatalf("%s: the route must not judge: %v", c.name, body)
		}
		access, _ := body["access"].(map[string]any)
		if access["kind"] != "text" || access["text"] != c.wantText {
			t.Fatalf("%s: access %v", c.name, access)
		}
	}
}

func TestTaskAssetWithoutAReaderSaysSo(t *testing.T) {
	s := &server{cfg: config.Defaults(), reg: metrics.New()}
	rec := httptest.NewRecorder()
	s.writeTaskAsset(rec, httptest.NewRequest(http.MethodGet, "/api/v1/bu/tasks/t-1/assets/gate-report", nil), "u:1", "t-1", "gate-report")
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "storage_unavailable") {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}
}
