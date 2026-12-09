package service

import (
	"context"
	"testing"
	"time"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
)

// TestStopInstance_SkipsWhatCanStillMove pins the two things a cancel must do:
// every unfinished task stops being claimable, and the instance itself stops.
// A completed task keeps its outcome, because history is not rewritten.
func TestStopInstance_SkipsWhatCanStillMove(t *testing.T) {
	port := store.NewMemPort()
	st := store.New(port)
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	st.WithClock(func() time.Time { return now })

	wf := &store.Workflow{
		ID: "wf_1", OrgID: "u:1", BUID: "bu", WorkflowID: "flow",
		State: "running", StartedAt: now,
	}
	if err := st.CreateWorkflow(wf); err != nil {
		t.Fatal(err)
	}
	lease := now.Add(30 * time.Minute)
	tasks := []*store.Task{
		{ID: "wf_1:T1", WorkflowID: "wf_1", Key: "T1", State: store.TaskInProgress, LeaseUntil: &lease, UpdatedAt: now},
		{ID: "wf_1:T2", WorkflowID: "wf_1", Key: "T2", State: store.TaskReady, UpdatedAt: now},
		{ID: "wf_1:T3", WorkflowID: "wf_1", Key: "T3", State: store.TaskPending, UpdatedAt: now},
		{ID: "wf_1:T4", WorkflowID: "wf_1", Key: "T4", State: store.TaskCompleted, Outcome: "done", UpdatedAt: now},
	}
	for _, task := range tasks {
		if err := st.CreateTask(task); err != nil {
			t.Fatal(err)
		}
	}

	svc := (&Service{Now: func() time.Time { return now }}).WithPort(port)
	if err := svc.stopInstance(context.Background(), "u:1", wf, "u:1"); err != nil {
		t.Fatalf("stopInstance: %v", err)
	}

	got, ok := st.LoadWorkflow("wf_1")
	if !ok || got.State != "cancelled" {
		t.Fatalf("workflow state = %q, want cancelled", got.State)
	}
	for _, id := range []string{"wf_1:T1", "wf_1:T2", "wf_1:T3"} {
		task, _ := st.LoadTask(id)
		if task.State != store.TaskSkipped {
			t.Fatalf("%s state = %q, want skipped", id, task.State)
		}
		if task.LeaseUntil != nil {
			t.Fatalf("%s kept its lease", id)
		}
	}
	done, _ := st.LoadTask("wf_1:T4")
	if done.State != store.TaskCompleted || done.Outcome != "done" {
		t.Fatalf("completed task rewritten: %+v", done)
	}
	if evs := st.Events("wf_1"); len(evs) != 1 || evs[0].Type != "workflow.cancelled" {
		t.Fatalf("ledger = %+v, want one workflow.cancelled", evs)
	}
}
