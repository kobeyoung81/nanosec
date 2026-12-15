package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
)

// workflowVersions lists every published version of one workflow. A unit test
// injects the list through the versions seam; production reads
// bu_workflow_versions.
func (s *Service) workflowVersions(ctx context.Context, orgID, buID, workflowID string) ([]WorkflowVersion, error) {
	if s.versions != nil {
		return s.versions(ctx, orgID, buID, workflowID)
	}
	if s.DB == nil {
		return nil, ErrNotPublished
	}
	cur, err := s.DB.Collection("bu_workflow_versions").Find(ctx,
		bson.M{"org_id": orgID, "bu_id": buID, "workflow_id": workflowID})
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	var out []WorkflowVersion
	for cur.Next(ctx) {
		var v WorkflowVersion
		if err := cur.Decode(&v); err == nil {
			out = append(out, v)
		}
	}
	return out, cur.Err()
}

// versionByID reads one version through the same seam, so Instance can run in
// a unit test that only injected the versions list.
func (s *Service) versionByID(ctx context.Context, wf *store.Workflow, id string) (*WorkflowVersion, error) {
	if id == "" {
		return &WorkflowVersion{}, nil
	}
	if s.versions != nil {
		all, err := s.versions(ctx, wf.OrgID, wf.BUID, wf.WorkflowID)
		if err != nil {
			return nil, err
		}
		for i := range all {
			if all[i].ID == id {
				v := all[i]
				return &v, nil
			}
		}
		return nil, ErrNotFound
	}
	if s.DB == nil {
		return nil, ErrNotPublished
	}
	var v WorkflowVersion
	err := s.DB.Collection("bu_workflow_versions").FindOne(ctx, bson.M{"_id": id}).Decode(&v)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &v, nil
}

// upgradeTarget picks the newest published version newer than the one the
// instance is pinned to, or nil when there is none.
func upgradeTarget(current *WorkflowVersion, all []WorkflowVersion) *WorkflowVersion {
	if current == nil {
		return nil
	}
	var best *WorkflowVersion
	for i := range all {
		v := &all[i]
		if v.Number <= current.Number {
			continue
		}
		if best == nil || v.Number > best.Number {
			best = v
		}
	}
	return best
}

// checkUpgradeKeys refuses an upgrade whose definition dropped a task key an
// existing task row still points at.
func checkUpgradeKeys(tasks []*store.Task, next spec.Workflow) error {
	have := make(map[string]bool, len(next.Tasks))
	for _, t := range next.Tasks {
		have[t.ID] = true
	}
	for _, t := range tasks {
		if !have[t.Key] {
			return problem("task_key_missing", fmt.Sprintf("task %s is not in the new version", t.Key), map[string]any{"task_key": t.Key})
		}
	}
	return nil
}

// SurfaceInstanceUpgrade moves a running or blocked instance to the newest
// published version of its workflow. Completed tasks and their assets stay as
// they are; only the version pointer changes.
func (s *Service) SurfaceInstanceUpgrade(ctx context.Context, agentID, orgID, instanceID, reason string) (res *StartResult, err error) {
	ctx = WithOperator(ctx, orgID)
	actor := PrincipalAgent + agentID
	rec := store.ActionRecord{
		OrgID: orgID, Actor: actor, Action: "upgrade_instance",
		ObjectType: "instance", ObjectID: instanceID, Reason: trimmedReason(reason),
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
	if s.Store == nil {
		return nil, problem("storage_unavailable", "the runtime has no storage", nil)
	}
	wf, ok := s.Store.LoadWorkflow(instanceID)
	if !ok || wf.OrgID != orgID {
		return nil, ErrNotFound
	}
	rec.BUID = wf.BUID
	if wf.State != "running" && wf.State != "blocked" {
		return nil, fmt.Errorf("%w: instance is %s", ErrConflict, wf.State)
	}
	all, err := s.workflowVersions(ctx, orgID, wf.BUID, wf.WorkflowID)
	if err != nil {
		return nil, err
	}
	var current *WorkflowVersion
	for i := range all {
		if all[i].ID == wf.VersionID {
			v := all[i]
			current = &v
			break
		}
	}
	if current == nil {
		v, verr := s.versionByID(ctx, wf, wf.VersionID)
		if verr != nil {
			return nil, verr
		}
		current = v
	}
	target := upgradeTarget(current, all)
	if target == nil {
		return nil, problem("no_newer_version", "there is no newer published version", nil)
	}
	var nextSpec spec.Workflow
	if err := json.Unmarshal(target.Spec, &nextSpec); err != nil {
		return nil, err
	}
	tasks := s.Store.ListTasks(func(t *store.Task) bool { return t.WorkflowID == wf.ID })
	if err := checkUpgradeKeys(tasks, nextSpec); err != nil {
		return nil, err
	}
	detail["from_version"] = current.Number
	detail["to_version"] = target.Number
	if err := s.Store.SetWorkflowVersion(wf.ID, target.ID); err != nil {
		if errors.Is(err, store.ErrConflict) {
			return nil, fmt.Errorf("%w: %v", ErrConflict, err)
		}
		if errors.Is(err, store.ErrNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if _, err := s.emit(ctx, orgID, wf, "workflow.upgraded", "", "", "upgrade", actor); err != nil {
		return nil, err
	}
	res, err = s.Instance(ctx, orgID, instanceID)
	return res, err
}
