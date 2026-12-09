package service

import (
	"context"
	"testing"
	"time"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
)

// A lease that ran out is a new round: the task goes back to ready and must be
// offered again. maybeDispatch skips a task that still carries a dispatched_at,
// so a crashed agent used to park the task at ready forever.
func TestReleaseExpired_ClearsTheDispatchOfTheOldRound(t *testing.T) {
	now := time.Date(2026, 12, 8, 7, 0, 0, 0, time.UTC)
	port := store.NewMemPort()
	st := store.New(port)
	st.WithClock(func() time.Time { return now })

	wf := &store.Workflow{ID: "wf_1", OrgID: "u:1", BUID: "bu", WorkflowID: "flow", State: "running", StartedAt: now}
	if err := st.CreateWorkflow(wf); err != nil {
		t.Fatal(err)
	}
	lease := now.Add(-time.Minute)
	dispatched := now.Add(-31 * time.Minute)
	task := &store.Task{
		ID: "wf_1:T1", WorkflowID: "wf_1", OrgID: "u:1", BUID: "bu", Key: "T1",
		State: store.TaskInProgress, Assignee: "agent:a", LeaseUntil: &lease,
		DispatchedAt: &dispatched, DispatchAttempts: 1, UpdatedAt: now,
	}
	if err := st.CreateTask(task); err != nil {
		t.Fatal(err)
	}

	svc := (&Service{Now: func() time.Time { return now }}).WithPort(port)
	svc.releaseExpired(context.Background())

	got, ok := st.LoadTask("wf_1:T1")
	if !ok {
		t.Fatal("task disappeared")
	}
	if got.State != store.TaskReady {
		t.Fatalf("state = %q, want ready", got.State)
	}
	if got.DispatchedAt != nil {
		t.Fatalf("the old round's dispatch survived: %v", got.DispatchedAt)
	}
	if got.DispatchAttempts != 0 {
		t.Fatalf("attempts = %d, want 0", got.DispatchAttempts)
	}
	if got.LeaseUntil != nil || got.Assignee != "" {
		t.Fatalf("lease or assignee survived: %v %q", got.LeaseUntil, got.Assignee)
	}
}
