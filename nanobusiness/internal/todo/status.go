// Package todo is the backlog's pure domain: the state machine, the action
// table, who may do what, and the list/stats filter. It has no database and no
// clock, so every rule here is provable without one.
package todo

// Status is one node of the backlog state machine.
type Status string

const (
	StatusTriage      Status = "triage"
	StatusTriaged     Status = "triaged"
	StatusSchedulable Status = "schedulable"
	StatusDeferred    Status = "deferred"
	StatusDeclined    Status = "declined"
	StatusMerged      Status = "merged"
	StatusDelivering  Status = "delivering"
	StatusDone        Status = "done"
	StatusReviewed    Status = "reviewed"
	StatusArchived    Status = "archived"
)

// AllStatuses is the machine in presentation order.
func AllStatuses() []Status {
	return []Status{
		StatusTriage, StatusTriaged, StatusSchedulable, StatusDeferred,
		StatusDeclined, StatusMerged, StatusDelivering, StatusDone,
		StatusReviewed, StatusArchived,
	}
}

// edges are the only allowed moves. "delivering" has no hand edge: a batch
// start writes it and a settlement writes it out, nothing else.
var edges = map[Status][]Status{
	StatusTriage:      {StatusTriaged},
	StatusTriaged:     {StatusSchedulable, StatusDeferred, StatusDeclined, StatusMerged, StatusDone},
	StatusDeferred:    {StatusTriage},
	StatusDeclined:    {StatusTriage},
	StatusSchedulable: {StatusDelivering, StatusDone},
	StatusDelivering:  {StatusDone, StatusSchedulable},
	StatusDone:        {StatusReviewed},
	StatusReviewed:    {StatusArchived},
}

// Allowed reports whether the machine permits one move. It is the single table
// the service consults, so a rejected transition is one answer, not two.
func Allowed(from, to Status) bool {
	for _, next := range edges[from] {
		if next == to {
			return true
		}
	}
	return false
}

// Next is the move an action performs. Actions that are not state writes
// (transfer, accept, return, suggest, candidate, restrict, batch_add) report
// false; the service handles those itself.
func Next(from Status, a Action) (Status, bool) {
	switch a {
	case ActionTriage:
		if from == StatusTriage {
			return StatusTriaged, true
		}
	case ActionSchedule:
		if from == StatusTriaged {
			return StatusSchedulable, true
		}
	case ActionDefer:
		if from == StatusTriaged {
			return StatusDeferred, true
		}
	case ActionDecline:
		if from == StatusTriaged {
			return StatusDeclined, true
		}
	case ActionMerge:
		if from == StatusTriaged {
			return StatusMerged, true
		}
	case ActionReopen:
		if from == StatusDeferred || from == StatusDeclined {
			return StatusTriage, true
		}
	case ActionClose:
		if from == StatusTriaged || from == StatusSchedulable {
			return StatusDone, true
		}
	case ActionReview:
		if from == StatusDone {
			return StatusReviewed, true
		}
	case ActionArchive:
		if from == StatusReviewed {
			return StatusArchived, true
		}
	}
	return from, false
}

// IsBatchable reports whether a todo may join a batch: only a scheduled one.
func IsBatchable(s Status) bool { return s == StatusSchedulable }

// IsTerminal reports states with no way back for a person.
func IsTerminal(s Status) bool { return s == StatusMerged || s == StatusArchived }
