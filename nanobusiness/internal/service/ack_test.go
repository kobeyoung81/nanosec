package service

import (
	"context"
	"testing"
	"time"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/dispatch"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
)

// ackFixture builds one running instance with one ready task whose seat is bound
// to agent:a. The definition comes from a seam: these tests must not need MongoDB
// to prove the state machine.
type ackFixture struct {
	port *store.MemPort
	st   *store.Store
	wf   *store.Workflow
	svc  *Service
	now  time.Time
}

func newAckFixture(t *testing.T) *ackFixture {
	t.Helper()
	now := time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC)
	port := store.NewMemPort()
	st := store.New(port).WithClock(func() time.Time { return now })
	wf := &store.Workflow{
		ID: "wf_1", OrgID: "u:1", BUID: "bu", WorkflowID: "flow",
		VersionID: "v1", State: "running", StartedAt: now,
	}
	if err := st.CreateWorkflow(wf); err != nil {
		t.Fatal(err)
	}
	task := &store.Task{
		ID: "wf_1:T1", WorkflowID: "wf_1", OrgID: "u:1", BUID: "bu", Key: "T1",
		State: store.TaskReady, UpdatedAt: now,
	}
	if err := st.CreateTask(task); err != nil {
		t.Fatal(err)
	}
	svc := (&Service{Now: func() time.Time { return now }}).WithPort(port)
	svc.Store.WithClock(func() time.Time { return now })
	svc.seams = &seams{
		Spec: func(context.Context, *store.Workflow) (spec.Workflow, error) {
			return spec.Workflow{
				ID: "flow",
				Tasks: []spec.Task{
					{ID: "T1", Grant: "role:worker", Preset: "execute"},
				},
			}, nil
		},
		Roles: func(context.Context, string, string) (map[string]string, error) {
			return map[string]string{"worker": "agent"}, nil
		},
		Agents: func(context.Context, string, string, string) ([]string, error) {
			return []string{"a"}, nil
		},
	}
	return &ackFixture{port: port, st: st, wf: wf, svc: svc, now: now}
}

// Delivery is assignment: once the bus accepts the message the task has an owner
// and a receipt clock, and nobody has to claim it.
func TestDispatch_AssignsOnDelivery(t *testing.T) {
	f := newAckFixture(t)
	bus := &fakeBus{}
	f.svc.Bus = bus

	f.svc.maybeDispatch(context.Background(), f.wf, "T1")

	if len(bus.sent) != 1 {
		t.Fatalf("posted %d messages, want 1", len(bus.sent))
	}
	got, _ := f.st.LoadTask("wf_1:T1")
	if got.State != store.TaskAssigned {
		t.Fatalf("state = %q, want assigned", got.State)
	}
	if got.Assignee != "agent:a" {
		t.Fatalf("assignee = %q, want agent:a", got.Assignee)
	}
	if got.LeaseUntil == nil || got.LeaseUntil.Sub(f.now) != ackLease {
		t.Fatalf("receipt lease = %v, want %v", got.LeaseUntil, ackLease)
	}
}

// The acknowledgement is what starts the work: it is the assignee's action, it
// opens the long lease, and it is the only way a task becomes writable.
func TestAck_MovesToInProgress(t *testing.T) {
	f := newAckFixture(t)
	if _, err := f.st.Assign("wf_1:T1", "agent:a", ackLease); err != nil {
		t.Fatal(err)
	}

	if _, err := f.svc.Ack(context.Background(), "u:1", "wf_1:T1", "agent:a"); err != nil {
		t.Fatalf("ack: %v", err)
	}
	got, _ := f.st.LoadTask("wf_1:T1")
	if got.State != store.TaskInProgress || got.AckedAt == nil {
		t.Fatalf("after ack: %+v", got)
	}
	if got.LeaseUntil == nil || got.LeaseUntil.Sub(f.now) != workLease {
		t.Fatalf("work lease = %v, want %v", got.LeaseUntil, workLease)
	}
}

func TestAck_OnlyTheAssignee(t *testing.T) {
	f := newAckFixture(t)
	if _, err := f.st.Assign("wf_1:T1", "agent:a", ackLease); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Ack(context.Background(), "u:1", "wf_1:T1", "agent:b"); err == nil {
		t.Fatal("another principal acknowledged the task")
	}
	got, _ := f.st.LoadTask("wf_1:T1")
	if got.State != store.TaskAssigned {
		t.Fatalf("state changed to %q", got.State)
	}
}

// A task that was delivered but not acknowledged cannot be produced against:
// "in progress" must mean somebody is actually working.
func TestSubmit_RequiresTheAcknowledgement(t *testing.T) {
	f := newAckFixture(t)
	if _, err := f.st.Assign("wf_1:T1", "agent:a", ackLease); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.SubmitTask(context.Background(), "u:1", "wf_1:T1", "agent:a", store.OutcomeDone, nil, "", ""); err == nil {
		t.Fatal("submitted a task that was never acknowledged")
	}
}

// An acknowledged task that goes quiet keeps its owner and is reported as
// stalled; the sweep must not take it back and lose the work.
func TestReleaseExpired_MarksAcknowledgedTasksStalled(t *testing.T) {
	f := newAckFixture(t)
	if _, err := f.st.Assign("wf_1:T1", "agent:a", ackLease); err != nil {
		t.Fatal(err)
	}
	if _, err := f.st.Ack("wf_1:T1", "agent:a", workLease); err != nil {
		t.Fatal(err)
	}
	// Rewind the lease to simulate silence.
	port := f.port
	task, _ := port.LoadTask("wf_1:T1")
	past := f.now.Add(-time.Minute)
	task.LeaseUntil = &past
	if err := port.CASUpdateTask(task.ID, task.State, task.Seq, func(cur *store.Task) { cur.LeaseUntil = &past }); err != nil {
		t.Fatal(err)
	}

	f.svc.releaseExpired(context.Background())

	got, _ := f.st.LoadTask("wf_1:T1")
	if got.State != store.TaskInProgress {
		t.Fatalf("state = %q, want in_progress", got.State)
	}
	if !got.Stalled {
		t.Fatal("quiet task was not marked stalled")
	}
	if got.Assignee != "agent:a" {
		t.Fatalf("assignee = %q, want agent:a", got.Assignee)
	}
}

// A task nobody acknowledged hands itself back so the seat can offer it again.
func TestReleaseExpired_UnacknowledgedGoesBackToReady(t *testing.T) {
	f := newAckFixture(t)
	if _, err := f.st.Assign("wf_1:T1", "agent:a", ackLease); err != nil {
		t.Fatal(err)
	}
	task, _ := f.port.LoadTask("wf_1:T1")
	past := f.now.Add(-time.Minute)
	if err := f.port.CASUpdateTask(task.ID, task.State, task.Seq, func(cur *store.Task) { cur.LeaseUntil = &past }); err != nil {
		t.Fatal(err)
	}

	f.svc.releaseExpired(context.Background())

	got, _ := f.st.LoadTask("wf_1:T1")
	if got.State != store.TaskReady || got.Assignee != "" {
		t.Fatalf("after the receipt window: %+v", got)
	}
}

type fakeBus struct {
	sent []dispatch.Message
	err  error
}

func (b *fakeBus) PostInbound(_ context.Context, m dispatch.Message) error {
	b.sent = append(b.sent, m)
	return b.err
}
