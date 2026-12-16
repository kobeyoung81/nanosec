package store

import (
	"errors"
	"testing"
	"time"
)

func TestResumeStalled_ClearsMarkRenewsLeaseAndCountsMessage(t *testing.T) {
	now := time.Date(2026, 12, 16, 8, 0, 0, 0, time.UTC)
	port := NewMemPort()
	st := New(port).WithClock(func() time.Time { return now })
	past := now.Add(-time.Hour)
	task := &Task{
		ID: "wf:T1", WorkflowID: "wf", Key: "T1", State: TaskInProgress,
		Assignee: "agent:a", Stalled: true, LeaseUntil: &past, DispatchAttempts: 1,
		DispatchError: "boom", UpdatedAt: now,
	}
	if err := st.CreateTask(task); err != nil {
		t.Fatal(err)
	}
	got, err := st.ResumeStalled("wf:T1", 2*time.Hour)
	if err != nil {
		t.Fatalf("resume: %v", err)
	}
	if got.State != TaskInProgress || got.Stalled || got.Assignee != "agent:a" {
		t.Fatalf("after resume: %+v", got)
	}
	if got.LeaseUntil == nil || got.LeaseUntil.Sub(now) != 2*time.Hour {
		t.Fatalf("lease = %v, want now+2h", got.LeaseUntil)
	}
	if got.DispatchAttempts != 2 {
		t.Fatalf("dispatch attempts = %d, want 2", got.DispatchAttempts)
	}
	if got.DispatchedAt == nil || !got.DispatchedAt.Equal(now) {
		t.Fatalf("dispatched at = %v, want %v", got.DispatchedAt, now)
	}
	if got.DispatchError != "" {
		t.Fatalf("dispatch error = %q, want empty", got.DispatchError)
	}
}

func TestResumeStalled_RefusesLiveWrongStateOrMissing(t *testing.T) {
	now := time.Date(2026, 12, 16, 8, 0, 0, 0, time.UTC)
	port := NewMemPort()
	st := New(port).WithClock(func() time.Time { return now })
	live := &Task{ID: "wf:live", WorkflowID: "wf", Key: "live", State: TaskInProgress, Assignee: "agent:a", Stalled: false}
	ready := &Task{ID: "wf:ready", WorkflowID: "wf", Key: "ready", State: TaskReady, Stalled: true}
	for _, task := range []*Task{live, ready} {
		if err := st.CreateTask(task); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := st.ResumeStalled("wf:live", time.Hour); !errors.Is(err, ErrConflict) {
		t.Fatalf("resume live = %v, want ErrConflict", err)
	}
	if _, err := st.ResumeStalled("wf:ready", time.Hour); !errors.Is(err, ErrConflict) {
		t.Fatalf("resume ready = %v, want ErrConflict", err)
	}
	if _, err := st.ResumeStalled("wf:missing", time.Hour); !errors.Is(err, ErrNotFound) {
		t.Fatalf("resume missing = %v, want ErrNotFound", err)
	}
}
