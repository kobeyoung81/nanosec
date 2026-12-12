package service

import (
	"context"
	"strings"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/todo"
)

// todoTransfer hands a todo to another unit. The item stays where it is until
// the target accepts; its status goes back to triage and the previous one is
// remembered, so a return restores exactly what it was (AC-24/26).
func (s *Service) todoTransfer(ctx context.Context, t *store.Todo, principal string, role todo.Role, in TodoActionInput) (*TodoView, error) {
	repo := s.todosRepo()
	if t.Transfer != nil && t.Transfer.State == "pending" {
		return nil, todoTransferConflict("source", "pending")
	}
	if t.BatchID != "" {
		return nil, todoTransferConflict("source", "in_batch")
	}
	// Only a row still in front of a decision can change units: triage, triaged
	// or schedulable. Everything else keeps its status and its owner (FR-7).
	switch todo.Status(t.Status) {
	case todo.StatusTriage, todo.StatusTriaged, todo.StatusSchedulable:
	default:
		return nil, todoIllegal(t.Status, string(todo.ActionTransfer))
	}
	unit := strings.SplitN(strings.TrimSpace(in.TargetUnit), "/", 2)
	if len(unit) != 2 || unit[0] == "" || unit[1] == "" {
		return nil, todoField("target_unit")
	}
	targetOrg, targetBU := unit[0], unit[1]
	if targetOrg == t.OrgID && targetBU == t.BUID {
		return nil, todoField("target_unit")
	}
	if _, ok, err := s.todoUnit(ctx, targetOrg, targetBU); err != nil {
		return nil, err
	} else if !ok {
		return nil, todoNotFound()
	}
	now := s.todoClock()
	err := repo.CAS(ctx, t.ID, t.Rev, func(cur *store.Todo) {
		from := cur.Status
		cur.Transfer = &store.TodoTransfer{
			State: "pending", SourceOrg: cur.OrgID, SourceBU: cur.BUID,
			TargetOrg: targetOrg, TargetBU: targetBU, BeforeStatus: from,
			Reason: strings.TrimSpace(in.Reason), Actor: principal, At: now,
		}
		cur.Status = string(todo.StatusTriage)
		openTriage(cur, principal, now)
		cur.UpdatedBy, cur.UpdatedAt = principal, now
		appendChange(cur, now, "ownership", string(todo.ActionTransfer), principal, strings.TrimSpace(in.Reason), from, cur.Status,
			map[string]any{"target_unit": targetOrg + "/" + targetBU, "before_status": from})
		appendChange(cur, now, "status", string(todo.ActionTransfer), principal, "", from, cur.Status, nil)
	})
	if err != nil {
		return nil, err
	}
	return s.todoViewDirect(ctx, t.ID, role, t.OrgID+"/"+t.BUID)
}

// todoAccept moves the todo into the target unit: new owner, new number, and
// the origin kept so the old number still resolves (AC-25/48).
func (s *Service) todoAccept(ctx context.Context, t *store.Todo, principal string, role todo.Role) (*TodoView, error) {
	repo := s.todosRepo()
	tr := t.Transfer
	if tr == nil || tr.State != "pending" {
		return nil, todoTransferConflict("target", "not_pending")
	}
	number, err := repo.NextNumber(ctx, tr.TargetOrg, tr.TargetBU)
	if err != nil {
		return nil, err
	}
	now := s.todoClock()
	err = repo.CAS(ctx, t.ID, t.Rev, func(cur *store.Todo) {
		fromUnit := cur.OrgID + "/" + cur.BUID
		from := cur.Status
		cur.OrgID, cur.BUID, cur.Number = tr.TargetOrg, tr.TargetBU, int(number)
		cur.Origin = &store.TodoOrigin{
			OrgID: tr.SourceOrg, BUID: tr.SourceBU, Number: t.Number,
			AcceptedAt: now, AcceptedBy: principal,
		}
		cur.Transfer.State = "accepted"
		cur.Status = string(todo.StatusTriage)
		openTriage(cur, principal, now)
		cur.UpdatedBy, cur.UpdatedAt = principal, now
		appendChange(cur, now, "ownership", string(todo.ActionAccept), principal, tr.Reason, fromUnit, cur.OrgID+"/"+cur.BUID,
			map[string]any{"before_status": tr.BeforeStatus, "number": int(number), "origin_number": t.Number})
		appendChange(cur, now, "status", string(todo.ActionAccept), principal, "", from, cur.Status, nil)
	})
	if err != nil {
		return nil, err
	}
	return s.todoViewDirect(ctx, t.ID, role, t.OrgID+"/"+t.BUID)
}

// todoReturn sends a pending hand-over back to its unit with a reason.
func (s *Service) todoReturn(ctx context.Context, t *store.Todo, principal string, role todo.Role, in TodoActionInput) (*TodoView, error) {
	repo := s.todosRepo()
	tr := t.Transfer
	if tr == nil || tr.State != "pending" {
		return nil, todoTransferConflict("target", "not_pending")
	}
	now := s.todoClock()
	err := repo.CAS(ctx, t.ID, t.Rev, func(cur *store.Todo) {
		from := cur.Status
		cur.Status = tr.BeforeStatus
		cur.Transfer.State = "returned"
		cur.Transfer.ReturnedReason = strings.TrimSpace(in.Reason)
		cur.UpdatedBy, cur.UpdatedAt = principal, now
		appendChange(cur, now, "ownership", string(todo.ActionReturn), principal, strings.TrimSpace(in.Reason), from, cur.Status,
			map[string]any{"returned_reason": strings.TrimSpace(in.Reason), "before_status": tr.BeforeStatus})
		appendChange(cur, now, "status", string(todo.ActionReturn), principal, "", from, cur.Status, nil)
	})
	if err != nil {
		return nil, err
	}
	return s.todoViewDirect(ctx, t.ID, role, t.OrgID+"/"+t.BUID)
}
