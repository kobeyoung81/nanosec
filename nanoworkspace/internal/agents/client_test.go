package agents

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestScheduledTaskModeReadsThePortalEndpoint(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/internal/v1/agents/agent-1/scheduled-task-mode" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"mode":"plan","source":"agent"}`))
	}))
	defer srv.Close()
	client := New(srv.URL, "tok")
	mode, err := client.ScheduledTaskMode(context.Background(), "agent-1")
	if err != nil || mode != "plan" {
		t.Fatalf("mode = %q, %v, want plan", mode, err)
	}
	if _, err := client.ScheduledTaskMode(context.Background(), "ghost"); err == nil {
		t.Fatal("404 answered without an error")
	}
}

func TestCronImportAgentsPaginates(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/internal/v1/cron/agents" {
			http.NotFound(w, r)
			return
		}
		switch r.URL.Query().Get("cursor") {
		case "":
			_, _ = w.Write([]byte(`{"agents":[{"id":"a-1","user_id":"u1"}],"next_cursor":"a-1"}`))
		case "a-1":
			_, _ = w.Write([]byte(`{"agents":[{"id":"a-2","user_id":"u2"}],"next_cursor":""}`))
		default:
			_, _ = w.Write([]byte(`{"agents":[],"next_cursor":""}`))
		}
	}))
	defer srv.Close()
	client := New(srv.URL, "tok")
	ctx := context.Background()
	first, next, err := client.CronImportAgents(ctx, "", 100)
	if err != nil || len(first) != 1 || first[0].ID != "a-1" || next != "a-1" {
		t.Fatalf("first page = %v next=%q err=%v", first, next, err)
	}
	second, next2, err := client.CronImportAgents(ctx, next, 100)
	if err != nil || len(second) != 1 || second[0].UserID != "u2" || next2 != "" {
		t.Fatalf("second page = %v next=%q err=%v", second, next2, err)
	}
}
