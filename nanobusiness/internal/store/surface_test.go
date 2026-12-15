package store

import (
	"errors"
	"testing"
	"time"
)

func intp(v int) *int { return &v }

func TestUnstall_ClearsStalledKeepsAssignee(t *testing.T) {
	now := time.Date(2026, 12, 14, 8, 0, 0, 0, time.UTC)
	port := NewMemPort()
	st := New(port).WithClock(func() time.Time { return now })
	past := now.Add(-time.Hour)
	task := &Task{
		ID: "wf:T1", WorkflowID: "wf", Key: "T1", State: TaskInProgress,
		Assignee: "agent:a", Stalled: true, LeaseUntil: &past, UpdatedAt: now,
	}
	if err := st.CreateTask(task); err != nil {
		t.Fatal(err)
	}
	got, err := st.Unstall("wf:T1", 2*time.Hour)
	if err != nil {
		t.Fatalf("unstall: %v", err)
	}
	if got.Stalled || got.Assignee != "agent:a" || got.State != TaskInProgress {
		t.Fatalf("after unstall: %+v", got)
	}
	if got.LeaseUntil == nil || got.LeaseUntil.Sub(now) != 2*time.Hour {
		t.Fatalf("lease = %v, want now+2h", got.LeaseUntil)
	}
}

func TestUnstall_RefusesUnstalledOrWrongState(t *testing.T) {
	now := time.Date(2026, 12, 14, 8, 0, 0, 0, time.UTC)
	port := NewMemPort()
	st := New(port).WithClock(func() time.Time { return now })
	live := &Task{ID: "wf:live", WorkflowID: "wf", Key: "live", State: TaskInProgress, Assignee: "agent:a", Stalled: false}
	ready := &Task{ID: "wf:ready", WorkflowID: "wf", Key: "ready", State: TaskReady, Stalled: true}
	if err := st.CreateTask(live); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateTask(ready); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Unstall("wf:live", time.Hour); !errors.Is(err, ErrConflict) {
		t.Fatalf("unstalled live = %v, want ErrConflict", err)
	}
	if _, err := st.Unstall("wf:ready", time.Hour); !errors.Is(err, ErrConflict) {
		t.Fatalf("unstall ready = %v, want ErrConflict", err)
	}
	if _, err := st.Unstall("wf:missing", time.Hour); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unstall missing = %v, want ErrNotFound", err)
	}
}

func TestSetWorkflowVersion(t *testing.T) {
	now := time.Date(2026, 12, 14, 8, 0, 0, 0, time.UTC)
	port := NewMemPort()
	st := New(port).WithClock(func() time.Time { return now })
	wf := &Workflow{ID: "wf_1", OrgID: "u:1", BUID: "bu", WorkflowID: "flow", VersionID: "v1", State: "running"}
	if err := st.CreateWorkflow(wf); err != nil {
		t.Fatal(err)
	}
	if err := st.SetWorkflowVersion("wf_1", "v2"); err != nil {
		t.Fatalf("set version: %v", err)
	}
	got, _ := st.LoadWorkflow("wf_1")
	if got.VersionID != "v2" {
		t.Fatalf("version = %q, want v2", got.VersionID)
	}
	if err := port.SetWorkflowVersion("wf_1", 99, "v3", now); !errors.Is(err, ErrConflict) {
		t.Fatalf("wrong seq = %v, want ErrConflict", err)
	}
	if err := st.SetWorkflowVersion("missing", "v2"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing = %v, want ErrNotFound", err)
	}
}

func TestTaskSeatAndReworkLimitSurviveClone(t *testing.T) {
	port := NewMemPort()
	st := New(port)
	task := &Task{ID: "wf:T1", WorkflowID: "wf", Key: "T1", State: TaskReady, Seat: "reviewer", ReworkLimit: intp(3)}
	if err := st.CreateTask(task); err != nil {
		t.Fatal(err)
	}
	loaded, ok := st.LoadTask("wf:T1")
	if !ok || loaded.Seat != "reviewer" || loaded.ReworkLimit == nil || *loaded.ReworkLimit != 3 {
		t.Fatalf("loaded = %+v", loaded)
	}
	*loaded.ReworkLimit = 99
	again, _ := st.LoadTask("wf:T1")
	if again.ReworkLimit == nil || *again.ReworkLimit != 3 {
		t.Fatalf("ReworkLimit pointer leaked out of the port: %+v", again.ReworkLimit)
	}
}
