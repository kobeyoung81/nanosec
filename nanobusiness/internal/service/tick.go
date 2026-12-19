package service

import (
	"context"
	"log/slog"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
)

// Tick is the engine's only background loop. It does four things, all of them
// repairs a request cannot make on its own:
//
//  1. a dispatched task nobody acknowledged goes to a person (awaiting_human),
//     and a task that was acknowledged but went quiet goes to a person with the
//     stall mark; neither sweeps work back out of the task on its own;
//  2. a commitment whose due date passed writes commitment.breached once;
//  3. a dispatch that failed is retried a few times.
//  4. a backlog batch whose run already ended is settled, when the completion
//     hook did not run (a crash, a restart, an instance ended elsewhere).
//
// It never invents work: a task only moves the way the definition says.
func (s *Service) Tick(ctx context.Context) {
	now := s.Now()
	s.releaseExpired(ctx)
	s.breachCommitments(ctx)
	s.retryDispatch(ctx, now)
	s.sweepTodos(ctx)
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

	// A task that was acknowledged and then went quiet becomes waiting-for-human
	// with the stall mark: the silence window is the lease, and a person decides
	// whether to resume it in place or reassign it. It keeps its owner and its
	// last activity time (going quiet is not activity).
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
		if _, err := s.Store.SilenceOut(t.ID); err != nil {
			continue
		}
		if _, err := s.emit(ctx, wf.OrgID, wf, "task.stalled", t.Key, "", assignee, "engine"); err != nil {
			slog.Error("emit stalled", "task", t.ID, "error", err)
		}
		if _, err := s.emit(ctx, wf.OrgID, wf, "task.awaiting_human", t.Key, "", store.AwaitSilenceTimeout, assignee); err != nil {
			slog.Error("emit silence awaiting_human", "task", t.ID, "error", err)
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

// breachCommitments writes commitment.breached for tasks whose due date passed.
//
// The cost is one indexed query for the candidates, one for the running
// instances, and one definition read per version (cached) — not one task-table
// scan per instance. Everything after the two queries is in memory.
func (s *Service) breachCommitments(ctx context.Context) {
	candidates, err := s.breachCandidates()
	if err != nil {
		slog.Error("sweep commitments", "error", err)
		return
	}
	if len(candidates) == 0 {
		return
	}
	instances, err := s.runningInstances(ctx)
	if err != nil {
		slog.Error("list running workflows", "error", err)
		return
	}
	running := make(map[string]*store.Workflow, len(instances))
	for _, wf := range instances {
		running[wf.ID] = wf
	}
	// Grouping is what removes the multiplication: a task whose instance is not
	// running is dropped here, and each version is asked for its table once.
	byWorkflow := map[string][]*store.Task{}
	var versionIDs []string
	seenVersion := map[string]bool{}
	for _, t := range candidates {
		wf, ok := running[t.WorkflowID]
		if !ok {
			continue
		}
		byWorkflow[wf.ID] = append(byWorkflow[wf.ID], t)
		if !seenVersion[wf.VersionID] {
			seenVersion[wf.VersionID] = true
			versionIDs = append(versionIDs, wf.VersionID)
		}
	}
	if len(byWorkflow) == 0 {
		return
	}
	tables, err := s.commitmentTables(ctx, versionIDs)
	if err != nil {
		// The versions that loaded are still judged; the rest are retried on the
		// next sweep because a load error is not cached.
		slog.Error("load commitments", "error", err)
	}
	for wfID, tasks := range byWorkflow {
		wf := running[wfID]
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

// breachCandidates is one read of every unfinished task that has not breached
// yet. It deliberately does not filter by instance state: the running set does
// that in memory, exactly where the old loop did.
func (s *Service) breachCandidates() ([]*store.Task, error) {
	return s.Store.SweepTasks(store.TaskSweep{
		States: []string{
			store.TaskReady, store.TaskInProgress, store.TaskPending, store.TaskAwaitingHuman,
		},
		NoBreach: true,
	})
}
