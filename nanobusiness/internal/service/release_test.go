package service

import (
	"context"
	"testing"
	"time"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
)

// A task that was acknowledged and then went quiet is reported, not taken back:
// taking it away would throw out whatever the agent already produced.
func TestReleaseExpired_MarksQuietTasksStalled(t *testing.T) {
	now := time.Date(2026, 12, 8, 7, 0, 0, 0, time.UTC)
	port := store.NewMemPort()
	st := store.New(port)
	st.WithClock(func() time.Time { return now })

	wf := &store.Workflow{ID: "wf_1", OrgID: "u:1", BUID: "bu", WorkflowID: "flow", State: "running", StartedAt: now}
	if err := st.CreateWorkflow(wf); err != nil {
		t.Fatal(err)
	}
	lease := now.Add(-time.Minute)
	task := &store.Task{
		ID: "wf_1:T1", WorkflowID: "wf_1", OrgID: "u:1", BUID: "bu", Key: "T1",
		State: store.TaskInProgress, Assignee: "agent:a", LeaseUntil: &lease,
		AckedAt: &now, UpdatedAt: now,
	}
	if err := st.CreateTask(task); err != nil {
		t.Fatal(err)
	}

	svc := (&Service{Now: func() time.Time { return now }}).WithPort(port)
	svc.Store.WithClock(func() time.Time { return now })
	svc.releaseExpired(context.Background())

	got, ok := st.LoadTask("wf_1:T1")
	if !ok {
		t.Fatal("task disappeared")
	}
	if got.State != store.TaskInProgress {
		t.Fatalf("state = %q, want in_progress", got.State)
	}
	if !got.Stalled {
		t.Fatal("quiet task was not marked stalled")
	}
	if got.Assignee != "agent:a" {
		t.Fatalf("the owner was dropped: %q", got.Assignee)
	}
}
