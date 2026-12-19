package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/dispatch"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
)

// SurfaceTaskRedispatch is the action surface's redispatch: the same move a
// person makes, permitted to the operator and recorded once.
func (s *Service) SurfaceTaskRedispatch(ctx context.Context, agentID, orgID, taskID string) (res *TaskResult, err error) {
	ctx = WithOperator(ctx, orgID)
	actor := PrincipalAgent + agentID
	rec := store.ActionRecord{
		OrgID: orgID, Actor: actor, Action: "redispatch",
		ObjectType: "task", ObjectID: taskID,
	}
	detail := map[string]any{}
	defer func() {
		if res != nil && res.Workflow != nil && rec.BUID == "" {
			rec.BUID = res.Workflow.BUID
		}
		err = s.recordOutcome(ctx, &rec, err, detail)
	}()
	if !s.isOperator(ctx, actor, orgID) {
		return nil, forbiddenOperator()
	}
	if _, wf, ok := s.taskWorkflow(taskID); ok && wf != nil {
		rec.BUID = wf.BUID
	}
	res, err = s.Redispatch(ctx, orgID, taskID, actor)
	return res, err
}

// SurfaceTaskResume is the action surface's resume: it wakes a stalled
// in-progress task's own session, permitted to the operator and recorded once.
func (s *Service) SurfaceTaskResume(ctx context.Context, agentID, orgID, taskID string) (res *TaskResult, err error) {
	ctx = WithOperator(ctx, orgID)
	actor := PrincipalAgent + agentID
	rec := store.ActionRecord{
		OrgID: orgID, Actor: actor, Action: "resume",
		ObjectType: "task", ObjectID: taskID,
	}
	detail := map[string]any{}
	defer func() {
		if res != nil && res.Workflow != nil && rec.BUID == "" {
			rec.BUID = res.Workflow.BUID
		}
		err = s.recordOutcome(ctx, &rec, err, detail)
	}()
	if !s.isOperator(ctx, actor, orgID) {
		return nil, forbiddenOperator()
	}
	if _, wf, ok := s.taskWorkflow(taskID); ok && wf != nil {
		rec.BUID = wf.BUID
	}
	res, err = s.ResumeStalled(ctx, orgID, taskID, actor)
	return res, err
}

// SurfaceTaskReassign hands a task to another seat of the same unit: the seat
// override, a fresh dispatch message, and a compare-and-set that puts the task
// back in assigned for the new assignee.
func (s *Service) SurfaceTaskReassign(ctx context.Context, agentID, orgID, taskID, toSeat, reason string) (res *TaskResult, err error) {
	ctx = WithOperator(ctx, orgID)
	actor := PrincipalAgent + agentID
	rec := store.ActionRecord{
		OrgID: orgID, Actor: actor, Action: "reassign",
		ObjectType: "task", ObjectID: taskID, Reason: trimmedReason(reason),
	}
	detail := map[string]any{}
	defer func() {
		if res != nil && res.Workflow != nil && rec.BUID == "" {
			rec.BUID = res.Workflow.BUID
		}
		err = s.recordOutcome(ctx, &rec, err, detail)
	}()
	if !s.isOperator(ctx, actor, orgID) {
		return nil, forbiddenOperator()
	}
	if trimmedReason(reason) == "" {
		return nil, reasonRequiredProblem()
	}
	t, wf, ok := s.taskWorkflow(taskID)
	if !ok || t == nil || wf == nil || wf.OrgID != orgID {
		return nil, ErrNotFound
	}
	rec.BUID = wf.BUID
	def, wfSpec, derr := s.taskDefinition(ctx, wf, t.Key)
	if derr != nil || def == nil {
		return nil, ErrNotFound
	}
	if t.State != store.TaskAssigned && t.State != store.TaskInProgress {
		return nil, fmt.Errorf("%w: task is %s", ErrConflict, t.State)
	}
	seat := strings.TrimPrefix(strings.TrimSpace(toSeat), "role:")
	fromSeat := seatOf(def, t)
	if seat == "" || seat == fromSeat {
		return nil, problem("bad_parameter", "to_seat must name another role of this unit", map[string]any{"field": "to_seat"})
	}
	kinds, kerr := s.roleKinds(ctx, orgID, wf.BUID)
	if kerr != nil {
		return nil, kerr
	}
	if _, exists := kinds[seat]; !exists {
		return nil, problem("bad_parameter", "to_seat must name another role of this unit", map[string]any{"field": "to_seat"})
	}
	detail["from_seat"] = fromSeat
	detail["to_seat"] = seat
	agents, err := s.agentBindings(ctx, orgID, wf.BUID, seat)
	if err != nil {
		return nil, err
	}
	if len(agents) == 0 {
		return nil, ErrNoAssignee
	}
	now := s.todoClock()
	attempt := t.DispatchAttempts + 1
	target := agents[t.DispatchAttempts%len(agents)]
	if s.Bus == nil {
		s.noteDispatchFailure(ctx, taskID, t.Seq, ErrDispatchFailed)
		return nil, ErrDispatchFailed
	}
	msg := s.buildTaskMessage(wf, t, def,
		renderTaskBrief(wf, t, def, wfSpec, s.upstreamSummaries(ctx, wf, def), s.roleManual(ctx, orgID, wf.BUID, seat)),
		attempt, now)
	msg.AgentID = target
	// Move the task before posting: an online agent may report started the instant
	// the reassignment message arrives, and that report needs the new seat.
	prev := cloneTaskSnapshot(t)
	lease := now.Add(s.ackLease())
	if err := s.Store.UpdateTask(taskID, t.State, t.Seq, func(cur *store.Task) {
		cur.Seat = seat
		cur.State = store.TaskAssigned
		cur.Assignee = PrincipalAgent + target
		cur.LeaseUntil = &lease
		cur.DispatchedAt = &now
		cur.DispatchAttempts++
		cur.DispatchError = ""
		cur.Stalled = false
		cur.DispatchID = msg.MessageID
		cur.AckedAt = nil
		cur.AwaitingCause, cur.AwaitingBy, cur.AwaitingAt = "", "", nil
		if r := lastRound(cur); r != nil {
			r.DispatchedAt = &now
		}
		cur.LastActivityAt = &now
		cur.UpdatedAt = now
	}); err != nil {
		if errors.Is(err, store.ErrConflict) {
			return nil, fmt.Errorf("%w: %v", ErrConflict, err)
		}
		if errors.Is(err, store.ErrNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if perr := s.Bus.PostInbound(ctx, msg); perr != nil {
		s.revertDispatch(taskID, msg.MessageID, PrincipalAgent+target, prev, ErrDispatchFailed, s.Now(), false)
		return nil, ErrDispatchFailed
	}
	if _, err := s.emit(ctx, orgID, wf, "task.assigned", t.Key, "", "reassign", actor); err != nil {
		return nil, err
	}
	if err := s.refreshBlocked(ctx, wf); err != nil {
		return nil, err
	}
	res, err = s.TaskDetail(ctx, orgID, taskID)
	return res, err
}

// SurfaceTaskRaiseLimit raises the task's rework cap by one. The override lives
// on the task row, so the definition and every other instance are untouched.
func (s *Service) SurfaceTaskRaiseLimit(ctx context.Context, agentID, orgID, taskID, reason string) (res *TaskResult, err error) {
	ctx = WithOperator(ctx, orgID)
	actor := PrincipalAgent + agentID
	rec := store.ActionRecord{
		OrgID: orgID, Actor: actor, Action: "raise_limit",
		ObjectType: "task", ObjectID: taskID, Reason: trimmedReason(reason),
	}
	detail := map[string]any{}
	defer func() {
		if res != nil && res.Workflow != nil && rec.BUID == "" {
			rec.BUID = res.Workflow.BUID
		}
		err = s.recordOutcome(ctx, &rec, err, detail)
	}()
	if !s.isOperator(ctx, actor, orgID) {
		return nil, forbiddenOperator()
	}
	if trimmedReason(reason) == "" {
		return nil, reasonRequiredProblem()
	}
	t, wf, ok := s.taskWorkflow(taskID)
	if !ok || t == nil || wf == nil || wf.OrgID != orgID {
		return nil, ErrNotFound
	}
	rec.BUID = wf.BUID
	def, _, derr := s.taskDefinition(ctx, wf, t.Key)
	if derr != nil {
		return nil, derr
	}
	limit, capped := reworkCapOf(def, t)
	if !capped {
		return nil, problem("no_rework_limit", "the task has no rework limit to raise", nil)
	}
	next := limit + 1
	detail["from_limit"] = limit
	detail["to_limit"] = next
	now := s.todoClock()
	if err := s.Store.UpdateTask(taskID, t.State, t.Seq, func(cur *store.Task) {
		v := next
		cur.ReworkLimit = &v
		cur.UpdatedAt = now
	}); err != nil {
		if errors.Is(err, store.ErrConflict) {
			return nil, fmt.Errorf("%w: %v", ErrConflict, err)
		}
		if errors.Is(err, store.ErrNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	res, err = s.TaskDetail(ctx, orgID, taskID)
	return res, err
}

// SurfaceTaskUnstall clears a stalled in-progress task's silence mark, renews
// its lease and keeps its assignee.
func (s *Service) SurfaceTaskUnstall(ctx context.Context, agentID, orgID, taskID, reason string) (res *TaskResult, err error) {
	ctx = WithOperator(ctx, orgID)
	actor := PrincipalAgent + agentID
	rec := store.ActionRecord{
		OrgID: orgID, Actor: actor, Action: "unstall",
		ObjectType: "task", ObjectID: taskID, Reason: trimmedReason(reason),
	}
	detail := map[string]any{}
	defer func() {
		if res != nil && res.Workflow != nil && rec.BUID == "" {
			rec.BUID = res.Workflow.BUID
		}
		err = s.recordOutcome(ctx, &rec, err, detail)
	}()
	if !s.isOperator(ctx, actor, orgID) {
		return nil, forbiddenOperator()
	}
	if trimmedReason(reason) == "" {
		return nil, reasonRequiredProblem()
	}
	t, wf, ok := s.taskWorkflow(taskID)
	if !ok || t == nil || wf == nil || wf.OrgID != orgID {
		return nil, ErrNotFound
	}
	rec.BUID = wf.BUID
	if t.State != store.TaskInProgress {
		return nil, fmt.Errorf("%w: task is %s", ErrConflict, t.State)
	}
	if _, err := s.Store.Unstall(taskID, s.workLease()); err != nil {
		if errors.Is(err, store.ErrConflict) {
			return nil, problem("task_not_stalled", "the task is not stalled", nil)
		}
		if errors.Is(err, store.ErrNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if _, err := s.emit(ctx, orgID, wf, "task.unstalled", t.Key, "", "unstall", actor); err != nil {
		return nil, err
	}
	res, err = s.TaskDetail(ctx, orgID, taskID)
	return res, err
}

// SurfaceTaskStop stops the running session of an in-progress task: it posts
// /stop to the task's conversation and moves the task to awaiting_human with
// awaiting_cause=stopped, keeping the assignee and the dispatch count.
func (s *Service) SurfaceTaskStop(ctx context.Context, agentID, orgID, taskID, reason string) (res *TaskResult, err error) {
	ctx = WithOperator(ctx, orgID)
	actor := PrincipalAgent + agentID
	rec := store.ActionRecord{
		OrgID: orgID, Actor: actor, Action: "stop",
		ObjectType: "task", ObjectID: taskID, Reason: trimmedReason(reason),
	}
	detail := map[string]any{}
	defer func() {
		if res != nil && res.Workflow != nil && rec.BUID == "" {
			rec.BUID = res.Workflow.BUID
		}
		err = s.recordOutcome(ctx, &rec, err, detail)
	}()
	if !s.isOperator(ctx, actor, orgID) {
		return nil, forbiddenOperator()
	}
	if trimmedReason(reason) == "" {
		return nil, reasonRequiredProblem()
	}
	t, wf, ok := s.taskWorkflow(taskID)
	if !ok || t == nil || wf == nil || wf.OrgID != orgID {
		return nil, ErrNotFound
	}
	rec.BUID = wf.BUID
	if t.State != store.TaskInProgress || !strings.HasPrefix(t.Assignee, PrincipalAgent) {
		return nil, fmt.Errorf("%w: task is %s", ErrConflict, t.State)
	}
	if s.Bus == nil {
		return nil, ErrDispatchFailed
	}
	now := s.todoClock()
	msg := dispatch.Message{
		UserID:    strings.TrimPrefix(wf.OrgID, PrincipalUser),
		AgentID:   strings.TrimPrefix(t.Assignee, PrincipalAgent),
		SessionID: "bu:" + wf.ID + ":" + t.ID,
		Channel:   "bu",
		ChatID:    t.ID,
		SenderID:  "bu:" + wf.BUID,
		MessageID: fmt.Sprintf("bu:%s:stop:%d", t.ID, t.DispatchAttempts),
		Content:   "/stop",
		Metadata: map[string]any{
			"source": "bu",
			"bu": map[string]any{
				"bu_id":       wf.BUID,
				"workflow_id": wf.ID,
				"workflow":    wf.WorkflowID,
				"task_id":     t.ID,
				"task_key":    t.Key,
			},
		},
		Timestamp: now,
	}
	if perr := s.Bus.PostInbound(ctx, msg); perr != nil {
		return nil, ErrDispatchFailed
	}
	if err := s.Store.UpdateTask(taskID, t.State, t.Seq, func(cur *store.Task) {
		cur.State = store.TaskAwaitingHuman
		cur.AwaitingCause = store.AwaitStopped
		cur.AwaitingBy = actor
		at := now
		cur.AwaitingAt = &at
		cur.LeaseUntil = nil
		cur.Stalled = false
		cur.LastActivityAt = &at
		cur.UpdatedAt = now
	}); err != nil {
		if errors.Is(err, store.ErrConflict) {
			return nil, fmt.Errorf("%w: %v", ErrConflict, err)
		}
		if errors.Is(err, store.ErrNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if _, err := s.emit(ctx, orgID, wf, "task.awaiting_human", t.Key, "", "stopped", actor); err != nil {
		return nil, err
	}
	if err := s.refreshBlocked(ctx, wf); err != nil {
		return nil, err
	}
	res, err = s.TaskDetail(ctx, orgID, taskID)
	return res, err
}

// taskWorkflow loads a task and the instance it belongs to.
func (s *Service) taskWorkflow(taskID string) (*store.Task, *store.Workflow, bool) {
	if s.Store == nil {
		return nil, nil, false
	}
	t, ok := s.Store.LoadTask(taskID)
	if !ok {
		return nil, nil, false
	}
	wf, ok := s.Store.LoadWorkflow(t.WorkflowID)
	if !ok {
		return t, nil, false
	}
	return t, wf, true
}
