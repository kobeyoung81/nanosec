package service

import (
	"context"
	"testing"
	"time"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
)

// A task that was acknowledged and then went quiet becomes awaiting_human with
// the stall mark; it keeps its owner and whatever the agent already produced.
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
	if got.State != store.TaskAwaitingHuman {
		t.Fatalf("state = %q, want awaiting_human", got.State)
	}
	if got.AwaitingCause != store.AwaitSilenceTimeout {
		t.Fatalf("awaiting cause = %q, want silence_timeout", got.AwaitingCause)
	}
	if !got.Stalled {
		t.Fatal("quiet task was not marked stalled")
	}
	if got.Assignee != "agent:a" {
		t.Fatalf("the owner was dropped: %q", got.Assignee)
	}
}

// The silence scan is bounded by the lease: a task that is still inside its
// window must not be marked, no matter how long it has been in progress. Without
// the bound every in_progress task would be flagged on the next tick.
func TestReleaseExpired_LeavesALiveTaskAlone(t *testing.T) {
	now := time.Date(2026, 12, 8, 7, 0, 0, 0, time.UTC)
	port := store.NewMemPort()
	st := store.New(port).WithClock(func() time.Time { return now })
	wf := &store.Workflow{ID: "wf_1", OrgID: "u:1", BUID: "bu", WorkflowID: "flow", State: "running", StartedAt: now}
	if err := st.CreateWorkflow(wf); err != nil {
		t.Fatal(err)
	}
	lease := now.Add(2 * time.Hour)
	if err := st.CreateTask(&store.Task{
		ID: "wf_1:T1", WorkflowID: "wf_1", OrgID: "u:1", BUID: "bu", Key: "T1",
		State: store.TaskInProgress, Assignee: "agent:a", LeaseUntil: &lease,
		AckedAt: &now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	svc := (&Service{Now: func() time.Time { return now }}).WithPort(port)
	svc.Store.WithClock(func() time.Time { return now })

	svc.releaseExpired(context.Background())

	got, _ := st.LoadTask("wf_1:T1")
	if got.Stalled {
		t.Fatal("a task whose lease is still running was marked stalled")
	}
	if n := countOfType(st, "wf_1", "task.stalled"); n != 0 {
		t.Fatalf("task.stalled events = %d for a live task, want 0", n)
	}
}

// A task that is already marked is not marked again: the flag is a signal, and
// re-writing it would emit one event per tick for the whole silence.
func TestReleaseExpired_MarksAStalledTaskOnce(t *testing.T) {
	now := time.Date(2026, 12, 8, 7, 0, 0, 0, time.UTC)
	port := store.NewMemPort()
	st := store.New(port).WithClock(func() time.Time { return now })
	wf := &store.Workflow{ID: "wf_1", OrgID: "u:1", BUID: "bu", WorkflowID: "flow", State: "running", StartedAt: now}
	if err := st.CreateWorkflow(wf); err != nil {
		t.Fatal(err)
	}
	lease := now.Add(-time.Minute)
	marked := now.Add(-5 * time.Minute)
	if err := st.CreateTask(&store.Task{
		ID: "wf_1:T1", WorkflowID: "wf_1", OrgID: "u:1", BUID: "bu", Key: "T1",
		State: store.TaskInProgress, Assignee: "agent:a", LeaseUntil: &lease,
		AckedAt: &now, Stalled: true, UpdatedAt: marked,
	}); err != nil {
		t.Fatal(err)
	}
	svc := (&Service{Now: func() time.Time { return now }}).WithPort(port)
	svc.Store.WithClock(func() time.Time { return now })

	svc.releaseExpired(context.Background())
	svc.releaseExpired(context.Background())

	if n := countOfType(st, "wf_1", "task.stalled"); n != 0 {
		t.Fatalf("task.stalled events = %d for an already-marked task, want 0", n)
	}
	got, _ := st.LoadTask("wf_1:T1")
	if !got.UpdatedAt.Equal(marked) {
		t.Fatalf("updated_at = %v, want it untouched at %v", got.UpdatedAt, marked)
	}
}

func countOfType(st *store.Store, workflowID, kind string) int {
	n := 0
	for _, ev := range st.Events(workflowID) {
		if ev.Type == kind {
			n++
		}
	}
	return n
}
