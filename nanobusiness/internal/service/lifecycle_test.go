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

func TestWorkLease_DefaultAndExpiryMovesToAwaitingHuman(t *testing.T) {
	if defaultWorkLease != 15*time.Minute {
		t.Fatalf("defaultWorkLease = %v, want 15m", defaultWorkLease)
	}
	f := newAckFixture(t)
	if _, err := f.st.Assign("wf_1:T1", "agent:a", f.svc.ackLease()); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Ack(context.Background(), "u:1", "wf_1:T1", "agent:a"); err != nil {
		t.Fatal(err)
	}
	got := stateOf(t, f)
	if got.LeaseUntil == nil || !got.LeaseUntil.Equal(f.now.Add(15*time.Minute)) {
		t.Fatalf("lease = %v, want now+15m", got.LeaseUntil)
	}

	later := f.now.Add(15*time.Minute + time.Second)
	f.svc.Now = func() time.Time { return later }
	f.svc.Store.WithClock(func() time.Time { return later })
	f.svc.releaseExpired(context.Background())

	got = stateOf(t, f)
	if got.State != store.TaskAwaitingHuman || got.AwaitingCause != store.AwaitSilenceTimeout || !got.Stalled {
		t.Fatalf("after silence: %+v", got)
	}
	if got.Assignee != "agent:a" {
		t.Fatalf("assignee changed: %q", got.Assignee)
	}
	if got.AwaitingAt == nil {
		t.Fatal("awaiting_at is nil")
	}
	elapsed := got.AwaitingAt.Sub(f.now)
	if elapsed < 10*time.Minute || elapsed > 16*time.Minute {
		t.Fatalf("time from ack to handoff = %v, want within [10m,16m]", elapsed)
	}
}

func TestSilenceTransitionKeepsLastActivity(t *testing.T) {
	f := newAckFixture(t)
	t0 := f.now.Add(-time.Hour)
	t1 := f.now
	task, _ := f.port.LoadTask("wf_1:T1")
	past := t1.Add(-time.Minute)
	if err := f.port.CASUpdateTask(task.ID, task.State, task.Seq, func(cur *store.Task) {
		cur.State = store.TaskInProgress
		cur.Assignee = "agent:a"
		cur.LeaseUntil = &past
		cur.LastActivityAt = &t0
		cur.UpdatedAt = t1
	}); err != nil {
		t.Fatal(err)
	}
	f.svc.Now = func() time.Time { return t1 }
	f.svc.Store.WithClock(func() time.Time { return t1 })
	f.svc.releaseExpired(context.Background())

	got := stateOf(t, f)
	if got.State != store.TaskAwaitingHuman || got.AwaitingCause != store.AwaitSilenceTimeout || !got.Stalled {
		t.Fatalf("after silence: %+v", got)
	}
	if got.LastActivityAt == nil || !got.LastActivityAt.Equal(t0) {
		t.Fatalf("last_activity_at = %v, want %v (stall must not move it)", got.LastActivityAt, t0)
	}
	if n := countEvents(f, "task.stalled"); n != 1 {
		t.Fatalf("task.stalled events = %d, want 1", n)
	}
	if n := countEvents(f, "task.awaiting_human"); n != 1 {
		t.Fatalf("task.awaiting_human events = %d, want 1", n)
	}
	for _, ev := range f.st.Events("wf_1") {
		if ev.Type == "task.awaiting_human" && ev.Cause != store.AwaitSilenceTimeout {
			t.Fatalf("awaiting_human cause = %q", ev.Cause)
		}
	}
	// The reason the panel shows is still the stalled sentence (AC-35).
	wfSpec := spec.Workflow{ID: "flow", Tasks: []spec.Task{{ID: "T1", Grant: "role:worker"}}}
	reason := ReasonFor(got, &wfSpec.Tasks[0], wfSpec, TaskFacts{}, t1)
	if reason == nil || reason.Code != "stalled" {
		t.Fatalf("reason = %+v, want stalled", reason)
	}
	if !strings.Contains(reason.Text, "已停摆") || !strings.Contains(reason.Text, "续派") {
		t.Fatalf("reason text = %q", reason.Text)
	}
}

func TestRedispatch_ClearsStalledAndResends(t *testing.T) {
	f := newRedispatchFixture(t)
	bus := &fakeBus{}
	f.svc.Bus = bus
	awaitingHuman(t, f, 1)
	task, _ := f.port.LoadTask("wf_1:T1")
	if err := f.port.CASUpdateTask(task.ID, task.State, task.Seq, func(cur *store.Task) {
		cur.Stalled = true
		cur.AwaitingCause = store.AwaitSilenceTimeout
		cur.AwaitingBy = "engine"
	}); err != nil {
		t.Fatal(err)
	}

	res, err := f.svc.Redispatch(context.Background(), "u:1", "wf_1:T1", "u:person")
	if err != nil {
		t.Fatalf("redispatch: %v", err)
	}
	if len(bus.sent) != 1 {
		t.Fatalf("posted %d messages", len(bus.sent))
	}
	if res.Task.State != store.TaskAssigned || res.Task.Stalled || res.Task.AwaitingCause != "" {
		t.Fatalf("after redispatch: %+v", res.Task)
	}
	if res.Task.DispatchAttempts != 2 {
		t.Fatalf("attempts = %d, want 2", res.Task.DispatchAttempts)
	}
	if res.Task.DispatchID != bus.sent[0].MessageID {
		t.Fatalf("dispatch_id = %q, want %q", res.Task.DispatchID, bus.sent[0].MessageID)
	}
	if res.Task.LastActivityAt == nil || !res.Task.LastActivityAt.Equal(f.now) {
		t.Fatalf("last_activity_at = %v, want %v", res.Task.LastActivityAt, f.now)
	}
	bu := bus.sent[0].Metadata["bu"].(map[string]any)
	if bu["dispatch_id"] != bus.sent[0].MessageID {
		t.Fatalf("metadata dispatch_id = %v", bu["dispatch_id"])
	}
}

func TestResumeStalled_FromAwaitingHumanReturnsToInProgress(t *testing.T) {
	f := newRedispatchFixture(t)
	bus := &fakeBus{}
	f.svc.Bus = bus
	awaitingHuman(t, f, 1)
	task, _ := f.port.LoadTask("wf_1:T1")
	if err := f.port.CASUpdateTask(task.ID, task.State, task.Seq, func(cur *store.Task) {
		cur.Stalled = true
		cur.AwaitingCause = store.AwaitSilenceTimeout
		cur.AwaitingBy = "engine"
	}); err != nil {
		t.Fatal(err)
	}

	res, err := f.svc.ResumeStalled(context.Background(), "u:1", "wf_1:T1", "u:person")
	if err != nil {
		t.Fatalf("resume: %v", err)
	}
	if res.Task.State != store.TaskInProgress || res.Task.Stalled || res.Task.AwaitingCause != "" {
		t.Fatalf("after resume: %+v", res.Task)
	}
	if res.Task.LeaseUntil == nil || res.Task.LeaseUntil.Sub(f.now) != defaultWorkLease {
		t.Fatalf("lease = %v", res.Task.LeaseUntil)
	}
	if res.Task.DispatchAttempts != 2 || res.Task.Assignee != "agent:a" {
		t.Fatalf("attempts=%d assignee=%q", res.Task.DispatchAttempts, res.Task.Assignee)
	}
	if len(bus.sent) != 1 {
		t.Fatalf("posted %d messages", len(bus.sent))
	}
	if res.Task.DispatchID != bus.sent[0].MessageID {
		t.Fatalf("dispatch_id = %q, want %q", res.Task.DispatchID, bus.sent[0].MessageID)
	}
	if res.Task.LastActivityAt == nil || !res.Task.LastActivityAt.Equal(f.now) {
		t.Fatalf("last_activity_at = %v, want %v", res.Task.LastActivityAt, f.now)
	}
}

func TestAck_ReAckAckTimeout(t *testing.T) {
	f := newAckFixture(t)
	task, _ := f.port.LoadTask("wf_1:T1")
	if err := f.port.CASUpdateTask(task.ID, task.State, task.Seq, func(cur *store.Task) {
		cur.State = store.TaskAwaitingHuman
		cur.AwaitingCause = store.AwaitAckTimeout
		cur.Assignee = "agent:a"
		cur.DispatchAttempts = 1
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Ack(context.Background(), "u:1", "wf_1:T1", "agent:a"); err != nil {
		t.Fatalf("re-ack: %v", err)
	}
	got := stateOf(t, f)
	if got.State != store.TaskInProgress || got.AwaitingCause != "" || got.Stalled {
		t.Fatalf("after re-ack: %+v", got)
	}
	if got.LeaseUntil == nil || got.LeaseUntil.Sub(f.now) != defaultWorkLease {
		t.Fatalf("lease = %v, want now+%v", got.LeaseUntil, defaultWorkLease)
	}
	if got.LastActivityAt == nil || !got.LastActivityAt.Equal(f.now) {
		t.Fatalf("last_activity_at = %v", got.LastActivityAt)
	}
	if n := countEvents(f, "task.acked"); n != 1 {
		t.Fatalf("task.acked events = %d, want 1", n)
	}
}

func TestAck_NonAckTimeoutCausesRejected(t *testing.T) {
	for _, cause := range []string{store.AwaitReworkLimit, store.AwaitSilenceTimeout, store.AwaitStopped, store.AwaitTurnFailed} {
		f := newAckFixture(t)
		task, _ := f.port.LoadTask("wf_1:T1")
		if err := f.port.CASUpdateTask(task.ID, task.State, task.Seq, func(cur *store.Task) {
			cur.State = store.TaskAwaitingHuman
			cur.AwaitingCause = cause
			cur.Assignee = "agent:a"
			cur.Stalled = cause == store.AwaitSilenceTimeout
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := f.svc.Ack(context.Background(), "u:1", "wf_1:T1", "agent:a"); !errors.Is(err, ErrConflict) {
			t.Fatalf("%s: ack = %v, want conflict", cause, err)
		}
		if _, err := f.svc.SubmitTask(context.Background(), "u:1", "wf_1:T1", "agent:a", store.OutcomeDone, nil, "", ""); !errors.Is(err, ErrConflict) {
			t.Fatalf("%s: submit = %v, want conflict", cause, err)
		}
	}
}

func TestAck_NonOriginalAssigneeRejected(t *testing.T) {
	f := newAckFixture(t)
	task, _ := f.port.LoadTask("wf_1:T1")
	if err := f.port.CASUpdateTask(task.ID, task.State, task.Seq, func(cur *store.Task) {
		cur.State = store.TaskAwaitingHuman
		cur.AwaitingCause = store.AwaitAckTimeout
		cur.Assignee = "agent:a"
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Ack(context.Background(), "u:1", "wf_1:T1", "agent:b"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("another agent re-acked = %v, want forbidden", err)
	}
	if _, err := f.svc.SubmitTask(context.Background(), "u:1", "wf_1:T1", "agent:b", store.OutcomeDone, nil, "", ""); err == nil {
		t.Fatal("another agent submitted an ack-timeout task")
	}
	got := stateOf(t, f)
	if got.State != store.TaskAwaitingHuman || got.Assignee != "agent:a" {
		t.Fatalf("rejected re-ack changed the task: %+v", got)
	}
}

func TestReAck_AfterRedispatchRejected(t *testing.T) {
	f := newRedispatchFixture(t)
	bus := &fakeBus{}
	f.svc.Bus = bus
	awaitingHuman(t, f, 1)
	task, _ := f.port.LoadTask("wf_1:T1")
	if err := f.port.CASUpdateTask(task.ID, task.State, task.Seq, func(cur *store.Task) {
		cur.AwaitingCause = store.AwaitAckTimeout
	}); err != nil {
		t.Fatal(err)
	}
	f.svc.seams.Agents = func(context.Context, string, string, string) ([]string, error) {
		return []string{"a", "b"}, nil
	}
	if _, err := f.svc.Redispatch(context.Background(), "u:1", "wf_1:T1", "u:person"); err != nil {
		t.Fatalf("redispatch: %v", err)
	}
	got := stateOf(t, f)
	if got.Assignee != "agent:b" {
		t.Fatalf("redispatch assignee = %q, want agent:b", got.Assignee)
	}
	if _, err := f.svc.Ack(context.Background(), "u:1", "wf_1:T1", "agent:a"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("old assignee ack after redispatch = %v, want forbidden", err)
	}
	if _, err := f.svc.SubmitTask(context.Background(), "u:1", "wf_1:T1", "agent:a", store.OutcomeDone, nil, "", ""); err == nil {
		t.Fatal("old assignee submitted after redispatch")
	}
	after := stateOf(t, f)
	if after.State != store.TaskAssigned || after.Assignee != "agent:b" {
		t.Fatalf("task changed after rejected old assignee: %+v", after)
	}
}

func TestReAck_ThenCanWriteAndSubmit(t *testing.T) {
	f := newAckFixture(t)
	task, _ := f.port.LoadTask("wf_1:T1")
	if err := f.port.CASUpdateTask(task.ID, task.State, task.Seq, func(cur *store.Task) {
		cur.State = store.TaskAwaitingHuman
		cur.AwaitingCause = store.AwaitAckTimeout
		cur.Assignee = "agent:a"
		cur.DispatchAttempts = 1
	}); err != nil {
		t.Fatal(err)
	}
	before, _ := f.st.LoadTask("wf_1:T1")
	if err := f.svc.canWrite(context.Background(), "u:1", f.wf, before, "agent:a"); err == nil {
		t.Fatal("awaiting_human was writable before the re-ack")
	}
	if _, err := f.svc.Ack(context.Background(), "u:1", "wf_1:T1", "agent:a"); err != nil {
		t.Fatalf("re-ack: %v", err)
	}
	after, _ := f.st.LoadTask("wf_1:T1")
	if err := f.svc.canWrite(context.Background(), "u:1", f.wf, after, "agent:a"); err != nil {
		t.Fatalf("canWrite after re-ack = %v", err)
	}
	res, err := f.svc.SubmitTask(context.Background(), "u:1", "wf_1:T1", "agent:a", store.OutcomeDone, nil, "", "")
	if err != nil {
		t.Fatalf("submit after re-ack: %v", err)
	}
	if res.Task.State != store.TaskCompleted || res.Task.Outcome != store.OutcomeDone {
		t.Fatalf("after submit: %+v", res.Task)
	}
}

func TestRowFor_StalledCurrentTask(t *testing.T) {
	now := time.Date(2026, 12, 19, 8, 0, 0, 0, time.UTC)
	t0 := now.Add(-time.Hour)
	t1 := now.Add(-time.Minute)
	port := store.NewMemPort()
	st := store.New(port).WithClock(func() time.Time { return now })
	wf := &store.Workflow{
		ID: "wf_1", OrgID: "u:1", BUID: "bu", WorkflowID: "flow",
		VersionID: "v1", State: "running", StartedAt: now,
	}
	if err := st.CreateWorkflow(wf); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateTask(&store.Task{
		ID: "wf_1:T1", WorkflowID: "wf_1", Key: "T1",
		State: store.TaskAwaitingHuman, AwaitingCause: store.AwaitSilenceTimeout,
		Stalled: true, Assignee: "agent:a", DispatchAttempts: 1,
		LastActivityAt: &t0, UpdatedAt: t1,
	}); err != nil {
		t.Fatal(err)
	}
	svc := (&Service{Now: func() time.Time { return now }}).WithPort(port)
	svc.seams = &seams{
		Spec: func(context.Context, *store.Workflow) (spec.Workflow, error) {
			return spec.Workflow{ID: "flow", Tasks: []spec.Task{{ID: "T1", Grant: "role:worker"}}}, nil
		},
	}
	row := svc.rowFor(context.Background(), *wf, "BU", "Flow")
	if !row.TaskStalled {
		t.Fatalf("task_stalled = false, want true for a stalled task")
	}
	if row.LastActivityAt == nil || !row.LastActivityAt.Equal(t0) {
		t.Fatalf("last_activity_at = %v, want %v (not the stall moment %v)", row.LastActivityAt, t0, t1)
	}
	if row.Code != "stalled" {
		t.Fatalf("code = %q, want stalled", row.Code)
	}

	live := &store.Workflow{
		ID: "wf_2", OrgID: "u:1", BUID: "bu", WorkflowID: "flow",
		VersionID: "v1", State: "running", StartedAt: now,
	}
	if err := st.CreateWorkflow(live); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateTask(&store.Task{
		ID: "wf_2:T1", WorkflowID: "wf_2", Key: "T1",
		State: store.TaskInProgress, Assignee: "agent:a", LastActivityAt: &t0, UpdatedAt: t1,
	}); err != nil {
		t.Fatal(err)
	}
	row = svc.rowFor(context.Background(), *live, "BU", "Flow")
	if row.TaskStalled {
		t.Fatalf("task_stalled = true for a live task")
	}
}

func TestTasks_CarriesStalledAndLastActivity(t *testing.T) {
	now := time.Date(2026, 12, 19, 8, 0, 0, 0, time.UTC)
	t0 := now.Add(-time.Hour)
	t1 := now.Add(-time.Minute)
	wf := &store.Workflow{ID: "wf_1", BUID: "bu", WorkflowID: "flow"}
	task := &store.Task{
		ID: "wf_1:T1", WorkflowID: "wf_1", Key: "T1",
		State: store.TaskAwaitingHuman, Stalled: true,
		LastActivityAt: &t0, UpdatedAt: t1,
	}
	row := newTaskRow(task, wf, "BU", "Flow")
	if !row.Stalled {
		t.Fatal("TaskRow.stalled = false")
	}
	if row.LastActivityAt == nil || !row.LastActivityAt.Equal(t0) {
		t.Fatalf("TaskRow.last_activity_at = %v, want %v", row.LastActivityAt, t0)
	}
	if !row.UpdatedAt.Equal(t1) {
		t.Fatalf("TaskRow.updated_at = %v, want %v", row.UpdatedAt, t1)
	}
}
