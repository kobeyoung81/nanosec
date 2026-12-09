package service

import (
	"context"
	"log/slog"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
)

// Tick is the engine's only background loop. It does three things, all of them
// repairs a request cannot make on its own:
//
//  1. a claim whose lease ran out goes back to ready, with an event and a fresh
//     dispatch, so a crashed agent does not park a task forever;
//  2. a commitment whose due date passed writes commitment.breached once;
//  3. a dispatch that failed is retried a few times.
//
// It never invents work: a task only moves the way the definition says.
func (s *Service) Tick(ctx context.Context) {
	now := s.Now()
	s.releaseExpired(ctx)
	s.breachCommitments(ctx)
	s.retryDispatch(ctx, now)
}

func (s *Service) releaseExpired(ctx context.Context) {
	list := s.Store.ListTasks(func(t *store.Task) bool {
		return t.State == store.TaskInProgress && t.LeaseUntil != nil && !t.LeaseUntil.After(s.Now())
	})
	for _, t := range list {
		wf, ok := s.Store.LoadWorkflow(t.WorkflowID)
		if !ok {
			continue
		}
		assignee := t.Assignee
		err := s.Store.UpdateTask(t.ID, store.TaskInProgress, t.Seq, func(cur *store.Task) {
			cur.State = store.TaskReady
			cur.Assignee = ""
			cur.LeaseUntil = nil
			// A released lease is a new round too: without clearing the dispatch
			// bookkeeping, maybeDispatch below skips the task and a crashed agent
			// parks it at ready forever.
			cur.DispatchedAt = nil
			cur.DispatchError = ""
			cur.DispatchAttempts = 0
			cur.UpdatedAt = s.Now()
		})
		if err != nil {
			continue
		}
		if _, err := s.emit(ctx, wf.OrgID, wf, "task.lease_expired", t.Key, "", assignee, "engine"); err != nil {
			slog.Error("emit lease_expired", "task", t.ID, "error", err)
		}
		if err := s.refreshBlocked(ctx, wf); err != nil {
			slog.Error("refresh blocked", "workflow", wf.ID, "error", err)
		}
		s.maybeDispatch(ctx, wf, t.Key)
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
				(t.State == store.TaskReady || t.State == store.TaskInProgress || t.State == store.TaskPending)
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
