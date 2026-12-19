package store

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"time"
)

// Store is the module's writing discipline over a Port.
type Store struct {
	p   Port
	now func() time.Time
}

// New builds a store. now is injected so lease tests do not sleep.
func New(p Port) *Store { return &Store{p: p, now: func() time.Time { return time.Now().UTC() }} }

// WithClock replaces the clock (tests).
func (s *Store) WithClock(now func() time.Time) *Store { s.now = now; return s }

// Assign hands a ready task to the principal that owns its seat. It replaces the
// old claim: the seat decides who works a task, so there is nothing to compete
// for - the transition is ready -> assigned and the lease is a receipt timeout.
func (s *Store) Assign(taskID, who string, lease time.Duration, dispatchID ...string) (*Task, error) {
	t, ok := s.p.LoadTask(taskID)
	if !ok {
		return nil, ErrNotFound
	}
	if t.State != TaskReady {
		return nil, ErrConflict
	}
	now := s.now()
	until := now.Add(lease)
	if err := s.p.CASUpdateTask(taskID, TaskReady, t.Seq, func(cur *Task) {
		cur.State = TaskAssigned
		cur.Assignee = who
		cur.LeaseUntil = &until
		cur.Stalled = false
		applyDispatchID(cur, dispatchID)
		cur.LastActivityAt = &now
		cur.UpdatedAt = now
	}); err != nil {
		return nil, err
	}
	got, _ := s.p.LoadTask(taskID)
	return got, nil
}

// applyDispatchID binds the task to a dispatch message when one was passed.
// Callers without a message id (older store tests) keep the previous binding
// instead of silently clearing it and turning every later turn report into a
// dispatch_mismatch.
func applyDispatchID(cur *Task, ids []string) {
	if len(ids) == 0 || strings.TrimSpace(ids[0]) == "" {
		return
	}
	cur.DispatchID = ids[0]
}

// AwaitHuman is the receipt timeout's end state: an assigned task nobody
// acknowledged stops waiting for that agent and waits for a person instead. It
// keeps the assignee and the dispatch count — the panel has to say who did not
// pick it up, and how many messages were already sent.
func (s *Store) AwaitHuman(taskID string) (*Task, error) {
	t, ok := s.p.LoadTask(taskID)
	if !ok {
		return nil, ErrNotFound
	}
	if t.State != TaskAssigned {
		return nil, ErrConflict
	}
	now := s.now()
	if t.LeaseUntil == nil || t.LeaseUntil.After(now) {
		return nil, ErrConflict
	}
	if err := s.p.CASUpdateTask(taskID, TaskAssigned, t.Seq, func(cur *Task) {
		cur.State = TaskAwaitingHuman
		cur.AwaitingCause = AwaitAckTimeout
		cur.LeaseUntil = nil
		cur.Stalled = false
		cur.UpdatedAt = now
	}); err != nil {
		return nil, err
	}
	got, _ := s.p.LoadTask(taskID)
	return got, nil
}

// Reassign hands an awaiting_human task back to an agent of its seat. The only
// differences from Assign are the state it accepts and the attempt it counts.
func (s *Store) Reassign(taskID, who string, lease time.Duration, dispatchID ...string) (*Task, error) {
	t, ok := s.p.LoadTask(taskID)
	if !ok {
		return nil, ErrNotFound
	}
	if t.State != TaskAwaitingHuman {
		return nil, ErrConflict
	}
	now := s.now()
	until := now.Add(lease)
	if err := s.p.CASUpdateTask(taskID, TaskAwaitingHuman, t.Seq, func(cur *Task) {
		cur.State = TaskAssigned
		cur.Assignee = who
		cur.LeaseUntil = &until
		cur.DispatchedAt = &now
		cur.DispatchError = ""
		cur.DispatchAttempts++
		cur.Stalled = false
		applyDispatchID(cur, dispatchID)
		cur.AwaitingCause, cur.AwaitingBy, cur.AwaitingAt = "", "", nil
		if r := lastRound(cur); r != nil {
			r.DispatchedAt = &now
		}
		cur.LastActivityAt = &now
		cur.UpdatedAt = now
	}); err != nil {
		return nil, err
	}
	got, _ := s.p.LoadTask(taskID)
	return got, nil
}

// Ack is the assignee confirming it took the task: assigned -> in_progress. Only
// the assignee may acknowledge (ErrForbidden otherwise), which is what keeps the
// seat meaningful now that nobody chooses a task.
func (s *Store) Ack(taskID, who string, lease time.Duration) (*Task, error) {
	t, ok := s.p.LoadTask(taskID)
	if !ok {
		return nil, ErrNotFound
	}
	// The receipt timeout leaves the original assignee in place. It may still
	// confirm the task it was sent (and then deliver): only that cause reopens
	// the acknowledgement, and only for the same principal.
	reack := t.State == TaskAwaitingHuman && t.AwaitingCause == AwaitAckTimeout
	if t.State != TaskAssigned && !reack {
		return nil, ErrConflict
	}
	if t.Assignee != who {
		return nil, ErrForbidden
	}
	now := s.now()
	until := now.Add(lease)
	if err := s.p.CASUpdateTask(taskID, t.State, t.Seq, func(cur *Task) {
		cur.State = TaskInProgress
		cur.LeaseUntil = &until
		cur.AckedAt = &now
		cur.Attempts++
		cur.Stalled = false
		cur.AwaitingCause, cur.AwaitingBy, cur.AwaitingAt = "", "", nil
		if r := lastRound(cur); r != nil {
			r.AckedAt = &now
		}
		cur.LastActivityAt = &now
		cur.UpdatedAt = now
	}); err != nil {
		return nil, err
	}
	got, _ := s.p.LoadTask(taskID)
	return got, nil
}

// Unstall clears the silence mark on a stalled in-progress task and renews its
// lease, keeping the assignee. Only a stalled in-progress row may be unstalled.
func (s *Store) Unstall(taskID string, lease time.Duration) (*Task, error) {
	t, ok := s.p.LoadTask(taskID)
	if !ok {
		return nil, ErrNotFound
	}
	if t.State != TaskInProgress || !t.Stalled {
		return nil, ErrConflict
	}
	now := s.now()
	until := now.Add(lease)
	if err := s.p.CASUpdateTask(taskID, TaskInProgress, t.Seq, func(cur *Task) {
		cur.Stalled = false
		cur.LeaseUntil = &until
		cur.LastActivityAt = &now
		cur.UpdatedAt = now
	}); err != nil {
		return nil, err
	}
	got, _ := s.p.LoadTask(taskID)
	return got, nil
}

// ResumeStalled clears the silence mark on a stalled in-progress task, renews
// its lease and counts the continue message it was sent. The task stays in
// progress and keeps its assignee: a resume is not a new assignment.
func (s *Store) ResumeStalled(taskID string, lease time.Duration, dispatchID ...string) (*Task, error) {
	t, ok := s.p.LoadTask(taskID)
	if !ok {
		return nil, ErrNotFound
	}
	// A silence timeout now lands in awaiting_human + stalled; tasks written
	// before that change still carry in_progress + stalled. Resume accepts both
	// and puts the task back in progress under the same assignee.
	if !t.Stalled || (t.State != TaskInProgress && t.State != TaskAwaitingHuman) {
		return nil, ErrConflict
	}
	now := s.now()
	until := now.Add(lease)
	if err := s.p.CASUpdateTask(taskID, t.State, t.Seq, func(cur *Task) {
		cur.State = TaskInProgress
		cur.Stalled = false
		cur.LeaseUntil = &until
		cur.DispatchAttempts++
		cur.DispatchedAt = &now
		cur.DispatchError = ""
		applyDispatchID(cur, dispatchID)
		cur.AwaitingCause, cur.AwaitingBy, cur.AwaitingAt = "", "", nil
		cur.LastActivityAt = &now
		cur.UpdatedAt = now
	}); err != nil {
		return nil, err
	}
	got, _ := s.p.LoadTask(taskID)
	return got, nil
}

// SilenceOut is the silence timeout's end state: an acknowledged task whose
// lease ran out with no activity becomes waiting-for-human and carries the
// stall mark. It keeps its assignee (a person decides whether to resume or
// reassign) and leaves LastActivityAt alone: going quiet is not an activity.
func (s *Store) SilenceOut(taskID string) (*Task, error) {
	t, ok := s.p.LoadTask(taskID)
	if !ok {
		return nil, ErrNotFound
	}
	if t.State != TaskInProgress {
		return nil, ErrConflict
	}
	now := s.now()
	if t.LeaseUntil == nil || t.LeaseUntil.After(now) {
		return nil, ErrConflict
	}
	if err := s.p.CASUpdateTask(taskID, TaskInProgress, t.Seq, func(cur *Task) {
		cur.State = TaskAwaitingHuman
		cur.AwaitingCause = AwaitSilenceTimeout
		cur.AwaitingBy = "engine"
		at := now
		cur.AwaitingAt = &at
		cur.Stalled = true
		cur.LeaseUntil = nil
		cur.UpdatedAt = now
	}); err != nil {
		return nil, err
	}
	got, _ := s.p.LoadTask(taskID)
	return got, nil
}

// Touch renews the lease of a task that is in progress. Every asset write calls
// it: a long task stays alive by working, not by finishing on time.
func (s *Store) Touch(taskID string, lease time.Duration) error {
	t, ok := s.p.LoadTask(taskID)
	if !ok {
		return ErrNotFound
	}
	if t.State != TaskInProgress {
		return ErrConflict
	}
	now := s.now()
	until := now.Add(lease)
	return s.p.CASUpdateTask(taskID, TaskInProgress, t.Seq, func(cur *Task) {
		cur.LeaseUntil = &until
		cur.Stalled = false
		cur.LastActivityAt = &now
		cur.UpdatedAt = now
	})
}

// AppendEvent writes one event. The id is derived from the content when absent,
// so replaying the same event three times stores it once: the second and third
// calls report created=false and no second row exists.
func (s *Store) AppendEvent(ev Event) (*Event, bool, error) {
	if ev.ID == "" {
		ev.ID = EventID(ev)
	}
	if ev.Seq == 0 {
		seq, err := s.p.NextSeq(ev.WorkflowID)
		if err != nil {
			return nil, false, err
		}
		ev.Seq = seq
	}
	if ev.At.IsZero() {
		ev.At = s.now()
	}
	created, err := s.p.AppendEvent(&ev)
	if err != nil {
		return nil, false, err
	}
	return &ev, created, nil
}

// MarkApplied closes the third step of the three-phase write.
func (s *Store) MarkApplied(eventID string) error {
	return s.p.MarkEventApplied(eventID, s.now())
}

// EventID is the content hash the card pins: sha256 over the six identifying
// fields, first 32 hex characters, prefixed evt_.
func EventID(ev Event) string {
	parts := []string{ev.WorkflowID, ev.Type, ev.Node, ev.Outcome, ev.Cause, ev.Dedupe}
	sum := sha256.Sum256([]byte(strings.Join(parts, "|")))
	return "evt_" + hex.EncodeToString(sum[:])[:32]
}

// SortedArrivals is a helper for assertions and for stable event payloads.
func SortedArrivals(in []string) []string {
	out := append([]string(nil), in...)
	sort.Strings(out)
	return out
}

// RequireState is used by callers that want a readable error.
func RequireState(t *Task, want string) error {
	if t.State != want {
		return fmt.Errorf("task %s is %s, want %s", t.ID, t.State, want)
	}
	return nil
}

// Passthroughs the engine needs. They keep the Port unexported so callers
// cannot reach around the writing discipline.
func (s *Store) CreateWorkflow(w *Workflow) error { return s.p.InsertWorkflow(w) }

func (s *Store) CreateTask(t *Task) error { return s.p.InsertTask(t) }

func (s *Store) LoadWorkflow(id string) (*Workflow, bool) { return s.p.LoadWorkflow(id) }

func (s *Store) LoadTask(id string) (*Task, bool) { return s.p.LoadTask(id) }

func (s *Store) ListTasks(match func(*Task) bool) []*Task { return s.p.ListTasks(match) }

// SweepTasks is the periodic scans' read: one indexed query per responsibility.
func (s *Store) SweepTasks(q TaskSweep) ([]*Task, error) { return s.p.SweepTasks(q) }

// PendingEvents returns events that were written but not applied yet. The
// engine drains them in seq order (the in-memory port keeps insertion order).
func (s *Store) PendingEvents(workflowID string) []*Event {
	return s.p.Unapplied(workflowID, s.now())
}

// UpdateTask applies a mutation under compare-and-set.
func (s *Store) UpdateTask(id, expectState string, expectSeq int64, mutate func(*Task)) error {
	return s.p.CASUpdateTask(id, expectState, expectSeq, mutate)
}

// CompleteWorkflow closes an instance. It is CAS on the current state so two
// workers cannot both write the ending.
func (s *Store) CompleteWorkflow(id string) error {
	w, ok := s.p.LoadWorkflow(id)
	if !ok {
		return ErrNotFound
	}
	if w.State == "completed" {
		return nil
	}
	now := s.now()
	// The port has no workflow CAS; the in-memory one is single-threaded by
	// mutex and the Mongo implementation will use the same filter shape.
	return s.p.CompleteWorkflow(id, w.Seq, now)
}

// Events lists the ledger in insertion order, for the CLI and replay checks.
func (s *Store) Events(workflowID string) []*Event { return s.p.Events(workflowID) }

// SetWorkflowVersion moves an instance to another definition version. It is
// CAS on seq like the state writes, so a racing event cannot be overwritten.
func (s *Store) SetWorkflowVersion(id, versionID string) error {
	w, ok := s.p.LoadWorkflow(id)
	if !ok {
		return ErrNotFound
	}
	return s.p.SetWorkflowVersion(id, w.Seq, versionID, s.now())
}

// SetWorkflowState is the cancel path. It re-reads the seq and passes it to the
// port, so a racing tick sees a conflict instead of overwriting the ending.
func (s *Store) SetWorkflowState(id, state string) error {
	w, ok := s.p.LoadWorkflow(id)
	if !ok {
		return ErrNotFound
	}
	if w.State == state {
		return nil
	}
	return s.p.SetWorkflowState(id, w.Seq, state, s.now())
}
