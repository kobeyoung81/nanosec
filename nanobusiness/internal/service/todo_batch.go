package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/todo"
)

// BatchAction is one move a batch accepts.
type BatchAction string

const (
	BatchRename BatchAction = "rename"
	BatchAdd    BatchAction = "add"
	BatchRemove BatchAction = "remove"
	BatchFreeze BatchAction = "freeze"
	BatchCancel BatchAction = "cancel"
	BatchStart  BatchAction = "start"
)

// TodoBatches lists the unit's batches, leaving out the cancelled ones.
func (s *Service) TodoBatches(ctx context.Context, principal, orgID, buID string) ([]store.TodoBatch, error) {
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
	return repo.ListBatches(ctx, bson.M{"org_id": orgID, "bu_id": buID, "state": bson.M{"$ne": "cancelled"}},
		bson.D{{Key: "created_at", Value: -1}})
}

// TodoBatchCreate opens a batch, optionally with its members in the same
// request (FR-23). A member that cannot join rolls the whole batch back: the
// person sees one error and no half-filled batch appears in the list.
func (s *Service) TodoBatchCreate(ctx context.Context, principal, orgID, buID, name string, memberIDs []string) (*store.TodoBatch, error) {
	repo := s.todosRepo()
	role, err := s.todoRole(ctx, principal, orgID, buID)
	if err != nil {
		return nil, err
	}
	if !ownerLevel(role) {
		if role == todo.RoleNone {
			return nil, todoNotFound()
		}
		return nil, todoNotOwner()
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, todoField("name")
	}
	now := s.todoClock()
	b := &store.TodoBatch{
		ID: newTodoID("tb"), OrgID: orgID, BUID: buID, Name: name, State: "open", Rev: 1,
		CreatedBy: principal, CreatedAt: now, UpdatedAt: now,
		ChangeLog: []store.TodoChange{{Seq: 1, Kind: "batch", Action: "create", Actor: principal, At: now}},
	}
	if err := repo.SaveBatch(ctx, b); err != nil {
		return nil, err
	}
	if len(memberIDs) > 0 {
		if err := s.batchAdd(ctx, b, principal, memberIDs); err != nil {
			if fresh, loadErr := repo.LoadBatch(ctx, b.ID); loadErr == nil {
				_ = s.cancelBatch(ctx, fresh, principal, "rollback")
			}
			return nil, err
		}
		if fresh, loadErr := repo.LoadBatch(ctx, b.ID); loadErr == nil {
			b = fresh
		}
	}
	return b, nil
}

// TodoBatchGet reads one batch.
func (s *Service) TodoBatchGet(ctx context.Context, principal, id string) (*store.TodoBatch, error) {
	repo := s.todosRepo()
	b, err := repo.LoadBatch(ctx, id)
	if err != nil {
		return nil, mapLoadErr(err)
	}
	role, err := s.todoRole(ctx, principal, b.OrgID, b.BUID)
	if err != nil {
		return nil, err
	}
	if role == todo.RoleNone {
		return nil, todoNotFound()
	}
	return b, nil
}

// TodoBatchAct is the one entrance for the six batch moves.
func (s *Service) TodoBatchAct(ctx context.Context, principal, id string, a BatchAction, in TodoBatchInput) (*store.TodoBatch, error) {
	repo := s.todosRepo()
	if repo == nil {
		return nil, problem("storage_unavailable", "the backlog has no storage", nil)
	}
	b, err := repo.LoadBatch(ctx, id)
	if err != nil {
		return nil, mapLoadErr(err)
	}
	role, err := s.todoRole(ctx, principal, b.OrgID, b.BUID)
	if err != nil {
		return nil, err
	}
	if role != todo.RoleOwner {
		if role == todo.RoleNone {
			return nil, todoNotFound()
		}
		// An operator may only start a batch; the other five batch moves stay
		// owner-only so the operator cannot rewrite what a person scheduled.
		if role != todo.RoleOperator || a != BatchStart {
			return nil, todoNotOwner()
		}
	}
	switch a {
	case BatchRename:
		if b.State != "open" {
			return nil, todoBatchConflict("frozen")
		}
		name := strings.TrimSpace(in.Name)
		if name == "" {
			return nil, todoField("name")
		}
		if err := s.mutateBatch(ctx, b, func(cur *store.TodoBatch) {
			cur.Name = name
			appendBatchChange(cur, s.todoClock(), "batch", string(a), principal, "", "", "", map[string]any{"name": name})
		}); err != nil {
			return nil, err
		}
	case BatchAdd:
		if b.State != "open" {
			return nil, todoBatchConflict("frozen")
		}
		if err := s.batchAdd(ctx, b, principal, in.MemberIDs); err != nil {
			return nil, err
		}
	case BatchRemove:
		if b.State != "open" {
			return nil, todoBatchConflict("frozen")
		}
		if err := s.batchRemove(ctx, b, principal, in.MemberIDs); err != nil {
			return nil, err
		}
	case BatchFreeze:
		if b.State != "open" {
			return nil, todoBatchConflict("not_open")
		}
		if len(b.Members) == 0 {
			return nil, todoBatchConflict("empty")
		}
		now := s.todoClock()
		if err := s.mutateBatch(ctx, b, func(cur *store.TodoBatch) {
			cur.State = "frozen"
			cur.FrozenAt, cur.FrozenBy = &now, principal
			appendBatchChange(cur, now, "batch", string(a), principal, "", "open", "frozen", nil)
		}); err != nil {
			return nil, err
		}
	case BatchCancel:
		if b.State != "open" && b.State != "frozen" {
			return nil, todoBatchConflict("not_cancellable")
		}
		reason := strings.TrimSpace(in.Reason)
		if reason == "" {
			return nil, todoReason("reason")
		}
		if err := s.cancelBatch(ctx, b, principal, reason); err != nil {
			return nil, err
		}
	case BatchStart:
		if role == todo.RoleOperator {
			if err := s.d13Start(ctx, b, principal, in); err != nil {
				return nil, err
			}
			break
		}
		if b.State == "running" {
			return nil, todoBatchConflict("started")
		}
		if b.State != "frozen" {
			return nil, todoBatchConflict("not_frozen")
		}
		if err := s.startBatch(ctx, b, principal, in); err != nil {
			return nil, err
		}
	default:
		return nil, problem("bad_parameter", "unknown batch action", map[string]any{"action": string(a)})
	}
	return s.TodoBatchGet(ctx, principal, id)
}

func (s *Service) mutateBatch(ctx context.Context, b *store.TodoBatch, mutate func(*store.TodoBatch)) error {
	repo := s.todosRepo()
	return repo.CASBatch(ctx, b.ID, b.Rev, func(cur *store.TodoBatch) {
		mutate(cur)
		cur.UpdatedAt = s.todoClock()
	})
}

// batchAdd puts scheduled todos in an open batch. Only a scheduled todo may
// join, and only one uncancelled batch at a time (AC-28/29).
func (s *Service) batchAdd(ctx context.Context, b *store.TodoBatch, principal string, ids []string) error {
	_, err := s.batchAddJoined(ctx, b, principal, ids)
	return err
}

// batchAddJoined reports the rows it actually wrote. There are no
// multi-document transactions here, so a caller — or this function itself, when
// a later member is refused — must put the written rows back; otherwise a todo
// keeps a batch_id the batch never recorded (review F2).
func (s *Service) batchAddJoined(ctx context.Context, b *store.TodoBatch, principal string, ids []string) ([]string, error) {
	repo := s.todosRepo()
	joined := []string{}
	if len(ids) == 0 {
		return joined, todoField("member_ids")
	}
	rollback := func(err error) ([]string, error) {
		s.releaseBatchMembers(ctx, principal, b.ID, joined)
		return joined, err
	}
	now := s.todoClock()
	// Every row is read before the batch CAS: the closure must not call back
	// into the repository while the compare-and-set is in flight.
	members := make([]store.TodoBatchMember, 0, len(ids))
	for _, id := range ids {
		t, err := repo.Load(ctx, id)
		if err != nil {
			return rollback(mapLoadErr(err))
		}
		// A hand-over in flight blocks both sides: the source may not freeze it
		// into a batch, and the target may not either until it accepts (AC-27).
		if t.Transfer != nil && t.Transfer.State == "pending" {
			if t.Transfer.TargetOrg == b.OrgID && t.Transfer.TargetBU == b.BUID {
				return rollback(todoTransferConflict("target", "pending"))
			}
			return rollback(todoTransferConflict("source", "pending"))
		}
		if t.OrgID != b.OrgID || t.BUID != b.BUID || t.DeletedAt != nil {
			return rollback(todoNotFound())
		}
		if !todo.IsBatchable(todo.Status(t.Status)) {
			return rollback(todoBatchConflict("not_schedulable:" + t.Status))
		}
		if t.BatchID != "" {
			if other, err := repo.LoadBatch(ctx, t.BatchID); err == nil && other.State != "cancelled" {
				return rollback(todoBatchConflict("already_batched:" + other.ID))
			}
		}
		if err := repo.CAS(ctx, t.ID, t.Rev, func(cur *store.Todo) {
			cur.BatchID = b.ID
			cur.UpdatedBy, cur.UpdatedAt = principal, now
			appendChange(cur, now, "batch", string(BatchAdd), principal, "", "", "", map[string]any{"batch_id": b.ID, "batch_name": b.Name})
		}); err != nil {
			return rollback(err)
		}
		joined = append(joined, t.ID)
		members = append(members, store.TodoBatchMember{ID: t.ID, Number: t.Number, Title: t.Title})
	}
	if err := s.mutateBatch(ctx, b, func(cur *store.TodoBatch) {
		cur.Members = append(cur.Members, members...)
		appendBatchChange(cur, now, "batch", string(BatchAdd), principal, "", "", "", map[string]any{"added": len(members)})
	}); err != nil {
		return rollback(err)
	}
	return joined, nil
}

// releaseBatchMembers clears batch_id on the rows a failed add wrote. It reads
// each row again inside the loop because the CAS closure must stay pure.
func (s *Service) releaseBatchMembers(ctx context.Context, principal, batchID string, ids []string) {
	repo := s.todosRepo()
	now := s.todoClock()
	for _, id := range ids {
		t, err := repo.Load(ctx, id)
		if err != nil || t.BatchID != batchID {
			continue
		}
		_ = repo.CAS(ctx, id, t.Rev, func(cur *store.Todo) {
			cur.BatchID = ""
			cur.UpdatedBy, cur.UpdatedAt = principal, now
			appendChange(cur, now, "batch", string(BatchRemove), principal, "rollback", "", "", map[string]any{"batch_id": batchID})
		})
	}
}

func (s *Service) batchRemove(ctx context.Context, b *store.TodoBatch, principal string, ids []string) error {
	repo := s.todosRepo()
	if len(ids) == 0 {
		return todoField("member_ids")
	}
	now := s.todoClock()
	drop := map[string]bool{}
	for _, id := range ids {
		drop[id] = true
		t, err := repo.Load(ctx, id)
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				continue
			}
			return err
		}
		if t.BatchID != b.ID {
			continue
		}
		if err := repo.CAS(ctx, t.ID, t.Rev, func(cur *store.Todo) {
			cur.BatchID = ""
			cur.UpdatedBy, cur.UpdatedAt = principal, now
			appendChange(cur, now, "batch", string(BatchRemove), principal, "", "", "", map[string]any{"batch_id": b.ID})
		}); err != nil {
			return err
		}
	}
	return s.mutateBatch(ctx, b, func(cur *store.TodoBatch) {
		kept := cur.Members[:0]
		for _, m := range cur.Members {
			if !drop[m.ID] {
				kept = append(kept, m)
			}
		}
		cur.Members = kept
		appendBatchChange(cur, now, "batch", string(BatchRemove), principal, "", "", "", map[string]any{"removed": len(ids)})
	})
}

// cancelBatch returns every member to scheduled and keeps a record with the
// reason (AC-31).
func (s *Service) cancelBatch(ctx context.Context, b *store.TodoBatch, principal, reason string) error {
	repo := s.todosRepo()
	now := s.todoClock()
	for _, m := range b.Members {
		t, err := repo.Load(ctx, m.ID)
		if err != nil {
			continue
		}
		if t.BatchID != b.ID {
			continue
		}
		if err := repo.CAS(ctx, t.ID, t.Rev, func(cur *store.Todo) {
			from := cur.Status
			cur.BatchID = ""
			cur.Status = string(todo.StatusSchedulable)
			cur.UpdatedBy, cur.UpdatedAt = principal, now
			appendChange(cur, now, "batch", string(BatchCancel), principal, reason, from, cur.Status, map[string]any{"batch_id": b.ID})
		}); err != nil {
			continue
		}
	}
	return s.mutateBatch(ctx, b, func(cur *store.TodoBatch) {
		from := cur.State
		cur.State = "cancelled"
		cur.EndReason = reason
		cur.SettledAt = &now
		appendBatchChange(cur, now, "batch", string(BatchCancel), principal, reason, from, "cancelled", nil)
	})
}

// ownerLevel reports the roles allowed to create a batch: the person who owns
// the unit and the action surface's operator.
func ownerLevel(r todo.Role) bool {
	return r == todo.RoleOwner || r == todo.RoleOperator
}

// d13Start is the operator's start: an open batch is validated first, then
// frozen, then started in the same call. The human path still freezes by hand.
func (s *Service) d13Start(ctx context.Context, b *store.TodoBatch, principal string, in TodoBatchInput) error {
	switch b.State {
	case "running":
		return todoBatchConflict("started")
	case "frozen":
		return s.startBatch(ctx, b, principal, in)
	case "open":
		if len(b.Members) == 0 {
			return todoBatchConflict("empty")
		}
		if err := s.validateBatchStart(ctx, b, in); err != nil {
			return err
		}
		now := s.todoClock()
		if err := s.mutateBatch(ctx, b, func(cur *store.TodoBatch) {
			cur.State = "frozen"
			cur.FrozenAt, cur.FrozenBy = &now, principal
			appendBatchChange(cur, now, "batch", string(BatchFreeze), principal, "", "open", "frozen", nil)
		}); err != nil {
			return err
		}
		fresh, err := s.todosRepo().LoadBatch(ctx, b.ID)
		if err != nil {
			return mapLoadErr(err)
		}
		return s.startBatch(ctx, fresh, principal, in)
	default:
		return todoBatchConflict("not_frozen")
	}
}

// validateBatchStart runs the start check without touching the batch. The
// operator's start relies on it to leave an open batch open when inputs are
// missing.
func (s *Service) validateBatchStart(ctx context.Context, b *store.TodoBatch, in TodoBatchInput) error {
	missingParams, missingBindings, err := s.checkBatchStart(ctx, b, in)
	if err != nil {
		return err
	}
	if len(missingParams) > 0 {
		return problem("bad_parameter", "required parameters are missing", map[string]any{"missing_parameters": missingParams})
	}
	if len(missingBindings) > 0 {
		return problem("bindings_missing", "asset bindings are missing", map[string]any{"missing_assets": missingBindings})
	}
	return nil
}

// checkBatchStart is the shared validation of startBatch and d13Start.
func (s *Service) checkBatchStart(ctx context.Context, b *store.TodoBatch, in TodoBatchInput) ([]string, []string, error) {
	workflowID := strings.TrimSpace(in.WorkflowID)
	if workflowID == "" {
		return nil, nil, problem("bad_parameter", "workflow_id is required", map[string]any{"missing_parameters": []string{"workflow_id"}})
	}
	check := s.todoCheckStart
	if check == nil {
		check = s.CheckStartInputs
	}
	return check(ctx, b.OrgID, b.BUID, workflowID, in.Parameters, in.Bindings)
}

// startBatch launches the delivery run. Parameters and bindings are checked
// first, with a machine-readable list of what is missing, so the person sees
// what to fill in rather than a 500 from the engine (AC-32).
func (s *Service) startBatch(ctx context.Context, b *store.TodoBatch, principal string, in TodoBatchInput) error {
	repo := s.todosRepo()
	workflowID := strings.TrimSpace(in.WorkflowID)
	if err := s.validateBatchStart(ctx, b, in); err != nil {
		return err
	}
	starter := s.todoStarter
	if starter == nil {
		starter = s.Start
	}
	res, err := starter(ctx, b.OrgID, b.BUID, workflowID, principal, in.Parameters, in.Bindings, "todo-batch:"+b.ID)
	if err != nil {
		return err
	}
	now := s.todoClock()
	if err := s.mutateBatch(ctx, b, func(cur *store.TodoBatch) {
		cur.State = "running"
		cur.WorkflowID = workflowID
		cur.Parameters = in.Parameters
		cur.InstanceID = res.Workflow.ID
		cur.StartedBy, cur.StartedAt = principal, &now
		appendBatchChange(cur, now, "batch", string(BatchStart), principal, "", "frozen", "running",
			map[string]any{"instance_id": res.Workflow.ID, "workflow_id": workflowID})
	}); err != nil {
		return err
	}
	for _, m := range b.Members {
		t, err := repo.Load(ctx, m.ID)
		if err != nil {
			continue
		}
		if err := repo.CAS(ctx, t.ID, t.Rev, func(cur *store.Todo) {
			from := cur.Status
			cur.Status = string(todo.StatusDelivering)
			cur.Delivery = &store.TodoDelivery{InstanceID: res.Workflow.ID, WorkflowID: workflowID, StartedAt: now}
			cur.UpdatedBy, cur.UpdatedAt = principal, now
			appendChange(cur, now, "batch", string(BatchStart), principal, "", from, cur.Status,
				map[string]any{"batch_id": b.ID, "instance_id": res.Workflow.ID})
		}); err != nil {
			return err
		}
	}
	return nil
}

// CheckStartInputs is the real check a batch start runs before it calls the
// engine: declared parameters and their defaults, then the asset bindings a run
// needs. Both lists come back whole so a UI can show them together.
func (s *Service) CheckStartInputs(ctx context.Context, orgID, buID, workflowID string, params map[string]any, bindings map[string]spec.AssetBinding) ([]string, []string, error) {
	decls, err := s.containerParameters(ctx, orgID, buID)
	if err != nil {
		return nil, nil, err
	}
	var missingParams []string
	for _, p := range decls {
		if !p.Required || p.Default != nil {
			continue
		}
		if v, ok := params[p.ID]; !ok || v == nil || v == "" {
			missingParams = append(missingParams, p.ID)
		}
	}
	version, err := s.PublishedVersion(ctx, orgID, buID, workflowID)
	if err != nil {
		return nil, nil, err
	}
	var wf spec.Workflow
	if err := json.Unmarshal(version.Spec, &wf); err != nil {
		return nil, nil, err
	}
	rawBU, err := s.currentSpec(ctx, orgID, buID)
	if err != nil {
		return nil, nil, err
	}
	buDoc, err := spec.Decode(rawBU)
	if err != nil {
		return nil, nil, err
	}
	defaults, err := s.assetBindingsMap(ctx, orgID, buID)
	if err != nil {
		return nil, nil, err
	}
	missingBindings := MissingForStart(spec.BindingNeeds(buDoc.BusinessUnit, wf), defaults, bindings)
	return missingParams, missingBindings, nil
}

// settleTodoBatch is the write-back: a completed run finishes its todos, any
// other outcome returns them to scheduled. It is idempotent; the second call
// sees a batch that is no longer running.
func (s *Service) settleTodoBatch(ctx context.Context, instanceID string) {
	repo := s.todosRepo()
	if repo == nil || instanceID == "" {
		return
	}
	b, err := repo.BatchByInstance(ctx, instanceID)
	if err != nil || b.State != "running" {
		return
	}
	state, ok := s.todoInstanceStateOf(ctx, instanceID)
	// Only a terminal run settles the batch. The sweep runs every second, so
	// reading "not completed" as "cancelled" would kill a batch one tick after
	// it started (FR-9).
	if !ok || !instanceSettled(state) {
		return
	}
	completed := state == "completed"
	now := s.todoClock()
	target := "cancelled"
	reason := "instance_" + state
	if completed {
		target, reason = "done", "instance_completed"
	}
	err = repo.CASBatch(ctx, b.ID, b.Rev, func(cur *store.TodoBatch) {
		if cur.State != "running" {
			return
		}
		cur.State = target
		cur.SettledAt = &now
		cur.EndReason = reason
		cur.UpdatedAt = now
		appendBatchChange(cur, now, "batch", "settle", "engine", reason, "running", target, nil)
	})
	if err != nil && !errors.Is(err, ErrConflict) {
		return
	}
	for _, m := range b.Members {
		t, lerr := repo.Load(ctx, m.ID)
		if lerr != nil {
			continue
		}
		if todo.Status(t.Status) != todo.StatusDelivering {
			continue
		}
		if t.Delivery == nil || t.Delivery.InstanceID != instanceID {
			continue
		}
		to := todo.StatusSchedulable
		if completed {
			to = todo.StatusDone
		}
		_ = repo.CAS(ctx, t.ID, t.Rev, func(cur *store.Todo) {
			from := cur.Status
			cur.Status = string(to)
			if cur.Delivery != nil {
				cur.Delivery.SettledAt = &now
			}
			cur.UpdatedBy, cur.UpdatedAt = "engine", now
			appendChange(cur, now, "batch", "settle", "engine", reason, from, cur.Status, map[string]any{"batch_id": b.ID})
		})
	}
}

// sweepTodos is the fallback: a hook that did not run (crash, restart, an
// instance ended by another path) is repaired on the next tick.
func (s *Service) sweepTodos(ctx context.Context) {
	repo := s.todosRepo()
	if repo == nil {
		return
	}
	rows, err := repo.ListBatches(ctx, bson.M{"state": "running"}, bson.D{{Key: "started_at", Value: 1}})
	if err != nil {
		return
	}
	for _, b := range rows {
		s.settleTodoBatch(ctx, b.InstanceID)
	}
}

func (s *Service) todoInstanceStateOf(ctx context.Context, id string) (string, bool) {
	if s.todoInstanceState != nil {
		return s.todoInstanceState(ctx, id)
	}
	if s.Store != nil {
		if wf, ok := s.Store.LoadWorkflow(id); ok {
			return wf.State, true
		}
	}
	return "", false
}

// newTodoID is random, not clock-based: two concurrent creates must not share
// an id even when they land in the same nanosecond.
func newTodoID(prefix string) string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return newID(prefix)
	}
	return prefix + "_" + hex.EncodeToString(b[:])
}

// instanceSettled reports the run states that end a batch. "running", "blocked"
// and "waiting_child" are alive; an unknown state is not a reason to cancel.
func instanceSettled(state string) bool {
	switch state {
	case "completed", "failed", "cancelled":
		return true
	}
	return false
}
