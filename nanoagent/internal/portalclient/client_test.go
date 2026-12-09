package portalclient

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// A rebuilt container's only chance to clear the stale flag is this startup call,
// so the path and the token are worth pinning.
func TestResetTurnRunning_CallsTheInternalEndpoint(t *testing.T) {
	var gotPath, gotAuth, gotMethod string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		gotMethod = r.Method
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"agent_id":"devmm-81ff30c1","reset":2}`))
	}))
	defer srv.Close()

	c := New(srv.URL, "tok")
	if err := c.ResetTurnRunning("devmm-81ff30c1"); err != nil {
		t.Fatalf("reset: %v", err)
	}
	if gotMethod != http.MethodPost {
		t.Fatalf("method = %s, want POST", gotMethod)
	}
	if gotPath != "/internal/v1/agents/devmm-81ff30c1/sessions/reset-running" {
		t.Fatalf("path = %q", gotPath)
	}
	if gotAuth != "Bearer tok" {
		t.Fatalf("authorization = %q", gotAuth)
	}
}

func TestResetTurnRunning_RequiresAnAgent(t *testing.T) {
	c := New("http://127.0.0.1:1", "")
	if err := c.ResetTurnRunning("  "); err == nil {
		t.Fatal("empty agent id was accepted")
	}
}
