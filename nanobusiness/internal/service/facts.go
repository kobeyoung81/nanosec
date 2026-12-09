package service

import (
	"context"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/engine"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
)

// dbFacts answers the evaluator's questions from the durable tables. It is the
// only place that knows how "an approval" or "a commitment" is stored, which is
// what keeps engine free of the database.
type dbFacts struct {
	s     *Service
	ctx   context.Context
	orgID string
	wf    *store.Workflow
	def   spec.Workflow
}

func (f dbFacts) AssetRevision(asset string) int {
	// Revisions live in bu_asset_revisions; bu_assets only carries the counter
	// when something increments it. Reading the ledger is the truthful answer and
	// works for every asset the engine ever produced.
	var row struct {
		Revision int `bson:"revision"`
	}
	if err := f.s.DB.Collection("bu_asset_revisions").FindOne(f.ctx,
		bson.M{"asset_id": asset},
		options.FindOne().SetSort(bson.D{{Key: "revision", Value: -1}})).Decode(&row); err != nil {
		return 0
	}
	return row.Revision
}

func (f dbFacts) ApprovalCount(task string, distinct bool) int {
	filter := bson.M{"workflow_id": f.wf.ID, "task_key": task}
	if distinct {
		var vals []string
		if err := f.s.DB.Collection("bu_approvals").Distinct(f.ctx, "approver", filter).Decode(&vals); err != nil {
			return 0
		}
		return len(vals)
	}
	n, err := f.s.DB.Collection("bu_approvals").CountDocuments(f.ctx, filter)
	if err != nil {
		return 0
	}
	return int(n)
}

// HumanSignoffs counts distinct approvers of this instance who are bound to the
// role. Reading it from tickets keeps "a person signed off" and "an approval
// exists" the same fact instead of two tables that can disagree.
func (f dbFacts) HumanSignoffs(role string) int {
	if role == "" {
		return 0
	}
	var approvers []string
	if err := f.s.DB.Collection("bu_approvals").Distinct(f.ctx, "approver", bson.M{"workflow_id": f.wf.ID}).Decode(&approvers); err != nil {
		return 0
	}
	principals := make([]any, 0, len(approvers))
	for _, v := range approvers {
		if v != "" {
			principals = append(principals, v)
		}
	}
	if len(principals) == 0 {
		return 0
	}
	n, err := f.s.DB.Collection("bu_role_bindings").CountDocuments(f.ctx, bson.M{
		"org_id": f.orgID, "bu_id": f.wf.BUID, "role_id": role,
		"principal": bson.M{"$in": principals},
	})
	if err != nil {
		return 0
	}
	return int(n)
}

func (f dbFacts) EventCount(eventType string, within time.Duration, outcome, node string) int {
	filter := bson.M{"workflow_id": f.wf.ID, "type": eventType}
	if within > 0 {
		filter["at"] = bson.M{"$gte": f.s.Now().Add(-within)}
	}
	if outcome != "" {
		filter["outcome"] = outcome
	}
	if node != "" {
		filter["node"] = node
	}
	n, err := f.s.DB.Collection("bu_events").CountDocuments(f.ctx, filter)
	if err != nil {
		return 0
	}
	return int(n)
}

// TaskDoneBeforeDue compares the first task.ready and the task.completed event.
// A task still running is not late-yet but is also not met, so it answers
// (false, true); a task without a commitment answers (false, false).
func (f dbFacts) TaskDoneBeforeDue(taskKey string) (bool, bool) {
	var def *spec.Task
	for i := range f.def.Tasks {
		if f.def.Tasks[i].ID == taskKey {
			def = &f.def.Tasks[i]
			break
		}
	}
	if def == nil || def.Commitment == nil || def.Commitment.Due == "" {
		return false, false
	}
	dueAt, ok := parseDue(def.Commitment.Due, f.wf.StartedAt)
	if !ok {
		return false, false
	}
	cur, err := f.s.DB.Collection("bu_events").Find(f.ctx, bson.M{
		"workflow_id": f.wf.ID,
		"node":        taskKey,
		"type":        bson.M{"$in": []string{"task.ready", "task.completed"}},
	})
	if err != nil {
		return false, false
	}
	defer cur.Close(f.ctx)
	var readyAt, doneAt *time.Time
	for cur.Next(f.ctx) {
		var row struct {
			Type string    `bson:"type"`
			At   time.Time `bson:"at"`
		}
		if err := cur.Decode(&row); err != nil {
			continue
		}
		at := row.At
		switch row.Type {
		case "task.ready":
			if readyAt == nil {
				readyAt = &at
			}
		case "task.completed":
			if doneAt == nil {
				doneAt = &at
			}
		}
	}
	if readyAt == nil {
		return false, false
	}
	if doneAt == nil {
		// Still running: not met, but the question was answerable.
		return false, true
	}
	return !doneAt.After(dueAt), true
}

// AssetContent reads the newest revision's inline body for this instance. The
// workflow id is part of the filter because revisions are numbered per
// (workflow, asset): two runs of the same workflow each start at 1, and reading
// the collection by asset id alone would mix them.
func (f dbFacts) AssetContent(asset string) (string, bool) {
	var row struct {
		Content string `bson:"content"`
	}
	if err := f.s.DB.Collection("bu_asset_revisions").FindOne(f.ctx,
		bson.M{"workflow_id": f.wf.ID, "asset_id": asset},
		options.FindOne().SetSort(bson.D{{Key: "revision", Value: -1}})).Decode(&row); err != nil {
		return "", false
	}
	if strings.TrimSpace(row.Content) == "" {
		return "", false
	}
	return row.Content, true
}

// newDBFacts builds the evaluator's view of one instance.
func newDBFacts(s *Service, ctx context.Context, orgID string, wf *store.Workflow, wfSpec spec.Workflow) engine.Facts {
	return dbFacts{s: s, ctx: ctx, orgID: orgID, wf: wf, def: wfSpec}
}

// goalVerdict is the sixth decision point as a pure function: a definition with
// no evaluator leaves the judgement to a person and always ends; one with an
// evaluator ends only on met.
func goalVerdict(wf spec.Workflow, facts engine.Facts) (engine.Verdict, string) {
	if wf.Intent.Evaluator == "" {
		return engine.Met, ""
	}
	return engine.Evaluate(wf.Intent, facts)
}
