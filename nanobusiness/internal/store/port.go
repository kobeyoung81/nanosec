package store

import (
	"errors"
	"sort"
	"sync"
	"time"
)

// Errors the callers branch on. A conflict means "someone else moved first,
// re-read", not a failure; forbidden means the caller is not the assignee.
var (
	ErrConflict  = errors.New("store: conflict")
	ErrNotFound  = errors.New("store: not found")
	ErrForbidden = errors.New("store: not the assignee")
)

// Port is the whole persistence surface the module needs. The MongoDB
// implementation maps each method to one or two operations; the in-memory one
// below is what the tests drive.
type Port interface {
	InsertWorkflow(w *Workflow) error
	LoadWorkflow(id string) (*Workflow, bool)
	NextSeq(workflowID string) (int64, error)

	InsertTask(t *Task) error
	LoadTask(id string) (*Task, bool)
	ListTasks(match func(*Task) bool) []*Task
	// SweepTasks is the periodic scans' one read: the predicate goes to the
	// backend instead of every task travelling to Go to be filtered.
	SweepTasks(q TaskSweep) ([]*Task, error)
	// SweepTasksAfter is the same read, bounded and ordered: the rows after
	// afterID in _id order, at most limit of them. A sweep over a large
	// candidate set walks it across ticks instead of decoding it in one, which
	// is what kept a 5 s tick from spiking.
	SweepTasksAfter(q TaskSweep, afterID string, limit int) ([]*Task, error)
	CASUpdateTask(id, expectState string, expectSeq int64, mutate func(*Task)) error

	AppendEvent(ev *Event) (bool, error) // false when the id already exists
	MarkEventApplied(id string, at time.Time) error
	Unapplied(workflowID string, olderThan time.Time) []*Event
	Events(workflowID string) []*Event
	CompleteWorkflow(id string, expectSeq int64, at time.Time) error
	SetWorkflowState(id string, expectSeq int64, state string, at time.Time) error
}

// MemPort is the in-memory Port. It is not a toy: the compare-and-set window is
// protected by one mutex, exactly the atomicity a single MongoDB document gives,
// so the concurrency tests exercise the same protocol the real backend must
// implement.
type MemPort struct {
	mu        sync.Mutex
	workflows map[string]*Workflow
	tasks     map[string]*Task
	events    map[string]*Event
	order     []string
}

// NewMemPort returns an empty in-memory backend.
func NewMemPort() *MemPort {
	return &MemPort{
		workflows: map[string]*Workflow{},
		tasks:     map[string]*Task{},
		events:    map[string]*Event{},
	}
}

func (m *MemPort) InsertWorkflow(w *Workflow) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.workflows[w.ID]; ok {
		return ErrConflict
	}
	cp := *w
	m.workflows[w.ID] = &cp
	return nil
}

func (m *MemPort) LoadWorkflow(id string) (*Workflow, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	w, ok := m.workflows[id]
	if !ok {
		return nil, false
	}
	cp := *w
	return &cp, true
}

// NextSeq allocates the next event number for one workflow. It is a single
// atomic increment; a gap is allowed (the event may fail to insert), a repeat is
// not.
func (m *MemPort) NextSeq(workflowID string) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	w, ok := m.workflows[workflowID]
	if !ok {
		return 0, ErrNotFound
	}
	w.Seq++
	return w.Seq, nil
}

func (m *MemPort) InsertTask(t *Task) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.tasks[t.ID]; ok {
		return ErrConflict
	}
	cp := cloneTask(t)
	m.tasks[t.ID] = cp
	return nil
}

func (m *MemPort) LoadTask(id string) (*Task, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.tasks[id]
	if !ok {
		return nil, false
	}
	return cloneTask(t), true
}

func (m *MemPort) ListTasks(match func(*Task) bool) []*Task {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []*Task
	for _, t := range m.tasks {
		if match(t) {
			out = append(out, cloneTask(t))
		}
	}
	return out
}

// SweepTasks runs the same predicate Doc sends to Mongo, through Match.
func (m *MemPort) SweepTasks(q TaskSweep) ([]*Task, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []*Task{}
	for _, t := range m.tasks {
		if q.Match(t) {
			out = append(out, cloneTask(t))
		}
	}
	return out, nil
}

// SweepTasksAfter is SweepTasks bounded to one page: the matching rows after
// afterID in id order, at most limit. The map has no order of its own, so the
// ids are sorted; production reads the same page from the _id index.
func (m *MemPort) SweepTasksAfter(q TaskSweep, afterID string, limit int) ([]*Task, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ids := make([]string, 0, len(m.tasks))
	for id := range m.tasks {
		if id > afterID {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	out := []*Task{}
	for _, id := range ids {
		t := m.tasks[id]
		if !q.Match(t) {
			continue
		}
		out = append(out, cloneTask(t))
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (m *MemPort) CASUpdateTask(id, expectState string, expectSeq int64, mutate func(*Task)) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.tasks[id]
	if !ok {
		return ErrNotFound
	}
	if t.State != expectState || t.Seq != expectSeq {
		return ErrConflict
	}
	mutate(t)
	t.Seq++
	return nil
}

func (m *MemPort) AppendEvent(ev *Event) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.events[ev.ID]; ok {
		return false, nil
	}
	cp := *ev
	m.events[ev.ID] = &cp
	m.order = append(m.order, ev.ID)
	return true, nil
}

func (m *MemPort) MarkEventApplied(id string, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	ev, ok := m.events[id]
	if !ok {
		return ErrNotFound
	}
	ev.Applied = true
	t := at
	ev.AppliedAt = &t
	return nil
}

func (m *MemPort) Unapplied(workflowID string, olderThan time.Time) []*Event {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []*Event
	for _, id := range m.order {
		ev := m.events[id]
		if ev.WorkflowID != workflowID || ev.Applied {
			continue
		}
		if ev.At.After(olderThan) {
			continue
		}
		cp := *ev
		out = append(out, &cp)
	}
	return out
}

func (m *MemPort) Events(workflowID string) []*Event {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []*Event
	for _, id := range m.order {
		ev := m.events[id]
		if ev.WorkflowID != workflowID {
			continue
		}
		cp := *ev
		out = append(out, &cp)
	}
	return out
}

func (m *MemPort) CompleteWorkflow(id string, expectSeq int64, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	w, ok := m.workflows[id]
	if !ok {
		return ErrNotFound
	}
	if w.Seq != expectSeq {
		return ErrConflict
	}
	w.State = "completed"
	t := at
	w.EndedAt = &t
	return nil
}

// SetWorkflowState is the cancel path: the instance stops where it is, and the
// ledger keeps every event that already happened.
func (m *MemPort) SetWorkflowState(id string, expectSeq int64, state string, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	w, ok := m.workflows[id]
	if !ok {
		return ErrNotFound
	}
	if w.Seq != expectSeq {
		return ErrConflict
	}
	w.State = state
	t := at
	w.EndedAt = &t
	return nil
}

func cloneTask(t *Task) *Task {
	cp := *t
	if t.LeaseUntil != nil {
		l := *t.LeaseUntil
		cp.LeaseUntil = &l
	}
	cp.Arrivals = append([]string(nil), t.Arrivals...)
	if t.ReadsPinned != nil {
		cp.ReadsPinned = make(map[string]int, len(t.ReadsPinned))
		for k, v := range t.ReadsPinned {
			cp.ReadsPinned[k] = v
		}
	}
	if t.Rounds != nil {
		cp.Rounds = make([]TaskRound, len(t.Rounds))
		for i, r := range t.Rounds {
			cp.Rounds[i] = r
			cp.Rounds[i].DispatchedAt = cloneTime(r.DispatchedAt)
			cp.Rounds[i].AckedAt = cloneTime(r.AckedAt)
			cp.Rounds[i].DeliveredAt = cloneTime(r.DeliveredAt)
		}
	}
	return &cp
}

// cloneTime copies the value a round's timestamp points at: the slice element is
// a value, so a shared pointer would let a test mutate the stored row.
func cloneTime(in *time.Time) *time.Time {
	if in == nil {
		return nil
	}
	out := *in
	return &out
}
