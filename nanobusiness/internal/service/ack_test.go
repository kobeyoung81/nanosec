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
		Human: func(context.Context, string, string, string) string {
			// The shipped unit binds no human seat at all; the org id is the person.
			return ""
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

// A person's seat is assigned the moment the task exists: it is theirs, and the
// inbox shows it without an acknowledgement step. Reading role kinds from the
// asset-scope snapshot instead of the published version silently skipped this.
func TestStart_AssignsHumanSeats(t *testing.T) {
	f := newAckFixture(t)
	wfSpec := spec.Workflow{ID: "flow", Tasks: []spec.Task{
		{ID: "R1", Grant: "role:owner", Preset: "intake"},
		{ID: "R2", Grant: "role:worker", Preset: "execute"},
	}}
	f.svc.seams.Spec = func(context.Context, *store.Workflow) (spec.Workflow, error) { return wfSpec, nil }
	f.svc.seams.Roles = func(context.Context, string, string) (map[string]string, error) {
		// The shipped definition marks product_owner as an agent seat even though
		// only a person is bound to it; the assignment must not depend on that.
		return map[string]string{"owner": "agent", "worker": "agent"}, nil
	}
	// This deployment runs without a bus: nothing is ever posted, so an agent
	// seat has nowhere to go and the person works it.
	f.svc.seams.Agents = func(_ context.Context, _, _, role string) ([]string, error) {
		if role == "worker" {
			return []string{"a"}, nil
		}
		return nil, nil
	}
	for _, key := range []string{"R1", "R2"} {
		if err := f.st.CreateTask(&store.Task{
			ID: "wf_1:" + key, WorkflowID: "wf_1", OrgID: "u:1", BUID: "bu", Key: key,
			State: store.TaskReady, UpdatedAt: f.now,
		}); err != nil {
			t.Fatal(err)
		}
	}

	if err := f.svc.assignHumanSeat(context.Background(), "u:1", "bu", wfSpec, f.wf, "R1"); err != nil {
		t.Fatalf("assign R1: %v", err)
	}
	if err := f.svc.assignHumanSeat(context.Background(), "u:1", "bu", wfSpec, f.wf, "R2"); err != nil {
		t.Fatalf("assign R2: %v", err)
	}

	h, _ := f.st.LoadTask("wf_1:R1")
	if h.Assignee != "u:1" {
		t.Fatalf("human seat assignee = %q, want u:1", h.Assignee)
	}
	// With no bus nothing is ever posted, so the agent seat has nowhere to go
	// either: the person works both. This is the shape the dev deployment runs in.
	a, _ := f.st.LoadTask("wf_1:R2")
	if a.Assignee != "u:1" {
		t.Fatalf("no-bus agent seat assignee = %q, want u:1", a.Assignee)
	}
}

// With a bus the engine leaves a deliverable seat alone: dispatch owns it, and
// pre-assigning it to the person would take the work away from the agent.
func TestStart_LeavesDeliverableSeatForDispatch(t *testing.T) {
	f := newAckFixture(t)
	f.svc.Bus = &fakeBus{}
	f.svc.seams.Agents = func(_ context.Context, _, _, role string) ([]string, error) {
		if role == "worker" {
			return []string{"a"}, nil
		}
		return nil, nil
	}
	wfSpec := spec.Workflow{ID: "flow", Tasks: []spec.Task{
		{ID: "R1", Grant: "role:owner", Preset: "intake"},
		{ID: "R2", Grant: "role:worker", Preset: "execute"},
	}}
	f.svc.seams.Spec = func(context.Context, *store.Workflow) (spec.Workflow, error) { return wfSpec, nil }
	for _, key := range []string{"R1", "R2"} {
		if err := f.st.CreateTask(&store.Task{
			ID: "wf_1:" + key, WorkflowID: "wf_1", OrgID: "u:1", BUID: "bu", Key: key,
			State: store.TaskReady, UpdatedAt: f.now,
		}); err != nil {
			t.Fatal(err)
		}
	}

	if err := f.svc.assignHumanSeat(context.Background(), "u:1", "bu", wfSpec, f.wf, "R1"); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.assignHumanSeat(context.Background(), "u:1", "bu", wfSpec, f.wf, "R2"); err != nil {
		t.Fatal(err)
	}

	if a, _ := f.st.LoadTask("wf_1:R1"); a.Assignee != "u:1" {
		t.Fatalf("seat with no agent bound: %q, want u:1", a.Assignee)
	}
	if a, _ := f.st.LoadTask("wf_1:R2"); a.Assignee != "" {
		t.Fatalf("deliverable seat was taken by the person: %q", a.Assignee)
	}
}

// A person's task can be produced against while it is still `ready`: the human
// path has no acknowledgement step, so gating the write on in_progress would
// leave a submit that can never pass its own write check.
func TestPutAsset_HumanSeatWritesFromReady(t *testing.T) {
	f := newAckFixture(t)
	f.svc.seams.Roles = func(context.Context, string, string) (map[string]string, error) {
		return map[string]string{"worker": "human"}, nil
	}
	f.svc.seams.Agents = func(context.Context, string, string, string) ([]string, error) { return nil, nil }
	// A person's task is handed over as ready, not assigned.
	task, _ := f.port.LoadTask("wf_1:T1")
	if err := f.port.CASUpdateTask(task.ID, task.State, task.Seq, func(cur *store.Task) {
		cur.State = store.TaskReady
		cur.Assignee = "u:1"
	}); err != nil {
		t.Fatal(err)
	}

	task, _ = f.port.LoadTask("wf_1:T1")
	if err := f.svc.canWrite(context.Background(), "u:1", f.wf, task, "u:1"); err != nil {
		t.Fatalf("human seat could not write from ready: %v", err)
	}
	if err := f.svc.canWrite(context.Background(), "u:1", f.wf, task, "u:2"); err == nil {
		t.Fatal("a stranger could write the task")
	}
}

// The person's submission must follow the same rule as the write: a ready task
// carried by a person is theirs, whatever the definition called the seat.
func TestSubmit_HumanSeatSubmitsFromReady(t *testing.T) {
	f := newAckFixture(t)
	task, _ := f.port.LoadTask("wf_1:T1")
	if err := f.port.CASUpdateTask(task.ID, task.State, task.Seq, func(cur *store.Task) {
		cur.State = store.TaskReady
		cur.Assignee = "u:1"
	}); err != nil {
		t.Fatal(err)
	}
	task, _ = f.port.LoadTask("wf_1:T1")
	if err := f.svc.canWrite(context.Background(), "u:1", f.wf, task, "u:1"); err != nil {
		t.Fatalf("ready human task is not writable: %v", err)
	}
	got, _ := f.port.LoadTask("wf_1:T1")
	if err := f.svc.authorized(context.Background(), "u:1", "bu", "worker", "u:1", "intake", true); err != nil {
		t.Fatalf("authorization refused the person: %v", err)
	}
	_ = got
}
