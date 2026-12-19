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

// stalledInProgress moves the fixture's task to the state the resume button
// acts on: acknowledged, lease expired and marked stalled.
func stalledInProgress(t *testing.T, f *ackFixture, attempts int) {
	t.Helper()
	task, ok := f.port.LoadTask("wf_1:T1")
	if !ok {
		t.Fatal("task disappeared")
	}
	past := f.now.Add(-time.Hour)
	if err := f.port.CASUpdateTask(task.ID, task.State, task.Seq, func(cur *store.Task) {
		cur.State = store.TaskInProgress
		cur.Assignee = "agent:a"
		cur.Stalled = true
		cur.DispatchAttempts = attempts
		cur.LeaseUntil = &past
	}); err != nil {
		t.Fatal(err)
	}
}

func newResumeFixture(t *testing.T) *ackFixture {
	t.Helper()
	f := newRedispatchFixture(t)
	stalledInProgress(t, f, 1)
	return f
}

func TestResumeStalled_SendsContinueNoteToSameSession(t *testing.T) {
	f := newResumeFixture(t)
	bus := &fakeBus{}
	f.svc.Bus = bus

	res, err := f.svc.ResumeStalled(context.Background(), "u:1", "wf_1:T1", "u:person")
	if err != nil {
		t.Fatalf("resume: %v", err)
	}
	if res.Task.State != store.TaskInProgress || res.Task.Stalled {
		t.Fatalf("after resume: state=%q stalled=%v", res.Task.State, res.Task.Stalled)
	}
	if res.Task.Assignee != "agent:a" {
		t.Fatalf("assignee = %q, want agent:a", res.Task.Assignee)
	}
	if res.Task.DispatchAttempts != 2 {
		t.Fatalf("dispatch attempts = %d, want 2", res.Task.DispatchAttempts)
	}
	if res.Task.LeaseUntil == nil || res.Task.LeaseUntil.Sub(f.now) != defaultWorkLease {
		t.Fatalf("lease = %v, want %v", res.Task.LeaseUntil, defaultWorkLease)
	}
	if len(bus.sent) != 1 {
		t.Fatalf("posted %d messages, want 1", len(bus.sent))
	}
	m := bus.sent[0]
	if m.Channel != "bu" || m.ChatID != "wf_1:T1" || m.SessionID != "bu:wf_1:wf_1:T1" {
		t.Fatalf("message routing = channel %q chat %q session %q", m.Channel, m.ChatID, m.SessionID)
	}
	if m.AgentID != "a" {
		t.Fatalf("agent = %q, want a", m.AgentID)
	}
	if !strings.HasSuffix(m.MessageID, ":r2") {
		t.Fatalf("message id = %q, want :r<attempt> suffix", m.MessageID)
	}
	bu, _ := m.Metadata["bu"].(map[string]any)
	if bu["ack_required"] != false || bu["resumed"] != true {
		t.Fatalf("metadata.bu = %v, want ack_required=false resumed=true", bu)
	}
	if !strings.Contains(m.Content, "无需 task_ack") {
		t.Fatalf("content = %q, want the no-ack sentence", m.Content)
	}
	if n := countEvents(f, "task.resumed"); n != 1 {
		t.Fatalf("resumed events = %d, want 1", n)
	}
}

func TestResumeStalled_Refusals(t *testing.T) {
	f := newResumeFixture(t)
	f.svc.Bus = &fakeBus{}
	ctx := context.Background()

	if _, err := f.svc.ResumeStalled(ctx, "u:1", "wf_1:T1", "agent:a"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("agent resume = %v, want forbidden", err)
	}
	if _, err := f.svc.ResumeStalled(ctx, "u:1", "wf_1:T1", "u:stranger"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("unbound person = %v, want forbidden", err)
	}

	live := newRedispatchFixture(t)
	live.svc.Bus = &fakeBus{}
	liveTask, _ := live.port.LoadTask("wf_1:T1")
	if err := live.port.CASUpdateTask(liveTask.ID, liveTask.State, liveTask.Seq, func(cur *store.Task) {
		cur.State = store.TaskInProgress
		cur.Assignee = "agent:a"
		cur.Stalled = false
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := live.svc.ResumeStalled(ctx, "u:1", "wf_1:T1", "u:person"); !errors.Is(err, ErrConflict) {
		t.Fatalf("resume on a live task = %v, want conflict", err)
	}

	f2 := newResumeFixture(t)
	bus2 := &fakeBus{}
	f2.svc.Bus = bus2
	task, _ := f2.port.LoadTask("wf_1:T1")
	if err := f2.port.CASUpdateTask(task.ID, task.State, task.Seq, func(cur *store.Task) {
		cur.State = store.TaskAwaitingHuman
		cur.Stalled = false
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := f2.svc.ResumeStalled(ctx, "u:1", "wf_1:T1", "u:person"); !errors.Is(err, ErrConflict) {
		t.Fatalf("resume on awaiting_human = %v, want conflict", err)
	}
	if len(bus2.sent) != 0 {
		t.Fatalf("refusals posted %d messages, want 0", len(bus2.sent))
	}
}

func TestResumeStalled_BudgetExhausted(t *testing.T) {
	f := newResumeFixture(t)
	bus := &fakeBus{}
	f.svc.Bus = bus
	stalledInProgress(t, f, 6)
	if _, err := f.svc.ResumeStalled(context.Background(), "u:1", "wf_1:T1", "u:person"); !errors.Is(err, ErrResumeExhausted) {
		t.Fatalf("resume over budget = %v, want ErrResumeExhausted", err)
	}
	if len(bus.sent) != 0 {
		t.Fatalf("exhausted resume posted %d messages, want 0", len(bus.sent))
	}
}

func TestResumeStalled_NoBusAndPostFailure(t *testing.T) {
	f := newResumeFixture(t)
	if _, err := f.svc.ResumeStalled(context.Background(), "u:1", "wf_1:T1", "u:person"); !errors.Is(err, ErrDispatchFailed) {
		t.Fatalf("resume without bus = %v, want ErrDispatchFailed", err)
	}
	got, _ := f.st.LoadTask("wf_1:T1")
	if !got.Stalled || got.State != store.TaskInProgress {
		t.Fatalf("state after failed resume = %+v, want still stalled", got)
	}

	f2 := newResumeFixture(t)
	f2.svc.Bus = &fakeBus{err: errors.New("down")}
	if _, err := f2.svc.ResumeStalled(context.Background(), "u:1", "wf_1:T1", "u:person"); !errors.Is(err, ErrDispatchFailed) {
		t.Fatalf("resume with failing bus = %v, want ErrDispatchFailed", err)
	}
	got2, _ := f2.st.LoadTask("wf_1:T1")
	if !got2.Stalled || got2.DispatchError == "" {
		t.Fatalf("state after failed post = %+v, want stalled with dispatch error", got2)
	}
}

// The action surface's operator is the one agent that may wake a stalled task,
// because it carries the mark saying it acts for a person.
func TestResumeStalled_OperatorAllowed(t *testing.T) {
	f := newResumeFixture(t)
	f.svc.Bus = &fakeBus{}
	ctx := WithOperator(context.Background(), "u:1")
	if _, err := f.svc.ResumeStalled(ctx, "u:1", "wf_1:T1", "agent:op"); err != nil {
		t.Fatalf("operator resume: %v", err)
	}
}

func TestResumeMessage_Shape(t *testing.T) {
	f := newAckFixture(t)
	task, _ := f.port.LoadTask("wf_1:T1")
	task.State = store.TaskInProgress
	task.Assignee = "agent:a"
	def := &spec.Task{ID: "T1", Title: "编码实现"}
	now := f.now
	note := renderResumeNote(f.wf, task, def, 2)
	if !strings.Contains(note, "无需 task_ack") {
		t.Fatalf("note = %q, want the no-ack sentence", note)
	}
	if !strings.Contains(note, "还可续派 4 次") {
		t.Fatalf("note = %q, want the remaining count", note)
	}
	if last := renderResumeNote(f.wf, task, def, 6); !strings.Contains(last, "最后一次续派") {
		t.Fatalf("last note = %q, want the last-send sentence", last)
	}
	msg := f.svc.buildResumeMessage(f.wf, task, def, note, 2, now)
	if msg.SessionID != "bu:wf_1:wf_1:T1" || msg.Channel != "bu" || msg.ChatID != "wf_1:T1" {
		t.Fatalf("routing = %+v", msg)
	}
	if !strings.HasSuffix(msg.MessageID, ":r2") {
		t.Fatalf("message id = %q, want :r2 suffix", msg.MessageID)
	}
	bu, _ := msg.Metadata["bu"].(map[string]any)
	if bu["ack_required"] != false || bu["resumed"] != true {
		t.Fatalf("metadata.bu = %v", bu)
	}
}
