package agent

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/kobeyoung81/nanosec/nanoprotocol"
)

func TestGoalContext_ManualSource(t *testing.T) {
	msg := &nanoprotocol.InboundMessage{
		SessionID: "web:chat1",
		Metadata: map[string]any{
			"source":  "goal_manual",
			"goal_id": "g1",
			"round":   float64(2),
			"verify":  false,
		},
	}
	gc := goalContextOf(msg)
	if gc.GoalID != "g1" || gc.Round != 2 {
		t.Fatalf("context = %+v, want goal g1 round 2", gc)
	}
	if !gc.Manual {
		t.Fatal("manual flag not set")
	}
}

func TestGoalContext_OrdinaryMessageHasNoGoal(t *testing.T) {
	msg := &nanoprotocol.InboundMessage{Metadata: map[string]any{"agent_mode": "build"}}
	if gc := goalContextOf(msg); gc.GoalID != "" {
		t.Fatalf("goal context = %+v, want empty", gc)
	}
}

func TestReportRoundFailure_PostsToWorkspace(t *testing.T) {
	var gotPath, gotAuth string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	t.Setenv("NANOSEC_WORKSPACE_URL", srv.URL)
	t.Setenv("NANOSEC_BUS_INTERNAL_TOKEN", "tok")

	a := &Agent{}
	msg := &nanoprotocol.InboundMessage{
		SessionID: "web:chat1",
		Metadata: map[string]any{
			"source":  "goal",
			"goal_id": "g1",
			"round":   float64(3),
		},
	}
	a.reportRoundFailure(msg, "provider_timeout", "timed out")

	if gotPath != "/goals/g1/round-failed" {
		t.Fatalf("path = %q, want /goals/g1/round-failed", gotPath)
	}
	if gotAuth != "Bearer tok" {
		t.Fatalf("authorization = %q, want Bearer tok", gotAuth)
	}
	if gotBody["round"] != float64(3) || gotBody["category"] != "provider_timeout" {
		t.Fatalf("body = %#v", gotBody)
	}
}

func TestReportRoundFailure_OrdinaryTurnSendsNothing(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	t.Setenv("NANOSEC_WORKSPACE_URL", srv.URL)

	a := &Agent{}
	a.reportRoundFailure(&nanoprotocol.InboundMessage{SessionID: "web:chat1"}, "provider_timeout", "x")

	if calls != 0 {
		t.Fatalf("workspace called %d times for an ordinary turn, want 0", calls)
	}
}
