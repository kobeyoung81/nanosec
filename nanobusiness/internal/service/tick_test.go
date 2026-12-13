package service

import (
	"context"
	"testing"
	"time"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/dispatch"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
)

// fakeBus records what the engine would have posted. A retry or a timeout must
// be provable without a bus, so the test asserts on the list, not on a log.
type fakeBus struct {
	sent []dispatch.Message
	err  error
}

func (b *fakeBus) PostInbound(_ context.Context, m dispatch.Message) error {
	b.sent = append(b.sent, m)
	return b.err
}

// expireReceipt rewinds a dispatched task's receipt clock so the sweep sees a
// timeout, and returns the row the sweep will act on.
func expireReceipt(t *testing.T, f *ackFixture) {
	t.Helper()
	task, ok := f.port.LoadTask("wf_1:T1")
	if !ok {
		t.Fatal("task disappeared")
	}
	past := f.now.Add(-time.Minute)
	if err := f.port.CASUpdateTask(task.ID, task.State, task.Seq, func(cur *store.Task) {
		cur.LeaseUntil = &past
	}); err != nil {
		t.Fatal(err)
	}
}

// dispatchedOnce puts the task where maybeDispatch leaves it: assigned, one
// message delivered, receipt clock running.
func dispatchedOnce(t *testing.T, f *ackFixture) {
	t.Helper()
	if _, err := f.st.Assign("wf_1:T1", "agent:a", defaultAckLease); err != nil {
		t.Fatal(err)
	}
	task, _ := f.st.LoadTask("wf_1:T1")
	at := f.now
	if err := f.st.UpdateTask(task.ID, task.State, task.Seq, func(cur *store.Task) {
		cur.DispatchAttempts = 1
		cur.DispatchedAt = &at
	}); err != nil {
		t.Fatal(err)
	}
}

func countEvents(f *ackFixture, kind string) int {
	n := 0
	for _, ev := range f.st.Events("wf_1") {
		if ev.Type == kind {
			n++
		}
	}
	return n
}

// The receipt timeout ends in a person's hands: the task is not offered to the
// same silent seat again, and the sweep posts nothing.
func TestTick_AckTimeoutGoesToHuman(t *testing.T) {
	f := newAckFixture(t)
	bus := &fakeBus{}
	f.svc.Bus = bus
	dispatchedOnce(t, f)
	expireReceipt(t, f)

	f.svc.releaseExpired(context.Background())

	got, _ := f.st.LoadTask("wf_1:T1")
	if got.State != store.TaskAwaitingHuman {
		t.Fatalf("state = %q, want awaiting_human", got.State)
	}
	if got.DispatchAttempts != 1 {
		t.Fatalf("dispatch attempts = %d, want the delivered count 1", got.DispatchAttempts)
	}
	if got.Assignee != "agent:a" {
		t.Fatalf("assignee = %q, want the agent that did not answer", got.Assignee)
	}
	if len(bus.sent) != 0 {
		t.Fatalf("the sweep posted %d messages, want 0", len(bus.sent))
	}
	if n := countEvents(f, "task.awaiting_human"); n != 1 {
		t.Fatalf("awaiting_human events = %d, want 1", n)
	}
	for _, ev := range f.st.Events("wf_1") {
		if ev.Type != "task.awaiting_human" {
			continue
		}
		if ev.Cause != "ack_timeout" {
			t.Fatalf("cause = %q, want ack_timeout", ev.Cause)
		}
		if ev.Actor != "agent:a" {
			t.Fatalf("actor = %q, want the original assignee", ev.Actor)
		}
	}
}

// Running the sweep three times changes nothing after the first pass: the task
// no longer matches the predicate, so no second event and no second message.
func TestTick_AckTimeoutIsIdempotent(t *testing.T) {
	f := newAckFixture(t)
	bus := &fakeBus{}
	f.svc.Bus = bus
	dispatchedOnce(t, f)
	expireReceipt(t, f)

	for i := 0; i < 3; i++ {
		f.svc.releaseExpired(context.Background())
	}

	got, _ := f.st.LoadTask("wf_1:T1")
	if got.State != store.TaskAwaitingHuman {
		t.Fatalf("state = %q, want awaiting_human", got.State)
	}
	if n := countEvents(f, "task.awaiting_human"); n != 1 {
		t.Fatalf("awaiting_human events = %d after three sweeps, want 1", n)
	}
	if len(bus.sent) != 0 {
		t.Fatalf("posted %d messages, want 0", len(bus.sent))
	}
}

// The handoff touches the receipt, not the work: rounds, pinned reads and the
// outcome the task carried all stay exactly as they were.
func TestAwaitHuman_KeepsWorkFields(t *testing.T) {
	f := newAckFixture(t)
	dispatchedOnce(t, f)
	task, _ := f.st.LoadTask("wf_1:T1")
	if err := f.st.UpdateTask(task.ID, task.State, task.Seq, func(cur *store.Task) {
		cur.Attempts = 2
		cur.ReadsPinned = map[string]int{"requirements": 3}
		cur.Outcome = store.OutcomeDone
		cur.DispatchAttempts = 2
	}); err != nil {
		t.Fatal(err)
	}
	expireReceipt(t, f)

	f.svc.releaseExpired(context.Background())

	got, _ := f.st.LoadTask("wf_1:T1")
	if got.Attempts != 2 {
		t.Fatalf("attempts = %d, want 2", got.Attempts)
	}
	if got.ReadsPinned["requirements"] != 3 {
		t.Fatalf("reads_pinned = %v", got.ReadsPinned)
	}
	if got.Outcome != store.OutcomeDone {
		t.Fatalf("outcome = %q, want done", got.Outcome)
	}
	if got.DispatchAttempts != 2 {
		t.Fatalf("dispatch attempts = %d, want 2", got.DispatchAttempts)
	}
}
