package engine

import (
	"context"
	"testing"
	"time"

	"github.com/kobeyoung81/nanosec/nanoworkspace/internal/goal"
	"github.com/kobeyoung81/nanosec/nanoworkspace/internal/store"
)

// TestSweep_FinishesAnUnacknowledgedStop is assertion #9: a goal stuck in
// cancelling is moved to cancelled by the host after the grace period, and the
// round it interrupted is recorded as such.
func TestSweep_FinishesAnUnacknowledgedStop(t *testing.T) {
	requested := time.Now().UTC().Add(-2 * time.Minute)
	g := &store.Goal{
		ID: "g_1", UserID: "u1", AgentID: "a1",
		Status: goal.Cancelling, Round: 5, CancelRequestedAt: &requested,
	}
	st := &fakeStore{overdue: []*store.Goal{g}}
	e := New(st, &fakeBus{}, fakeSwitch{on: true}, DefaultConfig())
	if err := e.Sweep(context.Background()); err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if st.outcomes != 1 {
		t.Fatalf("outcomes = %d, want 1", st.outcomes)
	}
	if st.lastValue.Status != goal.Cancelled {
		t.Errorf("status = %s, want cancelled", st.lastValue.Status)
	}
	if !st.lastValue.ClearSchedule {
		t.Error("a cancelled goal must lose its schedule")
	}
	if st.lastValue.Summary == nil || st.lastValue.Summary.Verdict != "interrupted" {
		t.Errorf("summary = %+v, want an interrupted round", st.lastValue.Summary)
	}
	// The deadline is "sixty seconds ago": a sweep that asked for anything else
	// would stop goals the agent is still working on, or never stop any.
	if age := time.Since(st.overdueBefore); age < 55*time.Second || age > 70*time.Second {
		t.Errorf("sweeper looked for cancellations before %v (%v ago), want about 60s", st.overdueBefore, age)
	}
	if st.lastValue.Summary != nil && st.lastValue.Summary.N != 5 {
		t.Errorf("summary round = %d, want the round that was interrupted", st.lastValue.Summary.N)
	}
}

// TestSweep_NothingToDoIsQuiet keeps the normal tick free of writes.
func TestSweep_NothingToDoIsQuiet(t *testing.T) {
	st := &fakeStore{}
	e := New(st, &fakeBus{}, fakeSwitch{on: true}, DefaultConfig())
	if err := e.Sweep(context.Background()); err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if st.outcomes != 0 {
		t.Fatal("the sweeper wrote to a goal it should not have touched")
	}
}

// TestSweep_StopsTheSessionAgain: the state change alone only parks the goal.
// The cancellation the agent never acknowledged usually belongs to a turn that is
// still running, so the sweeper — the last moment the platform has the goal in
// hand — posts the /stop a second time.
func TestSweep_StopsTheSessionAgain(t *testing.T) {
	requested := time.Now().UTC().Add(-2 * time.Minute)
	g := &store.Goal{
		ID: "g_1", UserID: "u1", AgentID: "a1",
		SessionKey: "chat-1", Channel: "web", ChatID: "chat-1",
		Status: goal.Cancelling, Round: 5, CancelRequestedAt: &requested,
	}
	bus := &fakeBus{}
	e := New(&fakeStore{overdue: []*store.Goal{g}}, bus, fakeSwitch{on: true}, DefaultConfig())
	if err := e.Sweep(context.Background()); err != nil {
		t.Fatalf("sweep: %v", err)
	}
	found := false
	for _, msg := range bus.sent {
		if msg.Content == "/stop" {
			found = true
			if msg.SessionID != "web:chat-1" {
				t.Errorf("stop session = %q, want web:chat-1", msg.SessionID)
			}
			if msg.ChatID != "chat-1" || msg.Channel != "web" {
				t.Errorf("stop routed to %s/%s, want web/chat-1", msg.Channel, msg.ChatID)
			}
		}
	}
	if !found {
		t.Fatal("the sweeper finished a cancellation without posting /stop")
	}
}

// Nothing overdue means nothing to stop: the normal tick must stay quiet.
func TestSweep_QuietTickSendsNoStop(t *testing.T) {
	bus := &fakeBus{}
	e := New(&fakeStore{}, bus, fakeSwitch{on: true}, DefaultConfig())
	if err := e.Sweep(context.Background()); err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if len(bus.sent) != 0 {
		t.Fatalf("sent %d messages on an empty sweep, want 0", len(bus.sent))
	}
}
