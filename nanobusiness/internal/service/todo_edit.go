package service

import (
	"context"
	"sort"
	"strings"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/todo"
)

// TodoPatch is one edit as the service understands it after the whitelist has
// run. A nil pointer means "not submitted": an omitted field is not the same as
// an empty one (FR-9).
type TodoPatch struct {
	Rev      int64
	Title    *string
	Problem  *string
	Details  *string
	Type     *string
	Source   *string
	Assignee *string
	Priority *string
}

// editableFields is the whitelist FR-1 names. Everything else — status, the
// owning unit, the batch, the creator, the number and the restricted flag — is a
// non-editable field when it appears in a submission.
var editableFields = map[string]bool{
	"rev": true, "title": true, "problem": true, "details": true,
	"type": true, "source": true, "assignee": true, "priority": true,
}

// parseTodoPatch is the one place the edit contract lives, so the HTTP route and
// the MCP tool cannot drift (FR-6). It collects every refused key, because a
// client that sends two illegal keys should learn both names.
func parseTodoPatch(raw map[string]any) (TodoPatch, error) {
	unknown := []string{}
	for key := range raw {
		if !editableFields[key] {
			unknown = append(unknown, key)
		}
	}
	if len(unknown) > 0 {
		sort.Strings(unknown)
		reason := ""
		for _, key := range unknown {
			if key == "restricted" {
				reason = "restricted"
			}
		}
		return TodoPatch{}, todoFieldNotEditable(unknown, reason)
	}
	rev, ok := todoRevValue(raw["rev"])
	if !ok {
		return TodoPatch{}, todoRevRequired()
	}
	patch := TodoPatch{Rev: rev}
	for _, field := range []struct {
		name string
		into **string
	}{
		{"title", &patch.Title}, {"problem", &patch.Problem}, {"details", &patch.Details},
		{"type", &patch.Type}, {"source", &patch.Source}, {"assignee", &patch.Assignee},
		{"priority", &patch.Priority},
	} {
		value, present := raw[field.name]
		if !present {
			continue
		}
		text, ok := value.(string)
		if !ok {
			return TodoPatch{}, todoFieldNotEditable([]string{field.name}, "")
		}
		v := text
		*field.into = &v
	}
	if patch.Priority != nil {
		if _, ok := todo.ParsePriority(*patch.Priority); !ok {
			return TodoPatch{}, todoPriorityInvalid(*patch.Priority)
		}
	}
	return patch, nil
}

// todoRevValue accepts the shapes JSON and an in-process caller produce.
func todoRevValue(value any) (int64, bool) {
	switch n := value.(type) {
	case float64:
		if n != float64(int64(n)) {
			return 0, false
		}
		return int64(n), true
	case int:
		return int64(n), true
	case int64:
		return n, true
	}
	return 0, false
}

// TodoEdit changes fields but never the status: a status change is a decision
// and goes through TodoAct. Visibility answers first, then the hand-over chain,
// then authorization, then content validation and finally the version — so a
// restricted row never leaks its existence through a parameter error (AC-4) and
// an agent on an accepted hand-over gets the hand-over answer, not a 404
// (FR-2, AC-5).
func (s *Service) TodoEdit(ctx context.Context, principal, id string, raw map[string]any) (*TodoView, error) {
	// The contract is checked before storage: an edit that names a refused key
	// is the caller's mistake whether or not a database is reachable.
	patch, err := parseTodoPatch(raw)
	if err != nil {
		return nil, err
	}
	repo := s.todosRepo()
	if repo == nil {
		return nil, problem("storage_unavailable", "the backlog has no storage", nil)
	}
	t, role, home, err := s.loadTodo(ctx, principal, id, false)
	if err != nil {
		return nil, err
	}
	// FR-2: an agent may edit what it can see, except a hand-over it is not on
	// the target side of. The source of an accepted hand-over is read-only even
	// for the mirror role that makes it visible.
	if t.Transfer != nil && t.Transfer.State == "accepted" {
		if role == todo.RoleAgent {
			return nil, todoTransferConflict("agent", "accepted")
		}
		if home == t.Transfer.SourceOrg+"/"+t.Transfer.SourceBU {
			return nil, todoNotOwner()
		}
	}
	if err := todoAccess(role, todo.ActionEdit); err != nil {
		return nil, err
	}
	if t.Transfer != nil && t.Transfer.State == "pending" {
		side := "source"
		if home == t.Transfer.TargetOrg+"/"+t.Transfer.TargetBU {
			side = "target"
		}
		return nil, todoTransferConflict(side, "pending")
	}
	// Validation happens before the write: a blank title must not be stored and
	// then reported. Failing here leaves rev and the change log untouched (AC-12).
	title, problemText := t.Title, t.Problem
	if patch.Title != nil {
		title = strings.TrimSpace(*patch.Title)
	}
	if patch.Problem != nil {
		problemText = strings.TrimSpace(*patch.Problem)
	}
	if title == "" {
		return nil, todoField("title")
	}
	if problemText == "" {
		return nil, todoField("problem")
	}
	if patch.Assignee != nil {
		if ok, err := s.todoAssigneeInUnit(ctx, t.OrgID, t.BUID, strings.TrimSpace(*patch.Assignee)); err != nil {
			return nil, err
		} else if !ok {
			return nil, todoField(string(todo.FieldAssignee))
		}
	}
	if patch.Rev != t.Rev {
		return nil, todoStateChanged(t.Rev, t.UpdatedBy, principal)
	}
	// A rev-only submission has nothing to change; answering the row as it is
	// keeps "save without touching a field" from adding a revision and an empty
	// change row (review F4).
	if patch.Title == nil && patch.Problem == nil && patch.Details == nil && patch.Type == nil &&
		patch.Source == nil && patch.Assignee == nil && patch.Priority == nil {
		return s.TodoGet(ctx, principal, id)
	}
	priority := todo.PriorityUnset
	if patch.Priority != nil {
		priority, _ = todo.ParsePriority(*patch.Priority)
	}
	var from, to map[string]any
	err = repo.CAS(ctx, id, t.Rev, func(cur *store.Todo) {
		from, to = map[string]any{}, map[string]any{}
		set := func(name string, ptr *string, field *string) {
			if ptr == nil {
				return
			}
			v := *ptr
			if name == "title" || name == "problem" {
				v = strings.TrimSpace(v)
			}
			from[name], to[name] = *field, v
			*field = v
		}
		set("title", patch.Title, &cur.Title)
		set("problem", patch.Problem, &cur.Problem)
		set("type", patch.Type, &cur.Type)
		set("source", patch.Source, &cur.Source)
		set("assignee", patch.Assignee, &cur.Assignee)
		set("details", patch.Details, &cur.Details)
		if patch.Priority != nil {
			from["priority"], to["priority"] = cur.Priority, string(priority)
			cur.Priority = string(priority)
		}
		now := s.todoClock()
		cur.UpdatedBy, cur.UpdatedAt = principal, now
		appendChange(cur, now, "edit", "edit", principal, "", "", "", map[string]any{"from": from, "to": to})
	})
	if err != nil {
		return nil, editCASError(err, t.Rev, t.UpdatedBy, principal)
	}
	return s.TodoGet(ctx, principal, id)
}

// editCASError fills the actor a competing writer cannot know: the repository
// sees the winner's row, not who lost (review F3, AC-9).
func editCASError(err error, expected int64, by, actor string) error {
	p, ok := asProblem(err)
	if !ok || p.Code != CodeTodoStateChanged {
		return err
	}
	rev := expected
	if v, ok := p.Params["rev"].(int64); ok {
		rev = v
	}
	if v, ok := p.Params["by"].(string); ok && v != "" {
		by = v
	}
	return todoStateChanged(rev, by, actor)
}
