package store

import (
	"errors"
	"testing"
	"time"
)

func newLifecycleFixture(t *testing.T, task *Task) (*Store, *MemPort, time.Time) {
	t.Helper()
	now := time.Date(2026, 12, 19, 8, 0, 0, 0, time.UTC)
	port := NewMemPort()
	st := New(port).WithClock(func() time.Time { return now })
	if err := port.InsertWorkflow(&Workflow{ID: "wf", BUID: "bu", State: "running", StartedAt: now}); err != nil {
		t.Fatal(err)
	}
	if task.WorkflowID == "" {
		task.WorkflowID = "wf"
	}
	if err := port.InsertTask(task); err != nil {
		t.Fatal(err)
	}
	return st, port, now
}

func TestAssign_RecordsDispatchIDAndLastActivity(t *testing.T) {
	task := &Task{ID: "wf:T1", Key: "T1", State: TaskReady}
	st, port, now := newLifecycleFixture(t, task)
	got, err := st.Assign("wf:T1", "agent:a", time.Minute, "bu:wf:T1:1:a1")
	if err != nil {
		t.Fatal(err)
	}
	if got.DispatchID != "bu:wf:T1:1:a1" {
		t.Fatalf("dispatch_id = %q", got.DispatchID)
	}
	if got.LastActivityAt == nil || !got.LastActivityAt.Equal(now) {
		t.Fatalf("last_activity_at = %v, want %v", got.LastActivityAt, now)
	}
	// The cloned row must not let a caller mutate the stored pointer.
	*got.LastActivityAt = now.Add(time.Hour)
	again, _ := port.LoadTask("wf:T1")
	if !again.LastActivityAt.Equal(now) {
		t.Fatalf("stored last_activity_at moved through a loaded copy: %v", again.LastActivityAt)
	}
}

func TestReassign_RecordsDispatchIDActivityAndClearsAwaiting(t *testing.T) {
	past := time.Date(2026, 12, 19, 7, 0, 0, 0, time.UTC)
	task := &Task{
		ID: "wf:T1", Key: "T1", State: TaskAwaitingHuman, Assignee: "agent:old",
		Stalled: true, AwaitingCause: AwaitSilenceTimeout, AwaitingBy: "engine", AwaitingAt: &past,
		DispatchAttempts: 1,
	}
	st, _, now := newLifecycleFixture(t, task)
	got, err := st.Reassign("wf:T1", "agent:new", time.Minute, "bu:wf:T1:1:a2")
	if err != nil {
		t.Fatal(err)
	}
	if got.State != TaskAssigned || got.Stalled || got.AwaitingCause != "" || got.Assignee != "agent:new" {
		t.Fatalf("after reassign: %+v", got)
	}
	if got.DispatchID != "bu:wf:T1:1:a2" {
		t.Fatalf("dispatch_id = %q", got.DispatchID)
	}
	if got.LastActivityAt == nil || !got.LastActivityAt.Equal(now) {
		t.Fatalf("last_activity_at = %v, want %v", got.LastActivityAt, now)
	}
}

func TestTouchAndAckUpdateLastActivityButAwaitHumanDoesNot(t *testing.T) {
	task := &Task{ID: "wf:T1", Key: "T1", State: TaskReady}
	st, port, now := newLifecycleFixture(t, task)
	if _, err := st.Assign("wf:T1", "agent:a", 5*time.Minute, "a1"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Ack("wf:T1", "agent:a", time.Hour); err != nil {
		t.Fatal(err)
	}
	t0 := now
	if got, _ := port.LoadTask("wf:T1"); got.LastActivityAt == nil || !got.LastActivityAt.Equal(t0) {
		t.Fatalf("ack last_activity_at = %v", got.LastActivityAt)
	}

	later := now.Add(10 * time.Minute)
	st.WithClock(func() time.Time { return later })
	if err := st.Touch("wf:T1", time.Hour); err != nil {
		t.Fatal(err)
	}
	if got, _ := port.LoadTask("wf:T1"); got.LastActivityAt == nil || !got.LastActivityAt.Equal(later) {
		t.Fatalf("touch last_activity_at = %v, want %v", got.LastActivityAt, later)
	}

	// Receipt timeout is a handoff, not activity: it must not move the stamp.
	task2 := &Task{ID: "wf:T2", Key: "T2", State: TaskReady}
	st2, port2, now2 := newLifecycleFixture(t, task2)
	if _, err := st2.Assign("wf:T2", "agent:a", 5*time.Minute, "a1"); err != nil {
		t.Fatal(err)
	}
	st2.WithClock(func() time.Time { return now2.Add(6 * time.Minute) })
	got, err := st2.AwaitHuman("wf:T2")
	if err != nil {
		t.Fatal(err)
	}
	if got.State != TaskAwaitingHuman || got.AwaitingCause != AwaitAckTimeout {
		t.Fatalf("await human: %+v", got)
	}
	if got.LastActivityAt == nil || !got.LastActivityAt.Equal(now2) {
		t.Fatalf("await_human moved last_activity_at: %v, want %v", got.LastActivityAt, now2)
	}
	_ = port2
}

func TestSilenceOut(t *testing.T) {
	past := time.Date(2026, 12, 19, 7, 0, 0, 0, time.UTC)
	activity := time.Date(2026, 12, 19, 6, 30, 0, 0, time.UTC)
	fresh := time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC)

	task := &Task{
		ID: "wf:T1", Key: "T1", State: TaskInProgress, Assignee: "agent:a",
		LeaseUntil: &past, LastActivityAt: &activity, DispatchAttempts: 1,
	}
	st, _, now := newLifecycleFixture(t, task)
	got, err := st.SilenceOut("wf:T1")
	if err != nil {
		t.Fatal(err)
	}
	if got.State != TaskAwaitingHuman || got.AwaitingCause != AwaitSilenceTimeout || !got.Stalled {
		t.Fatalf("after silence out: %+v", got)
	}
	if got.AwaitingBy != "engine" || got.AwaitingAt == nil || !got.AwaitingAt.Equal(now) {
		t.Fatalf("awaiting metadata: by=%q at=%v", got.AwaitingBy, got.AwaitingAt)
	}
	if got.LeaseUntil != nil || got.Assignee != "agent:a" {
		t.Fatalf("lease/assignee: %v %q", got.LeaseUntil, got.Assignee)
	}
	if got.LastActivityAt == nil || !got.LastActivityAt.Equal(activity) {
		t.Fatalf("silence out moved last_activity_at: %v, want %v", got.LastActivityAt, activity)
	}

	// A fresh lease, wrong state and missing id are refused.
	live := &Task{ID: "wf:T2", Key: "T2", State: TaskInProgress, LeaseUntil: &fresh}
	if err := st.p.InsertTask(live); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SilenceOut("wf:T2"); !errors.Is(err, ErrConflict) {
		t.Fatalf("fresh lease = %v, want conflict", err)
	}
	assigned := &Task{ID: "wf:T3", Key: "T3", State: TaskAssigned, LeaseUntil: &past}
	if err := st.p.InsertTask(assigned); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SilenceOut("wf:T3"); !errors.Is(err, ErrConflict) {
		t.Fatalf("assigned = %v, want conflict", err)
	}
	if _, err := st.SilenceOut("wf:missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing = %v, want not found", err)
	}
}

func TestAck_ReAckAckTimeout(t *testing.T) {
	past := time.Date(2026, 12, 19, 7, 0, 0, 0, time.UTC)
	task := &Task{
		ID: "wf:T1", Key: "T1", State: TaskAwaitingHuman, AwaitingCause: AwaitAckTimeout,
		Assignee: "agent:a", LeaseUntil: &past, DispatchAttempts: 1,
	}
	st, _, now := newLifecycleFixture(t, task)
	if _, err := st.Ack("wf:T1", "agent:b", time.Hour); !errors.Is(err, ErrForbidden) {
		t.Fatalf("another principal re-acked: %v", err)
	}
	got, err := st.Ack("wf:T1", "agent:a", time.Hour)
	if err != nil {
		t.Fatalf("re-ack: %v", err)
	}
	if got.State != TaskInProgress || got.AwaitingCause != "" || got.Stalled {
		t.Fatalf("after re-ack: %+v", got)
	}
	if got.LeaseUntil == nil || got.LeaseUntil.Sub(now) != time.Hour {
		t.Fatalf("lease = %v, want now+1h", got.LeaseUntil)
	}
	if got.LastActivityAt == nil || !got.LastActivityAt.Equal(now) {
		t.Fatalf("last_activity_at = %v, want now", got.LastActivityAt)
	}
	if got.AckedAt == nil || !got.AckedAt.Equal(now) || got.Attempts != 1 {
		t.Fatalf("acked_at=%v attempts=%d", got.AckedAt, got.Attempts)
	}

	for _, cause := range []string{AwaitReworkLimit, AwaitSilenceTimeout, AwaitStopped, AwaitTurnFailed} {
		task := &Task{
			ID: "wf:" + cause, Key: cause, State: TaskAwaitingHuman, AwaitingCause: cause,
			Assignee: "agent:a", Stalled: cause == AwaitSilenceTimeout,
		}
		st, _, _ := newLifecycleFixture(t, task)
		if _, err := st.Ack("wf:"+cause, "agent:a", time.Hour); !errors.Is(err, ErrConflict) {
			t.Fatalf("%s: re-ack = %v, want conflict", cause, err)
		}
	}
}

func TestAssignReassignResumeWithoutDispatchIDKeepExistingBinding(t *testing.T) {
	cases := []struct {
		name string
		task *Task
		call func(*Store) error
	}{
		{
			name: "assign",
			task: &Task{ID: "wf:A", Key: "A", State: TaskReady, DispatchID: "old-a"},
			call: func(s *Store) error { _, err := s.Assign("wf:A", "agent:a", time.Minute); return err },
		},
		{
			name: "reassign",
			task: &Task{ID: "wf:R", Key: "R", State: TaskAwaitingHuman, DispatchID: "old-r"},
			call: func(s *Store) error { _, err := s.Reassign("wf:R", "agent:a", time.Minute); return err },
		},
		{
			name: "resume",
			task: &Task{ID: "wf:S", Key: "S", State: TaskAwaitingHuman, Stalled: true, DispatchID: "old-s"},
			call: func(s *Store) error { _, err := s.ResumeStalled("wf:S", time.Minute); return err },
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			st, port, _ := newLifecycleFixture(t, c.task)
			if err := c.call(st); err != nil {
				t.Fatal(err)
			}
			got, _ := port.LoadTask(c.task.ID)
			if got.DispatchID != c.task.DispatchID {
				t.Fatalf("dispatch_id = %q, want the existing %q kept", got.DispatchID, c.task.DispatchID)
			}
		})
	}
}

func TestResumeStalled_FromAwaitingHuman(t *testing.T) {
	past := time.Date(2026, 12, 19, 7, 0, 0, 0, time.UTC)
	task := &Task{
		ID: "wf:T1", Key: "T1", State: TaskAwaitingHuman, AwaitingCause: AwaitSilenceTimeout,
		AwaitingBy: "engine", AwaitingAt: &past, Assignee: "agent:a", Stalled: true,
		LeaseUntil: nil, DispatchAttempts: 1,
	}
	st, _, now := newLifecycleFixture(t, task)
	got, err := st.ResumeStalled("wf:T1", time.Hour, "bu:wf:T1:1:r2")
	if err != nil {
		t.Fatal(err)
	}
	if got.State != TaskInProgress || got.Stalled || got.AwaitingCause != "" || got.AwaitingBy != "" || got.AwaitingAt != nil {
		t.Fatalf("after resume: %+v", got)
	}
	if got.LeaseUntil == nil || got.LeaseUntil.Sub(now) != time.Hour {
		t.Fatalf("lease = %v", got.LeaseUntil)
	}
	if got.DispatchAttempts != 2 || got.DispatchID != "bu:wf:T1:1:r2" {
		t.Fatalf("attempts=%d dispatch_id=%q", got.DispatchAttempts, got.DispatchID)
	}
	if got.LastActivityAt == nil || !got.LastActivityAt.Equal(now) {
		t.Fatalf("last_activity_at = %v, want now", got.LastActivityAt)
	}
}
