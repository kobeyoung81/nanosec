package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/dispatch"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
)

// hookBus posts through fakeBus and then invokes onPosted, which lets a test
// simulate an online agent reporting "started" the instant the message lands.
type hookBus struct {
	fakeBus
	onPosted func(dispatch.Message)
}

func (b *hookBus) PostInbound(ctx context.Context, m dispatch.Message) error {
	err := b.fakeBus.PostInbound(ctx, m)
	if err == nil && b.onPosted != nil {
		b.onPosted(m)
	}
	return err
}

func startedReportFor(m dispatch.Message, at time.Time) TurnReport {
	bu, _ := m.Metadata["bu"].(map[string]any)
	str := func(key string) string {
		v, _ := bu[key].(string)
		return v
	}
	return TurnReport{
		OrgID:      "u:" + strings.TrimPrefix(m.UserID, "u:"),
		WorkflowID: str("workflow_id"),
		TaskID:     str("task_id"),
		AgentID:    m.AgentID,
		DispatchID: str("dispatch_id"),
		TurnID:     "turn-online-" + m.AgentID,
		Event:      TurnEventStarted,
		At:         at,
	}
}

// D-1: an online agent reports started while PostInbound is still returning;
// the task must already carry the new assignee and dispatch round.
func TestDispatch_OnlineStartedAcceptedBeforePostReturns(t *testing.T) {
	f := newAckFixture(t)
	var result TurnReportResult
	var reportErr error
	bus := &hookBus{onPosted: func(m dispatch.Message) {
		result, reportErr = f.svc.ReportTurn(context.Background(), startedReportFor(m, f.now))
	}}
	f.svc.Bus = bus
	f.svc.maybeDispatch(context.Background(), f.wf, "T1")

	if reportErr != nil || !result.Applied {
		t.Fatalf("online started report = %+v, err=%v, want applied", result, reportErr)
	}
	got := stateOf(t, f)
	if got.LastTurnID != "turn-online-a" {
		t.Fatalf("last_turn_id = %q, want the online turn", got.LastTurnID)
	}
	if got.State != store.TaskAssigned || got.DispatchAttempts != 1 {
		t.Fatalf("after dispatch: state=%q attempts=%d", got.State, got.DispatchAttempts)
	}
	if got.LastActivityAt == nil || !got.LastActivityAt.Equal(f.now) {
		t.Fatalf("last_activity_at = %v, want %v", got.LastActivityAt, f.now)
	}
	if n := countEvents(f, "task.turn_started"); n != 1 {
		t.Fatalf("task.turn_started events = %d, want 1", n)
	}
}

func TestRedispatch_OnlineStartedAcceptedBeforePostReturns(t *testing.T) {
	f := newRedispatchFixture(t)
	awaitingHuman(t, f, 1)
	var result TurnReportResult
	var reportErr error
	bus := &hookBus{onPosted: func(m dispatch.Message) {
		result, reportErr = f.svc.ReportTurn(context.Background(), startedReportFor(m, f.now))
	}}
	f.svc.Bus = bus
	if _, err := f.svc.Redispatch(context.Background(), "u:1", "wf_1:T1", "u:person"); err != nil {
		t.Fatalf("redispatch: %v", err)
	}
	if reportErr != nil || !result.Applied {
		t.Fatalf("online started report = %+v, err=%v, want applied", result, reportErr)
	}
	got := stateOf(t, f)
	if got.LastTurnID != "turn-online-a" || got.State != store.TaskAssigned || got.DispatchAttempts != 2 {
		t.Fatalf("after redispatch: %+v", got)
	}
	if n := countEvents(f, "task.turn_started"); n != 1 {
		t.Fatalf("task.turn_started events = %d, want 1", n)
	}
}

func TestResume_OnlineStartedAcceptedBeforePostReturns(t *testing.T) {
	f := newRedispatchFixture(t)
	awaitingHuman(t, f, 1)
	task, _ := f.port.LoadTask("wf_1:T1")
	if err := f.port.CASUpdateTask(task.ID, task.State, task.Seq, func(cur *store.Task) {
		cur.Stalled = true
		cur.AwaitingCause = store.AwaitSilenceTimeout
		cur.AwaitingBy = "engine"
	}); err != nil {
		t.Fatal(err)
	}
	var result TurnReportResult
	var reportErr error
	bus := &hookBus{onPosted: func(m dispatch.Message) {
		result, reportErr = f.svc.ReportTurn(context.Background(), startedReportFor(m, f.now))
	}}
	f.svc.Bus = bus
	if _, err := f.svc.ResumeStalled(context.Background(), "u:1", "wf_1:T1", "u:person"); err != nil {
		t.Fatalf("resume: %v", err)
	}
	if reportErr != nil || !result.Applied {
		t.Fatalf("online started report = %+v, err=%v, want applied", result, reportErr)
	}
	got := stateOf(t, f)
	if got.LastTurnID != "turn-online-a" || got.State != store.TaskInProgress || got.Stalled {
		t.Fatalf("after resume: %+v", got)
	}
	if n := countEvents(f, "task.turn_started"); n != 1 {
		t.Fatalf("task.turn_started events = %d, want 1", n)
	}
}

func TestReassign_OnlineStartedAcceptedBeforePostReturns(t *testing.T) {
	f, _, _ := reassignFixture(t)
	var result TurnReportResult
	var reportErr error
	bus := &hookBus{onPosted: func(m dispatch.Message) {
		result, reportErr = f.svc.ReportTurn(context.Background(), startedReportFor(m, f.now))
	}}
	f.svc.Bus = bus
	if _, err := f.svc.SurfaceTaskReassign(context.Background(), "a1", "u:1", "wf_1:T1", "role:reviewer", "hand over"); err != nil {
		t.Fatalf("reassign: %v", err)
	}
	if reportErr != nil || !result.Applied {
		t.Fatalf("online started report = %+v, err=%v, want applied", result, reportErr)
	}
	got := stateOf(t, f)
	if got.LastTurnID != "turn-online-b" || got.Assignee != "agent:b" || got.State != store.TaskAssigned {
		t.Fatalf("after reassign: %+v", got)
	}
	if n := countEvents(f, "task.turn_started"); n != 1 {
		t.Fatalf("task.turn_started events = %d, want 1", n)
	}
}

// A failed bus post must leave the task exactly where it was and must not spend
// the dispatch budget.
func TestDispatch_BusFailureRevertsReadyAndKeepsBudget(t *testing.T) {
	f := newAckFixture(t)
	before := stateOf(t, f)
	f.svc.Bus = &fakeBus{err: errors.New("bus down")}
	f.svc.maybeDispatch(context.Background(), f.wf, "T1")

	got := stateOf(t, f)
	if got.State != store.TaskReady || got.Assignee != "" || got.LeaseUntil != nil || got.DispatchedAt != nil {
		t.Fatalf("failed dispatch moved the task: %+v", got)
	}
	if got.DispatchID != before.DispatchID || got.DispatchAttempts != before.DispatchAttempts || got.DispatchFailures != before.DispatchFailures+1 {
		t.Fatalf("failed dispatch bookkeeping: dispatch_id=%q attempts=%d failures=%d", got.DispatchID, got.DispatchAttempts, got.DispatchFailures)
	}
	if got.DispatchError == "" {
		t.Fatal("dispatch_error was not recorded")
	}
	if got.LastActivityAt != nil && before.LastActivityAt == nil {
		t.Fatalf("failed dispatch wrote last_activity_at = %v", got.LastActivityAt)
	}
	if countEvents(f, "task.dispatch_failed") != 1 || countEvents(f, "task.assigned") != 0 {
		t.Fatalf("events: failed=%d assigned=%d", countEvents(f, "task.dispatch_failed"), countEvents(f, "task.assigned"))
	}
}

func TestReassign_BusFailureRevertsSeatAndRecord(t *testing.T) {
	f, _, _ := reassignFixture(t)
	before := stateOf(t, f)
	f.svc.Bus = &fakeBus{err: errors.New("bus down")}
	if _, err := f.svc.SurfaceTaskReassign(context.Background(), "a1", "u:1", "wf_1:T1", "role:reviewer", "hand over"); !errors.Is(err, ErrDispatchFailed) {
		t.Fatalf("reassign with failing bus = %v, want dispatch_failed", err)
	}
	got := stateOf(t, f)
	if got.State != before.State || got.Assignee != before.Assignee || got.Seat != before.Seat {
		t.Fatalf("failed reassign left the task changed: %+v", got)
	}
	if got.DispatchAttempts != before.DispatchAttempts || got.DispatchID != before.DispatchID {
		t.Fatalf("failed reassign bookkeeping: attempts=%d dispatch_id=%q", got.DispatchAttempts, got.DispatchID)
	}
	if got.DispatchError == "" {
		t.Fatal("dispatch_error was not recorded")
	}
	if countEvents(f, "task.assigned") != 0 {
		t.Fatalf("failed reassign emitted task.assigned")
	}
	if before.LastActivityAt != nil && (got.LastActivityAt == nil || !got.LastActivityAt.Equal(*before.LastActivityAt)) {
		t.Fatalf("failed reassign moved last_activity_at")
	}
}
