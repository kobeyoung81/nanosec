package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/engine"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
)

// Runtime errors the handlers map to status codes.
var (
	ErrNotActive       = errors.New("business unit is not active")
	ErrNotPublished    = errors.New("workflow has no published version")
	ErrConflict        = errors.New("conflict")
	ErrForbidden       = errors.New("not yours to act on")
	ErrBadOutcome      = errors.New("outcome not allowed for this task")
	ErrMissingWrite    = errors.New("every declared output must be delivered")
	ErrReadOnly        = errors.New("asset locator is read-only")
	ErrBadBody         = errors.New("bad request body")
	ErrSchemaInvalid   = errors.New("definition schema is invalid")
	ErrBindingsMissing = errors.New("a grant role has no binding")
	// Asset binding and delivery errors.
	ErrBindingMissing      = errors.New("an input asset has no binding")
	ErrBindingInvalid      = errors.New("asset binding is invalid")
	ErrBindingScope        = errors.New("only unit-scope assets are bound here")
	ErrWriteTargetMissing  = errors.New("asset has no write target")
	ErrWriteTargetMismatch = errors.New("delivery does not match the bound write target")
	ErrContentTooLarge     = errors.New("inline delivery is too large")
	// Editing errors: a draft written from a stale read, and a workflow that
	// still has a live instance.
	ErrStaleDraft      = errors.New("stale draft")
	ErrInstanceRunning = errors.New("workflow has a running instance")
	// Human handoff. "Not yours" and "not yet" need different next actions, so
	// they are different errors: one says ask for the task, the other says
	// acknowledge it.
	ErrNotAcknowledged     = errors.New("先调用 task_ack 确认接手，再写资产")
	ErrRedispatchExhausted = errors.New("已重派 5 次，请改派或结束流程")
	ErrNoAssignee          = errors.New("这个座位没有可派发的 agent")
	ErrDispatchFailed      = errors.New("派发通道不可用，任务仍在待人工")
)

// WorkflowVersion is one immutable snapshot of a workflow definition. Instances
// read it by id, so a published workflow keeps running after the definition is
// republished.
type WorkflowVersion struct {
	ID         string          `bson:"_id" json:"id"`
	OrgID      string          `bson:"org_id" json:"org_id"`
	BUID       string          `bson:"bu_id" json:"bu_id"`
	WorkflowID string          `bson:"workflow_id" json:"workflow_id"`
	Number     int             `bson:"number" json:"number"`
	Spec       json.RawMessage `bson:"spec" json:"spec"`
	Checksum   string          `bson:"checksum" json:"checksum"`
	ReportID   string          `bson:"report_id" json:"report_id"`
	Actor      string          `bson:"actor" json:"actor"`
	CreatedAt  time.Time       `bson:"created_at" json:"created_at"`
}

// StartResult is what the caller gets when an instance starts.
type StartResult struct {
	Workflow *store.Workflow  `json:"workflow"`
	Version  *WorkflowVersion `json:"version"`
	Tasks    []*store.Task    `json:"tasks"`
	Reused   bool             `json:"reused"`
}

// TaskResult is a task plus the instance it belongs to.
type TaskResult struct {
	Task       *store.Task         `json:"task"`
	Workflow   *store.Workflow     `json:"workflow"`
	TaskSpec   *spec.Task          `json:"task_spec,omitempty"`
	Next       map[string][]string `json:"next,omitempty"`
	Assets     []string            `json:"assets,omitempty"`
	AssetViews []AssetView         `json:"asset_views,omitempty"`
	Reason     *BlockReason        `json:"reason,omitempty"`
	// AckWindowSeconds is the effective receipt window, for the console hint
	// that used to hard-code "5 minutes".
	AckWindowSeconds int `json:"ack_window_seconds"`
}

// RunRow is the run list's row: the instance, its current task and why it is
// blocked.
type RunRow struct {
	WorkflowID   string         `json:"id"`
	BUID         string         `json:"bu_id"`
	BUName       string         `json:"bu_name"`
	Workflow     string         `json:"workflow_id"`
	State        string         `json:"state"`
	Task         string         `json:"task,omitempty"`
	TaskTitle    string         `json:"task_title,omitempty"`
	TaskState    string         `json:"task_state,omitempty"`
	Reason       string         `json:"reason,omitempty"`
	ReasonParams map[string]any `json:"reason_params,omitempty"`
	Code         string         `json:"code"`
	Done         int            `json:"done"`
	Total        int            `json:"total"`
	BlockedAt    *time.Time     `json:"blocked_since,omitempty"`
	StartedAt    time.Time      `json:"started_at"`
	EndedAt      *time.Time     `json:"ended_at,omitempty"`
	WorkflowName string         `json:"workflow_name,omitempty"`
}

// RunsQuery is the instance list's filter and page. State is running, completed,
// cancelled or empty (all); Q matches the instance id or the workflow id.
type RunsQuery struct {
	OrgID string
	BUID  string
	State string
	Q     string
	Limit int
	Skip  int
}

// RunsPage is one page plus the counts the panel needs to tell "nothing ever
// ran" from "nothing matches this filter".
type RunsPage struct {
	Rows      []RunRow `json:"rows"`
	Total     int64    `json:"total"`
	Running   int64    `json:"running"`
	Completed int64    `json:"completed"`
	Cancelled int64    `json:"cancelled"`
}

// NormalizeRunsLimit clamps a page size; the panel asks for 20, the console 50.
func NormalizeRunsLimit(n int) int {
	if n <= 0 {
		return 50
	}
	if n > 100 {
		return 100
	}
	return n
}

// runFilterDoc is pure so the filter can be tested without a database.
func runFilterDoc(q RunsQuery) bson.M {
	f := bson.M{"org_id": q.OrgID}
	if q.BUID != "" {
		f["bu_id"] = q.BUID
	}
	switch q.State {
	case "running":
		// Anything that is neither finished nor cancelled still runs: an unknown
		// state must not disappear from the list.
		f["state"] = bson.M{"$nin": []string{"completed", "cancelled"}}
	case "completed":
		f["state"] = "completed"
	case "cancelled":
		f["state"] = "cancelled"
	}
	if q.Q != "" {
		needle := bson.M{"$regex": regexp.QuoteMeta(q.Q), "$options": "i"}
		f["$or"] = []bson.M{{"_id": needle}, {"workflow_id": needle}, {"bu_id": needle}}
	}
	return f
}

// InboxRow is one task that is waiting for, or held by, somebody.
type InboxRow struct {
	TaskID       string         `json:"task_id"`
	Key          string         `json:"task_key"`
	Title        string         `json:"title"`
	BUID         string         `json:"bu_id"`
	BUName       string         `json:"bu_name"`
	WorkflowID   string         `json:"workflow_id"`
	State        string         `json:"state"`
	Reason       string         `json:"reason,omitempty"`
	ReasonParams map[string]any `json:"reason_params,omitempty"`
	Code         string         `json:"code"`
	Action       string         `json:"action"`
	Assignee     string         `json:"assignee,omitempty"`
	Attempts     int            `json:"attempts"`
	// DispatchAttempts is how many messages the bus delivered for this task. It
	// is not the work round (Attempts): one task can be sent several times.
	DispatchAttempts int        `json:"dispatch_attempts"`
	LeaseUntil       *time.Time `json:"lease_until,omitempty"`
	UpdatedAt        time.Time  `json:"updated_at"`
}

// Evidence is the audit projection: the ledger, the task table rebuilt from it,
// and whether the two agree.
type Evidence struct {
	Workflow   *store.Workflow   `json:"workflow"`
	Tasks      []*store.Task     `json:"tasks"`
	Assets     []AssetRevision   `json:"assets"`
	AssetError string            `json:"asset_error,omitempty"`
	Events     []*store.Event    `json:"events"`
	Replayed   map[string]string `json:"replayed"`
	Consistent bool              `json:"consistent"`
	Mismatch   []string          `json:"mismatch,omitempty"`
}

// AssetRevision is one row of the produced-asset ledger.
type AssetRevision struct {
	Asset    string `bson:"asset_id" json:"asset"`
	Revision int    `bson:"revision" json:"revision"`
	Task     string `bson:"produced_by_task" json:"task"`
	Hash     string `bson:"content_hash" json:"hash"`
	// Locator is where the delivery actually lives. Every new revision carries
	// one; rows written before the split carry only the hash and the UI labels
	// those "摘要".
	Locator *spec.Locator `bson:"locator,omitempty" json:"locator,omitempty"`
	// Content is the inline text, capped at maxInlineBytes. An external locator
	// leaves it empty: the bytes live where the address points.
	Content string `bson:"content,omitempty" json:"content,omitempty"`
	Media   string `bson:"media_type,omitempty" json:"media_type,omitempty"`
	// Budget is the size verdict taken when this revision was written. It is
	// stored with the row so editing the definition later cannot rewrite it.
	Budget *AssetBudget `bson:"budget,omitempty" json:"budget,omitempty"`
	At     time.Time    `bson:"at" json:"at"`
}

// maxInlineBytes is the inline ceiling. A larger delivery must use an artifact
// or a repository; storing megabytes in a revision row would make every list
// query pay for it.
const maxInlineBytes = 256 << 10

// AssetView is one asset's latest revision on the task's instance, merged with
// the definition's read/write declaration by the front end.
type AssetView struct {
	Asset    string        `json:"asset"`
	Revision int           `json:"revision"`
	Task     string        `json:"task,omitempty"`
	Locator  *spec.Locator `json:"locator,omitempty"`
	Budget   *AssetBudget  `json:"budget,omitempty"`
	At       time.Time     `json:"at,omitempty"`
}

// Publish freezes one workflow definition into an immutable version. The number
// increases per (bu, workflow); republishing keeps older instances on the older
// number.
func (s *Service) Publish(ctx context.Context, orgID, buID, workflowID, actor string) (*WorkflowVersion, error) {
	bu, err := s.Get(ctx, orgID, buID)
	if err != nil {
		return nil, err
	}
	switch bu.State {
	case store.StateDraft, store.StateActive, store.StatePaused:
	default:
		return nil, fmt.Errorf("%w: %s", ErrNotActive, bu.State)
	}
	raw, err := s.currentSpec(ctx, orgID, buID)
	if err != nil {
		return nil, err
	}
	rep, err := spec.Validate(raw)
	if err != nil {
		return nil, err
	}
	if rep.Blocked() {
		return nil, fmt.Errorf("%w: %v", ErrBlocked, rep.Failed())
	}
	doc, err := spec.Decode(raw)
	if err != nil {
		return nil, err
	}
	for i := range doc.BusinessUnit.Workflows {
		if doc.BusinessUnit.Workflows[i].ID == workflowID {
			// An explicit publish always freezes a new snapshot; only the
			// activation path dedupes, because it may run on every save.
			return s.publishValidated(ctx, orgID, buID, doc.BusinessUnit.Workflows[i], *rep, actor, false)
		}
	}
	return nil, ErrNotFound
}

// publishValidated freezes a workflow the caller already validated. Activation
// must use this instead of Publish: at that moment the newest bu_versions row is
// still the one being replaced, so re-reading it would publish the old
// definition — which is exactly how a clean draft kept failing B-3.
func (s *Service) publishValidated(ctx context.Context, orgID, buID string, wf spec.Workflow, rep spec.Report, actor string, dedupe bool) (*WorkflowVersion, error) {
	encoded, err := json.Marshal(wf)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(encoded)
	want := "sha256:" + hex.EncodeToString(sum[:])
	if dedupe {
		cur, err := s.PublishedVersion(ctx, orgID, buID, wf.ID)
		switch {
		case err == nil && cur.Checksum == want:
			return cur, nil
		case err != nil && !errors.Is(err, ErrNotPublished):
			return nil, err
		}
	}

	number := 1
	var last WorkflowVersion
	err = s.DB.Collection("bu_workflow_versions").FindOne(ctx,
		bson.M{"org_id": orgID, "bu_id": buID, "workflow_id": wf.ID},
		options.FindOne().SetSort(bson.M{"number": -1})).Decode(&last)
	if err == nil {
		number = last.Number + 1
	} else if !errors.Is(err, mongo.ErrNoDocuments) {
		return nil, err
	}

	vid := newID("wfv")
	reportID := newID("rep")
	if _, err := s.DB.Collection("bu_check_reports").InsertOne(ctx, bson.M{
		"_id": reportID, "target_type": "workflow_version", "target_id": vid,
		"checks": rep.Checks, "summary": rep.Summary,
		"evaluators_version": rep.EvaluatorsVersion, "actor": actor, "at": s.Now(),
	}); err != nil {
		return nil, err
	}
	version := &WorkflowVersion{
		ID: vid, OrgID: orgID, BUID: buID, WorkflowID: wf.ID, Number: number,
		Spec: encoded, Checksum: want, ReportID: reportID, Actor: actor, CreatedAt: s.Now(),
	}
	if _, err := s.DB.Collection("bu_workflow_versions").InsertOne(ctx, version); err != nil {
		if mongo.IsDuplicateKeyError(err) {
			return nil, ErrConflict
		}
		return nil, err
	}
	return version, nil
}

// EnsurePublished makes one workflow runnable under the unit's current
// definition. It is used by upgrades and template installs, where the new
// version is already written and currentSpec is the right source.
func (s *Service) EnsurePublished(ctx context.Context, orgID, buID string, wf spec.Workflow, actor string) (*WorkflowVersion, error) {
	raw, err := s.currentSpec(ctx, orgID, buID)
	if err != nil {
		return nil, err
	}
	rep, err := spec.Validate(raw)
	if err != nil {
		return nil, err
	}
	if rep.Blocked() {
		return nil, fmt.Errorf("%w: %v", ErrBlocked, rep.Failed())
	}
	return s.publishValidated(ctx, orgID, buID, wf, *rep, actor, true)
}

// PublishedWorkflows is what the definition page reads: every workflow of the
// unit plus the number and checksum of its newest published version.
func (s *Service) PublishedWorkflows(ctx context.Context, orgID, buID string) ([]PublishedWorkflow, error) {
	v, err := s.currentVersion(ctx, orgID, buID)
	if err != nil {
		return nil, err
	}
	doc, err := spec.Decode(v.Spec)
	if err != nil {
		return nil, err
	}
	out := make([]PublishedWorkflow, 0, len(doc.BusinessUnit.Workflows))
	for _, wf := range doc.BusinessUnit.Workflows {
		row := PublishedWorkflow{ID: wf.ID, Tasks: len(wf.Tasks)}
		for _, need := range spec.BindingNeeds(doc.BusinessUnit, wf) {
			if need.Scope != "unit" {
				row.RunInputs = append(row.RunInputs, need.Asset)
			}
		}
		cur, perr := s.PublishedVersion(ctx, orgID, buID, wf.ID)
		switch {
		case perr == nil:
			row.Published = true
			row.Number = cur.Number
			row.Checksum = cur.Checksum
		case errors.Is(perr, ErrNotPublished):
			row.Published = false
		default:
			return nil, perr
		}
		out = append(out, row)
	}
	return out, nil
}

// PublishedWorkflow is one row of the definition page's publish state.
type PublishedWorkflow struct {
	ID        string `json:"id"`
	Tasks     int    `json:"tasks"`
	Published bool   `json:"published"`
	Number    int    `json:"number,omitempty"`
	Checksum  string `json:"checksum,omitempty"`
	// RunInputs are the inputs this workflow needs from the run itself: assets
	// it reads but never writes, minus the unit-scope ones the unit binds.
	RunInputs []string `json:"run_inputs,omitempty"`
}

// PublishedVersion returns the highest published version of one workflow.
func (s *Service) PublishedVersion(ctx context.Context, orgID, buID, workflowID string) (*WorkflowVersion, error) {
	var v WorkflowVersion
	err := s.DB.Collection("bu_workflow_versions").FindOne(ctx,
		bson.M{"org_id": orgID, "bu_id": buID, "workflow_id": workflowID},
		options.FindOne().SetSort(bson.M{"number": -1})).Decode(&v)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotPublished
	}
	if err != nil {
		return nil, err
	}
	return &v, nil
}

// Start creates one instance of a published workflow and seeds every task.
func (s *Service) Start(ctx context.Context, orgID, buID, workflowID, actor string, params map[string]any, bindings map[string]spec.AssetBinding, idem string) (*StartResult, error) {
	bu, err := s.Get(ctx, orgID, buID)
	if err != nil {
		return nil, err
	}
	if bu.DeletedAt != nil {
		return nil, ErrNotFound
	}
	if bu.State != store.StateActive {
		return nil, fmt.Errorf("%w: %s", ErrNotActive, bu.State)
	}
	if idem != "" {
		var existing store.Workflow
		if err := s.DB.Collection("bu_workflows").FindOne(ctx,
			bson.M{"org_id": orgID, "idempotency_key": idem}).Decode(&existing); err == nil {
			inst, err := s.Instance(ctx, orgID, existing.ID)
			if err != nil {
				return nil, err
			}
			inst.Reused = true
			return inst, nil
		}
	}
	params, err = s.validateParameters(ctx, orgID, buID, params)
	if err != nil {
		return nil, err
	}
	version, err := s.PublishedVersion(ctx, orgID, buID, workflowID)
	if err != nil {
		return nil, err
	}
	var wf spec.Workflow
	if err := json.Unmarshal(version.Spec, &wf); err != nil {
		return nil, err
	}
	// Asset scopes live in the unit's definition, not in the workflow snapshot.
	rawBU, err := s.currentSpec(ctx, orgID, buID)
	if err != nil {
		return nil, err
	}
	buDoc, err := spec.Decode(rawBU)
	if err != nil {
		return nil, err
	}

	// Bindings are resolved once and frozen on the instance: an input asset must
	// have a read address before the run starts, and a later rebind of the unit
	// must not move the addresses this run already uses.
	defaults, err := s.assetBindingsMap(ctx, orgID, buID)
	if err != nil {
		return nil, err
	}
	effective := ResolveBindings(defaults, bindings)
	for _, b := range effective {
		if err := ValidateBinding(b); err != nil {
			return nil, err
		}
	}
	// Unit-scope inputs may come from the unit's defaults; anything narrower must
	// come from this run, so two runs of the same workflow can differ.
	if missing := MissingForStart(spec.BindingNeeds(buDoc.BusinessUnit, wf), defaults, bindings); len(missing) > 0 {
		return nil, fmt.Errorf("%w: %v", ErrBindingMissing, missing)
	}

	now := s.Now()
	if params == nil {
		params = map[string]any{}
	}
	wfdoc := &store.Workflow{
		ID: newID("wf"), OrgID: orgID, BUID: buID, WorkflowID: workflowID,
		VersionID: version.ID, State: "running", CreatedBy: actor, StartedAt: now,
		IdempotencyKey: idem, Parameters: params, AssetBindings: effective,
		Delivery: buDoc.BusinessUnit.Delivery,
	}
	if _, err := s.DB.Collection("bu_workflows").InsertOne(ctx, wfdoc); err != nil {
		return nil, err
	}
	start := startTasks(wf)
	tasks := make([]*store.Task, 0, len(wf.Tasks))
	for _, def := range wf.Tasks {
		st := store.TaskPending
		for _, id := range start {
			if id == def.ID {
				st = store.TaskReady
			}
		}
		t := &store.Task{
			ID: wfdoc.ID + ":" + def.ID, WorkflowID: wfdoc.ID, OrgID: orgID, BUID: buID, Key: def.ID,
			State: st, UpdatedAt: now,
			JoinStrategy: joinStrategy(def.Join), JoinK: joinK(def.Join),
			ReadsPinned: map[string]int{},
			Rounds:      []store.TaskRound{{Round: 1, StartedAt: now}},
		}
		if err := s.Store.CreateTask(t); err != nil {
			return nil, err
		}
		tasks = append(tasks, t)
	}
	if _, err := s.emit(ctx, orgID, wfdoc, "workflow.started", "", "", "start", actor); err != nil {
		return nil, err
	}
	for _, id := range start {
		if _, err := s.emit(ctx, orgID, wfdoc, "task.ready", id, "", "start", "engine"); err != nil {
			return nil, err
		}
		if err := s.assignHumanSeat(ctx, orgID, buID, wf, wfdoc, id); err != nil {
			return nil, err
		}
		s.maybeDispatch(ctx, wfdoc, id)
	}
	if err := s.refreshBlocked(ctx, wfdoc); err != nil {
		return nil, err
	}
	return &StartResult{Workflow: wfdoc, Version: version, Tasks: tasks}, nil
}

// CancelWorkflow stops an instance that can still move. Nothing is deleted: the
// unfinished tasks become skipped and the ledger keeps what already happened.
func (s *Service) CancelWorkflow(ctx context.Context, orgID, id, actor string) (*StartResult, error) {
	wf, ok := s.Store.LoadWorkflow(id)
	if !ok || wf.OrgID != orgID {
		return nil, ErrNotFound
	}
	switch wf.State {
	case "running", "blocked":
	default:
		return nil, fmt.Errorf("%w: instance is %s", ErrConflict, wf.State)
	}
	if err := s.stopInstance(ctx, orgID, wf, actor); err != nil {
		return nil, err
	}
	return s.Instance(ctx, orgID, id)
}

// stopInstance is the part of a cancel that only touches the store and the
// ledger. Keeping it free of the read-back is what makes it testable without a
// database.
func (s *Service) stopInstance(ctx context.Context, orgID string, wf *store.Workflow, actor string) error {
	// Tasks first: a task left in_progress would keep its lease and the sweep
	// would release it back to ready, which looks like the cancel did nothing.
	for _, t := range s.Store.ListTasks(func(t *store.Task) bool { return t.WorkflowID == wf.ID }) {
		switch t.State {
		case store.TaskCompleted, store.TaskFailed, store.TaskSkipped:
			continue
		}
		if err := s.Store.UpdateTask(t.ID, t.State, t.Seq, func(cur *store.Task) {
			cur.State = store.TaskSkipped
			cur.LeaseUntil = nil
			cur.UpdatedAt = s.Now()
		}); err != nil && !errors.Is(err, store.ErrConflict) {
			return err
		}
	}
	if err := s.Store.SetWorkflowState(wf.ID, "cancelled"); err != nil {
		return err
	}
	if _, err := s.emit(ctx, orgID, wf, "workflow.cancelled", "", "", "cancel", actor); err != nil {
		return err
	}
	// A backlog batch this run was delivering goes back to scheduled. The sweep
	// repeats this if the process stops between the two writes.
	s.settleTodoBatch(ctx, wf.ID)
	return nil
}

// RetryWorkflow starts a new instance with the same definition and parameters.
// It never revives the old one: the cancelled row keeps its tasks and events, so
// "what happened" stays answerable after a re-run.
func (s *Service) RetryWorkflow(ctx context.Context, orgID, id, actor, idem string) (*StartResult, error) {
	wf, ok := s.Store.LoadWorkflow(id)
	if !ok || wf.OrgID != orgID {
		return nil, ErrNotFound
	}
	switch wf.State {
	case "failed", "cancelled":
	default:
		return nil, fmt.Errorf("%w: instance is %s", ErrConflict, wf.State)
	}
	res, err := s.Start(ctx, orgID, wf.BUID, wf.WorkflowID, actor, wf.Parameters, wf.AssetBindings, idem)
	if err != nil {
		return nil, err
	}
	if _, err := s.DB.Collection("bu_workflows").UpdateOne(ctx,
		bson.M{"_id": res.Workflow.ID},
		bson.M{"$set": bson.M{"retry_of": id}}); err != nil {
		return nil, err
	}
	res.Workflow.RetryOf = id
	return res, nil
}

// Reevaluate re-runs the goal decision on a blocked instance. It is the way out
// of a not_met verdict: the evidence changed, so the same question is asked
// again. A met answer completes the instance; anything else stays blocked.
func (s *Service) Reevaluate(ctx context.Context, orgID, id, actor string) (*StartResult, error) {
	wf, ok := s.Store.LoadWorkflow(id)
	if !ok || wf.OrgID != orgID {
		return nil, ErrNotFound
	}
	if wf.State != "blocked" {
		return nil, fmt.Errorf("%w: instance is %s", ErrConflict, wf.State)
	}
	wfSpec, err := s.workflowSpec(ctx, wf)
	if err != nil {
		return nil, err
	}
	verdict, reason := goalVerdict(wfSpec, newDBFacts(s, ctx, orgID, wf, wfSpec))
	if verdict == engine.Met {
		if err := s.completeWorkflow(ctx, orgID, wf); err != nil {
			return nil, err
		}
	} else if _, err := s.emit(ctx, orgID, wf, "intent."+string(verdict), "", "", reason, actor); err != nil {
		return nil, err
	}
	return s.Instance(ctx, orgID, id)
}

// Instance loads one instance with its tasks in definition order.
func (s *Service) Instance(ctx context.Context, orgID, id string) (*StartResult, error) {
	wf, ok := s.Store.LoadWorkflow(id)
	if !ok || wf.OrgID != orgID {
		return nil, ErrNotFound
	}
	version := &WorkflowVersion{}
	if wf.VersionID != "" {
		if err := s.DB.Collection("bu_workflow_versions").FindOne(ctx, bson.M{"_id": wf.VersionID}).Decode(version); err != nil {
			return nil, err
		}
	}
	tasks := s.Store.ListTasks(func(t *store.Task) bool { return t.WorkflowID == id })
	order := map[string]int{}
	if len(version.Spec) > 0 {
		var wfSpec spec.Workflow
		if err := json.Unmarshal(version.Spec, &wfSpec); err == nil {
			if len(tasks) > 0 {
				order = taskOrder(wfSpec)
			}
		}
	}
	sort.Slice(tasks, func(i, j int) bool {
		oi, oj := order[tasks[i].Key], order[tasks[j].Key]
		if oi != oj {
			return oi < oj
		}
		return tasks[i].Key < tasks[j].Key
	})
	return &StartResult{Workflow: wf, Version: version, Tasks: tasks}, nil
}

// Runs lists instances, newest blocked first: the run list's whole point is to
// show what is stuck.
func (s *Service) Runs(ctx context.Context, q RunsQuery) (RunsPage, error) {
	limit := NormalizeRunsLimit(q.Limit)
	filter := runFilterDoc(q)
	page := RunsPage{Rows: []RunRow{}}
	var err error
	page.Total, err = s.DB.Collection("bu_workflows").CountDocuments(ctx, filter)
	if err != nil {
		return page, err
	}
	page.Running, err = s.DB.Collection("bu_workflows").CountDocuments(ctx,
		runFilterDoc(RunsQuery{OrgID: q.OrgID, BUID: q.BUID, State: "running"}))
	if err != nil {
		return page, err
	}
	page.Completed, err = s.DB.Collection("bu_workflows").CountDocuments(ctx,
		runFilterDoc(RunsQuery{OrgID: q.OrgID, BUID: q.BUID, State: "completed"}))
	if err != nil {
		return page, err
	}
	page.Cancelled, err = s.DB.Collection("bu_workflows").CountDocuments(ctx,
		runFilterDoc(RunsQuery{OrgID: q.OrgID, BUID: q.BUID, State: "cancelled"}))
	if err != nil {
		return page, err
	}

	// Running and "all" put the stuck instances first; the two history filters
	// (completed, cancelled) show the newest end first. A null blocked_since must
	// sort last, which a plain descending sort cannot express, hence the computed
	// key.
	history := q.State == "completed" || q.State == "cancelled"
	pipeline := mongo.Pipeline{}
	if !history {
		pipeline = append(pipeline, bson.D{{Key: "$addFields", Value: bson.M{
			"_blocked": bson.M{"$cond": []any{bson.M{"$ne": []any{"$blocked_since", nil}}, 0, 1}},
		}}})
	}
	pipeline = append(pipeline,
		bson.D{{Key: "$match", Value: filter}},
	)
	if history {
		pipeline = append(pipeline, bson.D{{Key: "$sort", Value: bson.D{{Key: "ended_at", Value: -1}, {Key: "started_at", Value: -1}}}})
	} else {
		pipeline = append(pipeline, bson.D{{Key: "$sort", Value: bson.D{{Key: "_blocked", Value: 1}, {Key: "blocked_since", Value: 1}, {Key: "started_at", Value: -1}}}})
	}
	if q.Skip > 0 {
		pipeline = append(pipeline, bson.D{{Key: "$skip", Value: int64(q.Skip)}})
	}
	pipeline = append(pipeline, bson.D{{Key: "$limit", Value: int64(limit)}})

	cur, err := s.DB.Collection("bu_workflows").Aggregate(ctx, pipeline)
	if err != nil {
		return page, err
	}
	defer cur.Close(ctx)
	names := s.buNames(ctx, q.OrgID)
	var wfs []store.Workflow
	for cur.Next(ctx) {
		var wf store.Workflow
		if err := cur.Decode(&wf); err == nil {
			wfs = append(wfs, wf)
		}
	}
	if err := cur.Err(); err != nil {
		return page, err
	}
	wfNames := s.workflowNames(ctx, wfs)
	for _, wf := range wfs {
		page.Rows = append(page.Rows, s.rowFor(ctx, wf, names[wf.BUID], wfNames[wf.VersionID]))
	}
	return page, nil
}

// workflowNames resolves a display name per workflow version in one query.
func (s *Service) workflowNames(ctx context.Context, wfs []store.Workflow) map[string]string {
	out := map[string]string{}
	ids := make([]string, 0, len(wfs))
	seen := map[string]bool{}
	for _, wf := range wfs {
		if wf.VersionID != "" && !seen[wf.VersionID] {
			seen[wf.VersionID] = true
			ids = append(ids, wf.VersionID)
		}
	}
	if len(ids) == 0 {
		return out
	}
	cur, err := s.DB.Collection("bu_workflow_versions").Find(ctx, bson.M{"_id": bson.M{"$in": ids}})
	if err != nil {
		return out
	}
	defer cur.Close(ctx)
	for cur.Next(ctx) {
		var v WorkflowVersion
		if cur.Decode(&v) != nil || len(v.Spec) == 0 {
			continue
		}
		var wfSpec spec.Workflow
		if json.Unmarshal(v.Spec, &wfSpec) == nil {
			out[v.ID] = wfSpec.Name
		}
	}
	return out
}

// Inbox lists the tasks the caller can act on: ready to claim or already held.
// inboxStates is one list: the panel, the MCP tool and the counting strip read
// the same set, so a state cannot be visible in one place and missing in another.
var inboxStates = []string{
	store.TaskReady, store.TaskInProgress, store.TaskPending,
	store.TaskAssigned, store.TaskAwaitingHuman,
}

// inboxCodes answers a row's default code/action/reason from its state alone.
func inboxCodes(state string) (code, action, reason string) {
	switch state {
	case store.TaskReady:
		return "ready", "去处理", "等你处理"
	case store.TaskInProgress:
		return "in_progress", "continue", "处理中"
	case store.TaskAssigned:
		return "awaiting_ack", "确认接手", "已派发，等待接手"
	case store.TaskAwaitingHuman:
		return "awaiting_human", "重新派发", "等待人工处置"
	}
	return "", "打开", ""
}

// Inbox returns every task that is waiting for, or held by, somebody.
func (s *Service) Inbox(ctx context.Context, orgID, buID string) ([]InboxRow, error) {
	names := s.buNames(ctx, orgID)
	workflows := map[string]*store.Workflow{}
	cur, err := s.DB.Collection("bu_workflows").Find(ctx, bson.M{"org_id": orgID})
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	for cur.Next(ctx) {
		var wf store.Workflow
		if err := cur.Decode(&wf); err != nil {
			continue
		}
		workflows[wf.ID] = &wf
	}

	// One facts build per instance: revisions are per instance, and a big
	// organisation has many tasks per instance.
	facts := map[string]TaskFacts{}
	specs := map[string]spec.Workflow{}
	for id, wf := range workflows {
		f, err := s.factsFor(ctx, wf)
		if err != nil {
			continue
		}
		facts[id] = f
		if def, err := s.workflowSpec(ctx, wf); err == nil {
			specs[id] = def
		}
	}

	// The inbox is "my work": ready, in progress, tasks that cannot start yet,
	// and the two states a delivery turns into. Completed tasks are history and
	// live in the instance view.
	tasks, err := store.QueryTasks(ctx, s.DB, store.TaskFilter{
		OrgID: orgID, BUID: buID,
		States: inboxStates,
		Limit:  store.MaxTaskLimit,
	})
	if err != nil {
		return nil, err
	}
	out := make([]InboxRow, 0, len(tasks))
	now := s.Now()
	for _, t := range tasks {
		wf := workflows[t.WorkflowID]
		wfSpec, ok := specs[t.WorkflowID]
		if !ok {
			continue
		}
		def := defByID(wfSpec, t.Key)
		if def == nil {
			continue
		}
		f := facts[t.WorkflowID]
		reason := ReasonFor(t, def, wfSpec, f, now)
		code, action, text := inboxCodes(t.State)
		row := InboxRow{
			TaskID: t.ID, Key: t.Key, BUID: wf.BUID, BUName: names[wf.BUID],
			WorkflowID: t.WorkflowID, State: t.State, Assignee: t.Assignee, Attempts: t.Attempts,
			LeaseUntil: t.LeaseUntil, UpdatedAt: t.UpdatedAt,
			Code: code, Action: action, Reason: text,
			DispatchAttempts: t.DispatchAttempts,
		}
		if def.Title != "" {
			row.Title = def.Title
		}
		// A reason is the server's sentence for a state that cannot move; pending
		// tasks without one are not work anybody can do yet.
		if reason != nil {
			row.Code, row.Reason, row.ReasonParams = reason.Code, reason.Text, reason.Params
			row.Action = ReasonAction(reason.Code)
		} else if t.State == store.TaskPending {
			continue
		}
		out = append(out, row)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UpdatedAt.Before(out[j].UpdatedAt) })
	return out, nil
}

// TaskDetail returns the task with its definition (reads, writes, acceptance).
func (s *Service) TaskDetail(ctx context.Context, orgID, taskID string) (*TaskResult, error) {
	t, ok := s.Store.LoadTask(taskID)
	if !ok {
		return nil, ErrNotFound
	}
	wf, ok := s.Store.LoadWorkflow(t.WorkflowID)
	if !ok || wf.OrgID != orgID {
		return nil, ErrNotFound
	}
	res := &TaskResult{Task: t, Workflow: wf, AckWindowSeconds: int(s.ackLease() / time.Second)}
	if revs, err := s.revisions(ctx, wf.ID); err == nil {
		latest := map[string]AssetView{}
		for _, r := range revs {
			cur, ok := latest[r.Asset]
			if !ok || r.Revision > cur.Revision {
				latest[r.Asset] = AssetView{
					Asset: r.Asset, Revision: r.Revision, Task: r.Task,
					Locator: r.Locator, Budget: r.Budget, At: r.At,
				}
			}
		}
		for _, v := range latest {
			res.AssetViews = append(res.AssetViews, v)
		}
		sort.Slice(res.AssetViews, func(i, j int) bool { return res.AssetViews[i].Asset < res.AssetViews[j].Asset })
	}
	if def, wfSpec, err := s.taskDefinition(ctx, wf, t.Key); err == nil {
		res.TaskSpec = def
		res.Next = nextOutcomes(wfSpec, t.Key)
		if facts, ferr := s.factsFor(ctx, wf); ferr == nil {
			facts.Gate = s.gateFindings(ctx, wf, wfSpec)
			res.Reason = ReasonFor(t, def, wfSpec, facts, s.Now())
		}
	}
	return res, nil
}

// Ack is the assignee confirming it took a task the engine already assigned.
// It replaces claim: the seat decided who works this task, so there is nothing to
// compete for - this only starts the work and opens the long lease.
func (s *Service) Ack(ctx context.Context, orgID, taskID, actor string) (*TaskResult, error) {
	t, ok := s.Store.LoadTask(taskID)
	if !ok {
		return nil, ErrNotFound
	}
	wf, ok := s.Store.LoadWorkflow(t.WorkflowID)
	if !ok || wf.OrgID != orgID {
		return nil, ErrNotFound
	}
	def, _, derr := s.taskDefinition(ctx, wf, t.Key)
	if derr != nil || def == nil {
		return nil, ErrNotFound
	}
	// The seat still decides who may act: an agent cannot acknowledge a human's
	// task, and a principal that is not bound to the role is refused.
	if err := s.authorized(ctx, orgID, wf.BUID, strings.TrimPrefix(def.Grant, "role:"), actor, def.Preset, false); err != nil {
		return nil, err
	}
	got, err := s.Store.Ack(taskID, actor, s.workLease())
	switch {
	case errors.Is(err, store.ErrConflict):
		return nil, fmt.Errorf("%w: task is not awaiting acknowledgement", ErrConflict)
	case errors.Is(err, store.ErrNotFound):
		return nil, ErrNotFound
	case errors.Is(err, store.ErrForbidden):
		return nil, ErrForbidden
	case err != nil:
		return nil, err
	}
	// Acknowledging is part of the audit: without it the ledger cannot explain
	// why a task is in progress.
	if _, err := s.emit(ctx, orgID, wf, "task.acked", t.Key, "", taskID, actor); err != nil {
		return nil, err
	}
	return s.TaskDetail(ctx, orgID, got.ID)
}

// SubmitTask completes a claimed task. It is the only path to completed: the
// declared writes must all be delivered, and a read-only locator cannot be a
// write target.
func (s *Service) SubmitTask(ctx context.Context, orgID, taskID, actor, outcome string, assets []string, comment, idem string) (*TaskResult, error) {
	t, ok := s.Store.LoadTask(taskID)
	if !ok {
		return nil, ErrNotFound
	}
	wf, ok := s.Store.LoadWorkflow(t.WorkflowID)
	if !ok || wf.OrgID != orgID {
		return nil, ErrNotFound
	}
	def, wfSpec, err := s.taskDefinition(ctx, wf, t.Key)
	if err != nil {
		return nil, err
	}
	// Submit is where the human gate lives: a review task's final outcome is a
	// person's decision, whatever the binding says.
	if err := s.authorized(ctx, orgID, wf.BUID, strings.TrimPrefix(def.Grant, "role:"), actor, def.Preset, true); err != nil {
		return nil, err
	}
	if t.State == store.TaskCompleted {
		if t.Outcome != outcome {
			return nil, ErrConflict
		}
		return s.TaskDetail(ctx, orgID, taskID)
	}
	if t.State != store.TaskInProgress {
		// A person's seat has no acknowledgement step: the task is theirs the
		// moment it is activated, and acting on it is the acknowledgement.
		if !(t.State == store.TaskReady && strings.HasPrefix(t.Assignee, PrincipalUser)) {
			return nil, fmt.Errorf("%w: task is %s", ErrConflict, t.State)
		}
	}
	if t.Assignee != actor {
		return nil, ErrForbidden
	}
	if !allowedOutcome(def.Preset, outcome) {
		return nil, fmt.Errorf("%w: %s", ErrBadOutcome, outcome)
	}
	if err := s.checkWrites(wf, def, assets); err != nil {
		return nil, err
	}
	// A gate report is judged here, before the fallback below writes a revision
	// for an asset nobody delivered: a rejected report must not bump the number.
	if err := s.checkGates(ctx, wf, def); err != nil {
		return nil, err
	}
	for _, asset := range assets {
		done, err := s.hasRevision(ctx, wf.ID, t.ID, asset)
		if err != nil {
			return nil, err
		}
		if done {
			continue
		}
		if err := s.putRevision(ctx, orgID, wf, t, def, asset, comment, actor); err != nil {
			return nil, err
		}
	}
	now := s.Now()
	// The compare-and-set expects the state the task is actually in: a person's
	// task is still ready, an agent's is in progress.
	if err := s.Store.UpdateTask(taskID, t.State, t.Seq, func(cur *store.Task) {
		cur.State = store.TaskCompleted
		cur.Outcome = outcome
		cur.LeaseUntil = nil
		if r := lastRound(cur); r != nil {
			r.DeliveredAt = &now
			r.Outcome = outcome
		}
		cur.UpdatedAt = now
	}); err != nil {
		if errors.Is(err, store.ErrConflict) {
			return nil, ErrConflict
		}
		return nil, err
	}
	// The ledger row is what the state machine is driven with, actor included:
	// a re-opened task records who sent it back, and that answer only exists on
	// this event.
	done, err := s.emit(ctx, orgID, wf, "task.completed", t.Key, outcome, taskID, actor)
	if err != nil {
		return nil, err
	}
	// A review approval is a ticket, not just a status: evaluation counts
	// approvals per approver, so the person who pressed the button must be on
	// record. Upsert on the natural key keeps a retried submit idempotent.
	if def.Preset == "review" && outcome == store.OutcomeApproved {
		if err := s.recordApproval(ctx, orgID, wf, t, actor, comment); err != nil {
			return nil, err
		}
	}
	if err := s.applyEvent(ctx, orgID, wf, wfSpec, *done); err != nil {
		return nil, err
	}
	if err := s.refreshBlocked(ctx, wf); err != nil {
		return nil, err
	}
	res, err := s.TaskDetail(ctx, orgID, taskID)
	if err != nil {
		return nil, err
	}
	res.Assets = assets
	return res, nil
}

// PutAsset records one delivery outside a submit, which is what the MCP
// asset_put tool does while a task is in progress. text is the inline body; loc
// points at anything the platform does not hold. One of them is required: a
// bare hash is not a delivery, and the old shape let an agent record a revision
// nobody could ever read.
func (s *Service) PutAsset(ctx context.Context, orgID, taskID, asset, text string, loc *spec.Locator, media, actor string) (map[string]any, error) {
	t, ok := s.Store.LoadTask(taskID)
	if !ok {
		return nil, ErrNotFound
	}
	wf, ok := s.Store.LoadWorkflow(t.WorkflowID)
	if !ok || wf.OrgID != orgID {
		return nil, ErrNotFound
	}
	if err := s.canWrite(ctx, orgID, wf, t, actor); err != nil {
		return nil, err
	}
	// Writing is working: renew the lease so a long task is not reported stalled
	// while its agent is producing.
	defer func() { _ = s.Store.Touch(taskID, s.workLease()) }()
	def, _, derr := s.taskDefinition(ctx, wf, t.Key)
	if derr != nil || def == nil {
		return nil, ErrForbidden
	}
	if err := s.authorized(ctx, orgID, wf.BUID, strings.TrimPrefix(def.Grant, "role:"), actor, def.Preset, false); err != nil {
		return nil, err
	}
	if loc == nil {
		if strings.TrimSpace(text) == "" {
			return nil, fmt.Errorf("%w: asset_put needs text or a locator", ErrBadBody)
		}
		loc = &spec.Locator{Type: "inline"}
	}
	if media == "" {
		media = loc.MediaType
	}
	if media != "" {
		normalized, merr := spec.NormalizeMediaType(media)
		if merr != nil {
			return nil, fmt.Errorf("%w: %s", ErrBadBody, merr)
		}
		media = normalized
		loc.MediaType = media
	}
	if err := loc.Validate(); err != nil {
		return nil, fmt.Errorf("%w: %s", ErrBadBody, err)
	}
	if text != "" {
		if loc.Type != "inline" {
			return nil, fmt.Errorf("%w: text is only valid for an inline delivery", ErrBadBody)
		}
		if len(text) > maxInlineBytes {
			return nil, fmt.Errorf("%w: %d bytes", ErrContentTooLarge, len(text))
		}
	}
	if loc.Type == "inline" && strings.TrimSpace(text) == "" {
		return nil, fmt.Errorf("%w: an inline delivery needs text", ErrBadBody)
	}
	if b, ok := wf.AssetBindings[asset]; ok && b.Write != nil {
		if err := sameWriteTarget(b.Write, loc); err != nil {
			return nil, err
		}
	}
	rev, budget, err := s.nextRevision(ctx, orgID, wf, t, def, asset, delivery{Locator: loc, Content: text, Media: media}, actor)
	if err != nil {
		return nil, err
	}
	out := map[string]any{"asset": asset, "revision": rev, "task": t.ID, "media_type": media}
	if budget != nil {
		out["budget"] = budget
	}
	return out, nil
}

// AssetContent is what a task gets when it reads a delivery: the revision it is
// allowed to see, the representation, and one access form the caller can act on.
type AssetContent struct {
	Asset     string         `json:"asset"`
	Revision  int            `json:"revision"`
	MediaType string         `json:"media_type,omitempty"`
	Locator   *spec.Locator  `json:"locator,omitempty"`
	Access    map[string]any `json:"access"`
}

// AssetGet returns one asset as this task is allowed to see it. The order is:
// the revision pinned at claim time, then the newest produced revision, then
// the binding's starting point (revision 0).
func (s *Service) AssetGet(ctx context.Context, orgID, taskID, asset string) (*AssetContent, error) {
	t, ok := s.Store.LoadTask(taskID)
	if !ok {
		return nil, ErrNotFound
	}
	wf, ok := s.Store.LoadWorkflow(t.WorkflowID)
	if !ok || wf.OrgID != orgID {
		return nil, ErrNotFound
	}
	def, _, derr := s.taskDefinition(ctx, wf, t.Key)
	if derr != nil || def == nil {
		return nil, ErrNotFound
	}
	allowed := false
	for _, r := range def.Reads {
		if r.Asset == asset {
			allowed = true
		}
	}
	for _, w := range def.Writes {
		if w.Asset == asset {
			allowed = true
		}
	}
	if !allowed {
		return nil, fmt.Errorf("%w: %s is not part of this task", ErrForbidden, asset)
	}

	var row struct {
		Revision int           `bson:"revision"`
		Hash     string        `bson:"content_hash"`
		Locator  *spec.Locator `bson:"locator"`
		Content  string        `bson:"content"`
		Media    string        `bson:"media_type"`
	}
	filter := bson.M{"workflow_id": wf.ID, "asset_id": asset}
	if pinned, ok := t.ReadsPinned[asset]; ok && pinned > 0 {
		filter["revision"] = pinned
	}
	err := s.DB.Collection("bu_asset_revisions").FindOne(ctx, filter,
		options.FindOne().SetSort(bson.M{"revision": -1})).Decode(&row)
	if err == nil {
		return &AssetContent{
			Asset: asset, Revision: row.Revision, MediaType: row.Media,
			Locator: row.Locator, Access: accessFor(row.Locator, row.Content),
		}, nil
	}
	if !errors.Is(err, mongo.ErrNoDocuments) {
		return nil, err
	}
	if b, ok := wf.AssetBindings[asset]; ok && b.Read != nil {
		return &AssetContent{
			Asset: asset, Revision: 0, MediaType: b.Read.MediaType,
			Locator: b.Read, Access: accessFor(b.Read, ""),
		}, nil
	}
	return nil, fmt.Errorf("%w: %s has no revision and no binding", ErrNotFound, asset)
}

// accessFor turns an address into the one form a caller can act on: the text
// itself, a URL, or a repository checkout. A revision without an address (the
// rows written before the split) still returns its text.
func accessFor(loc *spec.Locator, content string) map[string]any {
	if loc == nil {
		return map[string]any{"kind": "text", "text": content}
	}
	switch loc.Type {
	case "inline":
		// Rows written before the split kept the text on the locator; new ones
		// keep it on the revision. Read whichever has it.
		if content == "" {
			content = loc.Text
		}
		return map[string]any{"kind": "text", "text": content}
	case "uri":
		return map[string]any{"kind": "url", "url": loc.URI}
	case "artifact":
		out := map[string]any{"kind": "url", "space": loc.Artifact.Space}
		if loc.Artifact.ID != "" {
			out["url"] = fmt.Sprintf("/api/v1/artifacts/%s/versions/%d/raw", loc.Artifact.ID, loc.Artifact.Seq)
			out["work"] = loc.Artifact.ID
			out["seq"] = loc.Artifact.Seq
		}
		return out
	case "repo":
		return map[string]any{"kind": "repo", "url": loc.Repo.URL, "ref": loc.Repo.Ref, "path": loc.Repo.Path}
	}
	return map[string]any{"kind": "unknown"}
}

// sameWriteTarget keeps a delivery on the address the unit bound. A repo write
// must go to the same repository; an artifact write to the same space and work.
func sameWriteTarget(target, loc *spec.Locator) error {
	if target.Type != loc.Type {
		return fmt.Errorf("%w: want %s, got %s", ErrWriteTargetMismatch, target.Type, loc.Type)
	}
	switch target.Type {
	case "repo":
		if target.Repo == nil || loc.Repo == nil || strings.TrimSpace(target.Repo.URL) != strings.TrimSpace(loc.Repo.URL) {
			return fmt.Errorf("%w: repository differs", ErrWriteTargetMismatch)
		}
	case "artifact":
		if target.Artifact == nil || loc.Artifact == nil || target.Artifact.Space != loc.Artifact.Space {
			return fmt.Errorf("%w: artifact space differs", ErrWriteTargetMismatch)
		}
		if target.Artifact.ID != "" && loc.Artifact.ID != "" && target.Artifact.ID != loc.Artifact.ID {
			return fmt.Errorf("%w: artifact work differs", ErrWriteTargetMismatch)
		}
	}
	return nil
}

// Evidence is the audit projection. It replays the ledger into task states and
// reports whether the table and the replay agree.
func (s *Service) Evidence(ctx context.Context, orgID, workflowID string) (*Evidence, error) {
	inst, err := s.Instance(ctx, orgID, workflowID)
	if err != nil {
		return nil, err
	}
	events := s.Store.Events(workflowID)
	out := &Evidence{Workflow: inst.Workflow, Tasks: inst.Tasks, Events: events, Replayed: map[string]string{}}
	if len(inst.Version.Spec) == 0 {
		return out, nil
	}
	var wfSpec spec.Workflow
	if err := json.Unmarshal(inst.Version.Spec, &wfSpec); err != nil {
		return nil, err
	}
	assets, err := s.revisions(ctx, workflowID)
	if err != nil {
		slog.Error("asset revisions", "workflow", workflowID, "error", err)
		out.AssetError = err.Error()
	}
	out.Assets = assets
	out.Replayed = engine.Replay(wfSpec, derefEvents(events))
	for _, t := range inst.Tasks {
		want := out.Replayed[t.Key]
		if want != t.State {
			out.Mismatch = append(out.Mismatch, t.Key+":"+t.State+"!="+want)
		}
	}
	out.Consistent = len(out.Mismatch) == 0
	return out, nil
}

// --- drafts, reports, subscriptions (the wizard's four steps) ---

// Draft is the import draft plus the check report it produced.
type Draft struct {
	DraftID string          `json:"draft_id"`
	BUID    string          `json:"bu_id"`
	Step    string          `json:"step"`
	Spec    json.RawMessage `json:"spec"`
	// Checksum is the digest of Spec as stored. Editing tools hand it back to
	// their caller and require it on the next write, so two writers cannot
	// silently overwrite each other.
	Checksum   string         `json:"checksum,omitempty"`
	ReportID   string         `json:"report_id"`
	Parameters map[string]any `json:"parameters,omitempty"`
	UpdatedAt  time.Time      `json:"updated_at"`
	Check      any            `json:"check,omitempty"`
}

// DraftGet returns a draft in any step: the wizard resumes where it stopped.
func (s *Service) DraftGet(ctx context.Context, orgID, draftID string) (*Draft, error) {
	var row struct {
		ID         string          `bson:"_id"`
		BUID       string          `bson:"bu_id"`
		Step       string          `bson:"step"`
		Spec       json.RawMessage `bson:"spec"`
		ReportID   string          `bson:"report_id"`
		Parameters map[string]any  `bson:"parameters"`
		UpdatedAt  time.Time       `bson:"updated_at"`
		Source     struct {
			Checksum string `bson:"checksum"`
		} `bson:"source"`
	}
	err := s.DB.Collection("bu_import_drafts").FindOne(ctx, bson.M{"_id": draftID, "org_id": orgID}).Decode(&row)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	out := &Draft{DraftID: row.ID, BUID: row.BUID, Step: row.Step, Spec: row.Spec,
		Checksum: row.Source.Checksum, ReportID: row.ReportID,
		Parameters: row.Parameters, UpdatedAt: row.UpdatedAt}
	var report struct {
		Checks  any `bson:"checks"`
		Summary any `bson:"summary"`
	}
	if err := s.DB.Collection("bu_check_reports").FindOne(ctx, bson.M{"_id": row.ReportID}).Decode(&report); err == nil {
		out.Check = map[string]any{"checks": report.Checks, "summary": report.Summary}
	}
	return out, nil
}

// DraftPatch moves the wizard forward and stores the answers it collected.
func (s *Service) DraftPatch(ctx context.Context, orgID, draftID string, patch map[string]any) (*Draft, error) {
	set := bson.M{"updated_at": s.Now()}
	if step, ok := patch["step"].(string); ok {
		switch step {
		case "preview", "parameters", "bindings", "trial", "activated":
			set["step"] = step
		default:
			return nil, fmt.Errorf("%w: unknown step %q", ErrBadBody, step)
		}
	}
	if params, ok := patch["parameters"].(map[string]any); ok {
		set["parameters"] = params
	}
	res, err := s.DB.Collection("bu_import_drafts").UpdateOne(ctx,
		bson.M{"_id": draftID, "org_id": orgID}, bson.M{"$set": set})
	if err != nil {
		return nil, err
	}
	if res.MatchedCount == 0 {
		return nil, ErrNotFound
	}
	return s.DraftGet(ctx, orgID, draftID)
}

// DraftBindings writes role → principal bindings for the draft's BU.
// validateDraftBinding applies the same rules as SetBindings to the import
// path: the role must exist in the draft and the principal must fit its kind.
func validateDraftBinding(roleKinds map[string]string, role, principal string) error {
	if role == "" || principal == "" {
		return fmt.Errorf("%w: role and principal are required", ErrBadBody)
	}
	if !strings.HasPrefix(principal, "u:") && !strings.HasPrefix(principal, "agent:") {
		return fmt.Errorf("%w: principal must be u:<id> or agent:<id>", ErrBadBody)
	}
	kind, ok := roleKinds[role]
	if !ok {
		return fmt.Errorf("%w: unknown role %s", ErrBadBody, role)
	}
	return CheckBindingKind(kind, principal)
}

func (s *Service) DraftBindings(ctx context.Context, orgID, draftID string, bindings []map[string]string) (int, error) {
	draft, err := s.DraftGet(ctx, orgID, draftID)
	if err != nil {
		return 0, err
	}
	doc, err := spec.Decode(draft.Spec)
	if err != nil {
		return 0, err
	}
	roleKinds := map[string]string{}
	for _, role := range doc.BusinessUnit.Roles {
		roleKinds[role.ID] = role.Kind
	}
	n := 0
	for _, b := range bindings {
		role, principal := b["role"], b["principal"]
		if err := validateDraftBinding(roleKinds, role, principal); err != nil {
			return n, err
		}
		_, err := s.DB.Collection("bu_role_bindings").UpdateOne(ctx,
			bson.M{"bu_id": draft.BUID, "role_id": role, "principal": principal},
			bson.M{"$set": bson.M{"org_id": orgID, "bu_id": draft.BUID, "role_id": role,
				"principal": principal, "updated_at": s.Now()}},
			options.UpdateOne().SetUpsert(true))
		if err != nil {
			return n, err
		}
		n++
	}
	if _, err := s.DraftPatch(ctx, orgID, draftID, map[string]any{"step": "bindings"}); err != nil {
		return n, err
	}
	return n, nil
}

// DraftTrial runs the draft's workflows in the sandbox engine: no instance, no
// event ledger, only the reachability answer the wizard shows.
func (s *Service) DraftTrial(ctx context.Context, orgID, draftID string) ([]map[string]any, error) {
	draft, err := s.DraftGet(ctx, orgID, draftID)
	if err != nil {
		return nil, err
	}
	doc, err := spec.Decode(draft.Spec)
	if err != nil {
		return nil, err
	}
	out := make([]map[string]any, 0, len(doc.BusinessUnit.Workflows))
	for _, wf := range doc.BusinessUnit.Workflows {
		loop := engine.NewLoop(wf)
		loop.ReviseOnce = true
		events, err := loop.Run("trial")
		completed := 0
		for _, ev := range events {
			if ev.Type == "task.completed" {
				completed++
			}
		}
		row := map[string]any{
			"workflow": wf.ID, "tasks": len(wf.Tasks), "completed": completed,
			"ended": loop.Completed(), "ok": err == nil && loop.Completed() && completed == len(wf.Tasks),
		}
		if err != nil {
			row["error"] = err.Error()
		}
		out = append(out, row)
	}
	if _, err := s.DraftPatch(ctx, orgID, draftID, map[string]any{"step": "trial"}); err != nil {
		return out, err
	}
	return out, nil
}

// Report returns one stored check report.
func (s *Service) Report(ctx context.Context, orgID, id string) (map[string]any, error) {
	var doc map[string]any
	err := s.DB.Collection("bu_check_reports").FindOne(ctx, bson.M{"_id": id}).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return doc, nil
}

// Subscribe records an event subscription. The dispatch loop reads this table.
func (s *Service) Subscribe(ctx context.Context, orgID, eventType, target string) (string, error) {
	if eventType == "" || target == "" {
		return "", ErrBadBody
	}
	id := newID("sub")
	_, err := s.DB.Collection("bu_subscriptions").InsertOne(ctx, bson.M{
		"_id": id, "org_id": orgID, "event_type": eventType, "target": target, "created_at": s.Now(),
	})
	return id, err
}

// --- internals ---

func (s *Service) emit(ctx context.Context, orgID string, wf *store.Workflow, evType, node, outcome, cause, actor string) (*store.Event, error) {
	dedupe := strconv.FormatInt(s.Now().UnixNano(), 10)
	// An intent verdict is a statement about the instance, not a repeatable
	// occurrence: re-evaluating the same blocked instance must not append the
	// same not_met row again.
	if strings.HasPrefix(evType, "intent.") {
		dedupe = "intent:" + wf.ID + ":" + evType
	}
	ev := store.Event{
		OrgID: orgID, WorkflowID: wf.ID, Type: evType, Node: node, Outcome: outcome,
		Cause: cause, Actor: actor, Dedupe: dedupe,
	}
	got, created, err := s.Store.AppendEvent(ev)
	if err != nil {
		return nil, err
	}
	if !created {
		return got, nil
	}
	if err := s.Store.MarkApplied(got.ID); err != nil {
		return nil, err
	}
	return got, nil
}

func (s *Service) applyEvent(ctx context.Context, orgID string, wf *store.Workflow, wfSpec spec.Workflow, ev store.Event) error {
	views := map[string]engine.TaskView{}
	for _, t := range s.Store.ListTasks(func(t *store.Task) bool { return t.WorkflowID == wf.ID }) {
		def := defByID(wfSpec, t.Key)
		var join *spec.Join
		if def != nil {
			join = def.Join
		}
		views[t.Key] = engine.TaskView{State: t.State, Arrivals: t.Arrivals, Join: join}
	}
	for _, step := range engine.Advance(wfSpec, views, ev) {
		if step.End {
			if err := s.completeWorkflow(ctx, orgID, wf); err != nil {
				return err
			}
			continue
		}
		if err := s.applyStep(ctx, orgID, wf, step, ev); err != nil {
			return err
		}
	}
	return nil
}

// applyStep applies one fired transition to its target task. The event is passed
// in because a rework round records who caused it: that answer exists only in
// the ledger.
func (s *Service) applyStep(ctx context.Context, orgID string, wf *store.Workflow, step engine.Step, ev store.Event) error {
	targetID := wf.ID + ":" + step.Target
	// An unreadable definition must not invent a cap: a failed read means "no
	// limit", never "limit 0".
	def, _, derr := s.taskDefinition(ctx, wf, step.Target)
	if derr != nil {
		def = nil
	}
	for attempt := 0; attempt < 3; attempt++ {
		t, ok := s.Store.LoadTask(targetID)
		if !ok {
			return nil
		}
		now := s.Now()
		var ready, braked bool
		err := s.Store.UpdateTask(targetID, t.State, t.Seq, func(cur *store.Task) {
			if !contains(cur.Arrivals, step.Transition) {
				cur.Arrivals = append(cur.Arrivals, step.Transition)
			}
			if !step.Activate {
				cur.UpdatedAt = now
				return
			}
			// One event may fire two transitions onto the same task, and both
			// Steps were decided on the pre-event view: the second step must not
			// lift a brake the first one just applied.
			if cur.State == store.TaskAwaitingHuman && cur.AwaitingCause == store.AwaitReworkLimit {
				return
			}
			rework := cur.State == store.TaskCompleted
			if rework && def != nil {
				if limit, capped := def.ReworkCap(); capped && reworkCount(cur) >= limit {
					braked = true
					cur.State = store.TaskAwaitingHuman
					cur.AwaitingCause = store.AwaitReworkLimit
					cur.AwaitingBy = ev.Actor
					at := now
					cur.AwaitingAt = &at
					cur.LeaseUntil = nil
					cur.Stalled = false
					cur.UpdatedAt = now
					return // DispatchAttempts / DispatchedAt stay: the panel says
					// who did not take it, and redispatch budgets count messages.
					// AckedAt / Outcome stay too: they describe the round that was
					// just sent back, which is what the person is looking at.
				}
			}
			if cur.State == store.TaskReady && !rework {
				cur.UpdatedAt = now
				return
			}
			if rework {
				// The round that was sent back is over: its ack time and verdict
				// must not leak into the new one.
				cur.AckedAt, cur.Stalled, cur.Outcome = nil, false, ""
				appendRound(cur, ev.Actor, now)
			}
			cur.AwaitingCause, cur.AwaitingBy, cur.AwaitingAt = "", "", nil
			cur.State = store.TaskReady
			cur.Assignee = ""
			cur.LeaseUntil = nil
			cur.DispatchedAt = nil
			cur.DispatchError = ""
			cur.DispatchAttempts = 0
			cur.DispatchFailures = 0
			cur.UpdatedAt = now
			ready = true
		})
		if errors.Is(err, store.ErrConflict) {
			continue
		}
		if err != nil {
			return err
		}
		switch {
		case braked:
			// The ledger must move with the row: Evidence compares Replay with
			// the task table and reports a mismatch otherwise.
			if _, err := s.emit(ctx, orgID, wf, "task.awaiting_human", t.Key, "", store.AwaitReworkLimit, t.Assignee); err != nil {
				return err
			}
			return s.refreshBlocked(ctx, wf)
		case ready:
			if _, err := s.emit(ctx, orgID, wf, "task.ready", t.Key, "", step.Transition, "engine"); err != nil {
				return err
			}
			if s.seatIsHuman(ctx, orgID, wf, t.Key) {
				if def, _, derr := s.taskDefinition(ctx, wf, t.Key); derr == nil && def != nil {
					if who := s.humanPrincipal(ctx, orgID, wf.BUID, strings.TrimPrefix(def.Grant, "role:")); who != "" {
						if err := s.assignHuman(ctx, orgID, wf, t.Key, who); err != nil {
							return err
						}
					}
				}
			}
			s.maybeDispatch(ctx, wf, t.Key)
		}
		return nil
	}
	return ErrConflict
}

func (s *Service) completeWorkflow(ctx context.Context, orgID string, wf *store.Workflow) error {
	cur, ok := s.Store.LoadWorkflow(wf.ID)
	if !ok {
		return ErrNotFound
	}
	if cur.State == "completed" {
		return nil
	}
	// Decision point 6. A definition that names an evaluator may only end when
	// that evaluator says met; anything else keeps the instance blocked, so the
	// ledger still shows why it did not finish. A definition with no evaluator
	// leaves the judgement to a person and keeps its old behaviour.
	if wfSpec, err := s.workflowSpec(ctx, cur); err == nil {
		// A stale gate report blocks the ending before the workflow intent is
		// even asked: an approval count cannot make a wrong commit right.
		if reason, stale := s.blockOnStaleGates(ctx, cur, wfSpec); stale {
			if _, err := s.emit(ctx, orgID, cur, "intent.not_met", "", "", reason, "engine"); err != nil {
				return err
			}
			return s.refreshBlocked(ctx, cur)
		}
		verdict, reason := goalVerdict(wfSpec, newDBFacts(s, ctx, orgID, cur, wfSpec))
		if verdict != engine.Met {
			if _, err := s.emit(ctx, orgID, cur, "intent."+string(verdict), "", "", reason, "engine"); err != nil {
				return err
			}
			return s.refreshBlocked(ctx, cur)
		}
	}
	if err := s.Store.CompleteWorkflow(wf.ID); err != nil && !errors.Is(err, store.ErrConflict) {
		return err
	}
	if _, err := s.emit(ctx, orgID, wf, "workflow.completed", "", "", "engine", "engine"); err != nil {
		return err
	}
	// Close the backlog batch this run was delivering, inside the same process
	// that knows the run ended (FR-9's one minute is generous here).
	s.settleTodoBatch(ctx, wf.ID)
	return nil
}

func (s *Service) refreshBlocked(ctx context.Context, wf *store.Workflow) error {
	if s.DB == nil {
		// The in-memory tests have no database; the caller only wants the task
		// side effects there.
		return nil
	}
	tasks := s.Store.ListTasks(func(t *store.Task) bool { return t.WorkflowID == wf.ID })
	ready := false
	for _, t := range tasks {
		if t.State == store.TaskReady || t.State == store.TaskInProgress {
			ready = true
			break
		}
	}
	if ready || wf.State == "completed" {
		_, err := s.DB.Collection("bu_workflows").UpdateOne(ctx, bson.M{"_id": wf.ID},
			bson.M{"$unset": bson.M{"blocked_since": ""}, "$set": bson.M{"updated_at": s.Now()}})
		wf.BlockedSince = nil
		return err
	}
	now := s.Now()
	_, err := s.DB.Collection("bu_workflows").UpdateOne(ctx, bson.M{"_id": wf.ID},
		bson.M{"$set": bson.M{"blocked_since": now, "updated_at": now}})
	wf.BlockedSince = &now
	return err
}

// checkWrites enforces the two delivery rules: every declared output must be
// submitted, and an asset whose binding fixes a read-only address cannot be
// written here.
func (s *Service) checkWrites(wf *store.Workflow, def *spec.Task, provided []string) error {
	given := map[string]bool{}
	for _, a := range provided {
		given[a] = true
	}
	for _, want := range def.Writes {
		if !given[want.Asset] {
			return fmt.Errorf("%w: %s", ErrMissingWrite, want.Asset)
		}
		if b, ok := wf.AssetBindings[want.Asset]; ok && b.Write != nil && !spec.WritableLocatorTypes[b.Write.Type] {
			return fmt.Errorf("%w: %s", ErrReadOnly, want.Asset)
		}
	}
	return nil
}

// delivery is one revision's payload: where it lives, the inline text when the
// platform holds the bytes, and the representation the writer declared.
type delivery struct {
	Locator *spec.Locator
	Content string
	Media   string
	Hash    string
}

// putRevision is the submit fallback: a declared output the agent never called
// asset_put for still needs a readable revision, so the comment becomes an
// inline delivery instead of a phantom hash.
func (s *Service) putRevision(ctx context.Context, orgID string, wf *store.Workflow, t *store.Task, def *spec.Task, asset, text, actor string) error {
	if strings.TrimSpace(text) == "" {
		text = t.ID + "@" + asset
	}
	_, _, err := s.nextRevision(ctx, orgID, wf, t, def, asset, delivery{
		Locator: &spec.Locator{Type: "inline", MediaType: "text/plain"},
		Content: text, Media: "text/plain",
	}, actor)
	return err
}

// hasRevision answers whether this task already recorded a delivery for the
// asset. Submit uses it so the fallback revision cannot add a second one on top
// of the one the UI registered.
func (s *Service) hasRevision(ctx context.Context, workflowID, taskID, asset string) (bool, error) {
	n, err := s.DB.Collection("bu_asset_revisions").CountDocuments(ctx,
		bson.M{"workflow_id": workflowID, "produced_by_task": taskID, "asset_id": asset})
	return n > 0, err
}

// nextRevision allocates the next number for one asset inside one instance. The
// counter is per (workflow, asset): two instances writing the same asset both
// start at 1, which is what "this run's revision 2" means.
func (s *Service) nextRevision(ctx context.Context, orgID string, wf *store.Workflow, t *store.Task, def *spec.Task, asset string, d delivery, actor string) (int, *AssetBudget, error) {
	source := d.Hash
	if source == "" {
		source = d.Content
	}
	if source == "" && d.Locator != nil {
		source = d.Locator.Canonical()
	}
	if source == "" {
		source = t.ID + "@" + asset
	}
	sum := sha256.Sum256([]byte(source))
	contentHash := "sha256:" + hex.EncodeToString(sum[:])

	var existing struct {
		Revision int `bson:"revision"`
	}
	if err := s.DB.Collection("bu_asset_revisions").FindOne(ctx,
		bson.M{"workflow_id": wf.ID, "asset_id": asset, "produced_by_task": t.ID, "content_hash": contentHash}).Decode(&existing); err == nil {
		// The same bytes again is not a new write, so there is no new verdict to
		// record.
		return existing.Revision, nil, nil
	} else if !errors.Is(err, mongo.ErrNoDocuments) {
		return 0, nil, err
	}

	var last struct {
		Revision int `bson:"revision"`
	}
	revision := 1
	if err := s.DB.Collection("bu_asset_revisions").FindOne(ctx,
		bson.M{"workflow_id": wf.ID, "asset_id": asset},
		options.FindOne().SetSort(bson.M{"revision": -1})).Decode(&last); err == nil {
		revision = last.Revision + 1
	} else if !errors.Is(err, mongo.ErrNoDocuments) {
		return 0, nil, err
	}
	budget := s.budgetForDelivery(ctx, orgID, wf, def, asset, d.Content)
	doc := bson.M{
		"_id": newID("rev"), "org_id": orgID, "workflow_id": wf.ID,
		"asset_id": asset, "revision": revision, "content_hash": contentHash,
		"produced_by_task": t.ID, "actor": actor, "at": s.Now(),
	}
	if d.Locator != nil {
		doc["locator"] = d.Locator
	}
	if d.Content != "" {
		doc["content"] = d.Content
	}
	if d.Media != "" {
		doc["media_type"] = d.Media
	}
	if budget != nil {
		doc["budget"] = budget
	}
	if _, err := s.DB.Collection("bu_asset_revisions").InsertOne(ctx, doc); err != nil {
		if mongo.IsDuplicateKeyError(err) {
			return 0, nil, ErrConflict
		}
		return 0, nil, err
	}
	return revision, budget, nil
}

// budgetForDelivery turns "what the definition says this asset may take" into a
// verdict. Nothing declared, or a delivery with no body, is not an error and
// writes no verdict at all.
func (s *Service) budgetForDelivery(ctx context.Context, orgID string, wf *store.Workflow, def *spec.Task, asset, content string) *AssetBudget {
	if content == "" {
		return nil
	}
	hint, source := s.schemaHint(ctx, orgID, wf, def, asset)
	if hint == "" {
		return nil
	}
	limit, ok := spec.ParseSchemaBudget(hint)
	if !ok {
		return nil
	}
	return budgetFor(limit, source, content)
}

// schemaHint answers the hint an asset declares in the definition that governs
// this instance: task scope, then the frozen workflow version, then the unit's
// current definition. source says which one answered.
func (s *Service) schemaHint(ctx context.Context, orgID string, wf *store.Workflow, def *spec.Task, asset string) (hint, source string) {
	find := func(assets []spec.Asset) string {
		for _, a := range assets {
			if a.ID == asset && strings.TrimSpace(a.SchemaHint) != "" {
				return a.SchemaHint
			}
		}
		return ""
	}
	if def != nil {
		if h := find(def.Assets); h != "" {
			return h, "task"
		}
	}
	if wf != nil && wf.VersionID != "" {
		if wfSpec, err := s.workflowSpec(ctx, wf); err == nil {
			if h := find(wfSpec.Assets); h != "" {
				return h, "workflow"
			}
		}
	}
	if s.DB == nil {
		return "", ""
	}
	raw, err := s.currentSpec(ctx, orgID, wf.BUID)
	if err != nil {
		return "", ""
	}
	doc, err := spec.Decode(raw)
	if err != nil {
		return "", ""
	}
	if h := find(doc.BusinessUnit.Assets); h != "" {
		return h, "unit"
	}
	return "", ""
}

func (s *Service) revisions(ctx context.Context, workflowID string) ([]AssetRevision, error) {
	if s.DB == nil {
		return nil, nil
	}
	cur, err := s.DB.Collection("bu_asset_revisions").Find(ctx,
		bson.M{"workflow_id": workflowID},
		// Driver v2 refuses a multi-key map for sort: the order must be explicit.
		options.Find().SetSort(bson.D{{Key: "asset_id", Value: 1}, {Key: "revision", Value: 1}}))
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	out := []AssetRevision{}
	for cur.Next(ctx) {
		var row AssetRevision
		if err := cur.Decode(&row); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, cur.Err()
}

func (s *Service) currentSpec(ctx context.Context, orgID, buID string) (json.RawMessage, error) {
	var v struct {
		Spec json.RawMessage `bson:"spec"`
	}
	err := s.DB.Collection("bu_versions").FindOne(ctx,
		bson.M{"org_id": orgID, "bu_id": buID},
		options.FindOne().SetSort(bson.M{"number": -1})).Decode(&v)
	if errors.Is(err, mongo.ErrNoDocuments) {
		var draft struct {
			Spec json.RawMessage `bson:"spec"`
		}
		if derr := s.DB.Collection("bu_import_drafts").FindOne(ctx,
			bson.M{"org_id": orgID, "bu_id": buID}).Decode(&draft); derr != nil {
			return nil, ErrNotFound
		}
		return draft.Spec, nil
	}
	if err != nil {
		return nil, err
	}
	return v.Spec, nil
}

// assignHuman writes the person who owns a human seat onto the task. It is the
// human half of "delivery is assignment": no message is posted, but the task is
// theirs the moment it becomes actionable, so it shows up in their inbox.
// assignHumanSeat gives a task to the person bound to its seat, if the seat is a
// person's. It is the human half of "delivery is assignment": no message is
// posted, the task is simply theirs the moment it is actionable, so it shows up
// in their inbox without an acknowledgement step.
func (s *Service) assignHumanSeat(ctx context.Context, orgID, buID string, wf spec.Workflow, wfdoc *store.Workflow, key string) error {
	def := defByID(wf, key)
	if def == nil {
		return nil
	}
	role := strings.TrimPrefix(def.Grant, "role:")
	who := s.humanPrincipal(ctx, orgID, buID, role)
	if who == "" && strings.HasPrefix(wfdoc.OrgID, PrincipalUser) {
		// This deployment is one person per organisation: the org id is that
		// person, and a unit that never bound its human seats still has exactly
		// one reader a task can land on. Without this the task has no owner at
		// all now that claiming is gone.
		who = wfdoc.OrgID
	}
	if who == "" {
		return nil
	}
	// Only a seat that can actually be delivered is left for dispatch. Without a
	// bus nothing is ever posted, and a seat with no agent bound has nowhere to
	// go: in both cases the person works the task, and it has to land in their
	// inbox. Claiming used to hide this - agents polled the task list and took
	// the work by hand.
	if s.Bus != nil {
		if agents, err := s.agentBindings(ctx, orgID, buID, role); err == nil && len(agents) > 0 {
			return nil
		}
	}
	return s.assignHuman(ctx, orgID, wfdoc, key, who)
}

func (s *Service) assignHuman(ctx context.Context, orgID string, wf *store.Workflow, key, who string) error {
	id := wf.ID + ":" + key
	for attempt := 0; attempt < 3; attempt++ {
		t, ok := s.Store.LoadTask(id)
		if !ok {
			return store.ErrNotFound
		}
		if t.Assignee == who {
			return nil
		}
		err := s.Store.UpdateTask(id, t.State, t.Seq, func(cur *store.Task) {
			cur.Assignee = who
			cur.UpdatedAt = s.Now()
		})
		if errors.Is(err, store.ErrConflict) {
			continue
		}
		return err
	}
	return ErrConflict
}

// canWrite decides who may produce against a task in its current state. An agent
// must have acknowledged (in_progress). A person has no acknowledgement step, so
// their task is writable the moment it is theirs - gating that on in_progress
// would leave them able to submit but unable to produce what they submit.
func (s *Service) canWrite(ctx context.Context, orgID string, wf *store.Workflow, t *store.Task, actor string) error {
	if t.Assignee != actor {
		return ErrForbidden
	}
	if t.State == store.TaskInProgress {
		return nil
	}
	// A task that is ready and already carried by a person is theirs to produce:
	// only a person's seat is assigned before work starts. Reading the role kind
	// instead would depend on the definition getting it right.
	if t.State == store.TaskReady && strings.HasPrefix(t.Assignee, PrincipalUser) {
		return nil
	}
	// Assigned means the message reached the agent and nobody picked it up yet.
	// Writing now would be work nobody acknowledged, and the agent gets a
	// different sentence from "not yours".
	if t.State == store.TaskAssigned {
		return ErrNotAcknowledged
	}
	return ErrForbidden
}

// seatIsHuman answers whether a task's seat belongs to a person. A person's task
// needs no acknowledgement: acting on it is the acknowledgement.
func (s *Service) seatIsHuman(ctx context.Context, orgID string, wf *store.Workflow, key string) bool {
	def, _, err := s.taskDefinition(ctx, wf, key)
	if err != nil || def == nil {
		return false
	}
	// The grant may name an id the unit renamed since this instance was pinned;
	// the alias table carries the kind, so an old instance keeps its human seat.
	_, kind := s.resolveRole(ctx, orgID, wf.BUID, strings.TrimPrefix(def.Grant, "role:"))
	return kind == "human"
}

// roleKinds reads a unit's role kinds, through the seam when a unit test set one.
func (s *Service) roleKinds(ctx context.Context, orgID, buID string) (map[string]string, error) {
	if s.seams != nil && s.seams.Roles != nil {
		return s.seams.Roles(ctx, orgID, buID)
	}
	return s.RoleKinds(ctx, orgID, buID)
}

// humanPrincipal returns the person bound to a human seat, so the task lands in
// their inbox the moment it is activated instead of waiting to be picked up.
func (s *Service) humanPrincipal(ctx context.Context, orgID, buID, role string) string {
	if s.seams != nil && s.seams.Human != nil {
		return s.seams.Human(ctx, orgID, buID, role)
	}
	if s.DB == nil || role == "" {
		return ""
	}
	// A pinned instance still names the old id; the binding lives under the new
	// one.
	canonical, _ := s.resolveRole(ctx, orgID, buID, role)
	if canonical != "" {
		role = canonical
	}
	cur, err := s.DB.Collection("bu_role_bindings").Find(ctx, bson.M{
		"org_id": orgID, "bu_id": buID, "role_id": role,
	})
	if err != nil {
		return ""
	}
	defer cur.Close(ctx)
	for cur.Next(ctx) {
		var row struct {
			Principal string `bson:"principal"`
		}
		if err := cur.Decode(&row); err != nil {
			continue
		}
		if strings.HasPrefix(row.Principal, PrincipalUser) {
			return row.Principal
		}
	}
	return ""
}

func (s *Service) taskDefinition(ctx context.Context, wf *store.Workflow, key string) (*spec.Task, spec.Workflow, error) {
	if s.seams != nil && s.seams.Spec != nil {
		wfSpec, err := s.seams.Spec(ctx, wf)
		if err != nil {
			return nil, spec.Workflow{}, err
		}
		if def := defByID(wfSpec, key); def != nil {
			return def, wfSpec, nil
		}
		return nil, wfSpec, ErrNotFound
	}
	if s.DB == nil {
		return nil, spec.Workflow{}, ErrNotPublished
	}
	var version WorkflowVersion
	if wf.VersionID == "" {
		return nil, spec.Workflow{}, ErrNotPublished
	}
	if err := s.DB.Collection("bu_workflow_versions").FindOne(ctx, bson.M{"_id": wf.VersionID}).Decode(&version); err != nil {
		return nil, spec.Workflow{}, err
	}
	var wfSpec spec.Workflow
	if err := json.Unmarshal(version.Spec, &wfSpec); err != nil {
		return nil, spec.Workflow{}, err
	}
	if def := defByID(wfSpec, key); def != nil {
		return def, wfSpec, nil
	}
	return nil, wfSpec, ErrNotFound
}

func (s *Service) taskTitle(ctx context.Context, wf *store.Workflow, key string) string {
	def, _, err := s.taskDefinition(ctx, wf, key)
	if err != nil || def == nil {
		return ""
	}
	if def.Title != "" {
		return def.Title
	}
	return key
}

func (s *Service) buNames(ctx context.Context, orgID string) map[string]string {
	out := map[string]string{}
	cur, err := s.DB.Collection("bu_business_units").Find(ctx, bson.M{"org_id": orgID})
	if err != nil {
		return out
	}
	defer cur.Close(ctx)
	for cur.Next(ctx) {
		var row struct {
			ID   string `bson:"id"`
			Name string `bson:"name"`
		}
		if err := cur.Decode(&row); err == nil {
			out[row.ID] = row.Name
		}
	}
	return out
}

func (s *Service) rowFor(ctx context.Context, wf store.Workflow, buName, wfName string) RunRow {
	row := RunRow{
		WorkflowID: wf.ID, BUID: wf.BUID, BUName: buName, Workflow: wf.WorkflowID, WorkflowName: wfName,
		State: wf.State, BlockedAt: wf.BlockedSince, StartedAt: wf.StartedAt, EndedAt: wf.EndedAt,
		Code: "waiting_join", Reason: "在等：上游任务",
	}
	tasks := s.Store.ListTasks(func(t *store.Task) bool { return t.WorkflowID == wf.ID })
	row.Total = len(tasks)
	var current *store.Task
	for _, t := range tasks {
		if t.State == store.TaskCompleted {
			row.Done++
			continue
		}
		// The task that best explains what the run waits for: work in progress
		// first, then a handoff to a person, then a delivery nobody picked up,
		// then a task that can start. Reporting "waiting for an upstream task"
		// while a person is the blocker was the complaint this order fixes.
		if current == nil || runTaskRank(t.State) > runTaskRank(current.State) {
			current = t
		}
	}
	if wf.State == "completed" {
		row.Code, row.Reason, row.Task = "done", "完成", ""
		return row
	}
	if current == nil {
		return row
	}
	row.Task, row.TaskTitle, row.TaskState = current.Key, current.Key, current.State
	wfSpec, serr := s.workflowSpec(ctx, &wf)
	if serr != nil {
		return row
	}
	def := defByID(wfSpec, current.Key)
	if def != nil && def.Title != "" {
		row.TaskTitle = def.Title
	}
	facts, ferr := s.factsFor(ctx, &wf)
	if ferr == nil && def != nil {
		if r := ReasonFor(current, def, wfSpec, facts, s.Now()); r != nil {
			row.Code, row.Reason, row.ReasonParams = r.Code, r.Text, r.Params
			return row
		}
	}
	switch current.State {
	case store.TaskInProgress:
		row.Code, row.Reason = "in_progress", "处理中"
	case store.TaskReady:
		row.Code, row.Reason = "ready", "可以领取"
	}
	return row
}

// runTaskRank answers which unfinished task best explains what the run waits for.
func runTaskRank(state string) int {
	switch state {
	case store.TaskInProgress:
		return 4
	case store.TaskAwaitingHuman:
		return 3
	case store.TaskAssigned:
		return 2
	case store.TaskReady:
		return 1
	}
	return 0
}

// startTasks is where a fresh instance begins. A transition on workflow.started
// names the entry task explicitly; only a definition without one falls back to
// "no inbound edge". Ignoring the explicit form left a template whose entry is
// declared that way with every task pending, which is what the first lab run hit.
func startTasks(wf spec.Workflow) []string {
	inbound := map[string]int{}
	var seeds []string
	for _, tr := range wf.Transitions {
		if tr.Activate == spec.End {
			continue
		}
		inbound[tr.Activate]++
		if tr.On.Type == "workflow.started" {
			seeds = append(seeds, tr.Activate)
		}
	}
	if len(seeds) > 0 {
		return seeds
	}
	out := []string{}
	for _, t := range wf.Tasks {
		if inbound[t.ID] == 0 {
			out = append(out, t.ID)
		}
	}
	return out
}

func taskOrder(wf spec.Workflow) map[string]int {
	out := map[string]int{}
	for i, t := range wf.Tasks {
		out[t.ID] = i
	}
	return out
}

// nextOutcomes lists the targets each outcome of one task can activate. The
// driver and the UI both need it: submitting an outcome the graph has no edge
// for would complete the task and stall the instance.
func nextOutcomes(wf spec.Workflow, key string) map[string][]string {
	out := map[string][]string{}
	for _, tr := range wf.Transitions {
		if tr.On.Node != key {
			continue
		}
		outcome := tr.On.Outcome
		if outcome == "" {
			outcome = store.OutcomeDone
		}
		out[outcome] = append(out[outcome], tr.Activate)
	}
	return out
}

func defByID(wf spec.Workflow, id string) *spec.Task {
	for i := range wf.Tasks {
		if wf.Tasks[i].ID == id {
			return &wf.Tasks[i]
		}
	}
	return nil
}

func joinStrategy(j *spec.Join) string {
	if j == nil || j.Strategy == "" {
		return "all"
	}
	return j.Strategy
}

func joinK(j *spec.Join) int {
	if j == nil {
		return 0
	}
	return j.K
}

func allowedOutcome(preset, outcome string) bool {
	switch preset {
	case "review":
		return outcome == store.OutcomeApproved || outcome == store.OutcomeRevise || outcome == store.OutcomeRejected
	default:
		return outcome == store.OutcomeDone || outcome == store.OutcomeApproved
	}
}

func contains(in []string, want string) bool {
	for _, v := range in {
		if v == want {
			return true
		}
	}
	return false
}

func derefEvents(in []*store.Event) []store.Event {
	out := make([]store.Event, 0, len(in))
	for _, ev := range in {
		out = append(out, *ev)
	}
	return out
}

// recordApproval writes one approval ticket per (instance, task, approver). The
// evaluator's approval_count counts distinct approvers, so pressing approve
// twice must not look like two people.
func (s *Service) recordApproval(ctx context.Context, orgID string, wf *store.Workflow, t *store.Task, approver, comment string) error {
	_, err := s.DB.Collection("bu_approvals").UpdateOne(ctx,
		bson.M{"workflow_id": wf.ID, "task_id": t.ID, "approver": approver},
		bson.M{"$setOnInsert": bson.M{
			"_id": newID("apr"), "org_id": orgID, "workflow_id": wf.ID,
			"task_id": t.ID, "task_key": t.Key, "approver": approver,
			"comment": comment, "at": s.Now(),
		}},
		options.UpdateOne().SetUpsert(true))
	if mongo.IsDuplicateKeyError(err) {
		return nil
	}
	return err
}

// Approvals lists a task's tickets, newest first. The instance panel reads it.
func (s *Service) Approvals(ctx context.Context, orgID, workflowID string) ([]Approval, error) {
	cur, err := s.DB.Collection("bu_approvals").Find(ctx,
		bson.M{"org_id": orgID, "workflow_id": workflowID},
		options.Find().SetSort(bson.D{{Key: "at", Value: -1}}))
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	out := []Approval{}
	for cur.Next(ctx) {
		var row Approval
		if err := cur.Decode(&row); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, cur.Err()
}

// Approval is one ticket row.
type Approval struct {
	ID         string    `bson:"_id" json:"id"`
	OrgID      string    `bson:"org_id" json:"org_id"`
	WorkflowID string    `bson:"workflow_id" json:"workflow_id"`
	TaskID     string    `bson:"task_id" json:"task_id"`
	TaskKey    string    `bson:"task_key,omitempty" json:"task_key,omitempty"`
	Approver   string    `bson:"approver" json:"approver"`
	Comment    string    `bson:"comment,omitempty" json:"comment,omitempty"`
	At         time.Time `bson:"at" json:"at"`
}

// roleManual answers "how does this role do the job" from the unit's current
// definition. A missing manual is not an error: the brief must still go out.
// The instance's pinned version is deliberately not used: a manual is a hint, not
// a judgement, and pinning it would make an old instance read old instructions
// for no benefit.
func (s *Service) roleManual(ctx context.Context, orgID, buID, role string) string {
	if s.seams != nil && s.seams.Manual != nil {
		m, _ := s.seams.Manual(ctx, orgID, buID, role)
		return m
	}
	if s.DB == nil || role == "" {
		return ""
	}
	raw, err := s.currentSpec(ctx, orgID, buID)
	if err != nil {
		return ""
	}
	doc, err := spec.Decode(raw)
	if err != nil {
		return ""
	}
	canonical, _ := s.resolveRole(ctx, orgID, buID, role)
	for _, r := range doc.BusinessUnit.Roles {
		if r.ID == canonical || r.ID == role {
			return r.Prompt()
		}
	}
	return ""
}
