package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/engine"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
)

func TestSurfaceTask_Redispatch(t *testing.T) {
	f := newAckFixture(t)
	recs, bus := f.withActions()
	awaitingHuman(t, f, 1)
	res, err := f.svc.SurfaceTaskRedispatch(context.Background(), "a1", "u:1", "wf_1:T1")
	if err != nil {
		t.Fatalf("surface redispatch: %v", err)
	}
	if res.Task.State != store.TaskAssigned || res.Task.DispatchAttempts != 2 {
		t.Fatalf("task = %+v", res.Task)
	}
	if len(bus.sent) != 1 {
		t.Fatalf("posted %d messages, want 1", len(bus.sent))
	}
	if bus.sent[0].SessionID != "bu:"+f.wf.ID+":"+"wf_1:T1" {
		t.Fatalf("session = %q", bus.sent[0].SessionID)
	}
	if m, ok := bus.sent[0].Metadata["bu"].(map[string]any); !ok || m["task_id"] != "wf_1:T1" {
		t.Fatalf("metadata = %+v", bus.sent[0].Metadata)
	}
	rows := recs.forObject("task", "wf_1:T1")
	if len(rows) != 1 || rows[0].Action != "redispatch" || rows[0].Result != "success" || rows[0].Actor != "agent:a1" || rows[0].BUID != "bu" {
		t.Fatalf("records = %+v", rows)
	}
}

func TestRedispatch_AgentRefusedWithoutOperator(t *testing.T) {
	f := newAckFixture(t)
	f.svc.Bus = &fakeBus{}
	awaitingHuman(t, f, 1)
	if _, err := f.svc.Redispatch(context.Background(), "u:1", "wf_1:T1", "agent:a1"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("agent redispatch without operator = %v, want forbidden", err)
	}
	ctx := WithOperator(context.Background(), "u:1")
	if _, err := f.svc.Redispatch(ctx, "u:1", "wf_1:T1", "agent:a1"); err != nil {
		t.Fatalf("operator redispatch: %v", err)
	}
}

func TestRedispatch_ExhaustedByOperator(t *testing.T) {
	f := newAckFixture(t)
	recs, bus := f.withActions()
	awaitingHuman(t, f, 6)
	_, err := f.svc.SurfaceTaskRedispatch(context.Background(), "a1", "u:1", "wf_1:T1")
	if !errors.Is(err, ErrRedispatchExhausted) {
		t.Fatalf("err = %v, want redispatch_exhausted", err)
	}
	if len(bus.sent) != 0 {
		t.Fatalf("posted %d at the limit", len(bus.sent))
	}
	got, _ := f.st.LoadTask("wf_1:T1")
	if got.State != store.TaskAwaitingHuman || got.DispatchAttempts != 6 {
		t.Fatalf("task changed at the limit: %+v", got)
	}
	rows := recs.forObject("task", "wf_1:T1")
	if len(rows) != 1 || rows[0].Result != "failure" || rows[0].Code != "redispatch_exhausted" || rows[0].Reason == "" {
		t.Fatalf("records = %+v", rows)
	}
}

// reassignFixture gives the unit a second agent seat and puts T1 in assigned.
func reassignFixture(t *testing.T) (*ackFixture, *memActionRepo, *fakeBus) {
	t.Helper()
	f := newAckFixture(t)
	recs, bus := f.withActions()
	f.svc.seams.Spec = func(context.Context, *store.Workflow) (spec.Workflow, error) {
		return spec.Workflow{
			ID: "flow",
			Tasks: []spec.Task{{
				ID: "T1", Grant: "role:worker", Preset: "execute",
			}},
		}, nil
	}
	f.svc.seams.Roles = func(context.Context, string, string) (map[string]string, error) {
		return map[string]string{"worker": "agent", "reviewer": "agent"}, nil
	}
	f.svc.seams.Agents = func(_ context.Context, _, _, role string) ([]string, error) {
		if role == "reviewer" {
			return []string{"b"}, nil
		}
		return []string{"a"}, nil
	}
	if _, err := f.st.Assign("wf_1:T1", "agent:a", defaultAckLease); err != nil {
		t.Fatal(err)
	}
	return f, recs, bus
}

func TestSurfaceTask_ReassignSeat(t *testing.T) {
	f, recs, bus := reassignFixture(t)
	if _, err := f.svc.SurfaceTaskReassign(context.Background(), "a1", "u:1", "wf_1:T1", "worker", "same"); err == nil {
		t.Fatal("reassign to the same seat succeeded")
	} else if p, ok := asProblem(err); !ok || p.Code != "bad_parameter" {
		t.Fatalf("same seat = %v", err)
	}
	if _, err := f.svc.SurfaceTaskReassign(context.Background(), "a1", "u:1", "wf_1:T1", "nobody", "unknown"); err == nil {
		t.Fatal("reassign to an unknown seat succeeded")
	} else if p, ok := asProblem(err); !ok || p.Code != "bad_parameter" {
		t.Fatalf("unknown seat = %v", err)
	}
	if len(bus.sent) != 0 {
		t.Fatalf("rejected reassign posted %d messages", len(bus.sent))
	}

	res, err := f.svc.SurfaceTaskReassign(context.Background(), "a1", "u:1", "wf_1:T1", "role:reviewer", "hand over")
	if err != nil {
		t.Fatalf("reassign: %v", err)
	}
	got := res.Task
	if got.Seat != "reviewer" || got.State != store.TaskAssigned || got.Assignee != "agent:b" || got.DispatchAttempts != 1 {
		t.Fatalf("task after reassign = %+v", got)
	}
	if len(bus.sent) != 1 || bus.sent[0].AgentID != "b" {
		t.Fatalf("posted = %+v", bus.sent)
	}
	if n := countEvents(f, "task.assigned"); n != 1 {
		t.Fatalf("task.assigned events = %d, want 1", n)
	}
	rows := recs.forObject("task", "wf_1:T1")
	var okRow *store.ActionRecord
	for i := range rows {
		if rows[i].Result == "success" {
			okRow = &rows[i]
		}
	}
	if okRow == nil {
		t.Fatalf("no success record: %+v", rows)
	}
	if okRow.Action != "reassign" || okRow.Detail["from_seat"] != "worker" || okRow.Detail["to_seat"] != "reviewer" || okRow.Reason != "hand over" {
		t.Fatalf("success record = %+v", okRow)
	}
	if _, err := f.svc.SurfaceTaskReassign(context.Background(), "a1", "u:1", "wf_1:T1", "reviewer", "again"); err == nil {
		t.Fatal("reassign to the current seat succeeded")
	} else if p, ok := asProblem(err); !ok || p.Code != "bad_parameter" {
		t.Fatalf("current seat = %v", err)
	}
}

// AC-13: after reassign the new assignee acknowledges and submits; the old
// assignee is refused.
func TestSubmitTask_ReassignedSeat(t *testing.T) {
	f, _, _ := reassignFixture(t)
	if _, err := f.svc.SurfaceTaskReassign(context.Background(), "a1", "u:1", "wf_1:T1", "reviewer", "hand over"); err != nil {
		t.Fatalf("reassign: %v", err)
	}
	if _, err := f.svc.Ack(context.Background(), "u:1", "wf_1:T1", "agent:b"); err != nil {
		t.Fatalf("new assignee ack: %v", err)
	}
	if _, err := f.svc.SubmitTask(context.Background(), "u:1", "wf_1:T1", "agent:a", store.OutcomeDone, nil, "", ""); !errors.Is(err, ErrForbidden) {
		t.Fatalf("old assignee submit = %v, want forbidden", err)
	}
	if _, err := f.svc.SubmitTask(context.Background(), "u:1", "wf_1:T1", "agent:b", store.OutcomeDone, nil, "", ""); err != nil {
		t.Fatalf("new assignee submit: %v", err)
	}
	got, _ := f.st.LoadTask("wf_1:T1")
	if got.State != store.TaskCompleted || got.Outcome != store.OutcomeDone {
		t.Fatalf("task after submit = %+v", got)
	}
}

func TestSurfaceTask_RaiseLimitThenRework(t *testing.T) {
	f := newAckFixture(t)
	recs, bus := f.withActions()
	zero := 0
	f.svc.seams.Spec = func(context.Context, *store.Workflow) (spec.Workflow, error) {
		return spec.Workflow{
			ID: "flow",
			Tasks: []spec.Task{{
				ID: "T1", Grant: "role:worker", Preset: "review", ReworkLimit: &zero,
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
	if _, err := f.svc.SubmitTask(context.Background(), "u:1", "wf_1:T1", "agent:a", store.OutcomeRevise, nil, "", ""); err != nil {
		t.Fatalf("first revise: %v", err)
	}
	got, _ := f.st.LoadTask("wf_1:T1")
	if got.State != store.TaskAwaitingHuman || got.AwaitingCause != store.AwaitReworkLimit {
		t.Fatalf("after the braked revise: state=%s cause=%q", got.State, got.AwaitingCause)
	}

	if _, err := f.svc.SurfaceTaskRaiseLimit(context.Background(), "a1", "u:1", "wf_1:T1", "give one more round"); err != nil {
		t.Fatalf("raise limit: %v", err)
	}
	got, _ = f.st.LoadTask("wf_1:T1")
	if got.ReworkLimit == nil || *got.ReworkLimit != 1 {
		t.Fatalf("rework_limit = %v", got.ReworkLimit)
	}
	rows := recs.forObject("task", "wf_1:T1")
	var raised *store.ActionRecord
	for i := range rows {
		if rows[i].Action == "raise_limit" && rows[i].Result == "success" {
			raised = &rows[i]
		}
	}
	if raised == nil || raised.Detail["from_limit"] != 0 || raised.Detail["to_limit"] != 1 || raised.Reason != "give one more round" {
		t.Fatalf("raise_limit record = %+v", raised)
	}
	def := &spec.Task{ID: "T1", Grant: "role:worker", ReworkLimit: &zero}
	if r := awaitingHumanReason(got, def, TaskFacts{}); r == nil || r.Params["limit"] != 1 {
		t.Fatalf("reason after raise = %+v", r)
	}

	if _, err := f.svc.SurfaceTaskRedispatch(context.Background(), "a1", "u:1", "wf_1:T1"); err != nil {
		t.Fatalf("redispatch after raise: %v", err)
	}
	if len(bus.sent) != 1 {
		t.Fatalf("redispatch posted %d messages", len(bus.sent))
	}
	if _, err := f.svc.Ack(context.Background(), "u:1", "wf_1:T1", "agent:a"); err != nil {
		t.Fatal(err)
	}
	// Stop the dispatcher so the assertion sees the ready state applyStep wrote.
	f.svc.Bus = nil
	if _, err := f.svc.SubmitTask(context.Background(), "u:1", "wf_1:T1", "agent:a", store.OutcomeRevise, nil, "", ""); err != nil {
		t.Fatalf("second revise: %v", err)
	}
	got, _ = f.st.LoadTask("wf_1:T1")
	if got.State != store.TaskReady || len(got.Rounds) != 2 || got.AwaitingCause != "" {
		t.Fatalf("after the second revise: state=%s rounds=%d cause=%q", got.State, len(got.Rounds), got.AwaitingCause)
	}
}

func TestSurfaceTask_RaiseLimitRefusals(t *testing.T) {
	f := newAckFixture(t)
	recs, _ := f.withActions()
	if _, err := f.svc.SurfaceTaskRaiseLimit(context.Background(), "a1", "u:1", "wf_1:T1", "why"); err == nil {
		t.Fatal("raise on an uncapped task succeeded")
	} else if p, ok := asProblem(err); !ok || p.Code != "no_rework_limit" {
		t.Fatalf("uncapped = %v", err)
	}
	zero := 0
	withLimit(f, &zero)
	if _, err := f.svc.SurfaceTaskRaiseLimit(context.Background(), "a1", "u:1", "wf_1:T1", "   "); err == nil {
		t.Fatal("blank reason accepted")
	} else if p, ok := asProblem(err); !ok || p.Code != "reason_required" {
		t.Fatalf("blank reason = %v", err)
	}
	if _, err := f.svc.SurfaceTaskRaiseLimit(context.Background(), "a1", "u:1", "wf_missing:T1", "why"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing task = %v, want not_found", err)
	}
	if rows := recs.forObject("task", "wf_1:T1"); len(rows) != 2 {
		t.Fatalf("refusal records = %d, want 2", len(rows))
	}
}

func TestSurfaceTask_Unstall(t *testing.T) {
	f := newAckFixture(t)
	recs, _ := f.withActions()
	if _, err := f.st.Assign("wf_1:T1", "agent:a", defaultAckLease); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Ack(context.Background(), "u:1", "wf_1:T1", "agent:a"); err != nil {
		t.Fatal(err)
	}
	cur, _ := f.st.LoadTask("wf_1:T1")
	past := f.now.Add(-f.svc.workLease())
	if err := f.st.UpdateTask(cur.ID, cur.State, cur.Seq, func(c *store.Task) {
		c.Stalled = true
		c.LeaseUntil = &past
	}); err != nil {
		t.Fatal(err)
	}
	control := &store.Task{ID: "wf_1:T2", WorkflowID: "wf_1", OrgID: "u:1", BUID: "bu", Key: "T2",
		State: store.TaskInProgress, Assignee: "agent:c", Stalled: true, LeaseUntil: &past, UpdatedAt: f.now}
	if err := f.port.InsertTask(control); err != nil {
		t.Fatal(err)
	}

	res, err := f.svc.SurfaceTaskUnstall(context.Background(), "a1", "u:1", "wf_1:T1", "still alive")
	if err != nil {
		t.Fatalf("unstall: %v", err)
	}
	got := res.Task
	if got.Stalled || got.Assignee != "agent:a" || got.State != store.TaskInProgress {
		t.Fatalf("unstalled task = %+v", got)
	}
	if got.LeaseUntil == nil || !got.LeaseUntil.After(f.now) {
		t.Fatalf("lease = %v, want > now", got.LeaseUntil)
	}
	if c, _ := f.st.LoadTask("wf_1:T2"); !c.Stalled {
		t.Fatal("the control task was unstalled too")
	}
	if n := countEvents(f, "task.unstalled"); n != 1 {
		t.Fatalf("task.unstalled events = %d", n)
	}
	rows := recs.forObject("task", "wf_1:T1")
	if len(rows) != 1 || rows[0].Action != "unstall" || rows[0].Result != "success" || rows[0].Reason != "still alive" {
		t.Fatalf("records = %+v", rows)
	}
	if _, err := f.svc.SurfaceTaskUnstall(context.Background(), "a1", "u:1", "wf_1:T1", "again"); err == nil {
		t.Fatal("unstall on a live task succeeded")
	} else if p, ok := asProblem(err); !ok || p.Code != "task_not_stalled" {
		t.Fatalf("second unstall = %v", err)
	}
	ready := &store.Task{ID: "wf_1:T3", WorkflowID: "wf_1", OrgID: "u:1", BUID: "bu", Key: "T3", State: store.TaskReady, UpdatedAt: f.now}
	if err := f.port.InsertTask(ready); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.SurfaceTaskUnstall(context.Background(), "a1", "u:1", "wf_1:T3", "x"); !errors.Is(err, ErrConflict) {
		t.Fatalf("unstall ready = %v, want conflict", err)
	}
	if _, err := f.svc.SurfaceTaskUnstall(context.Background(), "a1", "u:1", "wf_1:T1", "   "); err == nil {
		t.Fatal("blank reason accepted")
	} else if p, ok := asProblem(err); !ok || p.Code != "reason_required" {
		t.Fatalf("blank reason = %v", err)
	}
}

func TestSurfaceTask_Stop(t *testing.T) {
	f := newAckFixture(t)
	recs, bus := f.withActions()
	if _, err := f.st.Assign("wf_1:T1", "agent:a", defaultAckLease); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Ack(context.Background(), "u:1", "wf_1:T1", "agent:a"); err != nil {
		t.Fatal(err)
	}
	before, _ := f.st.LoadTask("wf_1:T1")
	stopAt := f.now.Add(time.Minute)
	f.svc.Now = func() time.Time { return stopAt }

	res, err := f.svc.SurfaceTaskStop(context.Background(), "a1", "u:1", "wf_1:T1", "wrong turn")
	if err != nil {
		t.Fatalf("stop: %v", err)
	}
	got := res.Task
	if got.State != store.TaskAwaitingHuman || got.AwaitingCause != store.AwaitStopped || got.Assignee != "agent:a" {
		t.Fatalf("task after stop = %+v", got)
	}
	if got.LastActivityAt == nil || !got.LastActivityAt.Equal(stopAt) {
		t.Fatalf("stop last_activity_at = %v, want %v", got.LastActivityAt, stopAt)
	}
	if got.DispatchAttempts != before.DispatchAttempts {
		t.Fatalf("dispatch attempts changed: %d -> %d", before.DispatchAttempts, got.DispatchAttempts)
	}
	if len(bus.sent) != 1 {
		t.Fatalf("posted %d messages, want 1", len(bus.sent))
	}
	msg := bus.sent[0]
	if msg.Content != "/stop" || msg.AgentID != "a" || msg.SessionID != "bu:"+f.wf.ID+":"+before.ID {
		t.Fatalf("stop message = %+v", msg)
	}
	if msg.MessageID != fmt.Sprintf("bu:%s:stop:%d", before.ID, before.DispatchAttempts) {
		t.Fatalf("message id = %q", msg.MessageID)
	}
	if n := countEvents(f, "task.awaiting_human"); n != 1 {
		t.Fatalf("task.awaiting_human events = %d", n)
	}
	rows := recs.forObject("task", "wf_1:T1")
	if len(rows) != 1 || rows[0].Action != "stop" || rows[0].Result != "success" || rows[0].Reason != "wrong turn" {
		t.Fatalf("records = %+v", rows)
	}
	if _, err := f.svc.SubmitTask(context.Background(), "u:1", "wf_1:T1", "agent:a", store.OutcomeDone, nil, "", ""); !errors.Is(err, ErrConflict) {
		t.Fatalf("submit after stop = %v, want conflict", err)
	}
	if _, err := f.svc.PutAsset(context.Background(), "u:1", "wf_1:T1", "asset", "text", nil, "", "agent:a"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("asset_put after stop = %v, want forbidden", err)
	}
	if r := awaitingHumanReason(got, &spec.Task{ID: "T1"}, TaskFacts{}); r == nil || r.Code != "stopped" || !strings.Contains(r.Text, "叫停") {
		t.Fatalf("stopped reason = %+v", r)
	}
	if _, err := f.svc.SurfaceTaskStop(context.Background(), "a1", "u:1", "wf_1:T1", "again"); !errors.Is(err, ErrConflict) {
		t.Fatalf("second stop = %v, want conflict", err)
	}
}

func TestUpgradeTarget_Latest(t *testing.T) {
	current := &WorkflowVersion{ID: "v1", Number: 1}
	all := []WorkflowVersion{{ID: "v1", Number: 1}, {ID: "v2", Number: 2}, {ID: "v3", Number: 3}}
	got := upgradeTarget(current, all)
	if got == nil || got.ID != "v3" {
		t.Fatalf("target = %+v, want v3", got)
	}
	if upgradeTarget(&WorkflowVersion{ID: "v3", Number: 3}, all) != nil {
		t.Fatal("upgradeTarget picked a version when none is newer")
	}
	if upgradeTarget(nil, all) != nil {
		t.Fatal("nil current must have no target")
	}
}

func TestApplyStep_ReworkUsesTheTaskOverride(t *testing.T) {
	f := newAckFixture(t)
	zero := 0
	withLimit(f, &zero)
	if _, err := f.st.Assign("wf_1:T1", "agent:a", defaultAckLease); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Ack(context.Background(), "u:1", "wf_1:T1", "agent:a"); err != nil {
		t.Fatal(err)
	}
	cur, _ := f.st.LoadTask("wf_1:T1")
	if err := f.st.UpdateTask(cur.ID, cur.State, cur.Seq, func(c *store.Task) {
		c.State = store.TaskCompleted
		c.Outcome = store.OutcomeRevise
		v := 1
		c.ReworkLimit = &v
	}); err != nil {
		t.Fatal(err)
	}
	step := engine.Step{Transition: "t9", Activate: true, Target: "T1"}
	if err := f.svc.applyStep(context.Background(), "u:1", f.wf, step,
		store.Event{Type: "task.completed", Actor: "agent:a"}); err != nil {
		t.Fatalf("applyStep: %v", err)
	}
	got, _ := f.st.LoadTask("wf_1:T1")
	if got.State != store.TaskReady || len(got.Rounds) != 2 {
		t.Fatalf("override not applied: state=%s rounds=%d", got.State, len(got.Rounds))
	}
}

func TestSeatOfAndReworkCap(t *testing.T) {
	two, zero := 2, 0
	def := &spec.Task{ID: "T1", Grant: "role:worker", ReworkLimit: &two}
	override := &store.Task{Seat: "reviewer", ReworkLimit: &zero}
	if got := seatOf(def, override); got != "reviewer" {
		t.Fatalf("seatOf with override = %q, want reviewer", got)
	}
	if got := seatOf(def, &store.Task{}); got != "worker" {
		t.Fatalf("seatOf from def = %q, want worker", got)
	}
	if got := seatOf(def, nil); got != "worker" {
		t.Fatalf("seatOf nil task = %q, want worker", got)
	}
	if limit, capped := reworkCapOf(def, override); !capped || limit != 0 {
		t.Fatalf("reworkCapOf override = (%d,%v), want (0,true)", limit, capped)
	}
	if limit, capped := reworkCapOf(def, &store.Task{}); !capped || limit != 2 {
		t.Fatalf("reworkCapOf def = (%d,%v), want (2,true)", limit, capped)
	}
	if _, capped := reworkCapOf(&spec.Task{}, &store.Task{}); capped {
		t.Fatal("reworkCapOf uncapped reported a cap")
	}
}
