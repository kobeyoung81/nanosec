package service

import (
	"log/slog"
	"time"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
)

// cloneTaskSnapshot copies a task row before a dispatch transition so a failed
// bus post can put every field back. The ports already return copies; cloning the
// pointer fields and round slice here keeps the rollback independent of the
// mutation path.
func cloneTaskSnapshot(t *store.Task) *store.Task {
	if t == nil {
		return nil
	}
	cp := *t
	cp.LeaseUntil = cloneTimeValue(t.LeaseUntil)
	cp.AckedAt = cloneTimeValue(t.AckedAt)
	cp.DispatchedAt = cloneTimeValue(t.DispatchedAt)
	cp.BreachedAt = cloneTimeValue(t.BreachedAt)
	cp.AwaitingAt = cloneTimeValue(t.AwaitingAt)
	cp.LastActivityAt = cloneTimeValue(t.LastActivityAt)
	cp.Arrivals = append([]string(nil), t.Arrivals...)
	if t.ReadsPinned != nil {
		cp.ReadsPinned = make(map[string]int, len(t.ReadsPinned))
		for k, v := range t.ReadsPinned {
			cp.ReadsPinned[k] = v
		}
	}
	if t.Rounds != nil {
		cp.Rounds = make([]store.TaskRound, len(t.Rounds))
		copy(cp.Rounds, t.Rounds)
		for i := range cp.Rounds {
			cp.Rounds[i].DispatchedAt = cloneTimeValue(t.Rounds[i].DispatchedAt)
			cp.Rounds[i].AckedAt = cloneTimeValue(t.Rounds[i].AckedAt)
			cp.Rounds[i].DeliveredAt = cloneTimeValue(t.Rounds[i].DeliveredAt)
		}
	}
	return &cp
}

func cloneTimeValue(in *time.Time) *time.Time {
	if in == nil {
		return nil
	}
	v := *in
	return &v
}

// restoreTaskSnapshot puts every dispatch-related field back from the snapshot.
// Seq, identity and timestamps the caller sets explicitly stay untouched here.
func restoreTaskSnapshot(cur, prev *store.Task) {
	cur.State = prev.State
	cur.Outcome = prev.Outcome
	cur.Assignee = prev.Assignee
	cur.Seat = prev.Seat
	cur.LeaseUntil = cloneTimeValue(prev.LeaseUntil)
	cur.Attempts = prev.Attempts
	cur.AckedAt = cloneTimeValue(prev.AckedAt)
	cur.Stalled = prev.Stalled
	cur.DispatchedAt = cloneTimeValue(prev.DispatchedAt)
	cur.DispatchError = prev.DispatchError
	cur.DispatchAttempts = prev.DispatchAttempts
	cur.DispatchFailures = prev.DispatchFailures
	cur.DispatchID = prev.DispatchID
	cur.LastActivityAt = cloneTimeValue(prev.LastActivityAt)
	cur.AwaitingCause = prev.AwaitingCause
	cur.AwaitingBy = prev.AwaitingBy
	cur.AwaitingAt = cloneTimeValue(prev.AwaitingAt)
	if prev.Rounds != nil {
		cur.Rounds = make([]store.TaskRound, len(prev.Rounds))
		copy(cur.Rounds, prev.Rounds)
		for i := range cur.Rounds {
			cur.Rounds[i].DispatchedAt = cloneTimeValue(prev.Rounds[i].DispatchedAt)
			cur.Rounds[i].AckedAt = cloneTimeValue(prev.Rounds[i].AckedAt)
			cur.Rounds[i].DeliveredAt = cloneTimeValue(prev.Rounds[i].DeliveredAt)
		}
	} else {
		cur.Rounds = nil
	}
}

// revertDispatch rolls back a state transition whose bus post failed. It only
// touches the row when it is still the dispatch we wrote (round id + assignee),
// so a concurrent human action is never clobbered. bumpFailures is for the
// first dispatch path, which counts bus failures separately from deliveries.
func (s *Service) revertDispatch(taskID, dispatchID, assignee string, prev *store.Task, cause error, now time.Time, bumpFailures bool) {
	if prev == nil {
		return
	}
	cur, ok := s.Store.LoadTask(taskID)
	if !ok {
		return
	}
	if cur.DispatchID != dispatchID || cur.Assignee != assignee {
		return
	}
	err := s.Store.UpdateTask(taskID, cur.State, cur.Seq, func(t *store.Task) {
		restoreTaskSnapshot(t, prev)
		t.DispatchError = cause.Error()
		if bumpFailures {
			t.DispatchFailures = prev.DispatchFailures + 1
		}
		t.UpdatedAt = now
	})
	if err != nil {
		slog.Warn("revert dispatch after failed post", "task", taskID, "error", err)
	}
}

// recordDelivered writes the delivery bookkeeping after the bus accepted the
// message. The agent can already have reported started or even acknowledged by
// now, so the update follows the row's current state and CAS sequence instead
// of insisting on TaskAssigned.
func (s *Service) recordDelivered(taskID, dispatchID string, now time.Time) {
	for attempt := 0; attempt < 3; attempt++ {
		cur, ok := s.Store.LoadTask(taskID)
		if !ok || cur.DispatchID != dispatchID {
			return
		}
		err := s.Store.UpdateTask(taskID, cur.State, cur.Seq, func(t *store.Task) {
			t.DispatchedAt = &now
			t.DispatchError = ""
			t.DispatchAttempts++
			t.DispatchFailures = 0
			if r := lastRound(t); r != nil {
				r.DispatchedAt = &now
			}
			t.UpdatedAt = now
		})
		if err == nil {
			return
		}
		if err != store.ErrConflict {
			slog.Warn("record delivered dispatch", "task", taskID, "error", err)
			return
		}
	}
}
