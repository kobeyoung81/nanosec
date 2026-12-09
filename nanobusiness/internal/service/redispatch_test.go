package service

import (
	"context"
	"testing"
	"time"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/engine"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
)

// A task that comes back through a revise edge is a new round. maybeDispatch
// skips anything that already has a dispatched_at, so keeping the previous
// round's bookkeeping meant the agent was never told again and the flow sat at
// ready forever — exactly what happened to R2 after the first R3 revise.
func TestApplyStep_NewRoundClearsThePreviousDispatch(t *testing.T) {
	now := time.Date(2026, 12, 8, 6, 0, 0, 0, time.UTC)
	port := store.NewMemPort()
	st := store.New(port)
	st.WithClock(func() time.Time { return now })

	wf := &store.Workflow{
		ID: "wf_1", OrgID: "u:1", BUID: "bu", WorkflowID: "flow",
		State: "running", StartedAt: now,
	}
	if err := st.CreateWorkflow(wf); err != nil {
		t.Fatal(err)
	}
	dispatched := now.Add(-time.Hour)
	task := &store.Task{
		ID: "wf_1:T1", WorkflowID: "wf_1", OrgID: "u:1", BUID: "bu", Key: "T1",
		State: store.TaskCompleted, Outcome: store.OutcomeRevise,
		DispatchedAt: &dispatched, DispatchAttempts: 2, DispatchError: "boom",
		UpdatedAt: now,
	}
	if err := st.CreateTask(task); err != nil {
		t.Fatal(err)
	}

	svc := (&Service{Now: func() time.Time { return now }}).WithPort(port)
	if err := svc.applyStep(context.Background(), "u:1", wf, engine.Step{Transition: "t9", Activate: true, Target: "T1"}); err != nil {
		t.Fatalf("applyStep: %v", err)
	}

	got, ok := st.LoadTask("wf_1:T1")
	if !ok {
		t.Fatal("task disappeared")
	}
	if got.State != store.TaskReady {
		t.Fatalf("state = %q, want ready", got.State)
	}
	if got.DispatchedAt != nil {
		t.Fatalf("dispatched_at survived the new round: %v", got.DispatchedAt)
	}
	if got.DispatchAttempts != 0 || got.DispatchError != "" {
		t.Fatalf("dispatch bookkeeping survived: attempts=%d err=%q", got.DispatchAttempts, got.DispatchError)
	}
}
