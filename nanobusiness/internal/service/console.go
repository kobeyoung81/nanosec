package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
)

// DefinitionRow is one published workflow definition in the workbench's
// "工作流" panel: enough to start it without opening the library.
type DefinitionRow struct {
	BUID        string    `json:"bu_id"`
	BUName      string    `json:"bu_name"`
	WorkflowID  string    `json:"workflow_id"`
	Name        string    `json:"name"`
	Number      int       `json:"number"`
	Tasks       int       `json:"tasks"`
	Transitions int       `json:"transitions"`
	PublishedAt time.Time `json:"published_at"`
	PublishedBy string    `json:"published_by"`
}

// Definitions lists the newest published row per (BU, workflow).
func (s *Service) Definitions(ctx context.Context, orgID string) ([]DefinitionRow, error) {
	cur, err := s.DB.Collection("bu_workflow_versions").Find(ctx, bson.M{"org_id": orgID},
		options.Find().SetSort(bson.D{
			{Key: "bu_id", Value: 1},
			{Key: "workflow_id", Value: 1},
			{Key: "number", Value: -1},
		}))
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	names := s.buNames(ctx, orgID)
	seen := map[string]bool{}
	out := []DefinitionRow{}
	for cur.Next(ctx) {
		var v WorkflowVersion
		if err := cur.Decode(&v); err != nil {
			continue
		}
		key := v.BUID + "\x00" + v.WorkflowID
		if seen[key] {
			continue
		}
		seen[key] = true
		var wf spec.Workflow
		_ = json.Unmarshal(v.Spec, &wf)
		name := wf.Name
		if name == "" {
			name = v.WorkflowID
		}
		out = append(out, DefinitionRow{
			BUID: v.BUID, BUName: names[v.BUID], WorkflowID: v.WorkflowID,
			Name: name, Number: v.Number, Tasks: len(wf.Tasks), Transitions: len(wf.Transitions),
			PublishedAt: v.CreatedAt, PublishedBy: v.Actor,
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].BUName != out[j].BUName {
			return out[i].BUName < out[j].BUName
		}
		return out[i].Name < out[j].Name
	})
	return out, cur.Err()
}

// TaskRow is one row of the cross-unit task overview.
type TaskRow struct {
	TaskID         string     `json:"task_id"`
	Key            string     `json:"key"`
	Title          string     `json:"title,omitempty"`
	BUID           string     `json:"bu_id"`
	BUName         string     `json:"bu_name"`
	WorkflowID     string     `json:"workflow_id"`
	WorkflowName   string     `json:"workflow_name"`
	Role           string     `json:"role,omitempty"`
	State          string     `json:"state"`
	Stalled        bool       `json:"stalled,omitempty"`
	Assignee       string     `json:"assignee,omitempty"`
	Attempts       int        `json:"attempts"`
	UpdatedAt      time.Time  `json:"updated_at"`
	LastActivityAt *time.Time `json:"last_activity_at,omitempty"`
	LeaseUntil     *time.Time `json:"lease_until,omitempty"`
	BreachedAt     *time.Time `json:"breached_at,omitempty"`
}

// Tasks reads the task overview. The org is always taken from the caller, never
// from the filter, so a request cannot widen its own scope.
// TaskTotal is the number behind a page ("1–50 of 128"), under the same filter.
func (s *Service) TaskTotal(ctx context.Context, orgID string, f store.TaskFilter) (int64, error) {
	f.OrgID = orgID
	return store.CountTasks(ctx, s.DB, f)
}

// Stats is the number strip on the console's overview. Counts are scoped to one
// unit when buID is set, otherwise to the whole organisation. The five task
// counts plus completed_7d add up to tasks_total: a task is in exactly one of
// them.
type Stats struct {
	TasksTotal     int64 `json:"tasks_total"`
	Ready          int64 `json:"tasks_ready"`
	InProgress     int64 `json:"tasks_in_progress"`
	Pending        int64 `json:"tasks_pending"`
	Assigned       int64 `json:"tasks_assigned"`
	AwaitingHuman  int64 `json:"tasks_awaiting_human"`
	Overdue        int64 `json:"tasks_overdue"`
	Completed7d    int64 `json:"tasks_completed_7d"`
	InstancesRun   int64 `json:"instances_running"`
	InstancesBlock int64 `json:"instances_blocked"`
	// LongestBlockedSeconds is "how long has the worst instance been stuck"; the
	// overview prints it beside the blocked count.
	LongestBlockedSeconds int64 `json:"longest_blocked_seconds"`
	// The rework block: how often work goes back, and the two waits that say
	// where the time goes. A nil average means "no sample", never "0 秒".
	Rework7d            int64    `json:"tasks_reworked_7d"`
	DispatchToAckAvgSec *float64 `json:"dispatch_to_ack_avg_seconds,omitempty"`
	DispatchToAckN      int64    `json:"dispatch_to_ack_samples"`
	AckToDeliverAvgSec  *float64 `json:"ack_to_deliver_avg_seconds,omitempty"`
	AckToDeliverN       int64    `json:"ack_to_deliver_samples"`
}

// Stats answers the overview's numbers in a handful of indexed counts.
func (s *Service) Stats(ctx context.Context, orgID, buID string) (Stats, error) {
	scope := bson.M{"org_id": orgID}
	if buID != "" {
		scope["bu_id"] = buID
	}
	with := func(extra bson.M) bson.M {
		out := bson.M{}
		for k, v := range scope {
			out[k] = v
		}
		for k, v := range extra {
			out[k] = v
		}
		return out
	}
	count := func(coll string, filter bson.M) int64 {
		n, err := s.DB.Collection(coll).CountDocuments(ctx, filter)
		if err != nil {
			return 0
		}
		return n
	}
	var out Stats
	out.TasksTotal = count("bu_tasks", scope)
	out.Ready = count("bu_tasks", with(bson.M{"state": store.TaskReady}))
	out.InProgress = count("bu_tasks", with(bson.M{"state": store.TaskInProgress}))
	out.Pending = count("bu_tasks", with(bson.M{"state": store.TaskPending}))
	out.Assigned = count("bu_tasks", with(bson.M{"state": store.TaskAssigned}))
	out.AwaitingHuman = count("bu_tasks", with(bson.M{"state": store.TaskAwaitingHuman}))
	out.Overdue = count("bu_tasks", with(bson.M{"breached_at": bson.M{"$ne": nil}}))
	out.Completed7d = count("bu_tasks", with(bson.M{
		"state":      store.TaskCompleted,
		"updated_at": bson.M{"$gte": s.Now().Add(-7 * 24 * time.Hour)},
	}))
	out.InstancesRun = count("bu_workflows", with(bson.M{"state": "running"}))
	out.InstancesBlock = count("bu_workflows", with(bson.M{"state": "blocked"}))
	var oldest struct {
		Since *time.Time `bson:"blocked_since"`
	}
	if err := s.DB.Collection("bu_workflows").FindOne(ctx,
		with(bson.M{"state": "blocked", "blocked_since": bson.M{"$ne": nil}}),
		options.FindOne().SetSort(bson.M{"blocked_since": 1})).Decode(&oldest); err == nil && oldest.Since != nil {
		if d := s.Now().Sub(*oldest.Since); d > 0 {
			out.LongestBlockedSeconds = int64(d.Seconds())
		}
	}
	since := s.Now().Add(-7 * 24 * time.Hour)
	if rows, err := s.roundRows(ctx, orgID, buID, since); err == nil {
		sum := SummarizeRounds(rows, since, s.Now())
		out.Rework7d, out.DispatchToAckAvgSec, out.DispatchToAckN,
			out.AckToDeliverAvgSec, out.AckToDeliverN = sum.Rework, sum.DispatchToAckAvgSec,
			sum.DispatchToAckN, sum.AckToDeliverAvgSec, sum.AckToDeliverN
	}
	return out, nil
}

// roundRows reads the rounds that started inside the window. One aggregate with
// a $match before and after $unwind: the second match drops the rounds of a task
// that has one recent round and older ones.
func (s *Service) roundRows(ctx context.Context, orgID, buID string, since time.Time) ([]RoundRow, error) {
	match := bson.M{"org_id": orgID, "rounds.started_at": bson.M{"$gte": since}}
	if buID != "" {
		match["bu_id"] = buID
	}
	cur, err := s.DB.Collection("bu_tasks").Aggregate(ctx, mongo.Pipeline{
		{{Key: "$match", Value: match}},
		{{Key: "$unwind", Value: "$rounds"}},
		{{Key: "$match", Value: bson.M{"rounds.started_at": bson.M{"$gte": since}}}},
		{{Key: "$project", Value: bson.M{"bu_id": 1, "task_id": "$_id", "rounds": 1}}},
	})
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	var out []RoundRow
	for cur.Next(ctx) {
		var row struct {
			TaskID string `bson:"task_id"`
			BUID   string `bson:"bu_id"`
			Round  struct {
				Round        int        `bson:"round"`
				Rework       bool       `bson:"rework"`
				StartedAt    time.Time  `bson:"started_at"`
				DispatchedAt *time.Time `bson:"dispatched_at"`
				AckedAt      *time.Time `bson:"acked_at"`
				DeliveredAt  *time.Time `bson:"delivered_at"`
			} `bson:"rounds"`
		}
		if err := cur.Decode(&row); err != nil {
			continue
		}
		out = append(out, RoundRow{
			TaskID: row.TaskID, BUID: row.BUID, Round: row.Round.Round, Rework: row.Round.Rework,
			StartedAt: row.Round.StartedAt, DispatchedAt: row.Round.DispatchedAt,
			AckedAt: row.Round.AckedAt, DeliveredAt: row.Round.DeliveredAt,
		})
	}
	return out, cur.Err()
}

func (s *Service) Tasks(ctx context.Context, orgID string, f store.TaskFilter) ([]TaskRow, error) {
	f.OrgID = orgID
	tasks, err := store.QueryTasks(ctx, s.DB, f)
	if err != nil {
		return nil, err
	}
	if len(tasks) == 0 {
		return []TaskRow{}, nil
	}
	names := s.buNames(ctx, orgID)
	ids := make([]string, 0, len(tasks))
	seenID := map[string]bool{}
	for _, t := range tasks {
		if !seenID[t.WorkflowID] {
			seenID[t.WorkflowID] = true
			ids = append(ids, t.WorkflowID)
		}
	}
	wfs := map[string]*store.Workflow{}
	cur, err := s.DB.Collection("bu_workflows").Find(ctx,
		bson.M{"_id": bson.M{"$in": ids}, "org_id": orgID})
	if err != nil {
		return nil, err
	}
	for cur.Next(ctx) {
		var wf store.Workflow
		if err := cur.Decode(&wf); err == nil {
			wfs[wf.ID] = &wf
		}
	}
	cur.Close(ctx)

	specs := map[string]spec.Workflow{}
	versionSpec := func(id string) spec.Workflow {
		if wfSpec, ok := specs[id]; ok {
			return wfSpec
		}
		var v WorkflowVersion
		if err := s.DB.Collection("bu_workflow_versions").FindOne(ctx, bson.M{"_id": id}).Decode(&v); err != nil {
			return spec.Workflow{}
		}
		var wfSpec spec.Workflow
		_ = json.Unmarshal(v.Spec, &wfSpec)
		specs[id] = wfSpec
		return wfSpec
	}

	out := make([]TaskRow, 0, len(tasks))
	for _, t := range tasks {
		wf := wfs[t.WorkflowID]
		if wf == nil {
			continue
		}
		wfSpec := versionSpec(wf.VersionID)
		row := newTaskRow(t, wf, names[wf.BUID], wfSpec.Name)
		if def := defByID(wfSpec, t.Key); def != nil {
			row.Title = def.Title
			if role, ok := grantRole(def.Grant); ok {
				row.Role = role
			}
		}
		out = append(out, row)
	}
	return out, nil
}

// newTaskRow maps one stored task to the overview row. It is separate from the
// database read so the stalled flag and the last-activity time can be pinned
// without a Mongo instance.
func newTaskRow(t *store.Task, wf *store.Workflow, buName, wfName string) TaskRow {
	return TaskRow{
		TaskID: t.ID, Key: t.Key, BUID: wf.BUID, BUName: buName,
		WorkflowID: wf.WorkflowID, WorkflowName: wfName,
		State: t.State, Stalled: t.Stalled, Assignee: t.Assignee, Attempts: t.Attempts,
		UpdatedAt: t.UpdatedAt, LastActivityAt: t.LastActivityAt,
		LeaseUntil: t.LeaseUntil, BreachedAt: t.BreachedAt,
	}
}

// BusinessDraft returns the unit's unpublished edit, or nil when there is none.
func (s *Service) BusinessDraft(ctx context.Context, orgID, buID string) (*Draft, error) {
	d, err := s.DraftGet(ctx, orgID, orgID+":"+buID)
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	return d, err
}

// SaveBusinessDraft validates a spec and stores it as the unit's draft. It never
// creates a version: publishing is Activate, which is a separate decision.
//
// expectedChecksum is the optimistic lock the editing surface uses: it must equal
// the checksum of the draft the caller read (or, when there is no draft, the unit's
// newest version). An empty value means "no check" and keeps the console's form
// working unchanged.
func (s *Service) SaveBusinessDraft(ctx context.Context, orgID, buID string, raw json.RawMessage, expectedChecksum string) (*Draft, error) {
	if len(raw) == 0 {
		return nil, fmt.Errorf("%w: spec is required", ErrBadBody)
	}
	bu, err := s.Get(ctx, orgID, buID)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(expectedChecksum) != "" {
		current, err := s.draftChecksum(ctx, orgID, buID)
		if err != nil {
			return nil, err
		}
		if err := checksumGate(expectedChecksum, current); err != nil {
			return nil, err
		}
	}
	rep, err := spec.Validate(raw)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrSchemaInvalid, err)
	}
	doc, err := spec.Decode(raw)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrSchemaInvalid, err)
	}
	// A unit carries a copy of the definition it was created from, so the
	// document keeps the definition's id. Comparing it with the unit id would
	// reject every unit whose id was chosen by hand.
	if err := docIDMatches(doc.BusinessUnit.ID, bu.SpecID, buID); err != nil {
		return nil, err
	}
	// An old id is a one-way edge: re-declaring one would make the alias chain
	// ambiguous, and a pinned instance would resolve to the wrong role.
	if err := s.guardAliasReuse(ctx, orgID, buID, raw); err != nil {
		return nil, err
	}
	sum := sha256.Sum256(raw)
	checksum := "sha256:" + hex.EncodeToString(sum[:])
	reportID := newID("rep")
	if _, err := s.DB.Collection("bu_check_reports").InsertOne(ctx, bson.M{
		"_id": reportID, "target_type": "bu_version", "target_id": buID,
		"checks": rep.Checks, "summary": rep.Summary,
		"evaluators_version": rep.EvaluatorsVersion, "actor": orgID, "at": s.Now(),
	}); err != nil {
		return nil, err
	}
	now := s.Now()
	draftID := orgID + ":" + buID
	if _, err := s.DB.Collection("bu_import_drafts").UpdateOne(ctx,
		bson.M{"_id": draftID},
		bson.M{
			"$set": bson.M{
				"org_id": orgID, "bu_id": buID, "step": "preview",
				"source": bson.M{"name": buID + ".bu.json", "checksum": checksum},
				"spec":   raw, "report_id": reportID, "updated_at": now,
			},
			"$setOnInsert": bson.M{"created_by": orgID, "created_at": now},
		}, options.UpdateOne().SetUpsert(true)); err != nil {
		return nil, err
	}
	return s.DraftGet(ctx, orgID, draftID)
}

// draftChecksum is the value expectedChecksum is compared against: the stored
// draft's digest, or the newest version's when nothing is being edited.
func (s *Service) draftChecksum(ctx context.Context, orgID, buID string) (string, error) {
	var draft struct {
		Source struct {
			Checksum string `bson:"checksum"`
		} `bson:"source"`
	}
	err := s.DB.Collection("bu_import_drafts").FindOne(ctx,
		bson.M{"org_id": orgID, "bu_id": buID}).Decode(&draft)
	if err == nil {
		return draft.Source.Checksum, nil
	}
	if !errors.Is(err, mongo.ErrNoDocuments) {
		return "", err
	}
	var v Version
	err = s.DB.Collection("bu_versions").FindOne(ctx,
		bson.M{"org_id": orgID, "bu_id": buID},
		options.FindOne().SetSort(bson.M{"number": -1})).Decode(&v)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return v.Checksum, nil
}

// CheckDraft validates what Activate would freeze: the draft when one exists,
// otherwise the newest version.
func (s *Service) CheckDraft(ctx context.Context, orgID, buID string) (*spec.Report, error) {
	if _, err := s.Get(ctx, orgID, buID); err != nil {
		return nil, err
	}
	raw, _, err := s.specForUnit(ctx, orgID, buID)
	if err != nil {
		return nil, err
	}
	return spec.Validate(raw)
}

// PatchDraft applies the field-level ops to the current draft and stores the
// result. The ops themselves are pure (internal/spec); the two database rules
// that an edit must not break live here: a workflow with a live instance may not
// disappear, and a binding for an element that no longer exists is removed.
func (s *Service) PatchDraft(ctx context.Context, orgID, buID string, ops []spec.PatchOp, expectedChecksum string) (*Draft, error) {
	// The prune is told what this very edit still needs, derived from the ops
	// here rather than taken as a parameter: a rename cannot delete the rows its
	// own migration is about to copy.
	keepRoles := keepFromOps(ops)
	if len(ops) == 0 {
		return nil, fmt.Errorf("%w: ops are required", ErrBadBody)
	}
	if _, err := s.Get(ctx, orgID, buID); err != nil {
		return nil, err
	}
	raw, _, err := s.specForUnit(ctx, orgID, buID)
	if err != nil {
		return nil, err
	}
	out, err := spec.Apply(raw, ops)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBadBody, err)
	}
	if err := s.guardRemovedWorkflows(ctx, orgID, buID, raw, out); err != nil {
		return nil, err
	}
	d, err := s.SaveBusinessDraft(ctx, orgID, buID, out, expectedChecksum)
	if err != nil {
		return nil, err
	}
	if err := s.pruneBindings(ctx, orgID, buID, out, keepRoles); err != nil {
		return nil, err
	}
	return d, nil
}

// keepFromOps lists the role ids an edit must not prune. A rename removes the old
// id from the document, but its binding rows are exactly what the caller's
// migration copies next; pruning them first would migrate an empty set and still
// answer 200.
func keepFromOps(ops []spec.PatchOp) []string {
	var out []string
	for _, op := range ops {
		if op.Kind == "role.rename" {
			if from := strings.TrimSpace(op.RoleID); from != "" {
				out = append(out, from)
			}
		}
	}
	return out
}

// guardRemovedWorkflows refuses to drop a flow that an instance is still running.
// Published versions and their history stay untouched either way.
func (s *Service) guardRemovedWorkflows(ctx context.Context, orgID, buID string, before, after json.RawMessage) error {
	oldDoc, err := spec.Decode(before)
	if err != nil {
		return err
	}
	newDoc, err := spec.Decode(after)
	if err != nil {
		return err
	}
	removed := removedWorkflows(oldDoc.BusinessUnit, newDoc.BusinessUnit)
	if len(removed) == 0 {
		return nil
	}
	n, err := s.DB.Collection("bu_workflows").CountDocuments(ctx, bson.M{
		"org_id": orgID, "bu_id": buID, "workflow_id": bson.M{"$in": removed},
		"state": bson.M{"$in": []string{"running", "blocked"}},
	})
	if err != nil {
		return err
	}
	if n > 0 {
		return fmt.Errorf("%w: %v", ErrInstanceRunning, removed)
	}
	return nil
}

// pruneBindings drops binding rows for assets and roles the edited definition no
// longer declares. Without it a deleted asset keeps a stale address that nothing
// can see or clear.
func (s *Service) pruneBindings(ctx context.Context, orgID, buID string, raw json.RawMessage, keepRoles []string) error {
	doc, err := spec.Decode(raw)
	if err != nil {
		return err
	}
	assets := make([]string, 0, len(doc.BusinessUnit.Assets))
	for _, a := range doc.BusinessUnit.Assets {
		if a.Scope == "unit" {
			assets = append(assets, a.ID)
		}
	}
	roles := make([]string, 0, len(doc.BusinessUnit.Roles)+len(keepRoles))
	for _, r := range doc.BusinessUnit.Roles {
		roles = append(roles, r.ID)
	}
	roles = append(roles, keepRoles...)
	// A role an instance can still dispatch must survive a draft edit: its grant
	// comes from the pinned version, and deleting the binding would leave a
	// running task that nobody can pick up.
	if live, err := s.liveGrants(ctx, orgID, buID); err == nil {
		roles = append(roles, live...)
	} else {
		// An unreadable instance table means "do not delete roles": a stale row is
		// better than a running instance with no seat.
		return nil
	}
	if _, err := s.DB.Collection("bu_asset_bindings").DeleteMany(ctx, bson.M{
		"org_id": orgID, "bu_id": buID, "asset": bson.M{"$nin": assets},
	}); err != nil {
		return err
	}
	_, err = s.DB.Collection("bu_role_bindings").DeleteMany(ctx, bson.M{
		"org_id": orgID, "bu_id": buID, "role_id": bson.M{"$nin": roles},
	})
	return err
}

// PublishUnitAsSpec writes the unit's newest version back into the definition
// library. Re-publishing identical bytes is a no-op: ImportSpec dedupes by
// checksum and answers duplicated=true.
func (s *Service) PublishUnitAsSpec(ctx context.Context, orgID, buID, actor string) (*ImportResult, error) {
	if _, err := s.Get(ctx, orgID, buID); err != nil {
		return nil, err
	}
	v, err := s.currentVersion(ctx, orgID, buID)
	if err != nil {
		return nil, err
	}
	return s.ImportSpec(ctx, orgID, actor, v.Spec, ImportOptions{CreateUnit: false})
}

// checksumGate is the optimistic lock: an empty expectation means "no check", a
// different digest means someone else wrote the draft first.
func checksumGate(expected, current string) error {
	want := strings.TrimSpace(expected)
	if want == "" {
		return nil
	}
	if want != current {
		return fmt.Errorf("%w: the draft changed since it was read", ErrStaleDraft)
	}
	return nil
}

// docIDMatches enforces that a draft still describes the definition the unit was
// created from. specID is empty for units that predate the definition library;
// those keep their own id as the expected one.
func docIDMatches(docID, specID, unitID string) error {
	expected := specID
	if expected == "" {
		expected = unitID
	}
	if docID != expected {
		return fmt.Errorf("%w: business_unit.id %q does not match the unit's definition %q", ErrBadBody, docID, expected)
	}
	return nil
}

// removedWorkflows lists the flow ids an edit dropped.
func removedWorkflows(before, after spec.BusinessUnit) []string {
	kept := make(map[string]bool, len(after.Workflows))
	for _, wf := range after.Workflows {
		kept[wf.ID] = true
	}
	var removed []string
	for _, wf := range before.Workflows {
		if !kept[wf.ID] {
			removed = append(removed, wf.ID)
		}
	}
	return removed
}

// UnitSpec is what an editor reads before changing anything: the document
// Activate would freeze, where it came from, its digest, and the check report
// that produced it.
type UnitSpec struct {
	BUID        string          `json:"bu_id"`
	Source      string          `json:"source"` // draft | published
	Spec        json.RawMessage `json:"spec"`
	Checksum    string          `json:"checksum"`
	UnitVersion int             `json:"unit_version"`
	SpecID      string          `json:"spec_id,omitempty"`
	SpecNumber  int             `json:"spec_number,omitempty"`
	SpecVersion string          `json:"spec_version,omitempty"`
	// SameAsPublished says the draft is byte-identical to the pinned version:
	// Activate leaves the draft behind, so "there is a draft" is not by itself
	// news.
	SameAsPublished bool `json:"same_as_published"`
	Report          any  `json:"report,omitempty"`
}

// SpecGet reads the draft when one exists, otherwise the newest version.
func (s *Service) SpecGet(ctx context.Context, orgID, buID string) (*UnitSpec, error) {
	bu, err := s.Get(ctx, orgID, buID)
	if err != nil {
		return nil, err
	}
	draft, err := s.BusinessDraft(ctx, orgID, buID)
	if err != nil {
		return nil, err
	}
	var v Version
	hasVersion := true
	err = s.DB.Collection("bu_versions").FindOne(ctx,
		bson.M{"org_id": orgID, "bu_id": buID},
		options.FindOne().SetSort(bson.M{"number": -1})).Decode(&v)
	if errors.Is(err, mongo.ErrNoDocuments) {
		hasVersion = false
	} else if err != nil {
		return nil, err
	}

	out := &UnitSpec{
		BUID: buID, UnitVersion: bu.CurrentVersion,
		SpecID: bu.SpecID, SpecNumber: bu.SpecNumber,
	}
	if hasVersion {
		out.SpecVersion = v.Version
	}
	switch {
	case draft != nil && len(draft.Spec) > 0:
		out.Source, out.Spec, out.Checksum, out.Report = "draft", draft.Spec, draft.Checksum, draft.Check
	case hasVersion:
		out.Source, out.Spec, out.Checksum = "published", v.Spec, v.Checksum
		if v.ReportID != "" {
			var report map[string]any
			if err := s.DB.Collection("bu_check_reports").FindOne(ctx,
				bson.M{"_id": v.ReportID}).Decode(&report); err == nil {
				delete(report, "_id")
				out.Report = report
			}
		}
	default:
		return nil, ErrNotFound
	}
	out.SameAsPublished = hasVersion && out.Checksum != "" && out.Checksum == v.Checksum
	if out.SpecVersion == "" {
		if doc, derr := spec.Decode(out.Spec); derr == nil {
			out.SpecVersion = doc.BusinessUnit.Version
		}
	}
	return out, nil
}
