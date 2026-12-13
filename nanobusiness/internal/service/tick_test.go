package service

import (
	"context"
	"testing"
	"time"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/dispatch"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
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

// retryFixture puts one workflow with the given ready tasks in front of a bus
// that records what it was asked to post.
func retryFixture(t *testing.T, keys ...string) (*Service, *store.Store, *fakeBus, time.Time) {
	t.Helper()
	now := time.Date(2026, 12, 13, 8, 0, 0, 0, time.UTC)
	port := store.NewMemPort()
	st := store.New(port).WithClock(func() time.Time { return now })
	wf := &store.Workflow{
		ID: "wf_1", OrgID: "u:1", BUID: "bu", WorkflowID: "flow",
		VersionID: "v1", State: "running", StartedAt: now.Add(-time.Hour),
	}
	if err := st.CreateWorkflow(wf); err != nil {
		t.Fatal(err)
	}
	defs := make([]spec.Task, 0, len(keys))
	for _, key := range keys {
		if err := st.CreateTask(&store.Task{
			ID: "wf_1:" + key, WorkflowID: "wf_1", Key: key,
			State: store.TaskReady, UpdatedAt: now,
		}); err != nil {
			t.Fatal(err)
		}
		defs = append(defs, spec.Task{ID: key, Grant: "role:worker", Preset: "execute"})
	}
	svc := (&Service{Now: func() time.Time { return now }}).WithPort(port)
	svc.Store.WithClock(func() time.Time { return now })
	bus := &fakeBus{}
	svc.Bus = bus
	svc.seams = &seams{
		Spec: func(context.Context, *store.Workflow) (spec.Workflow, error) {
			return spec.Workflow{ID: "flow", Tasks: defs}, nil
		},
		Roles: func(context.Context, string, string) (map[string]string, error) {
			return map[string]string{"worker": "agent"}, nil
		},
		Agents: func(context.Context, string, string, string) ([]string, error) {
			return []string{"a"}, nil
		},
	}
	return svc, st, bus, now
}

// A due commitment writes the event once, and the second sweep sees the row it
// already marked instead of writing it again.
func TestTick_BreachFiresOncePerTask(t *testing.T) {
	svc, calls := commitmentFixture(t, spec.Workflow{
		ID:    "flow",
		Tasks: []spec.Task{{ID: "T1", Grant: "role:worker", Commitment: &spec.Commit{Due: "PT1M"}}},
	}, 1)

	svc.breachCommitments(context.Background())
	if got := countEventsOf(svc, "wf_0", "commitment.breached"); got != 1 {
		t.Fatalf("commitment.breached events = %d, want 1", got)
	}
	svc.breachCommitments(context.Background())
	if got := countEventsOf(svc, "wf_0", "commitment.breached"); got != 1 {
		t.Fatalf("commitment.breached events = %d after a second sweep, want 1", got)
	}
	if got := calls.calls.Load(); got != 1 {
		t.Fatalf("definition reads = %d, want 1", got)
	}
}

// A task whose instance is no longer running is not a commitment candidate, and
// no definition is read for it: the filter lives in the in-memory running set,
// exactly where the old loop had it.
func TestTick_BreachIgnoresFinishedInstances(t *testing.T) {
	svc, calls := commitmentFixture(t, spec.Workflow{
		ID:    "flow",
		Tasks: []spec.Task{{ID: "T1", Grant: "role:worker", Commitment: &spec.Commit{Due: "PT1M"}}},
	}, 1)
	svc.instances = func(context.Context) ([]*store.Workflow, error) {
		return []*store.Workflow{{ID: "wf_other", OrgID: "u:1", BUID: "bu", State: "running"}}, nil
	}

	svc.breachCommitments(context.Background())

	if got := countEventsOf(svc, "wf_0", "commitment.breached"); got != 0 {
		t.Fatalf("commitment.breached events = %d for a finished instance, want 0", got)
	}
	if got := calls.calls.Load(); got != 0 {
		t.Fatalf("definition reads = %d, want 0: a task outside the running set must not load a version", got)
	}
}

func countEventsOf(svc *Service, workflowID, kind string) int {
	n := 0
	for _, ev := range svc.Store.Events(workflowID) {
		if ev.Type == kind {
			n++
		}
	}
	return n
}

// The retry scan is four conditions, and each one alone is not enough. The empty
// dispatch_error case is the one Mongo needs $type:"string" for.
func TestTick_RetrySkipsEmptyDispatchError(t *testing.T) {
	svc, st, bus, now := retryFixture(t, "T1", "T2", "T3", "T4")
	patch := func(key string, mutate func(*store.Task)) {
		t.Helper()
		task, ok := st.LoadTask("wf_1:" + key)
		if !ok {
			t.Fatalf("%s disappeared", key)
		}
		if err := st.UpdateTask(task.ID, task.State, task.Seq, mutate); err != nil {
			t.Fatal(err)
		}
	}
	old := now.Add(-31 * time.Second)
	patch("T1", func(cur *store.Task) { cur.DispatchError = "agent offline"; cur.UpdatedAt = old })
	patch("T2", func(cur *store.Task) { cur.DispatchError = ""; cur.UpdatedAt = old })
	patch("T3", func(cur *store.Task) {
		cur.DispatchError = "agent offline"
		cur.DispatchFailures = dispatchMaxAttempts
		cur.UpdatedAt = old
	})
	patch("T4", func(cur *store.Task) { cur.DispatchError = "agent offline"; cur.UpdatedAt = now.Add(-10 * time.Second) })

	svc.retryDispatch(context.Background(), now)

	if len(bus.sent) != 1 {
		t.Fatalf("posted %d messages, want only the one that satisfies all four conditions", len(bus.sent))
	}
	if got := bus.sent[0].Metadata["bu"].(map[string]any)["task_id"]; got != "wf_1:T1" {
		t.Fatalf("posted %v, want wf_1:T1", got)
	}
}

// The success path of a retry: the failure count is cleared, the delivery count
// grows, and the task is assigned — the same end state a first dispatch reaches.
func TestTick_RetrySuccessClearsFailures(t *testing.T) {
	svc, st, bus, now := retryFixture(t, "T1")
	task, _ := st.LoadTask("wf_1:T1")
	if err := st.UpdateTask(task.ID, task.State, task.Seq, func(cur *store.Task) {
		cur.DispatchError = "agent offline"
		cur.DispatchFailures = 3
		cur.UpdatedAt = now.Add(-time.Minute)
	}); err != nil {
		t.Fatal(err)
	}

	svc.retryDispatch(context.Background(), now)

	if len(bus.sent) != 1 {
		t.Fatalf("posted %d messages, want 1", len(bus.sent))
	}
	got, _ := st.LoadTask("wf_1:T1")
	if got.State != store.TaskAssigned {
		t.Fatalf("state = %q, want assigned", got.State)
	}
	if got.DispatchFailures != 0 {
		t.Fatalf("dispatch failures = %d, want 0 after a successful delivery", got.DispatchFailures)
	}
	if got.DispatchAttempts != 1 {
		t.Fatalf("dispatch attempts = %d, want 1", got.DispatchAttempts)
	}
}
