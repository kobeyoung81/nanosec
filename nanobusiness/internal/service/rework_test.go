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

// withLimit makes the fixture's task declare a rework cap (nil = not declared).
func withLimit(f *ackFixture, limit *int) {
	f.svc.seams.Spec = func(context.Context, *store.Workflow) (spec.Workflow, error) {
		return spec.Workflow{
			ID: "flow",
			Tasks: []spec.Task{{
				ID: "T1", Grant: "role:worker", Preset: "execute", ReworkLimit: limit,
				Intent: spec.Intent{Text: "done"},
			}},
		}, nil
	}
}

// bounce sends the task back through a transition, the same call applyEvent makes.
func bounce(t *testing.T, f *ackFixture) {
	t.Helper()
	cur, ok := f.st.LoadTask("wf_1:T1")
	if !ok {
		t.Fatal("task disappeared")
	}
	if cur.State != store.TaskCompleted {
		if err := f.st.UpdateTask(cur.ID, cur.State, cur.Seq, func(c *store.Task) {
			c.State = store.TaskCompleted
			c.Outcome = store.OutcomeDone
			c.UpdatedAt = f.now
		}); err != nil {
			t.Fatal(err)
		}
	}
	step := engine.Step{Transition: "t9", Activate: true, Target: "T1"}
	if err := f.svc.applyStep(context.Background(), "u:1", f.wf, step,
		store.Event{Type: "task.completed", Actor: "agent:a"}); err != nil {
		t.Fatalf("applyStep: %v", err)
	}
}

func stateOf(t *testing.T, f *ackFixture) *store.Task {
	t.Helper()
	got, ok := f.st.LoadTask("wf_1:T1")
	if !ok {
		t.Fatal("task disappeared")
	}
	return got
}

// T-A1: nothing declared, nothing capped.
func TestRework_NoLimitNeverBrakes(t *testing.T) {
	f := newAckFixture(t)
	bus := &fakeBus{}
	f.svc.Bus = bus
	withLimit(f, nil)
	for i := 0; i < 6; i++ {
		bounce(t, f)
		if got := stateOf(t, f); got.State == store.TaskAwaitingHuman {
			t.Fatalf("bounce %d was braked with no cap declared", i+1)
		}
	}
	if n := countEvents(f, "task.awaiting_human"); n != 0 {
		t.Fatalf("awaiting_human events = %d, want 0", n)
	}
	if len(stateOf(t, f).Rounds) != 7 {
		t.Fatalf("rounds = %d, want 7", len(stateOf(t, f).Rounds))
	}
}

// T-A2: the third bounce of a limit-2 task waits for a person, and the ledger
// says why.
func TestRework_LimitBrakesTheThirdBounce(t *testing.T) {
	f := newAckFixture(t)
	bus := &fakeBus{}
	f.svc.Bus = bus
	limit := 2
	withLimit(f, &limit)

	bounce(t, f)
	bounce(t, f)
	got := stateOf(t, f)
	if got.State == store.TaskAwaitingHuman || len(got.Rounds) != 3 {
		t.Fatalf("after two bounces: state=%s rounds=%d", got.State, len(got.Rounds))
	}
	sent := len(bus.sent)
	bounce(t, f)
	got = stateOf(t, f)
	if got.State != store.TaskAwaitingHuman || got.AwaitingCause != store.AwaitReworkLimit {
		t.Fatalf("after the third bounce: state=%s cause=%q", got.State, got.AwaitingCause)
	}
	if len(got.Rounds) != 3 {
		t.Fatalf("a braked bounce still appended a round: %d", len(got.Rounds))
	}
	if len(bus.sent) != sent {
		t.Fatalf("a braked bounce was dispatched again")
	}
	if n := countEvents(f, "task.awaiting_human"); n != 1 {
		t.Fatalf("awaiting_human events = %d, want 1", n)
	}
	// The brake does not append a round, so it records its own author and time;
	// otherwise the panel shows the previous bounce's author.
	if got.AwaitingBy != "agent:a" || got.AwaitingAt == nil {
		t.Fatalf("brake author = %q at %v", got.AwaitingBy, got.AwaitingAt)
	}
}

// T-A3: zero means the first bounce stops.
func TestRework_ZeroLimitBrakesImmediately(t *testing.T) {
	f := newAckFixture(t)
	zero := 0
	withLimit(f, &zero)
	f.svc.Bus = &fakeBus{}
	bounce(t, f)
	got := stateOf(t, f)
	if got.State != store.TaskAwaitingHuman || got.AwaitingCause != store.AwaitReworkLimit {
		t.Fatalf("state=%s cause=%q", got.State, got.AwaitingCause)
	}
	if len(got.Rounds) != 1 {
		t.Fatalf("rounds = %d, want 1", len(got.Rounds))
	}
}

// T-A5: a brake keeps the dispatch history: the panel must still say who did not
// take it, and a redispatch budget counts messages.
func TestRework_BrakeKeepsDispatchFacts(t *testing.T) {
	f := newAckFixture(t)
	limit := 0
	withLimit(f, &limit)
	if _, err := f.st.Assign("wf_1:T1", "agent:a", defaultAckLease); err != nil {
		t.Fatal(err)
	}
	cur := stateOf(t, f)
	at := f.now
	if err := f.st.UpdateTask(cur.ID, cur.State, cur.Seq, func(c *store.Task) {
		c.DispatchAttempts = 3
		c.DispatchedAt = &at
	}); err != nil {
		t.Fatal(err)
	}
	bounce(t, f)
	got := stateOf(t, f)
	if got.Assignee != "agent:a" || got.DispatchAttempts != 3 || got.DispatchedAt == nil {
		t.Fatalf("dispatch facts lost: %+v", got)
	}
	if got.LeaseUntil != nil {
		t.Fatalf("lease = %v, want nil", got.LeaseUntil)
	}
}

// A repeated delivery of the same event must not lift the brake the first one
// applied, and must not append a second event.
func TestRework_RepeatedStepDoesNotLiftTheBrake(t *testing.T) {
	f := newAckFixture(t)
	limit := 0
	withLimit(f, &limit)
	bounce(t, f)
	before := countEvents(f, "task.awaiting_human")
	bounce(t, f)
	got := stateOf(t, f)
	if got.State != store.TaskAwaitingHuman || got.AwaitingCause != store.AwaitReworkLimit {
		t.Fatalf("the brake was lifted: %+v", got)
	}
	if n := countEvents(f, "task.awaiting_human"); n != before {
		t.Fatalf("events = %d, want %d", n, before)
	}
}

// T-A7: the sentence and the button for a braked task.
func TestRework_ReasonAndAction(t *testing.T) {
	def := &spec.Task{ID: "T1", ReworkLimit: intPtr(2)}
	task := &store.Task{State: store.TaskAwaitingHuman, AwaitingCause: store.AwaitReworkLimit,
		Rounds: []store.TaskRound{{Round: 1}, {Round: 2, Rework: true}, {Round: 3, Rework: true}}}
	r := ReasonFor(task, def, spec.Workflow{}, TaskFacts{}, time.Now())
	if r == nil || r.Code != store.AwaitReworkLimit {
		t.Fatalf("reason = %+v", r)
	}
	if r.Params["rework"] != 2 || r.Params["limit"] != 2 {
		t.Fatalf("params = %v", r.Params)
	}
	if !strings.Contains(r.Text, "2/2") {
		t.Fatalf("text = %q", r.Text)
	}
	if ReasonAction(store.AwaitReworkLimit) != "重新派发" {
		t.Fatalf("action = %q", ReasonAction(store.AwaitReworkLimit))
	}
}

// T-A9: a task created before rounds existed gets round 1 before the new one.
func TestRework_LegacyTaskGetsRoundOneFirst(t *testing.T) {
	f := newAckFixture(t)
	limit := 5
	withLimit(f, &limit)
	cur := stateOf(t, f)
	if err := f.st.UpdateTask(cur.ID, cur.State, cur.Seq, func(c *store.Task) {
		c.Rounds = nil
	}); err != nil {
		t.Fatal(err)
	}
	bounce(t, f)
	got := stateOf(t, f)
	if len(got.Rounds) != 2 {
		t.Fatalf("rounds = %d, want 2", len(got.Rounds))
	}
	if got.Rounds[0].Round != 1 || !got.Rounds[1].Rework {
		t.Fatalf("rounds = %+v", got.Rounds)
	}
	if reworkCount(got) != 1 {
		t.Fatalf("rework = %d, want 1", reworkCount(got))
	}
}

// T-B1: the four times of one round are written by the four events that make it.
func TestRounds_OneRoundRecordsEachStage(t *testing.T) {
	f := newAckFixture(t)
	bus := &fakeBus{}
	f.svc.Bus = bus

	got := stateOf(t, f)
	if len(got.Rounds) != 1 || got.Rounds[0].Round != 1 || got.Rounds[0].StartedAt.IsZero() {
		t.Fatalf("created round = %+v", got.Rounds)
	}

	f.svc.maybeDispatch(context.Background(), f.wf, "T1")
	got = stateOf(t, f)
	if got.Rounds[0].DispatchedAt == nil {
		t.Fatal("dispatch did not stamp the round")
	}
	if _, err := f.svc.Ack(context.Background(), "u:1", "wf_1:T1", "agent:a"); err != nil {
		t.Fatal(err)
	}
	got = stateOf(t, f)
	if got.Rounds[0].AckedAt == nil {
		t.Fatal("ack did not stamp the round")
	}
	if _, err := f.svc.SubmitTask(context.Background(), "u:1", "wf_1:T1", "agent:a",
		store.OutcomeDone, nil, "done", ""); err != nil {
		t.Fatalf("submit: %v", err)
	}
	got = stateOf(t, f)
	if got.Rounds[0].DeliveredAt == nil || got.Rounds[0].Outcome != store.OutcomeDone {
		t.Fatalf("round after submit = %+v", got.Rounds[0])
	}
}

// T-B2/T-B3: a bounce starts a new round, and the previous one keeps its times.
func TestRounds_ReworkAppendsAndKeepsTheOldRound(t *testing.T) {
	f := newAckFixture(t)
	f.svc.Bus = &fakeBus{}
	if _, err := f.st.Assign("wf_1:T1", "agent:a", defaultAckLease); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Ack(context.Background(), "u:1", "wf_1:T1", "agent:a"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.SubmitTask(context.Background(), "u:1", "wf_1:T1", "agent:a",
		store.OutcomeDone, nil, "", ""); err != nil {
		t.Fatal(err)
	}
	first := stateOf(t, f).Rounds[0]

	bounce(t, f)
	got := stateOf(t, f)
	if len(got.Rounds) != 2 {
		t.Fatalf("rounds = %d, want 2", len(got.Rounds))
	}
	if !got.Rounds[0].StartedAt.Equal(first.StartedAt) || got.Rounds[0].DeliveredAt == nil {
		t.Fatalf("the delivered round was rewritten: %+v", got.Rounds[0])
	}
	if got.Rounds[1].CausedBy != "agent:a" || !got.Rounds[1].Rework {
		t.Fatalf("new round = %+v", got.Rounds[1])
	}
	if got.AckedAt != nil || got.Stalled || got.Outcome != "" {
		t.Fatalf("the sent-back round leaked: %+v", got)
	}
}

// T-B4: the clone copies the inner time pointers; mutating a loaded round must
// not reach the store.
func TestRounds_CloneCopiesInnerTimes(t *testing.T) {
	f := newAckFixture(t)
	f.svc.Bus = &fakeBus{}
	if _, err := f.st.Assign("wf_1:T1", "agent:a", defaultAckLease); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Ack(context.Background(), "u:1", "wf_1:T1", "agent:a"); err != nil {
		t.Fatal(err)
	}
	got := stateOf(t, f)
	if got.Rounds[0].AckedAt == nil {
		t.Fatal("no acked_at")
	}
	*got.Rounds[0].AckedAt = f.now.Add(72 * time.Hour)
	again := stateOf(t, f)
	if again.Rounds[0].AckedAt.Equal(*got.Rounds[0].AckedAt) {
		t.Fatal("the stored round changed through a loaded copy")
	}
}

// T-B5: a person's redispatch starts the wait again on the current round.
func TestRounds_ReassignStampsTheRoundAndClearsTheCause(t *testing.T) {
	f := newAckFixture(t)
	if _, err := f.st.Assign("wf_1:T1", "agent:a", defaultAckLease); err != nil {
		t.Fatal(err)
	}
	expireReceipt(t, f)
	if _, err := f.st.AwaitHuman("wf_1:T1"); err != nil {
		t.Fatal(err)
	}
	got := stateOf(t, f)
	if got.AwaitingCause != store.AwaitAckTimeout {
		t.Fatalf("cause = %q", got.AwaitingCause)
	}
	if _, err := f.st.Reassign("wf_1:T1", "agent:a", defaultAckLease); err != nil {
		t.Fatal(err)
	}
	got = stateOf(t, f)
	if got.AwaitingCause != "" || got.Rounds[len(got.Rounds)-1].DispatchedAt == nil {
		t.Fatalf("after reassign: cause=%q rounds=%+v", got.AwaitingCause, got.Rounds)
	}
}

// D1-D5: the arithmetic of the overview, with no database and no clock.
func TestSummarizeRounds(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	since := now.Add(-7 * 24 * time.Hour)
	at := func(d time.Duration) time.Time { return now.Add(d) }
	ptr := func(d time.Duration) *time.Time { v := at(d); return &v }
	rows := []RoundRow{
		// unit A: 3 reworks inside the window, one round with both waits
		{BUID: "A", Rework: true, StartedAt: at(-2 * time.Hour),
			DispatchedAt: ptr(-110 * time.Minute), AckedAt: ptr(-100 * time.Minute), DeliveredAt: ptr(-40 * time.Minute)},
		{BUID: "A", Rework: true, StartedAt: at(-3 * time.Hour)},
		{BUID: "A", Rework: true, StartedAt: at(-4 * time.Hour)},
		// A: outside the window
		{BUID: "A", Rework: true, StartedAt: now.Add(-8 * 24 * time.Hour)},
		{BUID: "A", Rework: true, StartedAt: now.Add(-9 * 24 * time.Hour)},
		// B: inside
		{BUID: "B", Rework: true, StartedAt: at(-time.Hour)},
		// boundary: exactly 7 days back is out, 1ms inside is in
		{BUID: "B", Rework: true, StartedAt: since.Add(-time.Millisecond)},
		{BUID: "B", Rework: true, StartedAt: since.Add(time.Millisecond)},
		// clock drift: ack before dispatch is skipped, not counted negative
		{BUID: "B", StartedAt: at(-time.Minute), DispatchedAt: ptr(-time.Minute), AckedAt: ptr(-2 * time.Minute)},
	}
	sum := SummarizeRounds(rows, since, now)
	if sum.Rework != 5 {
		t.Fatalf("rework = %d, want 5 (the exactly-7-days-old round is out)", sum.Rework)
	}
	if sum.DispatchToAckN != 1 {
		t.Fatalf("dispatch→ack samples = %d, want 1", sum.DispatchToAckN)
	}
	if sum.DispatchToAckAvgSec == nil || *sum.DispatchToAckAvgSec != 600 {
		t.Fatalf("dispatch→ack avg = %v, want 600", sum.DispatchToAckAvgSec)
	}
	if sum.AckToDeliverN != 1 || sum.AckToDeliverAvgSec == nil || *sum.AckToDeliverAvgSec != 3600 {
		t.Fatalf("ack→deliver = %v/%v", sum.AckToDeliverN, sum.AckToDeliverAvgSec)
	}
	// No samples at all must be nil, never 0.
	empty := SummarizeRounds(nil, since, now)
	if empty.DispatchToAckAvgSec != nil || empty.AckToDeliverAvgSec != nil {
		t.Fatalf("empty summary invented an average: %+v", empty)
	}
}

// The brake is a task-side decision; the definition is read once per step, and a
// definition that cannot be read never invents a cap.
func TestRework_UnreadableDefinitionDoesNotCap(t *testing.T) {
	f := newAckFixture(t)
	f.svc.seams.Spec = func(context.Context, *store.Workflow) (spec.Workflow, error) {
		return spec.Workflow{}, errors.New("boom")
	}
	bounce(t, f)
	if got := stateOf(t, f); got.State != store.TaskReady {
		t.Fatalf("state = %s, want ready", got.State)
	}
}

func intPtr(n int) *int { return &n }

// AC-1 through the real submit path: the event the state machine is driven with
// must carry the actor. The first version emitted a correct ledger row and then
// handed a bare event to applyEvent, so rounds[].caused_by and the brake's
// awaiting_by were empty in production while every hand-built fixture was green.
func TestRework_SubmitPathRecordsWhoSentItBack(t *testing.T) {
	f := newAckFixture(t)
	f.svc.seams.Spec = func(context.Context, *store.Workflow) (spec.Workflow, error) {
		return spec.Workflow{
			ID: "flow",
			Tasks: []spec.Task{{
				ID: "T1", Grant: "role:worker", Preset: "review", Intent: spec.Intent{Text: "done"},
			}},
			Transitions: []spec.Transition{{
				ID: "t9", On: spec.EventPattern{Type: "task.completed", Node: "T1", Outcome: "revise"},
				Activate: "T1",
			}},
		}, nil
	}
	if _, err := f.st.Assign("wf_1:T1", "agent:a", defaultAckLease); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Ack(context.Background(), "u:1", "wf_1:T1", "agent:a"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.SubmitTask(context.Background(), "u:1", "wf_1:T1", "agent:a",
		store.OutcomeRevise, nil, "one more round", ""); err != nil {
		t.Fatalf("submit: %v", err)
	}
	got := stateOf(t, f)
	if len(got.Rounds) != 2 || !got.Rounds[1].Rework {
		t.Fatalf("rounds = %+v", got.Rounds)
	}
	if got.Rounds[1].CausedBy != "agent:a" {
		t.Fatalf("caused_by = %q, want agent:a", got.Rounds[1].CausedBy)
	}
}

// The same path with a cap of zero: the brake must name its author too.
func TestRework_SubmitPathBrakeNamesItsAuthor(t *testing.T) {
	f := newAckFixture(t)
	zero := 0
	f.svc.seams.Spec = func(context.Context, *store.Workflow) (spec.Workflow, error) {
		return spec.Workflow{
			ID: "flow",
			Tasks: []spec.Task{{
				ID: "T1", Grant: "role:worker", Preset: "review", Intent: spec.Intent{Text: "done"},
				ReworkLimit: &zero,
			}},
			Transitions: []spec.Transition{{
				ID: "t9", On: spec.EventPattern{Type: "task.completed", Node: "T1", Outcome: "revise"},
				Activate: "T1",
			}},
		}, nil
	}
	if _, err := f.st.Assign("wf_1:T1", "agent:a", defaultAckLease); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Ack(context.Background(), "u:1", "wf_1:T1", "agent:a"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.SubmitTask(context.Background(), "u:1", "wf_1:T1", "agent:a",
		store.OutcomeRevise, nil, "", ""); err != nil {
		t.Fatalf("submit: %v", err)
	}
	got := stateOf(t, f)
	if got.State != store.TaskAwaitingHuman || got.AwaitingCause != store.AwaitReworkLimit {
		t.Fatalf("state=%s cause=%q", got.State, got.AwaitingCause)
	}
	if got.AwaitingBy != "agent:a" {
		t.Fatalf("awaiting_by = %q, want agent:a", got.AwaitingBy)
	}
	if got.AwaitingAt == nil {
		t.Fatal("awaiting_at is empty")
	}
}
