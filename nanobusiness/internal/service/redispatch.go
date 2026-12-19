package service

import (
	"context"
	"fmt"
	"log/slog"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
)

// redispatchMax is how many times a person may send the same task again before
// the only options left are reassigning it or ending the run.
const redispatchMax = 5

// Redispatch is the one human action on a task that timed out: it sends the
// agent a short note and starts the receipt clock again.
func (s *Service) Redispatch(ctx context.Context, orgID, taskID, actor string) (*TaskResult, error) {
	t, ok := s.Store.LoadTask(taskID)
	if !ok {
		return nil, ErrNotFound
	}
	wf, ok := s.Store.LoadWorkflow(t.WorkflowID)
	if !ok || wf.OrgID != orgID {
		return nil, ErrNotFound
	}
	def, _, err := s.taskDefinition(ctx, wf, t.Key)
	if err != nil || def == nil {
		return nil, ErrNotFound
	}
	// Only a person sends a message again: an agent that missed its own task
	// cannot give itself another round. The action surface's operator is the
	// exception, because it acts for a person and carries the mark.
	operator := s.isOperator(ctx, actor, orgID)
	if IsAgent(actor) && !operator {
		return nil, fmt.Errorf("%w: only a person may redispatch", ErrForbidden)
	}
	if !operator {
		bound, err := s.anyBound(ctx, orgID, wf.BUID, actor)
		if err != nil {
			return nil, err
		}
		if !bound {
			return nil, fmt.Errorf("%w: not bound to this unit", ErrForbidden)
		}
	}
	if t.State != store.TaskAwaitingHuman {
		return nil, fmt.Errorf("%w: task is %s", ErrConflict, t.State)
	}
	// attempts is the number of messages already delivered; the first one does
	// not use up a redispatch.
	if t.DispatchAttempts-1 >= redispatchMax {
		return nil, ErrRedispatchExhausted
	}
	role := seatOf(def, t)
	agents, err := s.agentBindings(ctx, orgID, wf.BUID, role)
	if err != nil {
		return nil, err
	}
	if len(agents) == 0 {
		return nil, ErrNoAssignee
	}
	next := agents[t.DispatchAttempts%len(agents)]
	attempt := t.DispatchAttempts + 1

	// Deliver first, then move the task: the other order leaves a task that looks
	// dispatched with no message behind it, and then nobody ever knows. The cost
	// is a duplicate note under a race, and the message id is the same, so the
	// bus can drop the copy.
	if s.Bus == nil {
		s.noteDispatchFailure(ctx, taskID, t.Seq, ErrDispatchFailed)
		return nil, ErrDispatchFailed
	}
	msg := s.buildTaskMessage(wf, t, def, renderRedispatchNote(wf, t, def, attempt), attempt, s.Now())
	msg.AgentID = next
	if perr := s.Bus.PostInbound(ctx, msg); perr != nil {
		s.noteDispatchFailure(ctx, taskID, t.Seq, perr)
		return nil, ErrDispatchFailed
	}
	if _, err := s.Store.Reassign(taskID, PrincipalAgent+next, s.ackLease(), msg.MessageID); err != nil {
		slog.Warn("redispatch raced", "task", taskID)
		return nil, fmt.Errorf("%w: %v", ErrConflict, err)
	}
	if _, err := s.emit(ctx, wf.OrgID, wf, "task.redispatched", t.Key, "", "manual", actor); err != nil {
		return nil, err
	}
	if err := s.refreshBlocked(ctx, wf); err != nil {
		return nil, err
	}
	return s.TaskDetail(ctx, orgID, taskID)
}

// noteDispatchFailure keeps the reason the button did nothing visible: the task
// stays awaiting_human and keeps its count, so a person can try again.
func (s *Service) noteDispatchFailure(ctx context.Context, taskID string, seq int64, cause error) {
	state := store.TaskAwaitingHuman
	if t, ok := s.Store.LoadTask(taskID); ok {
		state = t.State
	}
	err := s.Store.UpdateTask(taskID, state, seq, func(cur *store.Task) {
		cur.DispatchError = cause.Error()
		cur.UpdatedAt = s.Now()
	})
	if err != nil {
		slog.Warn("record dispatch failure", "task", taskID, "error", err)
	}
}

// anyBound answers whether a person is bound to any role of this unit.
func (s *Service) anyBound(ctx context.Context, orgID, buID, principal string) (bool, error) {
	if s.seams != nil && s.seams.Bound != nil {
		return s.seams.Bound(ctx, orgID, buID, "", principal)
	}
	if s.DB == nil {
		return false, nil
	}
	n, err := s.DB.Collection("bu_role_bindings").CountDocuments(ctx, bson.M{
		"org_id": orgID, "bu_id": buID, "principal": principal,
	})
	if err != nil {
		return false, err
	}
	return n > 0, nil
}
