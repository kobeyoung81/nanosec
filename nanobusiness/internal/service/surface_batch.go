package service

import (
	"context"
	"strings"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
)

// SurfaceBatchCreate is the action surface's batch creation: bu_id and name
// only. Members join one at a time through SurfaceTodoAct(batch_add), so each
// member leaves its own record.
func (s *Service) SurfaceBatchCreate(ctx context.Context, agentID, orgID, buID, name string) (batch *store.TodoBatch, err error) {
	ctx = WithOperator(ctx, orgID)
	actor := PrincipalAgent + agentID
	rec := store.ActionRecord{
		OrgID: orgID, BUID: buID, Actor: actor, Action: "batch_create",
		ObjectType: "unit", ObjectID: buID,
	}
	detail := map[string]any{}
	defer func() {
		if batch != nil {
			detail["batch_id"] = batch.ID
		}
		err = s.recordOutcome(ctx, &rec, err, detail)
	}()
	if !s.isOperator(ctx, actor, orgID) {
		return nil, forbiddenOperator()
	}
	batch, err = s.TodoBatchCreate(ctx, actor, orgID, buID, name, nil)
	return batch, err
}

// SurfaceBatchStart starts a batch from the action surface. An open batch is
// validated first and frozen internally; a frozen one starts as it is.
func (s *Service) SurfaceBatchStart(ctx context.Context, agentID, orgID, batchID, workflowID string, params map[string]any, bindings map[string]spec.AssetBinding) (batch *store.TodoBatch, err error) {
	ctx = WithOperator(ctx, orgID)
	actor := PrincipalAgent + agentID
	rec := store.ActionRecord{
		OrgID: orgID, Actor: actor, Action: "batch_start",
		ObjectType: "batch", ObjectID: batchID,
	}
	detail := map[string]any{"batch_id": strings.TrimSpace(batchID)}
	defer func() {
		if batch != nil {
			rec.BUID = batch.BUID
		}
		err = s.recordOutcome(ctx, &rec, err, detail)
	}()
	if !s.isOperator(ctx, actor, orgID) {
		return nil, forbiddenOperator()
	}
	batch, err = s.TodoBatchAct(ctx, actor, batchID, BatchStart, TodoBatchInput{
		WorkflowID: workflowID, Parameters: params, Bindings: bindings,
	})
	return batch, err
}
