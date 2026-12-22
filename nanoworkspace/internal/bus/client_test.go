package bus

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestEffectiveBuiltinToolsReadsTheCapabilityView(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/user/capabilities/agents/agent-1" {
			http.NotFound(w, r)
			return
		}
		// C-34: resolved without a type_id (the agent's default mode type).
		if r.URL.Query().Get("type_id") != "" {
			t.Errorf("type_id was sent: %q", r.URL.RawQuery)
		}
		if r.URL.Query().Get("user_id") != "u1" || r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"builtin_tools":[
			{"id":"cron","effective":true},
			{"id":"cron_admin","effective":false}
		]}`))
	}))
	defer srv.Close()
	client := New(srv.URL, "tok")
	tools, err := client.EffectiveBuiltinTools(context.Background(), "u1", "agent-1")
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if !tools["cron"] || tools["cron_admin"] {
		t.Fatalf("tools = %v, want cron on and cron_admin off", tools)
	}
	// A failed read is an error, never an "allowed" map.
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv2.Close()
	if _, err := New(srv2.URL, "tok").EffectiveBuiltinTools(context.Background(), "u1", "agent-1"); err == nil {
		t.Fatal("503 answered without an error")
	}
}
