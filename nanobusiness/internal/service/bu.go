// Package service is the business-unit lifecycle: import, check, activate,
// publish and the state machine around them. Handlers stay thin.
package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/dispatch"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
)

var (
	ErrNotFound  = errors.New("not found")
	ErrBadAction = errors.New("bad action")
	ErrBlocked   = errors.New("definition blocked")
)

// Service owns the collections behind the module. Store is the writing
// discipline (compare-and-set, event append) over the same database.
type Service struct {
	DB    *mongo.Database
	Store *store.Store
	Now   func() time.Time
	// Bus posts a ready task to the agent that owns its seat. Nil disables
	// dispatch, which is what unit tests and a bus-less deployment run with.
	Bus interface {
		PostInbound(ctx context.Context, m dispatch.Message) error
	}
	// PortalURL + InternalToken are how the service asks the portal which agent
	// belongs to an account (see DefaultAgent).
	PortalURL     string
	InternalToken string
	// PublicURL is the base the dispatch metadata hands the runtime as
	// report_url (NANOSEC_BUSINESS_URL); empty means the in-container default.
	PublicURL string

	// AckLease is the effective receipt window; zero means defaultAckLease.
	AckLease time.Duration
	// WorkLease is the effective silence window; zero means defaultWorkLease.
	WorkLease time.Duration

	// bodyFn replaces the revision lookup in unit tests; nil reads the database.
	bodyFn func(ctx context.Context, workflowID, asset string) (content, producedBy string, ok bool)
	// rows replaces the three role-binding operations a rename needs; nil uses
	// the database. A unit test injects a map so the migration order is provable.
	rows roleRows

	// seams let a unit test drive the three lookups that otherwise need the
	// database (published definition, role kinds, agent bindings). They are nil
	// in production, where every one of those is read from the published version.
	seams *seams

	// todos is the backlog's storage; nil builds the Mongo implementation from
	// DB. The three seams below keep the backlog's decisions provable without a
	// database, the same way the definition's seams do.
	todos             todoRepo
	todoStarter       func(ctx context.Context, orgID, buID, workflowID, actor string, params map[string]any, bindings map[string]spec.AssetBinding, idem string) (*StartResult, error)
	todoInstanceState func(ctx context.Context, id string) (string, bool)
	todoUnitName      func(ctx context.Context, orgID, buID string) (string, bool, error)
	todoCheckStart    func(ctx context.Context, orgID, buID, workflowID string, params map[string]any, bindings map[string]spec.AssetBinding) ([]string, []string, error)

	// actionRecords is the operator action log; nil builds the Mongo one from
	// DB. Unit tests inject the in-memory implementation.
	actionRecords actionRecordRepo
	// versions lists every published version of one workflow; nil reads
	// bu_workflow_versions. It lets an instance upgrade be proven without a
	// database.
	versions func(ctx context.Context, orgID, buID, workflowID string) ([]WorkflowVersion, error)

	// commitments caches "task key -> commitment offset" per version, so the
	// sweep reads a definition once instead of once per running instance.
	commitments *versionCommitments
	// instances replaces the running-instances query in unit tests; nil reads
	// bu_workflows. Without it Tick cannot be driven without a database.
	instances func(ctx context.Context) ([]*store.Workflow, error)
}

type seams struct {
	Spec   func(ctx context.Context, wf *store.Workflow) (spec.Workflow, error)
	Roles  func(ctx context.Context, orgID, buID string) (map[string]string, error)
	Agents func(ctx context.Context, orgID, buID, role string) ([]string, error)
	Human  func(ctx context.Context, orgID, buID, role string) string
	Bound  func(ctx context.Context, orgID, buID, role, principal string) (bool, error)
	Manual func(ctx context.Context, orgID, buID, role string) (string, error)
	// AssetBindings lets a unit test answer the binding list without a database;
	// the MCP tools project it, and that projection is what AC-12 pins.
	AssetBindings func(ctx context.Context, orgID, buID string) ([]spec.AssetBinding, error)
	Aliases       func(ctx context.Context, orgID, buID string) (map[string]store.RoleAlias, error)
}

// New builds a service over a database.
func New(db *mongo.Database) *Service {
	return &Service{
		DB:          db,
		Now:         func() time.Time { return time.Now().UTC() },
		commitments: newVersionCommitments(versionCacheCap),
	}
}

// WithPort gives the service its persistence port, which is what the runtime
// half needs. The lifecycle half works on the database directly.
func (s *Service) WithPort(p store.Port) *Service {
	s.Store = store.New(p)
	if s.commitments == nil {
		s.commitments = newVersionCommitments(versionCacheCap)
	}
	return s
}

// Version is one immutable snapshot of a definition.
type Version struct {
	ID          string          `bson:"_id" json:"id"`
	OrgID       string          `bson:"org_id" json:"org_id"`
	BUID        string          `bson:"bu_id" json:"bu_id"`
	Version     string          `bson:"version" json:"version"`
	Number      int             `bson:"number" json:"number"`
	Spec        json.RawMessage `bson:"spec" json:"spec"`
	Checksum    string          `bson:"checksum" json:"checksum"`
	ReportID    string          `bson:"report_id" json:"report_id"`
	PublishedBy string          `bson:"published_by" json:"published_by"`
	CreatedAt   time.Time       `bson:"created_at" json:"created_at"`
}

// ImportResult is what the wizard gets back from a successful import.
type ImportResult struct {
	DraftID    string      `json:"draft_id"`
	BUID       string      `json:"bu_id"`
	UnitID     string      `json:"unit_id,omitempty"`
	SpecID     string      `json:"spec_id,omitempty"`
	SpecNumber int         `json:"spec_number,omitempty"`
	State      string      `json:"state"`
	Checksum   string      `json:"checksum"`
	ReportID   string      `json:"report_id"`
	Check      spec.Report `json:"check"`
	Duplicated bool        `json:"duplicated"`
}

// Import is the historical single-file path: store the definition and deploy
// it as a unit whose id is the definition's. ImportSpec is the general form.
func (s *Service) Import(ctx context.Context, orgID, actor string, raw []byte) (*ImportResult, error) {
	return s.ImportSpec(ctx, orgID, actor, raw, ImportOptions{CreateUnit: true})
}

// Activate freezes the draft into a version and moves the BU to active.
func (s *Service) Activate(ctx context.Context, orgID, id, actor string) (*store.BusinessUnit, error) {
	bu, err := s.Get(ctx, orgID, id)
	if err != nil {
		return nil, err
	}
	if bu.DeletedAt != nil {
		return nil, ErrNotFound
	}
	rawSpec, reportID, err := s.specForUnit(ctx, orgID, id)
	if err != nil {
		return nil, err
	}
	draft := struct {
		Spec     json.RawMessage `bson:"spec"`
		ReportID string          `bson:"report_id"`
	}{Spec: rawSpec, ReportID: reportID}
	rep, err := spec.Validate(draft.Spec)
	if err != nil {
		return nil, err
	}
	if rep.Blocked() {
		return nil, fmt.Errorf("%w: %v", ErrBlocked, rep.Failed())
	}
	doc, err := spec.Decode(draft.Spec)
	if err != nil {
		return nil, err
	}
	// A grant role with no binding is a unit that cannot start: refuse at the
	// moment it would become "active" instead of leaving a trap in the library.
	required := requiredGrantRoles(doc.BusinessUnit)
	if len(required) > 0 {
		rows, err := s.Bindings(ctx, orgID, id)
		if err != nil {
			return nil, err
		}
		bound := map[string]bool{}
		for _, b := range rows {
			bound[b.Role] = true
		}
		var missing []string
		for _, role := range required {
			if !bound[role] {
				missing = append(missing, role)
			}
		}
		if len(missing) > 0 {
			return nil, fmt.Errorf("%w: %v", ErrBindingsMissing, missing)
		}
	}
	// Activating is also the moment the workflows become runnable: an instance
	// reads a published workflow version, so leaving them unpublished would make
	// "active" a lie that Start rejects with workflow_not_published.
	// Publish what was just validated, not what currentSpec would re-read: the
	// newest bu_versions row is still the definition being replaced.
	for _, wf := range doc.BusinessUnit.Workflows {
		if _, err := s.publishValidated(ctx, orgID, id, wf, *rep, actor, true); err != nil {
			return nil, err
		}
	}
	sum := sha256.Sum256(draft.Spec)
	checksum := "sha256:" + hex.EncodeToString(sum[:])

	// Activating the same bytes again is a no-op: the draft is replaced on every
	// import, so a wizard that re-runs step four must not pile up versions.
	var last Version
	number := 1
	err = s.DB.Collection("bu_versions").FindOne(ctx,
		bson.M{"org_id": orgID, "bu_id": id},
		options.FindOne().SetSort(bson.M{"number": -1})).Decode(&last)
	switch {
	case err == nil && last.Checksum == checksum:
		if _, err := s.DB.Collection("bu_business_units").UpdateOne(ctx,
			bson.M{"org_id": orgID, "id": id},
			bson.M{"$set": bson.M{"state": store.StateActive, "state_reason": "activated", "updated_at": s.Now()}}); err != nil {
			return nil, err
		}
		return s.Get(ctx, orgID, id)
	case err == nil:
		number = last.Number + 1
	case !errors.Is(err, mongo.ErrNoDocuments):
		return nil, err
	}

	vid := newID("ver")
	if _, err := s.DB.Collection("bu_versions").InsertOne(ctx, Version{
		ID: vid, OrgID: orgID, BUID: id, Version: doc.BusinessUnit.Version, Number: number,
		Spec: draft.Spec, Checksum: checksum,
		ReportID: draft.ReportID, PublishedBy: actor, CreatedAt: s.Now(),
	}); err != nil {
		if mongo.IsDuplicateKeyError(err) {
			return nil, ErrConflict
		}
		return nil, err
	}
	if _, err := s.DB.Collection("bu_business_units").UpdateOne(ctx,
		bson.M{"org_id": orgID, "id": id},
		bson.M{"$set": bson.M{
			"state": store.StateActive, "current_version": number, "version_id": vid,
			"state_reason": "activated", "updated_at": s.Now(),
		}}); err != nil {
		return nil, err
	}
	return s.Get(ctx, orgID, id)
}

// Get returns one BU row.
func (s *Service) Get(ctx context.Context, orgID, id string) (*store.BusinessUnit, error) {
	var bu store.BusinessUnit
	err := s.DB.Collection("bu_business_units").FindOne(ctx, bson.M{"org_id": orgID, "id": id}).Decode(&bu)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &bu, nil
}

// Rename changes the unit's display name. The definition's own name is left
// alone: a unit is what the operator calls this deployment, and it may differ
// from the template it came from.
func (s *Service) Rename(ctx context.Context, orgID, id, name string) (*store.BusinessUnit, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, fmt.Errorf("%w: name is required", ErrBadBody)
	}
	if len([]rune(name)) > 80 {
		return nil, fmt.Errorf("%w: name is longer than 80 characters", ErrBadBody)
	}
	bu, err := s.Get(ctx, orgID, id)
	if err != nil {
		return nil, err
	}
	if bu.DeletedAt != nil {
		return nil, ErrNotFound
	}
	if _, err := s.DB.Collection("bu_business_units").UpdateOne(ctx,
		bson.M{"org_id": orgID, "id": id},
		bson.M{"$set": bson.M{"name": name, "updated_at": s.Now()}}); err != nil {
		return nil, err
	}
	return s.Get(ctx, orgID, id)
}

// ExportBundle is what the definition tab and the export button read: the unit,
// the definition running instances are pinned to, and the report that admitted
// it. A draft has no version row yet, so the newest import draft supplies the
// spec and its report.
type ExportBundle struct {
	BusinessUnit *store.BusinessUnit `json:"business_unit"`
	Version      *Version            `json:"version,omitempty"`
	Report       map[string]any      `json:"report,omitempty"`
	// LastChange is the "最近变更" cell: which version, who published it, when.
	LastChange *LastChange `json:"last_change,omitempty"`
	// Draft is the unpublished edit, when one exists. The library uses it to
	// say "有未发布的修改" without exposing the whole spec a second time.
	Draft *DraftSummary `json:"draft,omitempty"`
}

// DraftSummary is the draft state the library shows next to a unit.
type DraftSummary struct {
	Step      string    `json:"step"`
	Checksum  string    `json:"checksum"`
	UpdatedAt time.Time `json:"updated_at"`
}

// LastChange is one line of the library table.
type LastChange struct {
	Number int       `json:"number"`
	By     string    `json:"by"`
	At     time.Time `json:"at"`
}

// Export reads one unit with the definition it is pinned to.
func (s *Service) Export(ctx context.Context, orgID, id string) (*ExportBundle, error) {
	bu, err := s.Get(ctx, orgID, id)
	if err != nil {
		return nil, err
	}
	out := &ExportBundle{BusinessUnit: bu}

	var last Version
	err = s.DB.Collection("bu_versions").FindOne(ctx,
		bson.M{"org_id": orgID, "bu_id": id},
		options.FindOne().SetSort(bson.M{"number": -1})).Decode(&last)
	switch {
	case err == nil:
		out.Version = &last
	case !errors.Is(err, mongo.ErrNoDocuments):
		return nil, err
	default:
		var draft struct {
			Spec     json.RawMessage `bson:"spec"`
			ReportID string          `bson:"report_id"`
		}
		if err := s.DB.Collection("bu_import_drafts").FindOne(ctx,
			bson.M{"org_id": orgID, "bu_id": id}).Decode(&draft); err == nil {
			out.Version = &Version{OrgID: orgID, BUID: id, Number: bu.CurrentVersion, Spec: draft.Spec, ReportID: draft.ReportID}
		}
	}

	if out.Version != nil {
		out.LastChange = &LastChange{Number: out.Version.Number, By: out.Version.PublishedBy, At: out.Version.CreatedAt}
	}
	if out.Version != nil && out.Version.ReportID != "" {
		var report map[string]any
		if err := s.DB.Collection("bu_check_reports").FindOne(ctx,
			bson.M{"_id": out.Version.ReportID}).Decode(&report); err == nil {
			delete(report, "_id")
			out.Report = report
		}
	}
	var draft struct {
		Step      string    `bson:"step"`
		UpdatedAt time.Time `bson:"updated_at"`
		Source    struct {
			Checksum string `bson:"checksum"`
		} `bson:"source"`
	}
	if err := s.DB.Collection("bu_import_drafts").FindOne(ctx,
		bson.M{"org_id": orgID, "bu_id": id}).Decode(&draft); err == nil {
		out.Draft = &DraftSummary{Step: draft.Step, Checksum: draft.Source.Checksum, UpdatedAt: draft.UpdatedAt}
	}
	return out, nil
}

// List returns the organisation's units, each carrying the newest published
// version's semver, author and time (the library table's 版本 and 最近变更
// columns).
func (s *Service) List(ctx context.Context, orgID string) ([]store.BusinessUnit, error) {
	cur, err := s.DB.Collection("bu_business_units").Find(ctx, bson.M{"org_id": orgID},
		options.Find().SetSort(bson.M{"updated_at": -1}))
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	var out []store.BusinessUnit
	for cur.Next(ctx) {
		var bu store.BusinessUnit
		if err := cur.Decode(&bu); err == nil {
			out = append(out, bu)
		}
	}
	if len(out) == 0 {
		return out, nil
	}
	// One query for every unit's newest version, then the spec's semver.
	newest := map[string]Version{}
	vcur, err := s.DB.Collection("bu_versions").Find(ctx, bson.M{"org_id": orgID},
		options.Find().SetSort(bson.D{{Key: "bu_id", Value: 1}, {Key: "number", Value: -1}}))
	if err == nil {
		defer vcur.Close(ctx)
		for vcur.Next(ctx) {
			var v Version
			if err := vcur.Decode(&v); err != nil {
				continue
			}
			if _, seen := newest[v.BUID]; !seen {
				newest[v.BUID] = v
			}
		}
	}
	reportIDs := make([]string, 0, len(newest))
	for _, v := range newest {
		if v.ReportID != "" {
			reportIDs = append(reportIDs, v.ReportID)
		}
	}
	checks := s.checksByReport(ctx, reportIDs)
	instances := s.instanceCounts(ctx, orgID)
	for i := range out {
		out[i].CheckPass, out[i].CheckBlock, out[i].CheckWarn, out[i].CheckTotal = -1, -1, -1, -1
		if v, ok := newest[out[i].ID]; ok {
			out[i].SpecVersion = specSemver(v.Spec)
			out[i].LastPublishedBy = v.PublishedBy
			at := v.CreatedAt
			out[i].LastPublishedAt = &at
			out[i].LastVersionNumber = v.Number
			out[i].Tasks, out[i].Transitions = specCounts(v.Spec)
			if rep, ok := checks[v.ReportID]; ok {
				out[i].CheckPass, out[i].CheckBlock, out[i].CheckWarn = rep.Pass, rep.Block, rep.Warn
				out[i].CheckTotal = rep.Pass + rep.Block + rep.Warn
			}
		}
		out[i].Instances = instances[out[i].ID]
	}
	return out, nil
}

// checksByReport resolves the summaries of the newest version's reports. It
// keys by report id, not target id: a definition import writes its report under
// target_type spec_version while an older unit version's report says bu_version,
// and both must surface in the library.
func (s *Service) checksByReport(ctx context.Context, ids []string) map[string]spec.Summary {
	out := map[string]spec.Summary{}
	if len(ids) == 0 {
		return out
	}
	cur, err := s.DB.Collection("bu_check_reports").Find(ctx, bson.M{"_id": bson.M{"$in": ids}})
	if err != nil {
		return out
	}
	defer cur.Close(ctx)
	for cur.Next(ctx) {
		var row struct {
			ID      string       `bson:"_id"`
			Summary spec.Summary `bson:"summary"`
		}
		if cur.Decode(&row) == nil && row.ID != "" {
			out[row.ID] = row.Summary
		}
	}
	return out
}

// instanceCounts is one aggregation instead of one query per unit.
func (s *Service) instanceCounts(ctx context.Context, orgID string) map[string]int {
	out := map[string]int{}
	cur, err := s.DB.Collection("bu_workflows").Aggregate(ctx, mongo.Pipeline{
		{{Key: "$match", Value: bson.M{"org_id": orgID, "state": bson.M{"$ne": "completed"}}}},
		{{Key: "$group", Value: bson.M{"_id": "$bu_id", "n": bson.M{"$sum": 1}}}},
	})
	if err != nil {
		return out
	}
	defer cur.Close(ctx)
	for cur.Next(ctx) {
		var row struct {
			ID string `bson:"_id"`
			N  int    `bson:"n"`
		}
		if cur.Decode(&row) == nil {
			out[row.ID] = row.N
		}
	}
	return out
}

// specCounts counts tasks and transitions across every workflow in the unit.
func specCounts(raw json.RawMessage) (int, int) {
	if len(raw) == 0 {
		return 0, 0
	}
	var doc struct {
		BusinessUnit struct {
			Workflows []struct {
				Tasks       []json.RawMessage `json:"tasks"`
				Transitions []json.RawMessage `json:"transitions"`
			} `json:"workflows"`
		} `json:"business_unit"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return 0, 0
	}
	tasks, transitions := 0, 0
	for _, wf := range doc.BusinessUnit.Workflows {
		tasks += len(wf.Tasks)
		transitions += len(wf.Transitions)
	}
	return tasks, transitions
}

// specSemver reads business_unit.version out of a stored BU document.
func specSemver(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var doc struct {
		BusinessUnit struct {
			Version string `json:"version"`
		} `json:"business_unit"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return ""
	}
	return doc.BusinessUnit.Version
}

// Action applies one lifecycle transition; anything the PRD does not allow is
// ErrBadAction.
func (s *Service) Action(ctx context.Context, orgID, id, action string) (*store.BusinessUnit, error) {
	if action == "delete" || action == "restore" {
		return s.setDeleted(ctx, orgID, id, action == "delete")
	}
	to := map[string]string{
		"pause": store.StatePaused, "resume": store.StateActive, "activate": store.StateActive,
		"disable": store.StateDisabled, "close": store.StateClosed, "archive": store.StateArchived,
	}
	next, ok := to[action]
	if !ok {
		return nil, ErrBadAction
	}
	bu, err := s.Get(ctx, orgID, id)
	if err != nil {
		return nil, err
	}
	if bu.DeletedAt != nil {
		// A deleted unit is read-only until it is restored.
		return nil, ErrNotFound
	}
	if !allowed(bu.State, next) {
		return nil, fmt.Errorf("%w: %s -> %s", ErrBadAction, bu.State, next)
	}
	if _, err := s.DB.Collection("bu_business_units").UpdateOne(ctx,
		bson.M{"org_id": orgID, "id": id, "state": bu.State},
		bson.M{"$set": bson.M{"state": next, "state_reason": action, "updated_at": s.Now()}}); err != nil {
		return nil, err
	}
	return s.Get(ctx, orgID, id)
}

// setDeleted is the soft delete / restore pair. Deleting keeps every document;
// it only hides the unit from the live list and makes it read-only.
func (s *Service) setDeleted(ctx context.Context, orgID, id string, deleteIt bool) (*store.BusinessUnit, error) {
	bu, err := s.Get(ctx, orgID, id)
	if err != nil {
		return nil, err
	}
	if deleteIt && bu.DeletedAt != nil {
		return nil, fmt.Errorf("%w: already deleted", ErrBadAction)
	}
	if !deleteIt && bu.DeletedAt == nil {
		return nil, fmt.Errorf("%w: not deleted", ErrBadAction)
	}
	update := bson.M{"$set": bson.M{"state_reason": map[bool]string{true: "deleted", false: "restored"}[deleteIt], "updated_at": s.Now()}}
	if deleteIt {
		update["$set"].(bson.M)["deleted_at"] = s.Now()
	} else {
		update["$unset"] = bson.M{"deleted_at": ""}
	}
	if _, err := s.DB.Collection("bu_business_units").UpdateOne(ctx,
		bson.M{"org_id": orgID, "id": id}, update); err != nil {
		return nil, err
	}
	return s.Get(ctx, orgID, id)
}

// ListScope filters the library: live (default), deleted, or all.
func (s *Service) ListScope(ctx context.Context, orgID, scope string) ([]store.BusinessUnit, error) {
	all, err := s.List(ctx, orgID)
	if err != nil {
		return nil, err
	}
	switch scope {
	case "deleted":
		out := []store.BusinessUnit{}
		for _, bu := range all {
			if bu.DeletedAt != nil {
				out = append(out, bu)
			}
		}
		return out, nil
	case "all":
		return all, nil
	default:
		out := []store.BusinessUnit{}
		for _, bu := range all {
			if bu.DeletedAt == nil {
				out = append(out, bu)
			}
		}
		return out, nil
	}
}

func allowed(from, to string) bool {
	switch to {
	case store.StateActive:
		return from == store.StateDraft || from == store.StatePaused || from == store.StateDisabled
	case store.StatePaused:
		return from == store.StateActive
	case store.StateDisabled:
		return from == store.StateActive || from == store.StatePaused
	case store.StateClosed:
		return from == store.StateDisabled
	case store.StateArchived:
		return from == store.StateClosed
	}
	return false
}

func newID(prefix string) string { return fmt.Sprintf("%s_%d", prefix, time.Now().UnixNano()) }
