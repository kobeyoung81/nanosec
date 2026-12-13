package service

import (
	"context"
	"log/slog"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
)

// Tick is the engine's only background loop. It does four things, all of them
// repairs a request cannot make on its own:
//
//  1. a dispatched task nobody acknowledged goes to a person (awaiting_human),
//     and a task that was acknowledged but went quiet is marked stalled instead
//     of being taken away;
//  2. a commitment whose due date passed writes commitment.breached once;
//  3. a dispatch that failed is retried a few times.
//  4. a backlog batch whose run already ended is settled, when the completion
//     hook did not run (a crash, a restart, an instance ended elsewhere).
//
// It never invents work: a task only moves the way the definition says.
func (s *Service) Tick(ctx context.Context) {
	now := s.Now()
	start := time.Now()
	s.releaseExpired(ctx)
	s.breachCommitments(ctx)
	s.retryDispatch(ctx, now)
	s.sweepTodos(ctx)
	// The acceptance run needs the per-tick duration and page size to show that
	// the bounded batch holds the peak down; both are debug-level so a normal
	// deployment stays quiet.
	slog.Debug("tick", "elapsed", time.Since(start))
}

func (s *Service) releaseExpired(ctx context.Context) {
	now := s.Now()
	// A dispatched task nobody acknowledged stops waiting for that agent and
	// waits for a person instead. It keeps its owner and its dispatch count: the
	// panel has to say who did not pick it up, and how often the message went
	// out. Nothing is re-posted here — a person decides whether to send it again.
	ack, err := s.Store.SweepTasks(store.TaskSweep{
		States:      []string{store.TaskAssigned},
		LeaseBefore: &now,
	})
	if err != nil {
		slog.Error("sweep lease", "error", err)
	}
	for _, t := range ack {
		wf, ok := s.Store.LoadWorkflow(t.WorkflowID)
		if !ok {
			continue
		}
		// A conflict means somebody else moved the task; the next sweep sees the
		// new state. This is the normal path under concurrency, not an error.
		if _, err := s.Store.AwaitHuman(t.ID); err != nil {
			continue
		}
		if _, err := s.emit(ctx, wf.OrgID, wf, "task.awaiting_human", t.Key, "", "ack_timeout", t.Assignee); err != nil {
			slog.Error("emit awaiting_human", "task", t.ID, "error", err)
		}
		if err := s.refreshBlocked(ctx, wf); err != nil {
			slog.Error("refresh blocked", "workflow", wf.ID, "error", err)
		}
	}

	// A task that was acknowledged keeps its owner when it goes quiet. Taking it
	// back would throw away everything the agent already produced; the state is a
	// signal for a person, not a transition.
	silent, err := s.Store.SweepTasks(store.TaskSweep{
		States:        []string{store.TaskInProgress},
		LeaseBefore:   &now,
		StalledNotSet: true,
	})
	if err != nil {
		slog.Error("sweep silence", "error", err)
	}
	for _, t := range silent {
		wf, ok := s.Store.LoadWorkflow(t.WorkflowID)
		if !ok {
			continue
		}
		assignee := t.Assignee
		err := s.Store.UpdateTask(t.ID, store.TaskInProgress, t.Seq, func(cur *store.Task) {
			cur.Stalled = true
			cur.UpdatedAt = s.Now()
		})
		if err != nil {
			continue
		}
		if _, err := s.emit(ctx, wf.OrgID, wf, "task.stalled", t.Key, "", assignee, "engine"); err != nil {
			slog.Error("emit stalled", "task", t.ID, "error", err)
		}
		if err := s.refreshBlocked(ctx, wf); err != nil {
			slog.Error("refresh blocked", "workflow", wf.ID, "error", err)
		}
	}
}

// runningInstances lists the instances that can still move. The seam lets a
// unit test drive the sweep without a database; production reads bu_workflows
// through the sweep_state index.
func (s *Service) runningInstances(ctx context.Context) ([]*store.Workflow, error) {
	if s.instances != nil {
		return s.instances(ctx)
	}
	return s.runningWorkflows(ctx)
}

// runningWorkflows lists instances that can still move.
func (s *Service) runningWorkflows(ctx context.Context) ([]*store.Workflow, error) {
	cur, err := s.DB.Collection("bu_workflows").Find(ctx, bson.M{"state": "running"})
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	var out []*store.Workflow
	for cur.Next(ctx) {
		var wf store.Workflow
		if err := cur.Decode(&wf); err == nil {
			out = append(out, &wf)
		}
	}
	return out, cur.Err()
}

// sweepBatch bounds one tick's share of a sweep. The cursor below walks the
// candidate set in pages, so a backlog of a few thousand tasks is judged over
// several ticks instead of inside one 5-second window (PO tail-optimisation,
// §25.5: the spike, not the average, was what missed AC-1).
const sweepBatch = 200

// breachCommitments writes commitment.breached for tasks whose due date passed.
//
// One page per tick: at most sweepBatch candidates are decoded, and only the
// workflows those candidates belong to are loaded, each once, by id. The cursor
// carries the rest of the set to the next tick, so the per-tick cost stays flat
// as history grows instead of scaling with it.
func (s *Service) breachCommitments(ctx context.Context) {
	candidates, err := s.Store.SweepTasksAfter(store.TaskSweep{
		States: []string{
			store.TaskReady, store.TaskInProgress, store.TaskPending, store.TaskAwaitingHuman,
		},
		NoBreach: true,
	}, s.breachCursor, sweepBatch)
	if err != nil {
		slog.Error("sweep commitments", "error", err)
		return
	}
	if len(candidates) == 0 {
		s.breachCursor = ""
		return
	}
	start := time.Now()
	s.breachCursor = candidates[len(candidates)-1].ID
	if len(candidates) < sweepBatch {
		// A short page is the end of the set: the next tick starts over.
		s.breachCursor = ""
	}

	// The page's grouping is bounded by sweepBatch; the maps are reused so a
	// steady state allocates nothing beyond the page itself.
	byWorkflow := s.breachByWorkflow
	if byWorkflow == nil {
		byWorkflow = make(map[string][]*store.Task, sweepBatch/4)
	}
	clear(byWorkflow)
	workflows := s.breachWorkflows
	if workflows == nil {
		workflows = make(map[string]*store.Workflow, sweepBatch/4)
	}
	clear(workflows)
	versions := s.breachVersions[:0]

	// A unit test injects the running set; production resolves each distinct
	// workflow of the page by id, so the read is bounded by the page and not by
	// the number of instances in the system.
	var injected map[string]*store.Workflow
	if s.instances != nil {
		all, err := s.instances(ctx)
		if err != nil {
			slog.Error("list running workflows", "error", err)
			return
		}
		injected = make(map[string]*store.Workflow, len(all))
		for _, wf := range all {
			injected[wf.ID] = wf
		}
	}
	load := func(id string) *store.Workflow {
		if wf, ok := workflows[id]; ok {
			return wf
		}
		var wf *store.Workflow
		if injected != nil {
			wf = injected[id]
		} else if loaded, ok := s.Store.LoadWorkflow(id); ok && loaded.State == "running" {
			wf = loaded
		}
		workflows[id] = wf
		return wf
	}
	for _, t := range candidates {
		wf := load(t.WorkflowID)
		if wf == nil {
			continue
		}
		if _, seen := byWorkflow[wf.ID]; !seen {
			versions = append(versions, wf.VersionID)
		}
		byWorkflow[wf.ID] = append(byWorkflow[wf.ID], t)
	}
	s.breachByWorkflow, s.breachWorkflows, s.breachVersions = byWorkflow, workflows, versions
	if len(byWorkflow) == 0 {
		return
	}

	tables, err := s.commitmentTables(ctx, versions)
	if err != nil {
		// The versions that loaded are still judged; the rest are retried on the
		// next sweep because a load error is not cached.
		slog.Error("load commitments", "error", err)
	}
	slog.Debug("sweep", "phase", "breach", "candidates", len(candidates), "elapsed", time.Since(start))
	for wfID, tasks := range byWorkflow {
		wf := workflows[wfID]
		table := tables[wf.VersionID]
		for _, t := range tasks {
			if !table.breached(t.Key, wf.StartedAt, s.Now()) {
				continue
			}
			at := s.Now()
			if err := s.Store.UpdateTask(t.ID, t.State, t.Seq, func(cur *store.Task) {
				cur.BreachedAt = &at
				cur.UpdatedAt = at
			}); err != nil {
				continue
			}
			if _, err := s.emit(ctx, wf.OrgID, wf, "commitment.breached", t.Key, "", "due", "engine"); err != nil {
				slog.Error("emit commitment.breached", "task", t.ID, "error", err)
			}
		}
	}
}
