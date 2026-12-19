package engine

import (
	"testing"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
)

func wfWith(transitions []spec.Transition, targets ...string) spec.Workflow {
	wf := spec.Workflow{ID: "wf"}
	for _, id := range targets {
		wf.Tasks = append(wf.Tasks, spec.Task{ID: id})
	}
	wf.Transitions = transitions
	return wf
}

// TestAdvance_JoinAllWaits pins the card's W-3 defect: the default join is all,
// so the first arrival must not make the target ready.
func TestAdvance_JoinAllWaits(t *testing.T) {
	wf := wfWith([]spec.Transition{
		{ID: "a", On: spec.EventPattern{Type: "task.completed", Node: "x", Outcome: "done"}, Activate: "join"},
		{ID: "b", On: spec.EventPattern{Type: "task.completed", Node: "y", Outcome: "done"}, Activate: "join"},
	}, "x", "y", "join")
	views := map[string]TaskView{
		"x":    {State: store.TaskCompleted},
		"y":    {State: store.TaskInProgress},
		"join": {State: store.TaskPending},
	}
	steps := Advance(wf, views, store.Event{Type: "task.completed", Node: "x", Outcome: "done"})
	if len(steps) != 1 || steps[0].Activate {
		t.Fatalf("first of two arrivals activated the join: %+v", steps)
	}
	if steps[0].Reason != "waiting_join" {
		t.Fatalf("reason %q, want waiting_join", steps[0].Reason)
	}

	// Second arrival: both are in, so it activates.
	views["join"] = TaskView{State: store.TaskPending, Arrivals: []string{"a"}}
	steps = Advance(wf, views, store.Event{Type: "task.completed", Node: "y", Outcome: "done"})
	if len(steps) != 1 || !steps[0].Activate {
		t.Fatalf("second arrival did not activate: %+v", steps)
	}
}

// TestAdvance_JoinAnyActivatesOnFirst: the rework loops carry join: any, or the
// first visit deadlocks (R2 waits for R3 while R3 waits for R2).
func TestAdvance_JoinAnyActivatesOnFirst(t *testing.T) {
	wf := wfWith([]spec.Transition{
		{ID: "a", On: spec.EventPattern{Type: "task.completed", Node: "x", Outcome: "done"}, Activate: "join"},
		{ID: "b", On: spec.EventPattern{Type: "task.completed", Node: "y", Outcome: "done"}, Activate: "join"},
	}, "x", "y", "join")
	views := map[string]TaskView{
		"x":    {State: store.TaskCompleted},
		"y":    {State: store.TaskInProgress},
		"join": {State: store.TaskPending, Join: &spec.Join{Strategy: "any"}},
	}
	steps := Advance(wf, views, store.Event{Type: "task.completed", Node: "x", Outcome: "done"})
	if len(steps) != 1 || !steps[0].Activate {
		t.Fatalf("join:any waited for the second arrival: %+v", steps)
	}
}

func TestAdvance_ReviseReopensCompleted(t *testing.T) {
	wf := wfWith([]spec.Transition{
		{ID: "back", On: spec.EventPattern{Type: "task.completed", Node: "review", Outcome: "revise"}, Activate: "work"},
	}, "work", "review")
	views := map[string]TaskView{
		"work":   {State: store.TaskCompleted},
		"review": {State: store.TaskInProgress},
	}
	steps := Advance(wf, views, store.Event{Type: "task.completed", Node: "review", Outcome: "revise"})
	if len(steps) != 1 || !steps[0].Activate || steps[0].Reason != "reopened" {
		t.Fatalf("revise did not reopen the work task: %+v", steps)
	}
}

func TestAdvance_EndCompletes(t *testing.T) {
	wf := wfWith([]spec.Transition{
		{ID: "end", On: spec.EventPattern{Type: "task.completed", Node: "last", Outcome: "done"}, Activate: spec.End},
	}, "last")
	steps := Advance(wf, map[string]TaskView{"last": {State: store.TaskInProgress}},
		store.Event{Type: "task.completed", Node: "last", Outcome: "done"})
	if len(steps) != 1 || !steps[0].End {
		t.Fatalf("no end step: %+v", steps)
	}
}

func TestAdvance_OutcomeMustMatch(t *testing.T) {
	wf := wfWith([]spec.Transition{
		{ID: "a", On: spec.EventPattern{Type: "task.completed", Node: "review", Outcome: "approved"}, Activate: "next"},
	}, "review", "next")
	steps := Advance(wf, map[string]TaskView{
		"review": {State: store.TaskInProgress},
		"next":   {State: store.TaskPending},
	}, store.Event{Type: "task.completed", Node: "review", Outcome: "revise"})
	if len(steps) != 0 {
		t.Fatalf("a revise event fired the approved transition: %+v", steps)
	}
}

func TestReplay_RebuildsStatesFromTheLedger(t *testing.T) {
	wf := wfWith(nil, "a", "b")
	events := []store.Event{
		{Type: "workflow.started"},
		{Type: "task.ready", Node: "a"},
		{Type: "task.claimed", Node: "a"},
		{Type: "task.completed", Node: "a", Outcome: "done"},
		{Type: "task.ready", Node: "b"},
	}
	states := Replay(wf, events)
	if states["a"] != store.TaskCompleted || states["b"] != store.TaskReady {
		t.Fatalf("replay states %v", states)
	}
	// A ledger missing the ready event must not look complete.
	states = Replay(wf, events[:4])
	if states["b"] != store.TaskPending {
		t.Fatalf("missing event produced %q", states["b"])
	}
}

// The ledger now has a timeout edge and a manual one. Without them a task that
// went to a person replays as pending, and Evidence reports a mismatch on every
// handoff.
func TestReplay_AwaitingHuman(t *testing.T) {
	wf := wfWith(nil, "T1")
	cases := []struct {
		name   string
		events []string
		want   string
	}{
		{"timeout", []string{"task.ready", "task.assigned", "task.awaiting_human"}, store.TaskAwaitingHuman},
		{"sent again", []string{"task.ready", "task.assigned", "task.awaiting_human", "task.redispatched"}, store.TaskAssigned},
		{"then acknowledged", []string{"task.ready", "task.assigned", "task.awaiting_human", "task.redispatched", "task.acked"}, store.TaskInProgress},
		{"resumed after silence timeout", []string{"task.ready", "task.assigned", "task.acked", "task.awaiting_human", "task.stalled", "task.resumed"}, store.TaskInProgress},
		{"resumed then completed", []string{"task.ready", "task.assigned", "task.acked", "task.awaiting_human", "task.stalled", "task.resumed", "task.completed"}, store.TaskCompleted},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var events []store.Event
			for i, kind := range c.events {
				events = append(events, store.Event{Type: kind, Node: "T1", Seq: int64(i + 1)})
			}
			if got := Replay(wf, events)["T1"]; got != c.want {
				t.Fatalf("replayed state = %q, want %q", got, c.want)
			}
		})
	}
}
