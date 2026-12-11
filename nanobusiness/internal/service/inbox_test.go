package service

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
)

// One list for the panel, the MCP tool and the counting strip: a state that is
// visible in one place and missing in another is the bug this pins.
func TestInboxStates_IncludeAssignedAndAwaitingHuman(t *testing.T) {
	want := []string{"ready", "in_progress", "pending", "assigned", "awaiting_human"}
	if len(inboxStates) != len(want) {
		t.Fatalf("inboxStates = %v, want %v", inboxStates, want)
	}
	for i := range want {
		if inboxStates[i] != want[i] {
			t.Fatalf("inboxStates[%d] = %q, want %q (%v)", i, inboxStates[i], want[i], inboxStates)
		}
	}

	if code, action, _ := inboxCodes(store.TaskAssigned); code != "awaiting_ack" || action != "确认接手" {
		t.Fatalf("assigned row = %q/%q", code, action)
	}
	if code, action, _ := inboxCodes(store.TaskAwaitingHuman); code != "awaiting_human" || action != "重新派发" {
		t.Fatalf("awaiting_human row = %q/%q", code, action)
	}
}

// A delivered task is not "waiting for an upstream task": it has a code of its
// own, and the handoff sentence counts the messages and the attempts left.
func TestReasonFor_AssignedAndAwaitingHuman(t *testing.T) {
	def := &spec.Task{ID: "T1", Grant: "role:r"}
	now := time.Now()

	assigned := &store.Task{ID: "i:T1", Key: "T1", State: store.TaskAssigned, DispatchAttempts: 2}
	r := ReasonFor(assigned, def, spec.Workflow{}, TaskFacts{}, now)
	if r == nil || r.Code != "awaiting_ack" {
		t.Fatalf("assigned reason = %+v, want awaiting_ack", r)
	}
	if r.Params["attempts"] != 2 {
		t.Fatalf("attempts param = %v, want 2", r.Params["attempts"])
	}
	if !strings.Contains(r.Text, "第 2 次派发") {
		t.Fatalf("text = %q", r.Text)
	}

	human := &store.Task{ID: "i:T1", Key: "T1", State: store.TaskAwaitingHuman, DispatchAttempts: 2}
	r = ReasonFor(human, def, spec.Workflow{}, TaskFacts{}, now)
	if r == nil || r.Code != "awaiting_human" {
		t.Fatalf("awaiting_human reason = %+v", r)
	}
	if r.Params["remaining"] != 4 {
		t.Fatalf("remaining = %v, want 4", r.Params["remaining"])
	}
	if !strings.Contains(r.Text, "最多再重派 4 次") {
		t.Fatalf("text = %q", r.Text)
	}

	exhausted := &store.Task{ID: "i:T1", Key: "T1", State: store.TaskAwaitingHuman, DispatchAttempts: 6}
	r = ReasonFor(exhausted, def, spec.Workflow{}, TaskFacts{}, now)
	if r == nil || r.Params["exhausted"] != true || r.Params["remaining"] != 0 {
		t.Fatalf("exhausted reason = %+v", r)
	}
	if r.Text != "已重派 5 次，请改派或结束流程" {
		t.Fatalf("exhausted text = %q", r.Text)
	}
}

// Which task a run is waiting for: work in progress first, then the handoff to a
// person, then a delivery nobody picked up, then anything that can start.
func TestRunTaskRank(t *testing.T) {
	cases := map[string]int{
		store.TaskInProgress:    4,
		store.TaskAwaitingHuman: 3,
		store.TaskAssigned:      2,
		store.TaskReady:         1,
		store.TaskPending:       0,
		store.TaskCompleted:     0,
	}
	for state, want := range cases {
		if got := runTaskRank(state); got != want {
			t.Fatalf("runTaskRank(%q) = %d, want %d", state, got, want)
		}
	}
}

// The run row must point at the person who is blocking it, not at a pending task
// that cannot start until somebody acts.
func TestRowFor_PicksTheHumanHandoff(t *testing.T) {
	now := time.Date(2026, 12, 11, 8, 0, 0, 0, time.UTC)
	port := store.NewMemPort()
	st := store.New(port).WithClock(func() time.Time { return now })
	wf := &store.Workflow{
		ID: "wf_1", OrgID: "u:1", BUID: "bu", WorkflowID: "flow",
		VersionID: "v1", State: "running", StartedAt: now,
	}
	if err := st.CreateWorkflow(wf); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateTask(&store.Task{ID: "wf_1:T1", WorkflowID: "wf_1", Key: "T1",
		State: store.TaskAwaitingHuman, DispatchAttempts: 1, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateTask(&store.Task{ID: "wf_1:T2", WorkflowID: "wf_1", Key: "T2",
		State: store.TaskPending, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	svc := (&Service{Now: func() time.Time { return now }}).WithPort(port)
	svc.seams = &seams{
		Spec: func(context.Context, *store.Workflow) (spec.Workflow, error) {
			return spec.Workflow{ID: "flow", Tasks: []spec.Task{
				{ID: "T1", Grant: "role:worker"},
				{ID: "T2", Grant: "role:worker"},
			}}, nil
		},
	}

	row := svc.rowFor(context.Background(), *wf, "业务单元", "流程")
	if row.Task != "T1" {
		t.Fatalf("current task = %q, want T1", row.Task)
	}
	if row.Code != "awaiting_human" {
		t.Fatalf("code = %q, want awaiting_human", row.Code)
	}
}
