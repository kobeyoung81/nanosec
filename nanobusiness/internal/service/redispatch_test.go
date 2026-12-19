package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/engine"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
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
		DispatchedAt: &dispatched, DispatchAttempts: 2, DispatchFailures: 3, DispatchError: "boom",
		UpdatedAt: now,
	}
	if err := st.CreateTask(task); err != nil {
		t.Fatal(err)
	}

	svc := (&Service{Now: func() time.Time { return now }}).WithPort(port)
	if err := svc.applyStep(context.Background(), "u:1", wf, engine.Step{Transition: "t9", Activate: true, Target: "T1"}, store.Event{Type: "task.completed", Actor: "agent:a1"}); err != nil {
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
	if got.DispatchAttempts != 0 || got.DispatchFailures != 0 || got.DispatchError != "" {
		t.Fatalf("dispatch bookkeeping survived: attempts=%d failures=%d err=%q", got.DispatchAttempts, got.DispatchFailures, got.DispatchError)
	}
}

// newRedispatchFixture is the ack fixture plus a person bound to the unit and a
// task that already timed out: exactly the state the button acts on.
func newRedispatchFixture(t *testing.T) *ackFixture {
	t.Helper()
	f := newAckFixture(t)
	f.svc.seams.Bound = func(_ context.Context, _, _, _, principal string) (bool, error) {
		return principal == "u:person", nil
	}
	return f
}

// awaitingHuman moves the fixture's task to the handoff state with a given
// number of delivered messages.
func awaitingHuman(t *testing.T, f *ackFixture, attempts int) {
	t.Helper()
	task, ok := f.port.LoadTask("wf_1:T1")
	if !ok {
		t.Fatal("task disappeared")
	}
	if err := f.port.CASUpdateTask(task.ID, task.State, task.Seq, func(cur *store.Task) {
		cur.State = store.TaskAwaitingHuman
		cur.Assignee = "agent:a"
		cur.LeaseUntil = nil
		cur.DispatchAttempts = attempts
	}); err != nil {
		t.Fatal(err)
	}
}

func TestRedispatch_MovesTheTask(t *testing.T) {
	f := newRedispatchFixture(t)
	bus := &fakeBus{}
	f.svc.Bus = bus
	awaitingHuman(t, f, 1)

	res, err := f.svc.Redispatch(context.Background(), "u:1", "wf_1:T1", "u:person")
	if err != nil {
		t.Fatalf("redispatch: %v", err)
	}
	if res.Task.State != store.TaskAssigned {
		t.Fatalf("state = %q, want assigned", res.Task.State)
	}
	if res.Task.DispatchAttempts != 2 {
		t.Fatalf("dispatch attempts = %d, want 2", res.Task.DispatchAttempts)
	}
	if len(bus.sent) != 1 {
		t.Fatalf("posted %d messages, want 1", len(bus.sent))
	}
	if n := countEvents(f, "task.redispatched"); n != 1 {
		t.Fatalf("redispatched events = %d, want 1", n)
	}
}

// Only a person bound to the unit sends a task again, and only a task that
// actually timed out.
func TestRedispatch_Refusals(t *testing.T) {
	f := newRedispatchFixture(t)
	f.svc.Bus = &fakeBus{}
	awaitingHuman(t, f, 1)

	if _, err := f.svc.Redispatch(context.Background(), "u:1", "wf_1:T1", "agent:a"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("agent redispatch = %v, want forbidden", err)
	}
	if _, err := f.svc.Redispatch(context.Background(), "u:1", "wf_1:T1", "u:stranger"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("unbound person = %v, want forbidden", err)
	}

	ready := newRedispatchFixture(t)
	ready.svc.Bus = &fakeBus{}
	if _, err := ready.svc.Redispatch(context.Background(), "u:1", "wf_1:T1", "u:person"); !errors.Is(err, ErrConflict) {
		t.Fatalf("redispatch on a ready task = %v, want conflict", err)
	}
}

func TestRedispatch_NoAssignee(t *testing.T) {
	f := newRedispatchFixture(t)
	f.svc.Bus = &fakeBus{}
	f.svc.seams.Agents = func(context.Context, string, string, string) ([]string, error) { return nil, nil }
	awaitingHuman(t, f, 1)

	if _, err := f.svc.Redispatch(context.Background(), "u:1", "wf_1:T1", "u:person"); !errors.Is(err, ErrNoAssignee) {
		t.Fatalf("empty seat = %v, want no_assignee", err)
	}
	got, _ := f.st.LoadTask("wf_1:T1")
	if got.State != store.TaskAwaitingHuman {
		t.Fatalf("state changed to %q", got.State)
	}
}

// The sixth attempt is refused before anything is sent: the budget is a limit,
// not a suggestion.
func TestRedispatch_RefusedAtMax(t *testing.T) {
	f := newRedispatchFixture(t)
	bus := &fakeBus{}
	f.svc.Bus = bus
	awaitingHuman(t, f, 6)

	_, err := f.svc.Redispatch(context.Background(), "u:1", "wf_1:T1", "u:person")
	if !errors.Is(err, ErrRedispatchExhausted) {
		t.Fatalf("err = %v, want redispatch_exhausted", err)
	}
	if err.Error() != "已重派 5 次，请改派或结束流程" {
		t.Fatalf("message = %q", err.Error())
	}
	if len(bus.sent) != 0 {
		t.Fatalf("posted %d messages at the limit, want 0", len(bus.sent))
	}
	got, _ := f.st.LoadTask("wf_1:T1")
	if got.State != store.TaskAwaitingHuman || got.DispatchAttempts != 6 {
		t.Fatalf("task changed at the limit: %+v", got)
	}
}

// The note is a diff, not a second brief: the same session, a different message
// id, and none of the sections the agent already has.
func TestRedispatch_MessageIsDiffOnly(t *testing.T) {
	f := newRedispatchFixture(t)
	bus := &fakeBus{}
	f.svc.Bus = bus
	awaitingHuman(t, f, 1)

	if _, err := f.svc.Redispatch(context.Background(), "u:1", "wf_1:T1", "u:person"); err != nil {
		t.Fatalf("redispatch: %v", err)
	}
	if len(bus.sent) != 1 {
		t.Fatalf("posted %d messages", len(bus.sent))
	}
	note := bus.sent[0]
	if len(note.Content) > 1024 {
		t.Fatalf("note is %d bytes, want <= 1024", len(note.Content))
	}
	for _, forbidden := range []string{"固定输入", "上游要点", "本任务要求"} {
		if strings.Contains(note.Content, forbidden) {
			t.Fatalf("note repeats %q:\n%s", forbidden, note.Content)
		}
	}
	task, _ := f.st.LoadTask("wf_1:T1")
	first := f.svc.buildTaskMessage(f.wf, task, &spec.Task{ID: "T1", Grant: "role:worker"}, "brief", 1, f.now)
	if note.SessionID != first.SessionID {
		t.Fatalf("session changed: %q vs %q", note.SessionID, first.SessionID)
	}
	if note.MessageID == first.MessageID {
		t.Fatalf("message id did not change: %q", note.MessageID)
	}
	if !strings.Contains(note.MessageID, ":a2") {
		t.Fatalf("message id = %q, want the second attempt", note.MessageID)
	}
}

// A bus that refuses the message must not consume an attempt or move the task:
// the person can try again.
func TestRedispatch_DeliveryFailureKeepsTheTask(t *testing.T) {
	f := newRedispatchFixture(t)
	f.svc.Bus = &fakeBus{err: errors.New("bus down")}
	awaitingHuman(t, f, 1)

	_, err := f.svc.Redispatch(context.Background(), "u:1", "wf_1:T1", "u:person")
	if !errors.Is(err, ErrDispatchFailed) {
		t.Fatalf("err = %v, want dispatch_failed", err)
	}
	got, _ := f.st.LoadTask("wf_1:T1")
	if got.State != store.TaskAwaitingHuman {
		t.Fatalf("state = %q, want awaiting_human", got.State)
	}
	if got.DispatchAttempts != 1 {
		t.Fatalf("dispatch attempts = %d, want the unchanged 1", got.DispatchAttempts)
	}
	if got.DispatchError == "" {
		t.Fatal("dispatch_error was not recorded")
	}
}
