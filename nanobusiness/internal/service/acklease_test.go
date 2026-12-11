package service

// The receipt window used to be one constant in two call sites: dispatch and
// redispatch. A deployment that needs a five-second window (UAT does) could not
// get one without rebuilding, and the reason sentences kept saying five minutes
// no matter what the engine waited. These tests pin the effective value at both
// call sites and in the text.

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
)

func TestHumanDuration(t *testing.T) {
	cases := []struct {
		in   time.Duration
		want string
	}{
		{5 * time.Second, "5 秒"},
		{300 * time.Second, "5 分钟"},
		{90 * time.Second, "1 分 30 秒"},
		{2 * time.Hour, "2 小时"},
		{1500 * time.Second, "25 分钟"},
		{60 * time.Second, "1 分钟"},
	}
	for _, c := range cases {
		if got := humanDuration(c.in); got != c.want {
			t.Fatalf("humanDuration(%v) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestAssignUsesConfiguredLease(t *testing.T) {
	f := newAckFixture(t)
	f.svc.Bus = &fakeBus{}
	f.svc.AckLease = 5 * time.Second

	f.svc.maybeDispatch(context.Background(), f.wf, "T1")

	got, _ := f.st.LoadTask("wf_1:T1")
	if got.LeaseUntil == nil || got.LeaseUntil.Sub(f.now) != 5*time.Second {
		t.Fatalf("receipt lease = %v, want 5s", got.LeaseUntil)
	}
}

func TestReassignUsesConfiguredLease(t *testing.T) {
	f := newRedispatchFixture(t)
	f.svc.Bus = &fakeBus{}
	f.svc.AckLease = 5 * time.Second
	awaitingHuman(t, f, 1)

	if _, err := f.svc.Redispatch(context.Background(), "u:1", "wf_1:T1", "u:person"); err != nil {
		t.Fatalf("redispatch: %v", err)
	}
	got, _ := f.st.LoadTask("wf_1:T1")
	if got.LeaseUntil == nil || got.LeaseUntil.Sub(f.now) != 5*time.Second {
		t.Fatalf("after redispatch the receipt lease = %v, want 5s", got.LeaseUntil)
	}
}

func TestTickExpiresAtConfiguredLease(t *testing.T) {
	f := newAckFixture(t)
	f.svc.AckLease = 5 * time.Second
	dispatchedOnce(t, f)

	// Four seconds in: still assigned.
	four := f.now.Add(time.Second)
	task, _ := f.st.LoadTask("wf_1:T1")
	if err := f.port.CASUpdateTask(task.ID, task.State, task.Seq, func(cur *store.Task) {
		cur.LeaseUntil = &four
	}); err != nil {
		t.Fatal(err)
	}
	f.svc.releaseExpired(context.Background())
	if got, _ := f.st.LoadTask("wf_1:T1"); got.State != store.TaskAssigned {
		t.Fatalf("stepped back before the window: %q", got.State)
	}

	// Six seconds in: handed to a person, with the assignee and the count kept.
	six := f.now.Add(-time.Second)
	task, _ = f.st.LoadTask("wf_1:T1")
	if err := f.port.CASUpdateTask(task.ID, task.State, task.Seq, func(cur *store.Task) {
		cur.LeaseUntil = &six
	}); err != nil {
		t.Fatal(err)
	}
	f.svc.releaseExpired(context.Background())
	got, _ := f.st.LoadTask("wf_1:T1")
	if got.State != store.TaskAwaitingHuman {
		t.Fatalf("state = %q, want awaiting_human", got.State)
	}
	if got.Assignee != "agent:a" || got.DispatchAttempts != 1 {
		t.Fatalf("handoff changed the seat: assignee=%q attempts=%d", got.Assignee, got.DispatchAttempts)
	}
}

func TestReasonFollowsLease(t *testing.T) {
	def := &spec.Task{ID: "T1", Grant: "role:worker"}
	wf := spec.Workflow{ID: "flow"}
	facts := TaskFacts{AckLease: 5 * time.Second}
	now := time.Date(2026, 12, 11, 8, 0, 0, 0, time.UTC)

	assigned := &store.Task{ID: "wf_1:T1", Key: "T1", State: store.TaskAssigned, DispatchAttempts: 1}
	reason := ReasonFor(assigned, def, wf, facts, now)
	if reason == nil || !strings.Contains(reason.Text, "5 秒") || strings.Contains(reason.Text, "5 分钟") {
		t.Fatalf("awaiting_ack sentence = %+v", reason)
	}
	if reason.Params["window_seconds"] != 5 {
		t.Fatalf("window_seconds = %v", reason.Params["window_seconds"])
	}

	human := &store.Task{ID: "wf_1:T1", Key: "T1", State: store.TaskAwaitingHuman, DispatchAttempts: 2}
	reason = ReasonFor(human, def, wf, facts, now)
	if reason == nil || !strings.Contains(reason.Text, "5 秒") {
		t.Fatalf("awaiting_human sentence = %+v", reason)
	}
	if reason.Params["window_seconds"] != 5 {
		t.Fatalf("window_seconds = %v", reason.Params["window_seconds"])
	}

	// The zero value keeps today's sentence for a TaskFacts built by an old test.
	reason = ReasonFor(assigned, def, wf, TaskFacts{}, now)
	if reason == nil || !strings.Contains(reason.Text, "5 分钟") {
		t.Fatalf("default sentence = %+v", reason)
	}
}

func TestTaskResultCarriesAckWindow(t *testing.T) {
	f := newAckFixture(t)
	f.svc.AckLease = 5 * time.Second
	res, err := f.svc.TaskDetail(context.Background(), "u:1", "wf_1:T1")
	if err != nil {
		t.Fatalf("detail: %v", err)
	}
	if res.AckWindowSeconds != 5 {
		t.Fatalf("ack_window_seconds = %d, want 5", res.AckWindowSeconds)
	}
}
