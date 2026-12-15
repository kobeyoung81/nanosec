package service

import (
	"context"
	"strings"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/todo"
)

// SurfaceTodoAct is the one write-record entrance for the nine todo actions on
// the action surface. The business decision still runs through TodoAct: this
// wrapper only turns on operator standing and records the outcome, success or
// failure, exactly once.
func (s *Service) SurfaceTodoAct(ctx context.Context, agentID, orgID, todoID string, a todo.Action, in TodoActionInput) (view *TodoView, err error) {
	ctx = WithOperator(ctx, orgID)
	actor := PrincipalAgent + agentID
	detail := map[string]any{}
	switch a {
	case todo.ActionDefer:
		if v := strings.TrimSpace(in.ReviewCondition); v != "" {
			detail["review_condition"] = v
		}
	case todo.ActionMerge:
		if in.TargetNumber > 0 {
			detail["target_number"] = in.TargetNumber
		}
	case todo.ActionTransfer:
		if v := strings.TrimSpace(in.TargetUnit); v != "" {
			detail["target_unit"] = v
		}
	case todo.ActionBatchAdd:
		if v := strings.TrimSpace(in.BatchID); v != "" {
			detail["batch_id"] = v
		}
	}
	rec := store.ActionRecord{
		OrgID: orgID, Actor: actor, Action: string(a),
		ObjectType: "todo", ObjectID: todoID,
		Reason: strings.TrimSpace(in.Reason),
	}
	defer func() {
		if view != nil {
			rec.BUID = view.BUID
		}
		err = s.recordOutcome(ctx, &rec, err, detail)
	}()
	if !s.isOperator(ctx, actor, orgID) {
		return nil, forbiddenOperator()
	}
	view, err = s.TodoAct(ctx, actor, todoID, a, in)
	return view, err
}
