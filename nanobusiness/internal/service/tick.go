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
	for _, t := range s.Store.ListTasks(func(t *store.Task) bool {
		return t.State == store.TaskAssigned && t.LeaseUntil != nil && !t.LeaseUntil.After(now)
	}) {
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
	for _, t := range s.Store.ListTasks(func(t *store.Task) bool {
		return t.State == store.TaskInProgress && !t.Stalled && t.LeaseUntil != nil && !t.LeaseUntil.After(now)
	}) {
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

// runningWorkflows lists instances that can still move.
func (s *Service) runningWorkflows(ctx context.Context) []*store.Workflow {
	cur, err := s.DB.Collection("bu_workflows").Find(ctx, bson.M{"state": "running"})
	if err != nil {
		slog.Error("list running workflows", "error", err)
		return nil
	}
	defer cur.Close(ctx)
	var out []*store.Workflow
	for cur.Next(ctx) {
		var wf store.Workflow
		if err := cur.Decode(&wf); err == nil {
			out = append(out, &wf)
		}
	}
	return out
}

func (s *Service) breachCommitments(ctx context.Context) {
	for _, wf := range s.runningWorkflows(ctx) {
		wfSpec, err := s.workflowSpec(ctx, wf)
		if err != nil {
			continue
		}
		facts, err := s.factsFor(ctx, wf)
		if err != nil {
			continue
		}
		for _, t := range s.Store.ListTasks(func(t *store.Task) bool {
			return t.WorkflowID == wf.ID && t.BreachedAt == nil &&
				(t.State == store.TaskReady || t.State == store.TaskInProgress ||
					t.State == store.TaskPending || t.State == store.TaskAwaitingHuman)
		}) {
			def := defByID(wfSpec, t.Key)
			if def == nil {
				continue
			}
			reason := breachReason(t, def, facts, s.Now())
			if reason == nil {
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
