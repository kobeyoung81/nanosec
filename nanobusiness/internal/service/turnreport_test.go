package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
)

type turnFixture struct {
	*ackFixture
	bus *fakeBus
	now time.Time
}

func newTurnFixture(t *testing.T) *turnFixture {
	t.Helper()
	f := newAckFixture(t)
	f.svc.WorkLease = 15 * time.Minute
	bus := &fakeBus{}
	f.svc.Bus = bus
	f.svc.Now = func() time.Time { return f.now }
	f.svc.Store.WithClock(func() time.Time { return f.now })
	f.svc.maybeDispatch(context.Background(), f.wf, "T1")
	return &turnFixture{ackFixture: f, bus: bus, now: f.now}
}

func (tf *turnFixture) setNow(at time.Time) {
	tf.now = at
	tf.svc.Now = func() time.Time { return at }
	tf.svc.Store.WithClock(func() time.Time { return at })
}

func (tf *turnFixture) task(t *testing.T) *store.Task {
	t.Helper()
	got, ok := tf.st.LoadTask("wf_1:T1")
	if !ok {
		t.Fatal("task disappeared")
	}
	return got
}

func (tf *turnFixture) ack(t *testing.T) {
	t.Helper()
	if _, err := tf.svc.Ack(context.Background(), "u:1", "wf_1:T1", "agent:a"); err != nil {
		t.Fatalf("ack: %v", err)
	}
}

func (tf *turnFixture) report(t *testing.T, event, turnID, category string) (TurnReportResult, error) {
	t.Helper()
	task := tf.task(t)
	rep := TurnReport{
		OrgID: "u:1", WorkflowID: "wf_1", TaskID: "wf_1:T1",
		AgentID: "a", DispatchID: task.DispatchID, TurnID: turnID,
		Event: event, At: tf.now,
	}
	if event == TurnEventFailed {
		rep.Failure = &TurnFailure{Category: category, Detail: "test failure"}
	}
	return tf.svc.ReportTurn(context.Background(), rep)
}

func (tf *turnFixture) mustReport(t *testing.T, event, turnID, category string) TurnReportResult {
	t.Helper()
	res, err := tf.report(t, event, turnID, category)
	if err != nil {
		t.Fatalf("report %s: %v", event, err)
	}
	return res
}

func countEventsOfType(f *ackFixture, kind string) int {
	n := 0
	for _, ev := range f.st.Events("wf_1") {
		if ev.Type == kind {
			n++
		}
	}
	return n
}

func TestBuildTaskMessage_IncludesReportFields(t *testing.T) {
	f := newAckFixture(t)
	f.svc.WorkLease = 15 * time.Minute
	def := &spec.Task{ID: "T1", Title: "编码实现"}
	msg := f.svc.buildTaskMessage(f.wf, &store.Task{ID: "wf_1:T1", Key: "T1"}, def, "brief", 1, f.now)
	bu, ok := msg.Metadata["bu"].(map[string]any)
	if !ok {
		t.Fatalf("metadata.bu = %T", msg.Metadata["bu"])
	}
	if bu["report_url"] != "http://nanobusiness:8080" {
		t.Fatalf("report_url = %v", bu["report_url"])
	}
	if bu["dispatch_id"] != msg.MessageID {
		t.Fatalf("dispatch_id = %v, want %q", bu["dispatch_id"], msg.MessageID)
	}
	if bu["heartbeat_seconds"] != 300 {
		t.Fatalf("heartbeat_seconds = %v, want 300", bu["heartbeat_seconds"])
	}

	f.svc.WorkLease = 2 * time.Minute
	msg = f.svc.buildTaskMessage(f.wf, &store.Task{ID: "wf_1:T1", Key: "T1"}, def, "brief", 2, f.now)
	bu = msg.Metadata["bu"].(map[string]any)
	if bu["heartbeat_seconds"] != 40 {
		t.Fatalf("heartbeat_seconds with 2m window = %v, want 40", bu["heartbeat_seconds"])
	}

	resume := f.svc.buildResumeMessage(f.wf, &store.Task{ID: "wf_1:T1", Key: "T1"}, def, "continue", 3, f.now)
	rbu := resume.Metadata["bu"].(map[string]any)
	if rbu["dispatch_id"] != resume.MessageID || rbu["heartbeat_seconds"] != 40 || rbu["resumed"] != true {
		t.Fatalf("resume metadata.bu = %v", rbu)
	}
}

func TestDispatch_WritesDispatchIDAndLastActivity(t *testing.T) {
	f := newTurnFixture(t)
	task := f.task(t)
	if len(f.bus.sent) != 1 {
		t.Fatalf("posted %d messages", len(f.bus.sent))
	}
	if task.DispatchID != f.bus.sent[0].MessageID {
		t.Fatalf("dispatch_id = %q, want %q", task.DispatchID, f.bus.sent[0].MessageID)
	}
	if task.LastActivityAt == nil || !task.LastActivityAt.Equal(f.now) {
		t.Fatalf("last_activity_at = %v, want %v", task.LastActivityAt, f.now)
	}
}

func TestTurnReport_StartedOnAssignedAdvancesLastActivity(t *testing.T) {
	tf := newTurnFixture(t)
	beforeAckLease := *tf.task(t).LeaseUntil
	startedAt := tf.now
	t1 := tf.now.Add(2 * time.Minute)
	tf.setNow(t1)

	res := tf.mustReport(t, TurnEventStarted, "turn-1", "")
	if !res.Applied {
		t.Fatalf("started not applied: %+v", res)
	}
	got := tf.task(t)
	if got.State != store.TaskAssigned {
		t.Fatalf("state = %q, want assigned", got.State)
	}
	if got.LastTurnID != "turn-1" {
		t.Fatalf("last_turn_id = %q", got.LastTurnID)
	}
	if got.LastActivityAt == nil || !got.LastActivityAt.Equal(t1) || got.LastActivityAt.Equal(startedAt) {
		t.Fatalf("last_activity_at = %v, want %v", got.LastActivityAt, t1)
	}
	if got.LeaseUntil == nil || !got.LeaseUntil.Equal(beforeAckLease) {
		t.Fatalf("started moved the receipt lease: %v -> %v", beforeAckLease, got.LeaseUntil)
	}
}

func TestTurnReport_EndedUpdatesLastActivityAndStaysInProgress(t *testing.T) {
	tf := newTurnFixture(t)
	tf.ack(t)
	endedAt := tf.now.Add(3 * time.Minute)
	tf.setNow(endedAt)

	res := tf.mustReport(t, TurnEventEnded, "turn-1", "")
	if !res.Applied {
		t.Fatalf("ended not applied: %+v", res)
	}
	got := tf.task(t)
	if got.State != store.TaskInProgress {
		t.Fatalf("state = %q, want in_progress", got.State)
	}
	if got.LastActivityAt == nil || !got.LastActivityAt.Equal(endedAt) {
		t.Fatalf("last_activity_at = %v, want %v", got.LastActivityAt, endedAt)
	}
	if got.LeaseUntil == nil || !got.LeaseUntil.Equal(endedAt.Add(15*time.Minute)) {
		t.Fatalf("lease = %v, want ended+15m", got.LeaseUntil)
	}
}

func TestTurnReport_EndedStartsSilenceFromEnd(t *testing.T) {
	tf := newTurnFixture(t)
	tf.ack(t)
	endedAt := tf.now.Add(time.Minute)
	tf.setNow(endedAt)
	tf.mustReport(t, TurnEventEnded, "turn-1", "")

	later := endedAt.Add(15*time.Minute + time.Second)
	tf.setNow(later)
	tf.svc.releaseExpired(context.Background())
	got := tf.task(t)
	if got.State != store.TaskAwaitingHuman || got.AwaitingCause != store.AwaitSilenceTimeout || !got.Stalled {
		t.Fatalf("after silence: %+v", got)
	}
	if got.LastActivityAt == nil || !got.LastActivityAt.Equal(endedAt) {
		t.Fatalf("last_activity_at = %v, want the ended time %v", got.LastActivityAt, endedAt)
	}
}

func TestTurnReport_HeartbeatRenewsLease(t *testing.T) {
	tf := newTurnFixture(t)
	tf.ack(t)
	for i := 1; i <= 5; i++ {
		at := tf.now.Add(time.Duration(i) * 5 * time.Minute)
		tf.setNow(at)
		res := tf.mustReport(t, TurnEventHeartbeat, "turn-1", "")
		if !res.Applied {
			t.Fatalf("heartbeat %d not applied: %+v", i, res)
		}
		got := tf.task(t)
		if got.State != store.TaskInProgress {
			t.Fatalf("heartbeat %d state = %q", i, got.State)
		}
		if got.LeaseUntil == nil || !got.LeaseUntil.Equal(at.Add(15*time.Minute)) {
			t.Fatalf("heartbeat %d lease = %v, want %v", i, got.LeaseUntil, at.Add(15*time.Minute))
		}
		if got.LastActivityAt == nil || !got.LastActivityAt.Equal(at) {
			t.Fatalf("heartbeat %d last_activity_at = %v, want %v", i, got.LastActivityAt, at)
		}
	}
	// 25m in, no sweep may have moved it: the heartbeat kept the lease alive.
	tf.svc.releaseExpired(context.Background())
	if got := tf.task(t); got.State != store.TaskInProgress {
		t.Fatalf("task left in_progress: %+v", got)
	}
}

func TestTurnReport_HeartbeatRequiresInProgress(t *testing.T) {
	tf := newTurnFixture(t)
	res, err := tf.report(t, TurnEventHeartbeat, "turn-1", "")
	if err != nil {
		t.Fatal(err)
	}
	if res.Applied {
		t.Fatal("heartbeat on an assigned task must not apply")
	}
}

func TestTurnReport_FailedMovesToAwaitingHuman(t *testing.T) {
	tf := newTurnFixture(t)
	tf.ack(t)
	activityAt := tf.task(t).LastActivityAt
	failedAt := tf.now.Add(4 * time.Minute)
	tf.setNow(failedAt)

	res := tf.mustReport(t, TurnEventFailed, "turn-1", "request_timeout")
	if !res.Applied {
		t.Fatalf("failed not applied: %+v", res)
	}
	got := tf.task(t)
	if got.State != store.TaskAwaitingHuman || got.AwaitingCause != store.AwaitTurnFailed {
		t.Fatalf("after failed: %+v", got)
	}
	if got.TurnFailureCategory != "request_timeout" {
		t.Fatalf("turn_failure_category = %q", got.TurnFailureCategory)
	}
	if got.Stalled || got.LeaseUntil != nil || got.Assignee != "agent:a" {
		t.Fatalf("failed fields: stalled=%v lease=%v assignee=%q", got.Stalled, got.LeaseUntil, got.Assignee)
	}
	if got.LastActivityAt == nil || !got.LastActivityAt.Equal(*activityAt) {
		t.Fatalf("failed moved last_activity_at: %v -> %v", activityAt, got.LastActivityAt)
	}
	if got.AwaitingBy != "engine" || got.AwaitingAt == nil || !got.AwaitingAt.Equal(failedAt) {
		t.Fatalf("awaiting metadata: by=%q at=%v", got.AwaitingBy, got.AwaitingAt)
	}
	if n := countEventsOfType(tf.ackFixture, "task.awaiting_human"); n != 1 {
		t.Fatalf("task.awaiting_human events = %d, want 1", n)
	}
	for _, ev := range tf.st.Events("wf_1") {
		if ev.Type == "task.awaiting_human" && ev.Cause != store.AwaitTurnFailed {
			t.Fatalf("awaiting_human cause = %q", ev.Cause)
		}
	}

	wfSpec := spec.Workflow{ID: "flow", Tasks: []spec.Task{{ID: "T1", Grant: "role:worker", Preset: "execute"}}}
	reason := ReasonFor(got, &wfSpec.Tasks[0], wfSpec, TaskFacts{}, failedAt)
	if reason == nil || reason.Code != "turn_failed" {
		t.Fatalf("reason = %+v, want turn_failed", reason)
	}
	if !strings.Contains(reason.Text, "上次回合失败") || !strings.Contains(reason.Text, "超时") {
		t.Fatalf("reason text = %q", reason.Text)
	}
	if reason.Params["category"] != "request_timeout" {
		t.Fatalf("reason params = %v", reason.Params)
	}
	if got := ReasonAction("turn_failed"); got != "重新派发" {
		t.Fatalf("ReasonAction(turn_failed) = %q", got)
	}
}

func TestTurnReport_FailedOnAssignedMovesToAwaitingHuman(t *testing.T) {
	tf := newTurnFixture(t)
	res := tf.mustReport(t, TurnEventFailed, "turn-1", "provider_unavailable")
	if !res.Applied {
		t.Fatalf("failed on assigned not applied: %+v", res)
	}
	got := tf.task(t)
	if got.State != store.TaskAwaitingHuman || got.AwaitingCause != store.AwaitTurnFailed {
		t.Fatalf("after failed: %+v", got)
	}
}

func TestTurnReport_LateFailureAfterCompletedIgnored(t *testing.T) {
	tf := newTurnFixture(t)
	tf.ack(t)
	if _, err := tf.svc.SubmitTask(context.Background(), "u:1", "wf_1:T1", "agent:a", store.OutcomeDone, nil, "", ""); err != nil {
		t.Fatalf("submit: %v", err)
	}
	res, err := tf.report(t, TurnEventFailed, "turn-1", "request_timeout")
	if err != nil {
		t.Fatal(err)
	}
	if res.Applied {
		t.Fatalf("late failure applied: %+v", res)
	}
	got := tf.task(t)
	if got.State != store.TaskCompleted || got.Outcome != store.OutcomeDone {
		t.Fatalf("completed task changed: %+v", got)
	}
}

func TestTurnReport_OldDispatchFailureIgnoredAfterReassign(t *testing.T) {
	tf := newTurnFixture(t)
	oldDispatch := tf.task(t).DispatchID
	task := tf.task(t)
	if err := tf.port.CASUpdateTask(task.ID, task.State, task.Seq, func(cur *store.Task) {
		cur.DispatchID = "bu:wf_1:T1:1:a2"
	}); err != nil {
		t.Fatal(err)
	}
	rep := TurnReport{
		OrgID: "u:1", WorkflowID: "wf_1", TaskID: "wf_1:T1", AgentID: "a",
		DispatchID: oldDispatch, TurnID: "turn-old", Event: TurnEventFailed, At: tf.now,
		Failure: &TurnFailure{Category: "request_timeout"},
	}
	res, err := tf.svc.ReportTurn(context.Background(), rep)
	if err != nil {
		t.Fatal(err)
	}
	if res.Applied {
		t.Fatalf("old dispatch failure applied: %+v", res)
	}
	got := tf.task(t)
	if got.State != store.TaskAssigned || got.Assignee != "agent:a" || got.AwaitingCause != "" {
		t.Fatalf("task changed by old dispatch: %+v", got)
	}
}

func TestTurnReport_DuplicateFailureIsIdempotent(t *testing.T) {
	tf := newTurnFixture(t)
	tf.ack(t)
	tf.mustReport(t, TurnEventFailed, "turn-1", "request_timeout")
	beforeEvents := len(tf.st.Events("wf_1"))
	before := tf.task(t)

	res, err := tf.report(t, TurnEventFailed, "turn-1", "request_timeout")
	if err != nil {
		t.Fatal(err)
	}
	if res.Applied {
		t.Fatalf("duplicate failure applied: %+v", res)
	}
	after := tf.task(t)
	if after.State != before.State || after.AwaitingCause != before.AwaitingCause || after.TurnFailureCategory != before.TurnFailureCategory {
		t.Fatalf("duplicate changed the task: %+v -> %+v", before, after)
	}
	if got := len(tf.st.Events("wf_1")); got != beforeEvents {
		t.Fatalf("duplicate added events: %d -> %d", beforeEvents, got)
	}
}

func TestTurnReport_ReplayedStartedIsDuplicate(t *testing.T) {
	tf := newTurnFixture(t)
	tf.mustReport(t, TurnEventStarted, "turn-1", "")
	first := tf.task(t)
	tf.setNow(tf.now.Add(time.Minute))
	res := tf.mustReport(t, TurnEventStarted, "turn-1", "")
	if res.Applied || res.Reason != "duplicate" {
		t.Fatalf("replayed started = %+v, want duplicate", res)
	}
	again := tf.task(t)
	if again.LastActivityAt == nil || !again.LastActivityAt.Equal(*first.LastActivityAt) {
		t.Fatalf("duplicate started moved last_activity_at")
	}
	if n := countEventsOfType(tf.ackFixture, "task.turn_started"); n != 1 {
		t.Fatalf("task.turn_started events = %d, want 1", n)
	}
}

func TestTurnReport_Validation(t *testing.T) {
	svc := (&Service{}).WithPort(store.NewMemPort())
	_, err := svc.ReportTurn(context.Background(), TurnReport{Event: TurnEventStarted})
	if !errors.Is(err, ErrBadBody) {
		t.Fatalf("missing fields = %v, want ErrBadBody", err)
	}
	base := TurnReport{
		OrgID: "u:1", WorkflowID: "wf", TaskID: "wf:T1", AgentID: "a",
		DispatchID: "d1", TurnID: "t1", Event: "bogus",
	}
	if _, err := svc.ReportTurn(context.Background(), base); !errors.Is(err, ErrBadBody) {
		t.Fatalf("unknown event = %v, want ErrBadBody", err)
	}
	base.Event = TurnEventFailed
	if _, err := svc.ReportTurn(context.Background(), base); !errors.Is(err, ErrBadBody) {
		t.Fatalf("failed without category = %v, want ErrBadBody", err)
	}
}

// conflictOncePort makes the first compare-and-set conflict after another writer
// legitimately moved the row, the way a concurrent Touch/Ack does.
type conflictOncePort struct {
	store.Port
	taskID    string
	conflicts int
}

func (p *conflictOncePort) CASUpdateTask(id, expectState string, expectSeq int64, mutate func(*store.Task)) error {
	if id == p.taskID && p.conflicts > 0 {
		p.conflicts--
		t, ok := p.Port.LoadTask(id)
		if ok {
			_ = p.Port.CASUpdateTask(id, t.State, t.Seq, func(cur *store.Task) {
				cur.UpdatedAt = cur.UpdatedAt.Add(time.Second)
			})
		}
		return store.ErrConflict
	}
	return p.Port.CASUpdateTask(id, expectState, expectSeq, mutate)
}

// A ledger append before the CAS cannot lose the effect when the CAS conflicts:
// the report retries on the fresh row instead of returning conflict forever
// behind the already-claimed dedupe event.
func TestTurnReport_RetriesAfterCASConflict(t *testing.T) {
	now := time.Date(2026, 12, 19, 8, 0, 0, 0, time.UTC)
	port := store.NewMemPort()
	wrapped := &conflictOncePort{Port: port, taskID: "wf_1:T1", conflicts: 1}
	st := store.New(wrapped).WithClock(func() time.Time { return now })
	if err := st.CreateWorkflow(&store.Workflow{ID: "wf_1", OrgID: "u:1", BUID: "bu", WorkflowID: "flow", State: "running", StartedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateTask(&store.Task{
		ID: "wf_1:T1", WorkflowID: "wf_1", OrgID: "u:1", BUID: "bu", Key: "T1",
		State: store.TaskInProgress, Assignee: "agent:a", DispatchID: "dispatch-1", UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	svc := (&Service{Now: func() time.Time { return now }}).WithPort(wrapped)
	svc.WorkLease = 15 * time.Minute
	rep := TurnReport{
		OrgID: "u:1", WorkflowID: "wf_1", TaskID: "wf_1:T1", AgentID: "a",
		DispatchID: "dispatch-1", TurnID: "turn-1", Event: TurnEventEnded, At: now,
	}
	res, err := svc.ReportTurn(context.Background(), rep)
	if err != nil {
		t.Fatalf("report: %v", err)
	}
	if !res.Applied {
		t.Fatalf("report after one conflict = %+v, want applied", res)
	}
	got, _ := st.LoadTask("wf_1:T1")
	if got.LastActivityAt == nil || !got.LastActivityAt.Equal(now) {
		t.Fatalf("last_activity_at = %v, want %v", got.LastActivityAt, now)
	}
	if got.LeaseUntil == nil || !got.LeaseUntil.Equal(now.Add(15*time.Minute)) {
		t.Fatalf("lease = %v, want now+15m", got.LeaseUntil)
	}
	if wrapped.conflicts != 0 {
		t.Fatalf("conflict was not injected: %d left", wrapped.conflicts)
	}
}
