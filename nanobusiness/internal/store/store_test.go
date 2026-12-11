package store

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func newFixture(t *testing.T) (*Store, *MemPort) {
	t.Helper()
	p := NewMemPort()
	if err := p.InsertWorkflow(&Workflow{ID: "wf1", BUID: "bu", State: "active", StartedAt: time.Unix(0, 0).UTC()}); err != nil {
		t.Fatal(err)
	}
	if err := p.InsertTask(&Task{ID: "t1", WorkflowID: "wf1", Key: "R1", State: TaskReady}); err != nil {
		t.Fatal(err)
	}
	return New(p), p
}

func TestAssign_ConcurrentCallersOnlyOneWins(t *testing.T) {
	s, _ := newFixture(t)

	var wins, conflicts, other int64
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			task, err := s.Assign("t1", "agent:agent-a", 5*time.Minute)
			switch {
			case err == nil && task.State == TaskAssigned && task.Assignee == "agent:agent-a":
				atomic.AddInt64(&wins, 1)
			case errors.Is(err, ErrConflict):
				atomic.AddInt64(&conflicts, 1)
			default:
				atomic.AddInt64(&other, 1)
			}
		}()
	}
	close(start)
	wg.Wait()

	if wins != 1 || conflicts != 49 || other != 0 {
		t.Fatalf("wins=%d conflicts=%d other=%d", wins, conflicts, other)
	}
}

func TestAssign_SecondAssignmentIsAConflict(t *testing.T) {
	s, _ := newFixture(t)
	if _, err := s.Assign("t1", "agent:a", time.Minute); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Assign("t1", "agent:b", time.Minute); !errors.Is(err, ErrConflict) {
		t.Fatalf("want conflict, got %v", err)
	}
}

func TestAssign_MissingTaskIsNotFound(t *testing.T) {
	s, _ := newFixture(t)
	if _, err := s.Assign("nope", "agent:a", time.Minute); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want not found, got %v", err)
	}
}

func TestAck_OnlyTheAssigneeMayAcknowledge(t *testing.T) {
	s, _ := newFixture(t)
	if _, err := s.Assign("t1", "agent:a", time.Minute); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Ack("t1", "agent:b", time.Hour); !errors.Is(err, ErrForbidden) {
		t.Fatalf("another principal acknowledged the task: %v", err)
	}
	got, err := s.Ack("t1", "agent:a", time.Hour)
	if err != nil {
		t.Fatalf("ack: %v", err)
	}
	if got.State != TaskInProgress || got.AckedAt == nil || got.Assignee != "agent:a" {
		t.Fatalf("after ack: %+v", got)
	}
}

func TestAck_RequiresAssignment(t *testing.T) {
	s, _ := newFixture(t)
	if _, err := s.Ack("t1", "agent:a", time.Hour); !errors.Is(err, ErrConflict) {
		t.Fatalf("ack on a ready task: %v", err)
	}
}

// The receipt timeout ends in a person's hands, not in another silent round:
// the task keeps its owner and its dispatch count so the panel can say who did
// not pick it up.
func TestAwaitHuman_KeepsTheCountAndTheOwner(t *testing.T) {
	s, _ := newFixture(t)
	now := time.Unix(1_700_000_000, 0).UTC()
	s.WithClock(func() time.Time { return now })

	if _, err := s.Assign("t1", "agent:a", 5*time.Minute); err != nil {
		t.Fatal(err)
	}
	cur, _ := s.p.LoadTask("t1")
	dispatched := now
	if err := s.p.CASUpdateTask("t1", TaskAssigned, cur.Seq, func(got *Task) {
		got.DispatchAttempts = 2
		got.DispatchedAt = &dispatched
	}); err != nil {
		t.Fatal(err)
	}

	s.WithClock(func() time.Time { return now.Add(6 * time.Minute) })
	got, err := s.AwaitHuman("t1")
	if err != nil {
		t.Fatalf("await human: %v", err)
	}
	if got.State != TaskAwaitingHuman {
		t.Fatalf("state = %q, want awaiting_human", got.State)
	}
	if got.DispatchAttempts != 2 {
		t.Fatalf("dispatch attempts = %d, want the literal 2", got.DispatchAttempts)
	}
	if got.Assignee != "agent:a" {
		t.Fatalf("assignee = %q, want agent:a", got.Assignee)
	}
	if got.LeaseUntil != nil {
		t.Fatalf("lease survived the handoff: %v", got.LeaseUntil)
	}
}

// A receipt that is still valid is not a timeout: the CAS must refuse, and the
// task stays exactly where it was.
func TestAwaitHuman_RefusesAFreshLease(t *testing.T) {
	s, _ := newFixture(t)
	now := time.Unix(1_700_000_000, 0).UTC()
	s.WithClock(func() time.Time { return now })
	if _, err := s.Assign("t1", "agent:a", 5*time.Minute); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AwaitHuman("t1"); !errors.Is(err, ErrConflict) {
		t.Fatalf("want conflict inside the receipt window, got %v", err)
	}
	got, _ := s.p.LoadTask("t1")
	if got.State != TaskAssigned {
		t.Fatalf("state changed to %q", got.State)
	}
	if got.LeaseUntil == nil || !got.LeaseUntil.After(now) {
		t.Fatalf("lease was cleared")
	}
}

// Sending it again is a new attempt with a new owner and a new receipt clock.
func TestReassign_CountsTheAttempt(t *testing.T) {
	s, _ := newFixture(t)
	now := time.Unix(1_700_000_000, 0).UTC()
	s.WithClock(func() time.Time { return now })
	if _, err := s.Assign("t1", "agent:a", 5*time.Minute); err != nil {
		t.Fatal(err)
	}
	cur, _ := s.p.LoadTask("t1")
	if err := s.p.CASUpdateTask("t1", TaskAssigned, cur.Seq, func(got *Task) {
		got.DispatchAttempts = 1
		got.DispatchError = "boom"
	}); err != nil {
		t.Fatal(err)
	}
	s.WithClock(func() time.Time { return now.Add(6 * time.Minute) })
	if _, err := s.AwaitHuman("t1"); err != nil {
		t.Fatal(err)
	}

	got, err := s.Reassign("t1", "agent:b", 5*time.Minute)
	if err != nil {
		t.Fatalf("reassign: %v", err)
	}
	if got.State != TaskAssigned {
		t.Fatalf("state = %q, want assigned", got.State)
	}
	if got.DispatchAttempts != 2 {
		t.Fatalf("dispatch attempts = %d, want 2", got.DispatchAttempts)
	}
	if got.Assignee != "agent:b" {
		t.Fatalf("assignee = %q, want agent:b", got.Assignee)
	}
	if got.DispatchedAt == nil {
		t.Fatal("dispatched_at was not set")
	}
	if got.DispatchError != "" {
		t.Fatalf("dispatch error survived: %q", got.DispatchError)
	}
	if got.LeaseUntil == nil || got.LeaseUntil.Sub(now.Add(6*time.Minute)) != 5*time.Minute {
		t.Fatalf("receipt lease = %v", got.LeaseUntil)
	}
}

func TestSeq_MonotonicUnderConcurrency(t *testing.T) {
	s, _ := newFixture(t)

	const n = 100
	var wg sync.WaitGroup
	seen := make([]int64, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			ev, created, err := s.AppendEvent(Event{
				WorkflowID: "wf1", Type: "task.ready", Node: "t1", Dedupe: "d" + string(rune('a'+i%26)) + string(rune('a'+i/26)),
			})
			if err != nil || !created {
				t.Errorf("append %d: created=%v err=%v", i, created, err)
				return
			}
			seen[i] = ev.Seq
		}(i)
	}
	wg.Wait()

	unique := map[int64]bool{}
	for _, v := range seen {
		if v == 0 {
			t.Fatal("a sequence number stayed zero")
		}
		if unique[v] {
			t.Fatalf("duplicate sequence %d", v)
		}
		unique[v] = true
	}
	if len(unique) != n {
		t.Fatalf("want %d unique seqs, got %d", n, len(unique))
	}
	wf, _ := s.p.LoadWorkflow("wf1")
	if wf.Seq != n {
		t.Fatalf("workflow seq = %d, want %d", wf.Seq, n)
	}
}

func TestEventIdempotent_SameEventThreeTimes(t *testing.T) {
	s, _ := newFixture(t)
	ev := Event{WorkflowID: "wf1", Type: "task.completed", Node: "R1", Outcome: "done", Cause: "tr1", Dedupe: "m1"}

	first, created, err := s.AppendEvent(ev)
	if err != nil || !created {
		t.Fatalf("first: created=%v err=%v", created, err)
	}
	if first.ID != EventID(ev) {
		t.Fatalf("id %s != %s", first.ID, EventID(ev))
	}
	for i := 0; i < 2; i++ {
		_, created, err = s.AppendEvent(ev)
		if err != nil || created {
			t.Fatalf("repeat %d: created=%v err=%v", i, created, err)
		}
	}
	if got := s.p.Unapplied("wf1", time.Now().Add(time.Hour)); len(got) != 1 {
		t.Fatalf("want exactly one ledger row, got %d", len(got))
	}
}

func TestEventID_DependsOnAllSixFields(t *testing.T) {
	base := Event{WorkflowID: "wf", Type: "t", Node: "n", Outcome: "o", Cause: "c", Dedupe: "d"}
	variants := []Event{
		{WorkflowID: "wf2", Type: "t", Node: "n", Outcome: "o", Cause: "c", Dedupe: "d"},
		{WorkflowID: "wf", Type: "t2", Node: "n", Outcome: "o", Cause: "c", Dedupe: "d"},
		{WorkflowID: "wf", Type: "t", Node: "n2", Outcome: "o", Cause: "c", Dedupe: "d"},
		{WorkflowID: "wf", Type: "t", Node: "n", Outcome: "o2", Cause: "c", Dedupe: "d"},
		{WorkflowID: "wf", Type: "t", Node: "n", Outcome: "o", Cause: "c2", Dedupe: "d"},
		{WorkflowID: "wf", Type: "t", Node: "n", Outcome: "o", Cause: "c", Dedupe: "d2"},
	}
	seen := map[string]bool{EventID(base): true}
	for i, v := range variants {
		id := EventID(v)
		if seen[id] {
			t.Fatalf("variant %d collides with another", i)
		}
		seen[id] = true
	}
}
