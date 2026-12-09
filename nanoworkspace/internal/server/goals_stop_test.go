package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/kobeyoung81/nanosec/nanoprotocol"
	"github.com/kobeyoung81/nanosec/nanoworkspace/internal/auth"
	"github.com/kobeyoung81/nanosec/nanoworkspace/internal/goal"
	"github.com/kobeyoung81/nanosec/nanoworkspace/internal/store"
)

type fakePublisher struct {
	msgs []nanoprotocol.InboundMessage
	err  error
}

func (f *fakePublisher) PostInbound(_ context.Context, msg nanoprotocol.InboundMessage) error {
	f.msgs = append(f.msgs, msg)
	return f.err
}

// goalServerTestStore opens a throwaway database without applying manifests:
// these tests only create and read documents, they never rely on an index.
func goalServerTestStore(t *testing.T) *store.Store {
	t.Helper()
	uri := os.Getenv("NANOSEC_WORKSPACE_MONGO_URI")
	if uri == "" {
		t.Skip("NANOSEC_WORKSPACE_MONGO_URI not set")
	}
	u, err := url.Parse(uri)
	if err != nil {
		t.Fatalf("parse uri: %v", err)
	}
	var b [6]byte
	_, _ = rand.Read(b[:])
	u.Path = "/workspace_server_test_" + hex.EncodeToString(b[:])

	st, err := store.Open(context.Background(), u.String())
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() {
		_ = st.DB().Drop(context.Background())
		_ = st.Close(context.Background())
	})
	return st
}

func runningGoal(userID, id string) *store.Goal {
	next := time.Now().UTC()
	return &store.Goal{
		ID:          id,
		UserID:      userID,
		AgentID:     "devmm-81ff30c1",
		Channel:     "web",
		ChatID:      "chat1",
		SessionKey:  "chat1",
		Origin:      "manual",
		Title:       "diagnose",
		Condition:   "done",
		Mode:        "build",
		Status:      goal.Running,
		MaxRounds:   40,
		NextRoundAt: &next,
	}
}

// Calling cancel must do two things in one request: park the goal and post the
// /stop that aborts the turn. The state change alone left the agent running for
// the sweeper's whole grace period.
func TestGoalCancel_PostsStopForTheGoalSession(t *testing.T) {
	st := goalServerTestStore(t)
	ctx := context.Background()
	if err := st.Create(ctx, runningGoal("u1", "g_cancel")); err != nil {
		t.Fatalf("create: %v", err)
	}

	pub := &fakePublisher{}
	s := &Server{goals: st, stops: pub}
	req := httptest.NewRequest(http.MethodPost, "/goals/g_cancel/cancel", nil)
	req.SetPathValue("id", "g_cancel")
	req = req.WithContext(auth.WithIdentity(req.Context(), auth.Identity{UserID: "u1"}))
	rec := httptest.NewRecorder()

	s.handleGoalCancel(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
	}
	if len(pub.msgs) != 1 {
		t.Fatalf("posted %d messages, want 1", len(pub.msgs))
	}
	got := pub.msgs[0]
	if got.Content != "/stop" {
		t.Fatalf("content = %q, want /stop", got.Content)
	}
	if got.SessionID != "web:chat1" {
		t.Fatalf("session = %q, want web:chat1", got.SessionID)
	}
	if got.Channel != "web" || got.ChatID != "chat1" || got.AgentID != "devmm-81ff30c1" {
		t.Fatalf("message routing = %+v", got)
	}

	reloaded, err := st.Get(ctx, "u1", "g_cancel")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if reloaded.Status != goal.Cancelling {
		t.Fatalf("status = %q, want cancelling", reloaded.Status)
	}
}

// A bus that is down must not turn the cancel into an error: the sweeper still
// finishes the stop.
func TestGoalCancel_SucceedsWhenStopCannotBeDelivered(t *testing.T) {
	st := goalServerTestStore(t)
	ctx := context.Background()
	if err := st.Create(ctx, runningGoal("u1", "g_cancel_offline")); err != nil {
		t.Fatalf("create: %v", err)
	}

	s := &Server{goals: st, stops: &fakePublisher{err: context.DeadlineExceeded}}
	req := httptest.NewRequest(http.MethodPost, "/goals/g_cancel_offline/cancel", nil)
	req.SetPathValue("id", "g_cancel_offline")
	req = req.WithContext(auth.WithIdentity(req.Context(), auth.Identity{UserID: "u1"}))
	rec := httptest.NewRecorder()

	s.handleGoalCancel(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 even when /stop fails", rec.Code)
	}
}
