package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/kobeyoung81/nanosec/nanoportal/server/internal/api"
	"github.com/kobeyoung81/nanosec/nanoportal/server/internal/bustoken"
	"github.com/kobeyoung81/nanosec/nanoportal/server/internal/store"
)

// admin answers {"keys":[...]}, which is what broke the effective read on dev:
// the parser expected a bare array and the four keys came back empty. Both shapes
// are accepted so an older module cannot regress it either.
func TestPermissionKeysBothShapes(t *testing.T) {
	for _, body := range []string{
		`{"keys":[{"id":"agent_manage","default_action":"allow"}]}`,
		`[{"id":"agent_manage","default_action":"allow"}]`,
	} {
		body := body
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch {
			case r.URL.Path == "/api/v1/permission-keys":
				_, _ = w.Write([]byte(body))
			default:
				_, _ = w.Write([]byte(`{"permissions":[],"agent_permissions":[]}`))
			}
		}))
		t.Cleanup(srv.Close)

		t.Setenv(bustoken.EnvVar, "shared-token")
		env := newTestEnv(t, "user", api.Backends{BusURL: srv.URL, AdminURL: srv.URL})
		env.store.withAgent(store.AgentRecord{ID: "a-1", UserID: "test-admin", TypeID: "build", DisplayName: "One"})

		rec := doRequest(t, env.handler, http.MethodGet, "/api/user/v1/agents/a-1", "", env.token)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
		}
		var detail struct {
			Permissions map[string]string `json:"permissions"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &detail); err != nil {
			t.Fatal(err)
		}
		if detail.Permissions["agent_manage"] != "allow" {
			t.Fatalf("body %s: permissions = %v, want agent_manage=allow", body, detail.Permissions)
		}
	}
}
