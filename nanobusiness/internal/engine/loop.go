package engine

import (
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
)

// Loop is one in-memory run of a workflow definition. It is the harness the CLI
// uses to prove the definition reaches $end; the served engine drives the same
// decisions from inbound deliveries.
type Loop struct {
	WF        spec.Workflow
	tasks     map[string]*taskState
	events    []store.Event
	seq       int64
	facts     *memFacts
	completed bool
	// ReviseOnce sends every review task down its revise edge on the first visit,
	// which is how the fixture exercises the rework paths. The second visit
	// approves, so the flow still ends.
	ReviseOnce bool
	visits     map[string]int
	// Locators maps an asset id to its locator type. Only "uri" matters here:
	// it is the one kind a write cannot target.
	Locators map[string]string
}

type taskState struct {
	id       string
	preset   string
	state    string // pending | ready | in_progress | completed
	outcome  string
	arrivals map[string]bool
}

// NewLoop seeds every task as pending.
func NewLoop(wf spec.Workflow) *Loop {
	l := &Loop{WF: wf, tasks: map[string]*taskState{}, facts: newMemFacts(), visits: map[string]int{}}
	for _, t := range wf.Tasks {
		l.tasks[t.ID] = &taskState{id: t.ID, preset: t.Preset, state: store.TaskPending, arrivals: map[string]bool{}}
	}
	return l
}

// Facts exposes the run's asset revisions and sign-offs to evaluators.
func (l *Loop) Facts() Facts { return l.facts }

// Run starts the instance and lets a simulated actor complete whatever becomes
// ready, until $end or no progress. The returned slice is the ledger.
func (l *Loop) Run(actor string) ([]store.Event, error) {
	l.append("workflow.started", "", "", "start", actor)

	// A task no transition activates is a starting point. The shipped definition
	// has no `workflow.started` edges at all, so without this the flow never
	// begins; definitions that do have them reach their first task by transition.
	inbound := map[string]int{}
	for _, tr := range l.WF.Transitions {
		if tr.Activate != spec.End {
			inbound[tr.Activate]++
		}
	}
	for _, t := range l.WF.Tasks {
		if inbound[t.ID] == 0 && l.tasks[t.ID].state == store.TaskPending {
			l.tasks[t.ID].state = store.TaskReady
			l.append("task.ready", t.ID, "", "start", "engine")
		}
	}

	for i := 0; i < 200 && !l.completed; i++ {
		id, ok := l.firstReady()
		if !ok {
			break
		}
		t := l.tasks[id]
		t.state = store.TaskInProgress
		def := l.def(id)
		if def == nil {
			return l.events, fmt.Errorf("task %s left the definition", id)
		}
		for _, ref := range def.Writes {
			if _, err := l.facts.put(ref.Asset, t.id); err != nil {
				return l.events, err
			}
		}
		outcome := store.OutcomeDone
		if def.Preset == "review" {
			outcome = store.OutcomeApproved
			if l.ReviseOnce && l.reviseUnblocks(id) {
				outcome = store.OutcomeRevise
			}
			l.visits[id]++
			l.facts.signed(def.Grant, actor)
			if outcome == store.OutcomeApproved {
				l.facts.approve(id, actor)
			}
		}
		l.append("task.completed", id, outcome, id, actor)
		t.state = store.TaskCompleted
	}
	return l.events, nil
}

// Events is the ledger so far.
func (l *Loop) Events() []store.Event { return l.events }

// Completed reports whether the run reached $end.
func (l *Loop) Completed() bool { return l.completed }

// Intent evaluates the workflow acceptance against the run's facts.
func (l *Loop) Intent() (Verdict, string) { return Evaluate(l.WF.Intent, l.facts) }

func (l *Loop) firstReady() (string, bool) {
	var ids []string
	for id, t := range l.tasks {
		if t.state == store.TaskReady {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return "", false
	}
	sort.Strings(ids)
	return ids[0], true
}

func (l *Loop) def(id string) *spec.Task {
	for i := range l.WF.Tasks {
		if l.WF.Tasks[i].ID == id {
			return &l.WF.Tasks[i]
		}
	}
	return nil
}

// append writes an event and applies it immediately: the loop is the only
// consumer, so applying synchronously keeps the sequence readable.
func (l *Loop) append(evType, node, outcome, cause, actor string) {
	l.seq++
	ev := store.Event{
		ID:         fmt.Sprintf("evt_%03d", l.seq),
		WorkflowID: l.WF.ID,
		Seq:        l.seq,
		Type:       evType,
		Node:       node,
		Outcome:    outcome,
		Cause:      cause,
		Actor:      actor,
		At:         time.Unix(0, 0).UTC().Add(time.Duration(l.seq) * time.Second),
		Applied:    true,
	}
	l.events = append(l.events, ev)
	l.apply(ev)
}

func (l *Loop) apply(ev store.Event) {
	for _, tr := range l.WF.Transitions {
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
			if !l.completed {
				l.completed = true
				l.append("workflow.completed", tr.ID, "", ev.ID, "engine")
			}
			continue
		}
		t, ok := l.tasks[tr.Activate]
		if !ok {
			continue
		}
		t.arrivals[tr.ID] = true
		// Rework: a revise edge may activate a task that already completed. The
		// plan's rework loops depend on it (评审打回 → 任务重开), so a completed
		// task goes back to ready instead of ignoring the arrival.
		if t.state == store.TaskCompleted {
			t.state = store.TaskReady
			l.append("task.ready", t.id, "", tr.ID, "engine")
			continue
		}
		if t.state != store.TaskPending {
			continue
		}
		if !l.joinSatisfied(t) {
			continue
		}
		t.state = store.TaskReady
		l.append("task.ready", t.id, "", tr.ID, "engine")
	}
}

func (l *Loop) joinSatisfied(t *taskState) bool {
	inbound := 0
	for _, tr := range l.WF.Transitions {
		if tr.Activate == t.id {
			inbound++
		}
	}
	strategy := "all"
	if def := l.def(t.id); def != nil && def.Join != nil {
		strategy = def.Join.Strategy
	}
	switch strategy {
	case "any":
		return len(t.arrivals) > 0
	case "n_of":
		k := 1
		if def := l.def(t.id); def != nil && def.Join != nil && def.Join.K > 0 {
			k = def.Join.K
		}
		return len(t.arrivals) >= k
	default:
		return len(t.arrivals) >= inbound
	}
}

// JSONL renders the ledger as one JSON object per line, which is what the CLI
// prints and what the acceptance check parses.
func JSONL(events []store.Event) string {
	out := ""
	for _, ev := range events {
		b, _ := json.Marshal(ev)
		out += string(b) + "\n"
	}
	return out
}

type memFacts struct {
	book      *AssetBook
	approvals map[string]map[string]bool
	signoffs  map[string]int
}

func newMemFacts() *memFacts {
	return &memFacts{book: NewAssetBook(), approvals: map[string]map[string]bool{}, signoffs: map[string]int{}}
}

func (f *memFacts) put(asset, task string) (int, error) {
	return f.book.Put(asset, task, task+"@"+asset)
}

func (f *memFacts) signed(role, actor string) { f.signoffs[role]++ }

// approve records one distinct approver for a task. The durable path writes the
// same fact into bu_approvals; without it here an approval-based intent could
// never be met in the dry run, and the dry run would be lying about the shape
// of the check rather than about the data.
func (f *memFacts) approve(task, actor string) {
	if f.approvals[task] == nil {
		f.approvals[task] = map[string]bool{}
	}
	f.approvals[task][actor] = true
}

func (f *memFacts) AssetRevision(asset string) int { return f.book.Revision(asset) }

func (f *memFacts) ApprovalCount(task string, distinct bool) int { return len(f.approvals[task]) }

func (f *memFacts) HumanSignoffs(role string) int { return f.signoffs[role] }

// EventCount is zero in the in-memory dry run: the fixture has no ledger, so an
// event-based intent is unknown rather than invented.
func (f *memFacts) EventCount(eventType string, within time.Duration, outcome, node string) int {
	return 0
}

// TaskDoneBeforeDue is unknown in the dry run for the same reason.
func (f *memFacts) TaskDoneBeforeDue(taskKey string) (bool, bool) { return false, false }

// AssetContent is empty in the dry run: the in-memory book keeps revisions, not
// bytes, so a content-based intent is unknown here instead of inventing a pass.
func (f *memFacts) AssetContent(asset string) (string, bool) { return "", false }

// GateKey is the identity mapping: the engine has no project rules, and the
// in-memory fixture is what the workflow unit tests drive.
func (f *memFacts) GateKey(semantic string) string { return semantic }

// Submit completes a claimed task with every declared write delivered.
func (l *Loop) Submit(id, actor, outcome, comment string) error {
	def := l.def(id)
	if def == nil {
		return fmt.Errorf("task %s not in the definition", id)
	}
	provided := make([]string, 0, len(def.Writes))
	for _, w := range def.Writes {
		provided = append(provided, w.Asset)
	}
	return l.SubmitWith(id, actor, outcome, provided, comment)
}

// SubmitWith takes an explicit delivery list so the two write rules can be
// proven: every declared output must be present, and a read-only locator cannot
// be a write target.
func (l *Loop) SubmitWith(id, actor, outcome string, provided []string, _ string) error {
	t, ok := l.tasks[id]
	if !ok {
		return fmt.Errorf("task %s not found", id)
	}
	if t.state != store.TaskInProgress {
		return fmt.Errorf("task %s is %s, want in_progress", id, t.state)
	}
	def := l.def(id)
	if def == nil {
		return fmt.Errorf("task %s not in the definition", id)
	}
	if !canProduce(def.Preset, outcome) {
		return fmt.Errorf("task %s cannot produce %q", id, outcome)
	}
	declared := make([]string, 0, len(def.Writes))
	for _, w := range def.Writes {
		declared = append(declared, w.Asset)
	}
	if err := checkWrites(declared, provided, l.Locators); err != nil {
		return err
	}
	for _, asset := range provided {
		if _, err := l.facts.put(asset, id); err != nil {
			return err
		}
	}
	if def.Preset == "review" && outcome == store.OutcomeApproved {
		l.facts.signed(def.Grant, actor)
		l.facts.approve(id, actor)
	}
	t.state = store.TaskCompleted
	t.outcome = outcome
	l.append("task.completed", id, outcome, id, actor)
	return nil
}

// reviseUnblocks reports whether taking the revise edge would activate a task
// that has not completed yet. The driver uses it to walk rework paths without
// looping forever: once the target is done, the next visit approves.
func (l *Loop) reviseUnblocks(id string) bool {
	for _, tr := range l.WF.Transitions {
		if tr.On.Node != id || tr.On.Outcome != store.OutcomeRevise {
			continue
		}
		if tr.Activate == spec.End {
			continue
		}
		if t, ok := l.tasks[tr.Activate]; ok && t.state != store.TaskCompleted {
			return true
		}
	}
	return false
}

func canProduce(preset, outcome string) bool {
	switch preset {
	case "review":
		return outcome == store.OutcomeApproved || outcome == store.OutcomeRevise || outcome == store.OutcomeRejected
	default:
		return outcome == store.OutcomeDone
	}
}

// Snapshot reports each task's state, for the e2e report and for debugging a
// stalled definition.
func (l *Loop) Snapshot() map[string]string {
	out := make(map[string]string, len(l.tasks))
	for id, t := range l.tasks {
		out[id] = t.state
	}
	return out
}
