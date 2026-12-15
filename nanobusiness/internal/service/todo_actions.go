package service

import (
	"context"
	"errors"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/todo"
)

// TodoAct is the single entrance for every action: the HTTP route and the MCP
// tool both land here, so AC-13's refusal and AC-38's owner check cannot drift
// into two implementations.
func (s *Service) TodoAct(ctx context.Context, principal, id string, a todo.Action, in TodoActionInput) (*TodoView, error) {
	repo := s.todosRepo()
	if repo == nil {
		return nil, problem("storage_unavailable", "the backlog has no storage", nil)
	}
	t, err := repo.Load(ctx, id)
	if err != nil {
		return nil, mapLoadErr(err)
	}
	// Accepting and returning are the target unit's moves: the caller's standing
	// is read where the todo is going, not where it is.
	handover := a == todo.ActionAccept || a == todo.ActionReturn
	pending := t.Transfer != nil && t.Transfer.State == "pending"
	roleOrg, roleBU := t.OrgID, t.BUID
	if handover && pending {
		roleOrg, roleBU = t.Transfer.TargetOrg, t.Transfer.TargetBU
	}
	role, err := s.todoRole(ctx, principal, roleOrg, roleBU)
	if err != nil {
		return nil, err
	}
	// A pending row is also visible to the target unit; if the caller stands
	// there, authorization answers from that standing (a member gets
	// todo_not_owner for an owner-only move, not a missing-row answer).
	if role == todo.RoleNone && pending && !handover {
		if r, rerr := s.todoRole(ctx, principal, t.Transfer.TargetOrg, t.Transfer.TargetBU); rerr == nil && r != todo.RoleNone {
			role, roleOrg, roleBU = r, t.Transfer.TargetOrg, t.Transfer.TargetBU
		}
	}
	if role == todo.RoleNone {
		return nil, todoNotFound()
	}
	if !todo.Visible(t.Restricted, role) && !handover {
		return nil, todoNotFound()
	}
	// Authorization first, state second: AC-13 counts a state-shaped refusal of
	// an unauthorized action as a failure of the check. Only after the caller is
	// known to be allowed does a hand-over in flight turn the answer into a
	// conflict, so a stranger never learns the row exists (AC-39) and a member
	// never gets a state code for an owner-only move (AC-13).
	if err := todoAccess(role, a); err != nil {
		return nil, err
	}
	if handover && !pending {
		return nil, todoTransferConflict("target", "not_pending")
	}
	if pending && !handover {
		side := "source"
		if roleOrg == t.Transfer.TargetOrg && roleBU == t.Transfer.TargetBU {
			side = "target"
		}
		return nil, todoTransferConflict(side, "pending")
	}
	input := todo.Input{
		Reason: in.Reason, ReviewCondition: in.ReviewCondition, TargetNumber: in.TargetNumber,
		TargetUnit: in.TargetUnit, BatchID: in.BatchID, Rationale: in.Rationale, Evidence: in.Evidence,
		SuggestedAction: in.SuggestedAction, Restricted: in.Restricted,
	}
	if field, err := todo.Validate(a, input); err != nil {
		return nil, todoInputProblem(field)
	}
	if a == todo.ActionRestrict && in.Restricted == nil {
		return nil, todoField("restricted")
	}

	switch a {
	case todo.ActionRequestTriage:
		return s.todoRequestTriage(ctx, t, principal, role)
	case todo.ActionSuggest:
		return s.todoSuggest(ctx, t, principal, role, in)
	case todo.ActionCandidate:
		return s.todoCandidate(ctx, t, principal, role, in)
	case todo.ActionMerge:
		return s.todoMerge(ctx, t, principal, role, in)
	case todo.ActionTransfer:
		return s.todoTransfer(ctx, t, principal, role, in)
	case todo.ActionAccept:
		return s.todoAccept(ctx, t, principal, role)
	case todo.ActionReturn:
		return s.todoReturn(ctx, t, principal, role, in)
	case todo.ActionRestrict:
		return s.todoRestrict(ctx, t, principal, role, in)
	case todo.ActionBatchAdd:
		return s.todoBatchAddByTodo(ctx, t, principal, in)
	}

	// Everything left is a plain state edge.
	next, ok := todo.Next(todo.Status(t.Status), a)
	if !ok {
		// Already in the state this action writes means somebody else got there
		// first: that is the concurrency answer, not an illegal move (NFR-2).
		if target, has := actionTarget(a); has && todo.Status(t.Status) == target {
			return nil, todoStateChanged(t.Rev, t.UpdatedBy, principal)
		}
		return nil, todoIllegal(t.Status, string(a))
	}
	now := s.todoClock()
	var adopted int
	err = repo.CAS(ctx, id, t.Rev, func(cur *store.Todo) {
		from := cur.Status
		cur.Status = string(next)
		cur.UpdatedBy, cur.UpdatedAt = principal, now
		if a == todo.ActionTriage && cur.Triage != nil {
			cur.Triage.Open = false
		}
		if isDecision(a) {
			adopted = adoptLatest(cur)
			detail := map[string]any{}
			if in.TargetNumber > 0 {
				detail["target_number"] = in.TargetNumber
			}
			if adopted > 0 {
				detail["adopted"] = adopted
			}
			appendChange(cur, now, "decision", string(a), principal, strings.TrimSpace(in.Reason), from, string(next), detail)
		}
		appendChange(cur, now, "status", string(a), principal, strings.TrimSpace(in.Reason), from, string(next), nil)
		switch a {
		case todo.ActionDefer:
			cur.Deferral = &store.TodoDeferral{Reason: strings.TrimSpace(in.Reason), ReviewCondition: strings.TrimSpace(in.ReviewCondition)}
		case todo.ActionDecline:
			cur.Decline = &store.TodoReason{Reason: strings.TrimSpace(in.Reason), At: now, By: principal}
		case todo.ActionReopen:
			cur.Reopen = &store.TodoReason{Reason: strings.TrimSpace(in.Reason), At: now, By: principal}
			openTriage(cur, principal, now)
		}
	})
	if err != nil {
		return nil, err
	}
	return s.TodoGet(ctx, principal, id)
}

// actionTarget is the state an action writes out of the machine, for the
// "already there" reading above.
func actionTarget(a todo.Action) (todo.Status, bool) {
	switch a {
	case todo.ActionTriage:
		return todo.StatusTriaged, true
	case todo.ActionSchedule:
		return todo.StatusSchedulable, true
	case todo.ActionDefer:
		return todo.StatusDeferred, true
	case todo.ActionDecline:
		return todo.StatusDeclined, true
	case todo.ActionMerge:
		return todo.StatusMerged, true
	case todo.ActionClose:
		return todo.StatusDone, true
	case todo.ActionReopen:
		return todo.StatusTriage, true
	case todo.ActionReview:
		return todo.StatusReviewed, true
	case todo.ActionArchive:
		return todo.StatusArchived, true
	}
	return "", false
}

func todoInputProblem(field todo.Field) error {
	switch field {
	case todo.FieldReason, todo.FieldReviewCondition:
		return todoReason(string(field))
	}
	return todoField(string(field))
}

func isDecision(a todo.Action) bool {
	switch a {
	case todo.ActionSchedule, todo.ActionDefer, todo.ActionDecline, todo.ActionMerge:
		return true
	}
	return false
}

// todoBatchAddByTodo puts one todo into an open batch. The batch-level add
// takes a list; a single todo is the same move through the same helper.
func (s *Service) todoBatchAddByTodo(ctx context.Context, t *store.Todo, principal string, in TodoActionInput) (*TodoView, error) {
	repo := s.todosRepo()
	batchID := strings.TrimSpace(in.BatchID)
	b, err := repo.LoadBatch(ctx, batchID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, todoBatchConflict("not_found")
		}
		return nil, err
	}
	if b.OrgID != t.OrgID || b.BUID != t.BUID {
		return nil, todoBatchConflict("not_found")
	}
	if b.State != "open" {
		return nil, todoBatchConflict("frozen")
	}
	if err := s.batchAdd(ctx, b, principal, []string{t.ID}); err != nil {
		return nil, err
	}
	return s.TodoGet(ctx, principal, t.ID)
}

// adoptLatest marks the newest suggestion as the one the decision followed. The
// record carries its sequence number, which is what AC-16 asks for.
func adoptLatest(t *store.Todo) int {
	if len(t.Suggestions) == 0 {
		return 0
	}
	last := len(t.Suggestions) - 1
	t.Suggestions[last].Adopted = true
	return t.Suggestions[last].Seq
}

// openTriage overwrites the pending request instead of appending one: a repeat
// request is the same request (AC-17).
// todoRequestTriage is a member's ask: it fills the triage queue and leaves the
// status alone, so a repeated request still holds one open row (FR-4, AC-17).
func (s *Service) todoRequestTriage(ctx context.Context, t *store.Todo, principal string, role todo.Role) (*TodoView, error) {
	repo := s.todosRepo()
	now := s.todoClock()
	err := repo.CAS(ctx, t.ID, t.Rev, func(cur *store.Todo) {
		status := cur.Status
		openTriage(cur, principal, now)
		cur.UpdatedBy, cur.UpdatedAt = principal, now
		appendChange(cur, now, "triage", string(todo.ActionRequestTriage), principal, "", status, status, nil)
	})
	if err != nil {
		return nil, err
	}
	return s.TodoGet(ctx, principal, t.ID)
}

func openTriage(t *store.Todo, by string, at time.Time) {
	if t.Triage == nil {
		t.Triage = &store.TodoTriage{}
	}
	t.Triage.RequestedAt = &at
	t.Triage.RequestedBy = by
	t.Triage.Open = true
}

func (s *Service) todoSuggest(ctx context.Context, t *store.Todo, principal string, role todo.Role, in TodoActionInput) (*TodoView, error) {
	repo := s.todosRepo()
	now := s.todoClock()
	evidence := make([]store.TodoEvidence, 0, len(in.Evidence))
	for _, ev := range in.Evidence {
		evidence = append(evidence, store.TodoEvidence{Kind: ev.Kind, Ref: ev.Ref, Note: ev.Note})
	}
	err := repo.CAS(ctx, t.ID, t.Rev, func(cur *store.Todo) {
		from := cur.Status
		cur.Suggestions = append(cur.Suggestions, store.TodoSuggestion{
			Seq: len(cur.Suggestions) + 1, By: principal, Kind: "triage", Action: in.SuggestedAction,
			Rationale: strings.TrimSpace(in.Rationale), Evidence: evidence, At: now,
		})
		if todo.Status(cur.Status) == todo.StatusTriage {
			cur.Status = string(todo.StatusTriaged)
			if cur.Triage != nil {
				cur.Triage.Open = false
			}
			appendChange(cur, now, "status", string(todo.ActionTriage), principal, "", from, cur.Status, nil)
		}
		cur.UpdatedBy, cur.UpdatedAt = principal, now
		appendChange(cur, now, "suggestion", string(todo.ActionSuggest), principal, strings.TrimSpace(in.Rationale), "", "", map[string]any{"seq": len(cur.Suggestions)})
	})
	if err != nil {
		return nil, err
	}
	return s.TodoGet(ctx, principal, t.ID)
}

func (s *Service) todoCandidate(ctx context.Context, t *store.Todo, principal string, role todo.Role, in TodoActionInput) (*TodoView, error) {
	repo := s.todosRepo()
	target, err := s.todoByNumber(ctx, t.OrgID, t.BUID, in.TargetNumber)
	if err != nil {
		return nil, err
	}
	if target.ID == t.ID {
		return nil, todoField("target_number")
	}
	now := s.todoClock()
	err = repo.CAS(ctx, t.ID, t.Rev, func(cur *store.Todo) {
		cur.MergeCandidate = &store.TodoCandidate{
			TargetID: target.ID, TargetNumber: target.Number,
			Rationale: strings.TrimSpace(in.Rationale), By: principal, At: now,
		}
		cur.UpdatedBy, cur.UpdatedAt = principal, now
		appendChange(cur, now, "candidate", string(todo.ActionCandidate), principal, strings.TrimSpace(in.Rationale), "", "", map[string]any{"target_number": target.Number})
	})
	if err != nil {
		return nil, err
	}
	return s.TodoGet(ctx, principal, t.ID)
}

// todoMerge confirms a merge. The source keeps its row and points at the
// target; the target carries the source's number, title, source and evidence
// (AC-22). A candidate is optional: the owner may merge without one (AC-23).
func (s *Service) todoMerge(ctx context.Context, t *store.Todo, principal string, role todo.Role, in TodoActionInput) (*TodoView, error) {
	repo := s.todosRepo()
	// Merge is the triaged -> merged edge and nothing else; going around the
	// machine was a second write path (FR-3).
	if todo.Status(t.Status) != todo.StatusTriaged {
		return nil, todoIllegal(t.Status, string(todo.ActionMerge))
	}
	target, err := s.todoByNumber(ctx, t.OrgID, t.BUID, in.TargetNumber)
	if err != nil {
		return nil, err
	}
	if target.ID == t.ID {
		return nil, todoField("target_number")
	}
	now := s.todoClock()
	err = repo.CAS(ctx, t.ID, t.Rev, func(cur *store.Todo) {
		from := cur.Status
		cur.Status = string(todo.StatusMerged)
		cur.MergedInto = &store.TodoTarget{ID: target.ID, OrgID: target.OrgID, BUID: target.BUID, Number: target.Number}
		cur.UpdatedBy, cur.UpdatedAt = principal, now
		detail := map[string]any{"target_number": target.Number}
		if seq := adoptLatest(cur); seq > 0 {
			detail["adopted"] = seq
		}
		appendChange(cur, now, "decision", string(todo.ActionMerge), principal, strings.TrimSpace(in.Reason), from, cur.Status, detail)
		appendChange(cur, now, "status", string(todo.ActionMerge), principal, strings.TrimSpace(in.Reason), from, cur.Status, nil)
	})
	if err != nil {
		return nil, err
	}
	var evidence []store.TodoEvidence
	if len(t.Suggestions) > 0 {
		evidence = t.Suggestions[len(t.Suggestions)-1].Evidence
	}
	err = repo.CAS(ctx, target.ID, target.Rev, func(cur *store.Todo) {
		cur.MergedFrom = append(cur.MergedFrom, store.TodoMergeSource{
			ID: t.ID, Number: t.Number, Title: t.Title, Source: t.Source,
			Evidence: evidence, MergedAt: now,
		})
		cur.UpdatedBy, cur.UpdatedAt = principal, now
		appendChange(cur, now, "decision", string(todo.ActionMerge), principal, strings.TrimSpace(in.Reason), "", "",
			map[string]any{"merged_from": t.Number})
	})
	if err != nil {
		return nil, err
	}
	return s.TodoGet(ctx, principal, t.ID)
}

func (s *Service) todoRestrict(ctx context.Context, t *store.Todo, principal string, role todo.Role, in TodoActionInput) (*TodoView, error) {
	repo := s.todosRepo()
	now := s.todoClock()
	err := repo.CAS(ctx, t.ID, t.Rev, func(cur *store.Todo) {
		cur.Restricted = *in.Restricted
		cur.UpdatedBy, cur.UpdatedAt = principal, now
		appendChange(cur, now, "restriction", string(todo.ActionRestrict), principal, strings.TrimSpace(in.Reason), "", "", map[string]any{"restricted": *in.Restricted})
	})
	if err != nil {
		return nil, err
	}
	return s.TodoGet(ctx, principal, t.ID)
}

// todoViewDirect renders one todo for the caller the caller already was judged
// as. Return needs it: the row has just gone back to the source unit, so a
// second visibility lookup would answer "missing" for the very person who
// pressed the button.
func (s *Service) todoViewDirect(ctx context.Context, id string, role todo.Role, home string) (*TodoView, error) {
	t, err := s.todosRepo().Load(ctx, id)
	if err != nil {
		return nil, mapLoadErr(err)
	}
	view := todoView(*t, role, home)
	return &view, nil
}

// todoByNumber finds one todo in a unit by its number.
func (s *Service) todoByNumber(ctx context.Context, orgID, buID string, number int) (*store.Todo, error) {
	repo := s.todosRepo()
	rows, err := repo.List(ctx, todoFilterDoc(todo.Filter{OrgID: orgID, BUID: buID, Archived: todo.ArchivedInclude}),
		bson.D{{Key: "number", Value: 1}}, 0, 0)
	if err != nil {
		return nil, err
	}
	for i := range rows {
		if rows[i].Number == number && rows[i].DeletedAt == nil {
			return &rows[i], nil
		}
	}
	return nil, todoNotFound()
}
