package service

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
)

// ResumeStalled sends a stalled task's own session a continue note. It accepts
// the silence-timeout handoff (awaiting_human + stalled) and the older
// in-progress + stalled rows; both go back to in_progress under the same
// assignee, with the silence mark cleared and the work lease renewed.
func (s *Service) ResumeStalled(ctx context.Context, orgID, taskID, actor string) (*TaskResult, error) {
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
	// Only a person (or the action surface's operator acting for one) may wake
	// a stalled task; an agent that went quiet cannot give itself another note.
	operator := s.isOperator(ctx, actor, orgID)
	if IsAgent(actor) && !operator {
		return nil, fmt.Errorf("%w: only a person may resume", ErrForbidden)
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
	if !t.Stalled || (t.State != store.TaskInProgress && t.State != store.TaskAwaitingHuman) {
		return nil, fmt.Errorf("%w: task is %s", ErrConflict, t.State)
	}
	if !strings.HasPrefix(t.Assignee, PrincipalAgent) {
		return nil, fmt.Errorf("%w: task is %s", ErrConflict, t.State)
	}
	if t.DispatchAttempts-1 >= redispatchMax {
		return nil, ErrResumeExhausted
	}
	attempt := t.DispatchAttempts + 1

	// Deliver first, then move the task: the other order leaves a task that looks
	// awake with no message behind it. The message id is stable, so a race
	// produces a duplicate the bus can drop.
	if s.Bus == nil {
		s.noteDispatchFailure(ctx, taskID, t.Seq, ErrDispatchFailed)
		return nil, ErrDispatchFailed
	}
	msg := s.buildResumeMessage(wf, t, def, renderResumeNote(wf, t, def, attempt), attempt, s.Now())
	msg.AgentID = strings.TrimPrefix(t.Assignee, PrincipalAgent)
	// Move the task before posting: an online agent may report started the instant
	// the continue note arrives, and that report needs the fresh dispatch round.
	prev := cloneTaskSnapshot(t)
	if _, err := s.Store.ResumeStalled(taskID, s.workLease(), msg.MessageID); err != nil {
		slog.Warn("resume raced", "task", taskID)
		return nil, fmt.Errorf("%w: %v", ErrConflict, err)
	}
	if perr := s.Bus.PostInbound(ctx, msg); perr != nil {
		s.revertDispatch(taskID, msg.MessageID, t.Assignee, prev, perr, s.Now(), false)
		return nil, ErrDispatchFailed
	}
	if _, err := s.emit(ctx, wf.OrgID, wf, "task.resumed", t.Key, "", "stalled", actor); err != nil {
		return nil, err
	}
	if err := s.refreshBlocked(ctx, wf); err != nil {
		return nil, err
	}
	return s.TaskDetail(ctx, orgID, taskID)
}
