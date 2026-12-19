package engine

import (
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
)

// TaskView is the slice of a task the transition rule needs. The served engine
// keeps the full document in MongoDB; Advance stays a pure function so the
// decision is testable without a database.
type TaskView struct {
	State    string
	Arrivals []string
	Join     *spec.Join
}

// Step is one fired transition plus what it does to the target. Activate is
// false while the join is still waiting: the arrival is recorded either way, so
// a later event can complete the set.
type Step struct {
	Transition string
	Target     string
	Activate   bool
	End        bool
	Reason     string
}

// Advance applies one event to the graph. It matches on type, node and outcome,
// records the arrival on the target and decides whether the target may become
// ready. A task that already completed is re-opened by a transition (the rework
// loop); a task that is pending waits for its join.
func Advance(wf spec.Workflow, tasks map[string]TaskView, ev store.Event) []Step {
	var out []Step
	for _, tr := range wf.Transitions {
		if tr.On.Type != ev.Type {
			continue
		}
		if tr.On.Node != "" && tr.On.Node != ev.Node {
			continue
		}
		if tr.On.Outcome != "" && tr.On.Outcome != ev.Outcome {
			continue
		}
		if tr.Activate == spec.End {
			out = append(out, Step{Transition: tr.ID, Target: spec.End, Activate: true, End: true})
			continue
		}
		view, ok := tasks[tr.Activate]
		if !ok {
			out = append(out, Step{Transition: tr.ID, Target: tr.Activate, Reason: "target_not_found"})
			continue
		}
		arrived := make([]string, 0, len(view.Arrivals)+1)
		arrived = append(arrived, view.Arrivals...)
		seen := false
		for _, id := range view.Arrivals {
			if id == tr.ID {
				seen = true
			}
		}
		if !seen {
			arrived = append(arrived, tr.ID)
		}
		step := Step{Transition: tr.ID, Target: tr.Activate}
		switch view.State {
		case store.TaskCompleted:
			step.Activate = true
			step.Reason = "reopened"
		case store.TaskPending, store.TaskReady:
			step.Activate = joinSatisfied(wf, tr.Activate, view.Join, arrived)
			if !step.Activate {
				step.Reason = "waiting_join"
			}
		case store.TaskInProgress:
			step.Reason = "already_claimed"
		default:
			step.Reason = "state_" + view.State
		}
		out = append(out, step)
	}
	return out
}

// joinSatisfied counts arrivals against the inbound edges of the target. The
// default is all: a join that silently accepts the first arrival reads empty
// inputs, which is the defect the card pins (W-3).
func joinSatisfied(wf spec.Workflow, target string, join *spec.Join, arrivals []string) bool {
	strategy := "all"
	k := 0
	if join != nil && join.Strategy != "" {
		strategy, k = join.Strategy, join.K
	}
	switch strategy {
	case "any":
		return len(arrivals) > 0
	case "n_of":
		if k <= 0 {
			k = 1
		}
		return len(arrivals) >= k
	default:
		inbound := 0
		for _, tr := range wf.Transitions {
			if tr.Activate == target {
				inbound++
			}
		}
		return len(arrivals) >= inbound
	}
}

// Replay rebuilds the task states from the ledger alone. It reads the three
// events that change state and ignores everything else, so a ledger that lost
// or reordered an event shows up as a difference from the task table.
func Replay(wf spec.Workflow, events []store.Event) map[string]string {
	states := make(map[string]string, len(wf.Tasks))
	for _, t := range wf.Tasks {
		states[t.ID] = store.TaskPending
	}
	for _, ev := range events {
		switch ev.Type {
		case "task.ready":
			if _, ok := states[ev.Node]; ok {
				states[ev.Node] = store.TaskReady
			}
		case "task.assigned":
			if _, ok := states[ev.Node]; ok {
				states[ev.Node] = store.TaskAssigned
			}
		case "task.acked":
			if _, ok := states[ev.Node]; ok {
				states[ev.Node] = store.TaskInProgress
			}
		case "task.awaiting_human":
			if _, ok := states[ev.Node]; ok {
				states[ev.Node] = store.TaskAwaitingHuman
			}
		case "task.redispatched":
			if _, ok := states[ev.Node]; ok {
				states[ev.Node] = store.TaskAssigned
			}
		// Resuming a stalled awaiting_human task puts it back in progress in
		// place. Without this the ledger replays as awaiting_human while the task
		// table says in_progress, and Evidence reports a permanent mismatch.
		case "task.resumed":
			if _, ok := states[ev.Node]; ok {
				states[ev.Node] = store.TaskInProgress
			}
		// Historical ledgers still carry the claim/release pair: the capability is
		// gone, but an old instance must replay to the state its table shows.
		case "task.claimed":
			if _, ok := states[ev.Node]; ok {
				states[ev.Node] = store.TaskInProgress
			}
		case "task.released":
			if _, ok := states[ev.Node]; ok {
				states[ev.Node] = store.TaskReady
			}
		case "task.completed":
			if _, ok := states[ev.Node]; ok {
				states[ev.Node] = store.TaskCompleted
			}
		}
	}
	return states
}
