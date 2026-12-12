package service

import (
	"context"
	"errors"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/todo"
)

// TodoUnit is one backlog a caller can open, with the caller's standing in it.
type TodoUnit struct {
	OrgID string `json:"org_id"`
	BUID  string `json:"bu_id"`
	Name  string `json:"name"`
	Role  string `json:"role"`
}

// TodoView is a todo plus what this caller may do with it. The front end never
// derives permissions itself: it renders allowed_actions.
type TodoView struct {
	store.Todo
	Role           string   `json:"role"`
	AllowedActions []string `json:"allowed_actions"`
}

// TodoPage is one list answer.
type TodoPage struct {
	Todos []TodoView `json:"todos"`
	Total int64      `json:"total"`
	Page  int        `json:"page"`
	Limit int        `json:"limit"`
	Role  string     `json:"role"`
}

// TodoMemberView is one member with the role the row grants.
type TodoMemberView struct {
	Principal string    `json:"principal"`
	IsOwner   bool      `json:"is_owner"`
	IsTriage  bool      `json:"is_triage"`
	Role      string    `json:"role"`
	AddedBy   string    `json:"added_by"`
	AddedAt   time.Time `json:"added_at"`
}

// TodoInput is the create/edit payload. A quick add fills only Title and
// Problem; everything else may stay empty.
type TodoInput struct {
	Title      string `json:"title"`
	Problem    string `json:"problem"`
	Type       string `json:"type"`
	Source     string `json:"source"`
	Assignee   string `json:"assignee"`
	Details    string `json:"details"`
	Restricted bool   `json:"restricted"`
}

// TodoPatch carries only the fields an edit actually changes.
type TodoPatch struct {
	Title      *string `json:"title"`
	Problem    *string `json:"problem"`
	Type       *string `json:"type"`
	Source     *string `json:"source"`
	Assignee   *string `json:"assignee"`
	Details    *string `json:"details"`
	Restricted *bool   `json:"restricted"`
}

// TodoActionInput is one action's arguments.
type TodoActionInput struct {
	Reason          string          `json:"reason"`
	ReviewCondition string          `json:"review_condition"`
	TargetNumber    int             `json:"target_number"`
	TargetUnit      string          `json:"target_unit"`
	Rationale       string          `json:"rationale"`
	Evidence        []todo.Evidence `json:"evidence"`
	SuggestedAction string          `json:"suggested_action"`
	Restricted      *bool           `json:"restricted"`
}

// TodoBatchInput is one batch action's arguments.
type TodoBatchInput struct {
	Name       string                       `json:"name"`
	MemberIDs  []string                     `json:"member_ids"`
	Reason     string                       `json:"reason"`
	WorkflowID string                       `json:"workflow_id"`
	Parameters map[string]any               `json:"parameters"`
	Bindings   map[string]spec.AssetBinding `json:"bindings"`
}

func (s *Service) todoClock() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

// todoRole answers the caller's standing in one unit. The creator of the unit
// is an implicit owner: an empty member table still has someone who can decide
// (AC-43). An agent is never an owner, however its header is spelled.
// todoAssigneeInUnit reports whether an assignee can be written on a todo of
// this unit: the owner is always valid, everyone else must be on the member
// list (FR-1). An empty assignee clears the field.
func (s *Service) todoAssigneeInUnit(ctx context.Context, orgID, buID, assignee string) (bool, error) {
	if assignee == "" || assignee == orgID {
		return true, nil
	}
	repo := s.todosRepo()
	if repo == nil {
		return false, problem("storage_unavailable", "the backlog has no storage", nil)
	}
	_, err := repo.Member(ctx, orgID, buID, assignee)
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, ErrNotFound):
		return false, nil
	}
	return false, err
}

func (s *Service) todoRole(ctx context.Context, principal, orgID, buID string) (todo.Role, error) {
	repo := s.todosRepo()
	if repo == nil {
		return todo.RoleNone, problem("storage_unavailable", "the backlog has no storage", nil)
	}
	if principal == "" {
		return todo.RoleNone, nil
	}
	if principal == orgID {
		return todo.RoleOwner, nil
	}
	m, err := repo.Member(ctx, orgID, buID, principal)
	if err == nil {
		switch {
		case m.IsOwner:
			return todo.RoleOwner, nil
		case m.IsTriage:
			return todo.RoleTriage, nil
		default:
			return todo.RoleMember, nil
		}
	}
	if !errors.Is(err, ErrNotFound) {
		return todo.RoleNone, err
	}
	if strings.HasPrefix(principal, "agent:") {
		return todo.RoleAgent, nil
	}
	return todo.RoleNone, nil
}

// todoUnit looks a unit up by name; a test injects the seam.
func (s *Service) todoUnit(ctx context.Context, orgID, buID string) (string, bool, error) {
	if s.todoUnitName != nil {
		return s.todoUnitName(ctx, orgID, buID)
	}
	if s.DB == nil {
		return "", false, nil
	}
	var row struct {
		Name string `bson:"name"`
	}
	err := s.DB.Collection("bu_business_units").FindOne(ctx, bson.M{"org_id": orgID, "id": buID}).Decode(&row)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return row.Name, true, nil
}

// TodoUnits is the picker: units this caller owns plus units it was added to.
func (s *Service) TodoUnits(ctx context.Context, principal string) ([]TodoUnit, error) {
	repo := s.todosRepo()
	if repo == nil {
		return nil, problem("storage_unavailable", "the backlog has no storage", nil)
	}
	seen := map[string]bool{}
	out := []TodoUnit{}
	if s.DB != nil {
		rows, err := s.List(ctx, principal)
		if err == nil {
			for _, bu := range rows {
				if bu.DeletedAt != nil {
					continue
				}
				key := principal + "/" + bu.ID
				seen[key] = true
				out = append(out, TodoUnit{OrgID: principal, BUID: bu.ID, Name: bu.Name, Role: string(todo.RoleOwner)})
			}
		}
	}
	rows, err := repo.UnitsOf(ctx, principal)
	if err != nil {
		return nil, err
	}
	for _, m := range rows {
		key := m.OrgID + "/" + m.BUID
		if seen[key] {
			continue
		}
		name, ok, err := s.todoUnit(ctx, m.OrgID, m.BUID)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		role := todo.RoleMember
		if m.IsOwner {
			role = todo.RoleOwner
		} else if m.IsTriage {
			role = todo.RoleTriage
		}
		seen[key] = true
		out = append(out, TodoUnit{OrgID: m.OrgID, BUID: m.BUID, Name: name, Role: string(role)})
	}
	return out, nil
}

// TodoList is the one read path for the four views.
func (s *Service) TodoList(ctx context.Context, principal, orgID, buID string, f todo.Filter) (*TodoPage, error) {
	repo := s.todosRepo()
	if repo == nil {
		return nil, problem("storage_unavailable", "the backlog has no storage", nil)
	}
	role, err := s.todoRole(ctx, principal, orgID, buID)
	if err != nil {
		return nil, err
	}
	if role == todo.RoleNone {
		return nil, todoNotFound()
	}
	if f.View == todo.ViewTriage && role != todo.RoleOwner && role != todo.RoleTriage {
		return nil, todoNotFound()
	}
	f = todo.Normalize(f)
	f.OrgID, f.BUID = orgID, buID
	q := todoFilterDoc(f)
	if !todoVisibleTo(role) {
		q["restricted"] = bson.M{"$ne": true}
	}
	total, err := repo.Count(ctx, q)
	if err != nil {
		return nil, err
	}
	rows, err := repo.List(ctx, q, bson.D{{Key: "updated_at", Value: -1}, {Key: "number", Value: -1}},
		int64((f.Page-1)*f.Limit), int64(f.Limit))
	if err != nil {
		return nil, err
	}
	page := &TodoPage{Todos: make([]TodoView, 0, len(rows)), Total: total, Page: f.Page, Limit: f.Limit, Role: string(role)}
	for _, row := range rows {
		page.Todos = append(page.Todos, todoView(row, role, orgID+"/"+buID))
	}
	return page, nil
}

func todoVisibleTo(r todo.Role) bool { return r == todo.RoleOwner || r == todo.RoleTriage }

// TodoCreate is the one entrance for a quick add and the full form.
func (s *Service) TodoCreate(ctx context.Context, principal, orgID, buID string, in TodoInput) (*TodoView, error) {
	repo := s.todosRepo()
	if repo == nil {
		return nil, problem("storage_unavailable", "the backlog has no storage", nil)
	}
	role, err := s.todoRole(ctx, principal, orgID, buID)
	if err != nil {
		return nil, err
	}
	if err := todoAccess(role, todo.ActionCreate); err != nil {
		return nil, err
	}
	if _, ok, err := s.todoUnit(ctx, orgID, buID); err != nil {
		return nil, err
	} else if !ok {
		return nil, todoNotFound()
	}
	title := strings.TrimSpace(in.Title)
	problemText := strings.TrimSpace(in.Problem)
	if title == "" {
		return nil, todoField("title")
	}
	if problemText == "" {
		return nil, todoField("problem")
	}
	if in.Restricted && role != todo.RoleOwner {
		return nil, todoNotOwner()
	}
	if ok, err := s.todoAssigneeInUnit(ctx, orgID, buID, strings.TrimSpace(in.Assignee)); err != nil {
		return nil, err
	} else if !ok {
		return nil, todoField(string(todo.FieldAssignee))
	}
	number, err := repo.NextNumber(ctx, orgID, buID)
	if err != nil {
		return nil, err
	}
	now := s.todoClock()
	t := &store.Todo{
		ID: newID("td"), OrgID: orgID, BUID: buID, Number: int(number), Rev: 1,
		Title: title, Problem: problemText, Type: in.Type, Source: in.Source,
		Assignee: in.Assignee, Details: in.Details, Status: string(todo.StatusTriage),
		Restricted: in.Restricted,
		CreatedBy:  principal, CreatedAt: now, UpdatedBy: principal, UpdatedAt: now,
		ChangeLog: []store.TodoChange{{
			Seq: 1, Kind: "created", Actor: principal, At: now,
			Detail: map[string]any{"number": int(number), "title": title},
		}},
	}
	if err := repo.Create(ctx, t); err != nil {
		return nil, err
	}
	view := todoView(*t, role, orgID+"/"+buID)
	return &view, nil
}

// loadForRead loads one todo the caller may see. A restricted row the caller
// cannot see answers exactly like a missing one, so the answer never leaks the
// row's existence (AC-39).
func (s *Service) loadForRead(ctx context.Context, principal, id string) (*store.Todo, todo.Role, error) {
	t, role, _, err := s.loadTodo(ctx, principal, id, false)
	return t, role, err
}

// loadTodo resolves the caller's role and visibility. allowDeleted is for the
// change register only: AC-7 keeps the history readable after a soft delete.
func (s *Service) loadTodo(ctx context.Context, principal, id string, allowDeleted bool) (*store.Todo, todo.Role, string, error) {
	repo := s.todosRepo()
	if repo == nil {
		return nil, todo.RoleNone, "", problem("storage_unavailable", "the backlog has no storage", nil)
	}
	t, err := repo.Load(ctx, id)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, todo.RoleNone, "", todoNotFound()
		}
		return nil, todo.RoleNone, "", err
	}
	home := t.OrgID + "/" + t.BUID
	role, err := s.todoRole(ctx, principal, t.OrgID, t.BUID)
	if err != nil {
		return nil, todo.RoleNone, "", err
	}
	// A pending hand-over is readable from the target unit too: that is where the
	// person who accepts it sits.
	if role == todo.RoleNone && t.Transfer != nil && t.Transfer.State == "pending" {
		if target, err := s.todoRole(ctx, principal, t.Transfer.TargetOrg, t.Transfer.TargetBU); err == nil && target != todo.RoleNone {
			role = target
			home = t.Transfer.TargetOrg + "/" + t.Transfer.TargetBU
		}
	}
	// An accepted hand-over stays readable from the unit that gave it away, as a
	// read-only record (AC-25).
	if role == todo.RoleNone && t.Transfer != nil && t.Transfer.State == "accepted" && t.Transfer.SourceOrg == principal {
		role = todo.RoleMember
		home = t.Transfer.SourceOrg + "/" + t.Transfer.SourceBU
	}
	if role == todo.RoleNone {
		return nil, todo.RoleNone, "", todoNotFound()
	}
	if !todo.Visible(t.Restricted, role) {
		return nil, todo.RoleNone, "", todoNotFound()
	}
	if t.DeletedAt != nil && !allowDeleted {
		return nil, todo.RoleNone, "", todoNotFound()
	}
	return t, role, home, nil
}

// TodoGet reads one todo by id.
func (s *Service) TodoGet(ctx context.Context, principal, id string) (*TodoView, error) {
	return s.todoGet(ctx, principal, id, false)
}

// todoGet is the read path with the deleted question left to the caller. A
// deleted row is gone from lists and search, but its number still resolves so
// the change record stays traceable (AC-7).
func (s *Service) todoGet(ctx context.Context, principal, id string, allowDeleted bool) (*TodoView, error) {
	t, role, home, err := s.loadTodo(ctx, principal, id, allowDeleted)
	if err != nil {
		return nil, err
	}
	view := todoView(*t, role, home)
	return &view, nil
}

// TodoGetByNumber is the second entrance AC-39 names.
func (s *Service) TodoGetByNumber(ctx context.Context, principal, orgID, buID string, number int) (*TodoView, error) {
	repo := s.todosRepo()
	if repo == nil {
		return nil, problem("storage_unavailable", "the backlog has no storage", nil)
	}
	base := todoFilterDoc(todo.Filter{OrgID: orgID, BUID: buID, Archived: todo.ArchivedInclude})
	// A number keeps resolving after a delete: the row is out of the list but its
	// change record must stay reachable (AC-7).
	delete(base, "deleted_at")
	byNumber := bson.M{}
	for k, v := range base {
		byNumber[k] = v
	}
	byNumber["number"] = number
	if rows, err := repo.List(ctx, byNumber, bson.D{{Key: "number", Value: 1}}, 0, 1); err == nil && len(rows) > 0 {
		return s.todoGet(ctx, principal, rows[0].ID, true)
	}
	// A number may also point at an item that was handed in from another unit:
	// the row is stored under the target's org_id/bu_id, so the source reads it
	// through origin.*. Copying the list filter here queried the target unit with
	// the source number and could never match (AC-25/48); deleted_at stays out of
	// this one lookup for the same reason it does above (AC-7).
	byOrigin := bson.M{
		"origin.org_id": orgID,
		"origin.bu_id":  buID,
		"origin.number": number,
	}
	rows, err := repo.List(ctx, byOrigin, bson.D{{Key: "number", Value: 1}}, 0, 1)
	if err != nil {
		return nil, err
	}
	if len(rows) > 0 {
		return s.todoGet(ctx, principal, rows[0].ID, true)
	}
	return nil, todoNotFound()
}

// TodoEdit changes fields but never the status: a status change is a decision
// and goes through TodoAct.
func (s *Service) TodoEdit(ctx context.Context, principal, id string, in TodoPatch) (*TodoView, error) {
	repo := s.todosRepo()
	if repo == nil {
		return nil, problem("storage_unavailable", "the backlog has no storage", nil)
	}
	// Visibility is resolved before anything answers differently from 404: an
	// unrelated account must not learn that a row exists just because it is in a
	// hand-over (AC-39). Authorization comes next, the hand-over state last.
	t, role, home, err := s.loadTodo(ctx, principal, id, false)
	if err != nil {
		return nil, err
	}
	// The source of an accepted hand-over reads a mirror row; its RoleMember is
	// visibility, not a write grant (FR-7 keeps the source read-only).
	if t.Transfer != nil && t.Transfer.State == "accepted" && home == t.Transfer.SourceOrg+"/"+t.Transfer.SourceBU {
		return nil, todoNotOwner()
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
	if in.Restricted != nil && *in.Restricted != t.Restricted && role != todo.RoleOwner {
		return nil, todoNotOwner()
	}
	// Validation happens before the write: a blank title must not be stored and
	// then reported.
	title, problemText := t.Title, t.Problem
	if in.Title != nil {
		title = strings.TrimSpace(*in.Title)
	}
	if in.Problem != nil {
		problemText = strings.TrimSpace(*in.Problem)
	}
	if title == "" {
		return nil, todoField("title")
	}
	if problemText == "" {
		return nil, todoField("problem")
	}
	if in.Assignee != nil {
		if ok, err := s.todoAssigneeInUnit(ctx, t.OrgID, t.BUID, strings.TrimSpace(*in.Assignee)); err != nil {
			return nil, err
		} else if !ok {
			return nil, todoField(string(todo.FieldAssignee))
		}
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
		set("title", in.Title, &cur.Title)
		set("problem", in.Problem, &cur.Problem)
		set("type", in.Type, &cur.Type)
		set("source", in.Source, &cur.Source)
		set("assignee", in.Assignee, &cur.Assignee)
		set("details", in.Details, &cur.Details)
		if in.Restricted != nil && *in.Restricted != cur.Restricted {
			from["restricted"], to["restricted"] = cur.Restricted, *in.Restricted
			cur.Restricted = *in.Restricted
		}
		now := s.todoClock()
		cur.UpdatedBy, cur.UpdatedAt = principal, now
		appendChange(cur, now, "edit", "edit", principal, "", "", "", map[string]any{"from": from, "to": to})
	})
	if err != nil {
		return nil, err
	}
	return s.TodoGet(ctx, principal, id)
}

// TodoDelete is a soft delete: history and the number stay answerable (AC-7).
func (s *Service) TodoDelete(ctx context.Context, principal, id string) error {
	repo := s.todosRepo()
	if repo == nil {
		return problem("storage_unavailable", "the backlog has no storage", nil)
	}
	t, err := repo.Load(ctx, id)
	if err != nil {
		return mapLoadErr(err)
	}
	if t.DeletedAt != nil {
		return todoNotFound()
	}
	role, err := s.todoRole(ctx, principal, t.OrgID, t.BUID)
	if err != nil {
		return err
	}
	if role != todo.RoleOwner {
		if role == todo.RoleNone {
			return todoNotFound()
		}
		return todoNotOwner()
	}
	if t.BatchID != "" {
		return todoBatchConflict("in_batch")
	}
	if t.Transfer != nil && t.Transfer.State == "pending" {
		return todoTransferConflict("source", "pending")
	}
	if todo.Status(t.Status) == todo.StatusDelivering {
		return todoBatchConflict("delivering")
	}
	now := s.todoClock()
	return repo.CAS(ctx, id, t.Rev, func(cur *store.Todo) {
		cur.DeletedAt, cur.DeletedBy = &now, principal
		cur.UpdatedBy, cur.UpdatedAt = principal, now
		appendChange(cur, now, "edit", "delete", principal, "", "", "", nil)
	})
}

// TodoHistory reads the append-only register. ref accepts the current number or
// "<origin unit> #<original number>"; both resolve to the same document
// (AC-48).
func (s *Service) TodoHistory(ctx context.Context, principal, id, ref string) ([]store.TodoChange, error) {
	t, _, _, err := s.loadTodo(ctx, principal, id, true)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(ref) != "" {
		parsed, ok := todo.ParseRef(ref)
		if !ok {
			return nil, todoNotFound()
		}
		match := parsed.Number == t.Number
		if parsed.HasUnit && t.Origin != nil {
			match = match || (parsed.Unit == t.Origin.OrgID+"/"+t.Origin.BUID && parsed.Number == t.Origin.Number)
		}
		if !match {
			return nil, todoNotFound()
		}
	}
	out := make([]store.TodoChange, 0, len(t.ChangeLog))
	for i := len(t.ChangeLog) - 1; i >= 0; i-- {
		out = append(out, t.ChangeLog[i])
	}
	return out, nil
}

// TodoStats counts the four dimensions under the same filter the list uses.
func (s *Service) TodoStats(ctx context.Context, principal, orgID, buID string) (*todo.Stats, error) {
	repo := s.todosRepo()
	if repo == nil {
		return nil, problem("storage_unavailable", "the backlog has no storage", nil)
	}
	role, err := s.todoRole(ctx, principal, orgID, buID)
	if err != nil {
		return nil, err
	}
	if role == todo.RoleNone {
		return nil, todoNotFound()
	}
	f := todo.Filter{OrgID: orgID, BUID: buID, Archived: todo.ArchivedInclude}
	q := todoFilterDoc(todo.Normalize(f))
	if !todoVisibleTo(role) {
		q["restricted"] = bson.M{"$ne": true}
	}
	total, err := repo.Count(ctx, q)
	if err != nil {
		return nil, err
	}
	archivedFilter := bson.M{}
	for k, v := range q {
		archivedFilter[k] = v
	}
	archivedFilter["status"] = string(todo.StatusArchived)
	archived, err := repo.Count(ctx, archivedFilter)
	if err != nil {
		return nil, err
	}
	stats := &todo.Stats{
		Total: int(total), Archived: int(archived),
		ByStatus: map[string]int{}, ByType: map[string]int{},
		BySource: map[string]int{}, ByAssignee: map[string]int{},
	}
	// One grouped count per dimension: the server does the tally, so the page
	// never depends on how many rows the unit has (NFR-1).
	for field, into := range map[string]map[string]int{
		"status": stats.ByStatus, "type": stats.ByType,
		"source": stats.BySource, "assignee": stats.ByAssignee,
	} {
		counts, err := repo.Group(ctx, field, q)
		if err != nil {
			return nil, err
		}
		for key, n := range counts {
			into[key] = int(n)
		}
	}
	return stats, nil
}

// todoView attaches the caller's role and the buttons it may press.
func todoView(t store.Todo, role todo.Role, home string) TodoView {
	if t.DeletedAt != nil {
		// A deleted row answers by number for its record only; it has no buttons.
		return TodoView{Todo: t, Role: string(role), AllowedActions: []string{}}
	}
	return TodoView{Todo: t, Role: string(role), AllowedActions: allowedActions(t, role, home)}
}

// allowedActions answers the buttons. A hand-over in flight is read-only for
// both units except for the two moves that finish it: the target unit's owner
// accepts or returns it, and nobody decides anything else until they do
// (AC-24).
func allowedActions(t store.Todo, role todo.Role, home string) []string {
	out := []string{}
	status := todo.Status(t.Status)
	if t.Transfer != nil && t.Transfer.State == "pending" {
		target := t.Transfer.TargetOrg + "/" + t.Transfer.TargetBU
		if home == target && role == todo.RoleOwner {
			return []string{string(todo.ActionAccept), string(todo.ActionReturn)}
		}
		return out
	}
	// The unit that handed an accepted todo away keeps a read-only record, even
	// for its owner: the buttons belong to the unit that now owns it (AC-25).
	if t.Transfer != nil && t.Transfer.State == "accepted" {
		if home == t.Transfer.SourceOrg+"/"+t.Transfer.SourceBU {
			return out
		}
	}
	add := func(a todo.Action, ok bool) {
		if ok {
			out = append(out, string(a))
		}
	}
	if todo.Can(role, todo.ActionTriage) == nil {
		add(todo.ActionTriage, status == todo.StatusTriage)
	}
	// A member who may not confirm triage can still ask for it (FR-4). The
	// triage person answers with a suggestion, so the request is not offered.
	if role == todo.RoleMember {
		add(todo.ActionRequestTriage, status == todo.StatusTriage)
	}
	for _, a := range []todo.Action{todo.ActionSchedule, todo.ActionDefer, todo.ActionDecline, todo.ActionMerge} {
		if todo.Can(role, a) == nil {
			_, next := todo.Next(status, a)
			add(a, next)
		}
	}
	if todo.Can(role, todo.ActionReopen) == nil {
		_, next := todo.Next(status, todo.ActionReopen)
		add(todo.ActionReopen, next)
	}
	if todo.Can(role, todo.ActionReview) == nil {
		_, next := todo.Next(status, todo.ActionReview)
		add(todo.ActionReview, next)
	}
	if todo.Can(role, todo.ActionArchive) == nil {
		_, next := todo.Next(status, todo.ActionArchive)
		add(todo.ActionArchive, next)
	}
	add(todo.ActionRestrict, role == todo.RoleOwner)
	add(todo.ActionSuggest, todo.Can(role, todo.ActionSuggest) == nil)
	add(todo.ActionCandidate, todo.Can(role, todo.ActionCandidate) == nil)
	return out
}

// todoAccess maps the domain's refusal onto the settled problem codes, in the
// authorization-then-state order AC-13 requires.
func todoAccess(role todo.Role, a todo.Action) error {
	err := todo.Can(role, a)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, todo.ErrAgentNotAllowed):
		return todoAgentDenied()
	case errors.Is(err, todo.ErrForbidden):
		if role == todo.RoleNone {
			return todoNotFound()
		}
		return todoNotOwner()
	}
	return todoNotOwner()
}

func mapLoadErr(err error) error {
	if errors.Is(err, ErrNotFound) {
		return todoNotFound()
	}
	return err
}

// appendChange is the only writer of change_log. It runs inside the CAS
// closure, so the row and the state change land in the same single-document
// update (NFR-3).
func appendChange(t *store.Todo, at time.Time, kind, action, actor, reason, from, to string, detail map[string]any) {
	t.ChangeLog = append(t.ChangeLog, store.TodoChange{
		Seq: len(t.ChangeLog) + 1, Kind: kind, Action: action, Actor: actor,
		At: at, Reason: reason, From: from, To: to, Detail: detail,
	})
}

// appendBatchChange is the batch register's only writer: same discipline as a
// todo's, inside the batch's CAS closure.
func appendBatchChange(b *store.TodoBatch, at time.Time, kind, action, actor, reason, from, to string, detail map[string]any) {
	b.ChangeLog = append(b.ChangeLog, store.TodoChange{
		Seq: len(b.ChangeLog) + 1, Kind: kind, Action: action, Actor: actor,
		At: at, Reason: reason, From: from, To: to, Detail: detail,
	})
}
