package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
)

// Definition-library errors. The handler maps them to 404/409/422; none of them
// means the storage is broken.
var (
	ErrSpecNotFound        = errors.New("definition not found")
	ErrSpecVersionNotFound = errors.New("definition version not found")
	ErrUnitExists          = errors.New("unit already exists")
	ErrUnitIDInvalid       = errors.New("unit id invalid")
	ErrDraftPending        = errors.New("unit has an unpublished draft")
)

var unitIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// ImportOptions says what an import should do besides storing the definition.
// CreateUnit is the historical behaviour (one file, one unit); UnitID lets the
// caller name the instance instead of reusing the definition id.
type ImportOptions struct {
	CreateUnit bool
	UnitID     string
	UnitName   string
}

// SpecView is one row of the definition library. The fields are explicit
// rather than embedding store.Spec: its json tags would collide with the
// derived ones (latest/units), and a silently overwritten key is the kind of
// bug the library table shows as an empty column.
type SpecView struct {
	ID            string       `json:"id"`
	Name          string       `json:"name"`
	Latest        int          `json:"latest"`
	Versions      int          `json:"versions"`
	UnitCount     int          `json:"unit_count"`
	Version       string       `json:"version,omitempty"`
	Units         []UnitBrief  `json:"units,omitempty"`
	LatestVersion *SpecVersion `json:"latest_version,omitempty"`
	UpdatedAt     time.Time    `json:"updated_at"`
}

// SpecVersion is the metadata half of a definition version: the bytes are left
// out of list responses, and a definition can be up to 4 MB.
type SpecVersion struct {
	ID        string `json:"id"`
	SpecID    string `json:"spec_id"`
	Number    int    `json:"number"`
	Version   string `json:"version"`
	Name      string `json:"name"`
	Checksum  string `json:"checksum"`
	ReportID  string `json:"report_id"`
	CreatedBy string `json:"created_by,omitempty"`
	CreatedAt string `json:"created_at"`
}

// UnitBrief is one unit created from a definition.
type UnitBrief struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	State      string `json:"state"`
	SpecNumber int    `json:"spec_number"`
}

// specImportPlan decides where an import lands. A checksum that already exists
// means "same bytes": the import is a no-op for the library. Otherwise the new
// number is one past the newest. Pure so the rule can be tested row by row.
func specImportPlan(existing []store.SpecVersion, checksum string) (number int, duplicated bool) {
	latest := 0
	for _, v := range existing {
		if v.Checksum == checksum {
			return v.Number, true
		}
		if v.Number > latest {
			latest = v.Number
		}
	}
	return latest + 1, false
}

// slugify turns a display name into an ASCII id fragment. A name with no ASCII
// letters or digits (a pure Chinese name, for example) yields "" and the caller
// falls back to the definition id.
func slugify(name string) string {
	var b strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(name) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			lastDash = false
		default:
			if b.Len() > 0 && !lastDash {
				b.WriteByte('-')
				lastDash = true
			}
		}
		if b.Len() >= 40 {
			break
		}
	}
	return strings.Trim(b.String(), "-")
}

// unitIDBase is the default key when the caller gives none: the ASCII slug of
// the display name, or the definition id when the name has no usable ASCII.
// The import path passes the definition id directly — it has always meant "the
// unit is named after the file" and scripts depend on it.
func unitIDBase(name, specID string) string {
	if s := slugify(name); s != "" && unitIDPattern.MatchString(s) {
		return s
	}
	return specID
}

// allocateUnitID decides the key a new unit gets. A requested id must not belong
// to a live unit; an id held by a soft-deleted row is reused with a suffix
// rather than reviving that row. Without a request the slug of the display name
// is used, falling back to the definition id.
func allocateUnitID(requested, fallback string, live, taken func(string) bool) (string, error) {
	base := strings.TrimSpace(requested)
	if base != "" {
		if !unitIDPattern.MatchString(base) {
			return "", ErrUnitIDInvalid
		}
		if live(base) {
			return "", ErrUnitExists
		}
	} else {
		base = fallback
		if !unitIDPattern.MatchString(base) {
			return "", ErrUnitIDInvalid
		}
	}
	if !taken(base) {
		return base, nil
	}
	for i := 2; i < 1000; i++ {
		cand := fmt.Sprintf("%s-%d", base, i)
		if !taken(cand) {
			return cand, nil
		}
	}
	return "", ErrUnitExists
}

// upgradeIsNoop reports whether the target definition is already what the unit
// runs, so the caller can answer 200 with changed:false instead of piling up an
// identical version.
func upgradeIsNoop(currentChecksum, targetChecksum string) bool {
	return currentChecksum != "" && currentChecksum == targetChecksum
}

// ImportSpec stores one validated definition version and, when asked, creates
// the unit it is deployed as. Re-importing identical bytes never adds a version.
func (s *Service) ImportSpec(ctx context.Context, orgID, actor string, raw []byte, opts ImportOptions) (*ImportResult, error) {
	rep, err := spec.Validate(raw)
	if err != nil {
		return nil, err
	}
	doc, err := spec.Decode(raw)
	if err != nil {
		return nil, err
	}
	definition := doc.BusinessUnit
	sum := sha256.Sum256(raw)
	checksum := "sha256:" + hex.EncodeToString(sum[:])

	reportID := newID("rep")
	if _, err := s.DB.Collection("bu_check_reports").InsertOne(ctx, bson.M{
		"_id": reportID, "target_type": "spec_version", "target_id": definition.ID,
		"spec_id": definition.ID, "checksum": checksum,
		"checks": rep.Checks, "summary": rep.Summary,
		"evaluators_version": rep.EvaluatorsVersion, "actor": actor, "at": s.Now(),
	}); err != nil {
		return nil, err
	}

	existing, err := s.specVersions(ctx, orgID, definition.ID)
	if err != nil {
		return nil, err
	}
	number, duplicated := specImportPlan(existing, checksum)
	if !duplicated {
		if _, err := s.DB.Collection("bu_spec_versions").InsertOne(ctx, store.SpecVersion{
			ID: newID("spv"), OrgID: orgID, SpecID: definition.ID, Number: number,
			Version: definition.Version, Name: definition.Name, Spec: raw,
			Checksum: checksum, ReportID: reportID, CreatedBy: actor, CreatedAt: s.Now(),
		}); err != nil {
			if mongo.IsDuplicateKeyError(err) {
				return nil, ErrConflict
			}
			return nil, err
		}
	}
	if _, err := s.DB.Collection("bu_specs").UpdateOne(ctx,
		bson.M{"org_id": orgID, "id": definition.ID},
		bson.M{
			"$setOnInsert": bson.M{"org_id": orgID, "id": definition.ID, "created_by": actor, "created_at": s.Now()},
			"$set":         bson.M{"name": definition.Name, "updated_at": s.Now()},
			"$max":         bson.M{"latest": number},
		}, options.UpdateOne().SetUpsert(true)); err != nil {
		return nil, err
	}

	res := &ImportResult{
		SpecID: definition.ID, SpecNumber: number, Checksum: checksum,
		ReportID: reportID, Check: *rep, Duplicated: duplicated,
	}
	if !opts.CreateUnit {
		return res, nil
	}

	// A file whose definition id is already taken by a unit is the historical
	// "re-import updates the unit" path: keep that id rather than inventing -2.
	unitName := opts.UnitName
	if unitName == "" {
		unitName = definition.Name
	}
	unitID := ""
	occupied, _ := s.unitExists(ctx, orgID, definition.ID)
	if opts.UnitID == "" && occupied {
		unitID = definition.ID
	} else {
		live := func(id string) bool { ok, _ := s.liveUnitExists(ctx, orgID, id); return ok }
		taken := func(id string) bool { ok, _ := s.unitExists(ctx, orgID, id); return ok }
		var aerr error
		unitID, aerr = allocateUnitID(opts.UnitID, definition.ID, live, taken)
		if aerr != nil {
			return nil, aerr
		}
	}
	if err := s.ensureUnit(ctx, orgID, unitID, unitName, definition.ID, number, actor, true); err != nil {
		return nil, err
	}
	if err := s.putUnitDraft(ctx, orgID, unitID, definition.ID, number, raw, checksum, reportID, actor); err != nil {
		return nil, err
	}
	res.UnitID = unitID
	res.BUID = unitID
	res.DraftID = orgID + ":" + unitID
	res.State = store.StateDraft
	return res, nil
}

// unitExists counts every row, including soft-deleted ones: the unique index is
// on (org_id, id), so a deleted unit still occupies its key.
func (s *Service) unitExists(ctx context.Context, orgID, id string) (bool, error) {
	n, err := s.DB.Collection("bu_business_units").CountDocuments(ctx, bson.M{"org_id": orgID, "id": id})
	return n > 0, err
}

// liveUnitExists answers the operator's question: "is that id taken by a unit I
// can still see?" A deleted unit does not block the request, it only shifts the
// allocated id to the next free suffix.
func (s *Service) liveUnitExists(ctx context.Context, orgID, id string) (bool, error) {
	n, err := s.DB.Collection("bu_business_units").CountDocuments(ctx,
		bson.M{"org_id": orgID, "id": id, "deleted_at": bson.M{"$exists": false}})
	return n > 0, err
}

// ensureUnit inserts a unit row when it is missing. When it exists and revive
// is false the row keeps its state; the draft carries the new bytes.
func (s *Service) ensureUnit(ctx context.Context, orgID, unitID, name, specID string, number int, actor string, revive bool) error {
	if _, err := s.DB.Collection("bu_business_units").UpdateOne(ctx,
		bson.M{"org_id": orgID, "id": unitID},
		unitUpsertDoc(orgID, unitID, name, specID, number, actor, s.Now()),
		options.UpdateOne().SetUpsert(true)); err != nil {
		return err
	}
	if revive {
		if _, err := s.DB.Collection("bu_business_units").UpdateOne(ctx,
			bson.M{"org_id": orgID, "id": unitID, "deleted_at": bson.M{"$exists": true}},
			bson.M{"$unset": bson.M{"deleted_at": ""}, "$set": bson.M{"state_reason": "restored", "updated_at": s.Now()}}); err != nil {
			return err
		}
	}
	return nil
}

// unitUpsertDoc is what create-or-update writes. The display name lives on the
// insert branch only: once a unit exists its name is the operator's, and a
// re-import or an upgrade must not rename it back to the definition's.
func unitUpsertDoc(orgID, unitID, name, specID string, number int, actor string, now time.Time) bson.M {
	return bson.M{
		"$setOnInsert": bson.M{
			"org_id": orgID, "id": unitID, "state": store.StateDraft,
			"current_version": 0, "created_by": actor, "created_at": now,
			"name": name,
		},
		"$set": bson.M{"spec_id": specID, "spec_number": number, "updated_at": now},
	}
}

// putUnitDraft writes the wizard's working copy. It is keyed by the unit, so a
// definition import that creates no unit leaves no draft behind.
func (s *Service) putUnitDraft(ctx context.Context, orgID, unitID, specID string, number int, raw []byte, checksum, reportID, actor string) error {
	// The editor's save-draft writes the same key (org:unit); one unit must have
	// exactly one working copy or activation would read whichever came first.
	draftID := orgID + ":" + unitID
	_, err := s.DB.Collection("bu_import_drafts").ReplaceOne(ctx,
		bson.M{"_id": draftID},
		bson.M{
			"_id": draftID, "org_id": orgID, "bu_id": unitID,
			"spec_id": specID, "spec_number": number, "step": "preview",
			"source": bson.M{"name": specID + ".bu.json", "checksum": checksum},
			"spec":   raw, "report_id": reportID, "created_by": actor,
			"created_at": s.Now(), "updated_at": s.Now(),
		}, options.Replace().SetUpsert(true))
	return err
}

// briefVersion turns a stored version into the metadata one the library shows.
func briefVersion(v store.SpecVersion) SpecVersion {
	return SpecVersion{
		ID: v.ID, SpecID: v.SpecID, Number: v.Number, Version: v.Version,
		Name: v.Name, Checksum: v.Checksum, ReportID: v.ReportID,
		CreatedBy: v.CreatedBy, CreatedAt: v.CreatedAt.UTC().Format("2006-01-02T15:04:05Z"),
	}
}

// CreateUnitFromSpec deploys one definition version as a new unit. The unit
// starts as a draft with its own copy of the definition and the wizard's draft,
// so activation follows exactly the same path as a file import.
func (s *Service) CreateUnitFromSpec(ctx context.Context, orgID, specID string, number int, unitID, name, actor string) (*store.BusinessUnit, error) {
	v, err := s.specVersion(ctx, orgID, specID, number)
	if err != nil {
		return nil, err
	}
	doc, err := spec.Decode(v.Spec)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(name) == "" {
		name = doc.BusinessUnit.Name
	}
	name = strings.TrimSpace(name)
	live := func(id string) bool { ok, _ := s.liveUnitExists(ctx, orgID, id); return ok }
	taken := func(id string) bool { ok, _ := s.unitExists(ctx, orgID, id); return ok }
	id, err := allocateUnitID(unitID, unitIDBase(name, specID), live, taken)
	if err != nil {
		return nil, err
	}
	if err := s.ensureUnit(ctx, orgID, id, name, specID, v.Number, actor, false); err != nil {
		return nil, err
	}
	if err := s.putUnitDraft(ctx, orgID, id, specID, v.Number, v.Spec, v.Checksum, v.ReportID, actor); err != nil {
		return nil, err
	}
	return s.Get(ctx, orgID, id)
}

// UpgradeUnit moves one unit to a newer definition version. Running instances
// keep the version id they were started with; only new starts see the new one.
func (s *Service) UpgradeUnit(ctx context.Context, orgID, unitID string, number int, actor string) (*store.BusinessUnit, bool, error) {
	unit, err := s.Get(ctx, orgID, unitID)
	if err != nil {
		return nil, false, err
	}
	if unit.DeletedAt != nil {
		return nil, false, ErrNotFound
	}
	switch unit.State {
	case store.StateDraft, store.StateActive, store.StatePaused, store.StateDisabled:
	default:
		return nil, false, fmt.Errorf("%w: %s", ErrBadAction, unit.State)
	}
	target, err := s.specVersion(ctx, orgID, unit.SpecID, number)
	if err != nil {
		return nil, false, err
	}

	var last Version
	hasVersion := true
	err = s.DB.Collection("bu_versions").FindOne(ctx,
		bson.M{"org_id": orgID, "bu_id": unitID},
		options.FindOne().SetSort(bson.M{"number": -1})).Decode(&last)
	if errors.Is(err, mongo.ErrNoDocuments) {
		hasVersion = false
	} else if err != nil {
		return nil, false, err
	}
	if hasVersion && upgradeIsNoop(last.Checksum, target.Checksum) {
		return unit, false, nil
	}
	// A unit that has been activated must not carry unpublished edits into an
	// upgrade: they would be silently replaced by the definition's bytes.
	if hasVersion {
		var draft struct {
			Spec json.RawMessage `bson:"spec"`
		}
		derr := s.DB.Collection("bu_import_drafts").FindOne(ctx,
			bson.M{"org_id": orgID, "bu_id": unitID}).Decode(&draft)
		if derr == nil {
			sum := sha256.Sum256(draft.Spec)
			if "sha256:"+hex.EncodeToString(sum[:]) != last.Checksum {
				return nil, false, ErrDraftPending
			}
		} else if !errors.Is(derr, mongo.ErrNoDocuments) {
			return nil, false, derr
		}
	}

	if !hasVersion {
		// Never activated: upgrading is just replacing the working copy.
		if err := s.putUnitDraft(ctx, orgID, unitID, target.SpecID, target.Number, target.Spec, target.Checksum, target.ReportID, actor); err != nil {
			return nil, false, err
		}
		if _, err := s.DB.Collection("bu_business_units").UpdateOne(ctx,
			bson.M{"org_id": orgID, "id": unitID},
			bson.M{"$set": bson.M{"spec_number": target.Number, "updated_at": s.Now()}}); err != nil {
			return nil, false, err
		}
		updated, err := s.Get(ctx, orgID, unitID)
		return updated, true, err
	}

	doc, err := spec.Decode(target.Spec)
	if err != nil {
		return nil, false, err
	}
	vid := newID("ver")
	if _, err := s.DB.Collection("bu_versions").InsertOne(ctx, Version{
		ID: vid, OrgID: orgID, BUID: unitID, Version: doc.BusinessUnit.Version,
		Number: last.Number + 1, Spec: target.Spec, Checksum: target.Checksum,
		ReportID: target.ReportID, PublishedBy: actor, CreatedAt: s.Now(),
	}); err != nil {
		if mongo.IsDuplicateKeyError(err) {
			return nil, false, ErrConflict
		}
		return nil, false, err
	}
	if _, err := s.DB.Collection("bu_business_units").UpdateOne(ctx,
		bson.M{"org_id": orgID, "id": unitID},
		bson.M{"$set": bson.M{
			"current_version": last.Number + 1, "version_id": vid,
			"spec_number": target.Number, "updated_at": s.Now(),
		}}); err != nil {
		return nil, false, err
	}
	// The unit is published now, so its workflows must be runnable under the new
	// definition. Publishing is idempotent: an unchanged flow keeps its version.
	for _, wf := range doc.BusinessUnit.Workflows {
		if _, err := s.EnsurePublished(ctx, orgID, unitID, wf, actor); err != nil {
			return nil, false, err
		}
	}
	if _, err := s.DB.Collection("bu_import_drafts").DeleteOne(ctx,
		bson.M{"org_id": orgID, "bu_id": unitID}); err != nil {
		return nil, false, err
	}
	updated, err := s.Get(ctx, orgID, unitID)
	return updated, true, err
}

// specVersions returns one definition's versions, newest first.
func (s *Service) specVersions(ctx context.Context, orgID, specID string) ([]store.SpecVersion, error) {
	cur, err := s.DB.Collection("bu_spec_versions").Find(ctx,
		bson.M{"org_id": orgID, "spec_id": specID},
		options.Find().SetSort(bson.M{"number": -1}))
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	var out []store.SpecVersion
	for cur.Next(ctx) {
		var v store.SpecVersion
		if err := cur.Decode(&v); err == nil {
			out = append(out, v)
		}
	}
	return out, cur.Err()
}

// specVersion loads one version by number; number 0 means "the newest".
func (s *Service) specVersion(ctx context.Context, orgID, specID string, number int) (*store.SpecVersion, error) {
	filter := bson.M{"org_id": orgID, "spec_id": specID}
	if number > 0 {
		filter["number"] = number
	}
	var v store.SpecVersion
	err := s.DB.Collection("bu_spec_versions").FindOne(ctx, filter,
		options.FindOne().SetSort(bson.M{"number": -1})).Decode(&v)
	if errors.Is(err, mongo.ErrNoDocuments) {
		if number > 0 {
			return nil, ErrSpecVersionNotFound
		}
		return nil, ErrSpecNotFound
	}
	if err != nil {
		return nil, err
	}
	return &v, nil
}

// ListSpecs is the definition library: one row per definition with its newest
// version and how many units follow it.
func (s *Service) ListSpecs(ctx context.Context, orgID string) ([]SpecView, error) {
	cur, err := s.DB.Collection("bu_specs").Find(ctx, bson.M{"org_id": orgID},
		options.Find().SetSort(bson.M{"updated_at": -1}))
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	var out []SpecView
	for cur.Next(ctx) {
		var sp store.Spec
		if err := cur.Decode(&sp); err == nil {
			out = append(out, SpecView{
				ID: sp.ID, Name: sp.Name, Latest: sp.Latest, UpdatedAt: sp.UpdatedAt,
			})
		}
	}
	if len(out) == 0 {
		return out, nil
	}
	ids := make([]string, 0, len(out))
	for i := range out {
		ids = append(ids, out[i].ID)
	}
	versions, err := s.versionsForSpecs(ctx, orgID, ids)
	if err != nil {
		return nil, err
	}
	units, err := s.unitsForSpecs(ctx, orgID, ids)
	if err != nil {
		return nil, err
	}
	for i := range out {
		if vs, ok := versions[out[i].ID]; ok && len(vs) > 0 {
			out[i].Versions = len(vs)
			latest := briefVersion(vs[0])
			out[i].LatestVersion = &latest
			out[i].Version = vs[0].Version
		}
		if us, ok := units[out[i].ID]; ok {
			out[i].Units = us
			out[i].UnitCount = len(us)
		}
	}
	return out, nil
}

// GetSpec returns one definition with its versions and the units it serves.
func (s *Service) GetSpec(ctx context.Context, orgID, specID string) (*SpecView, error) {
	var sp store.Spec
	err := s.DB.Collection("bu_specs").FindOne(ctx, bson.M{"org_id": orgID, "id": specID}).Decode(&sp)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrSpecNotFound
	}
	if err != nil {
		return nil, err
	}
	versions, err := s.specVersions(ctx, orgID, specID)
	if err != nil {
		return nil, err
	}
	units, err := s.unitsForSpecs(ctx, orgID, []string{specID})
	if err != nil {
		return nil, err
	}
	out := &SpecView{
		ID: sp.ID, Name: sp.Name, Latest: sp.Latest, UpdatedAt: sp.UpdatedAt,
		Versions: len(versions), Units: units[specID],
	}
	out.UnitCount = len(out.Units)
	if len(versions) > 0 {
		latest := briefVersion(versions[0])
		out.LatestVersion = &latest
		out.Version = versions[0].Version
	}
	return out, nil
}

// versionsForSpecs loads every version of every requested definition in one
// $in query, newest first per definition.
func (s *Service) versionsForSpecs(ctx context.Context, orgID string, ids []string) (map[string][]store.SpecVersion, error) {
	out := map[string][]store.SpecVersion{}
	cur, err := s.DB.Collection("bu_spec_versions").Find(ctx,
		bson.M{"org_id": orgID, "spec_id": bson.M{"$in": ids}},
		options.Find().SetSort(bson.D{{Key: "spec_id", Value: 1}, {Key: "number", Value: -1}}))
	if err != nil {
		return out, err
	}
	defer cur.Close(ctx)
	for cur.Next(ctx) {
		var v store.SpecVersion
		if err := cur.Decode(&v); err != nil {
			continue
		}
		out[v.SpecID] = append(out[v.SpecID], v)
	}
	return out, cur.Err()
}

// unitsForSpecs groups the live units by the definition they follow.
func (s *Service) unitsForSpecs(ctx context.Context, orgID string, ids []string) (map[string][]UnitBrief, error) {
	out := map[string][]UnitBrief{}
	cur, err := s.DB.Collection("bu_business_units").Find(ctx,
		bson.M{"org_id": orgID, "spec_id": bson.M{"$in": ids}, "deleted_at": bson.M{"$exists": false}},
		options.Find().SetSort(bson.M{"updated_at": -1}))
	if err != nil {
		return out, err
	}
	defer cur.Close(ctx)
	for cur.Next(ctx) {
		var bu store.BusinessUnit
		if err := cur.Decode(&bu); err != nil {
			continue
		}
		out[bu.SpecID] = append(out[bu.SpecID], UnitBrief{
			ID: bu.ID, Name: bu.Name, State: bu.State, SpecNumber: bu.SpecNumber,
		})
	}
	return out, cur.Err()
}

// specForUnit is the definition a unit should be activated with: the
// unpublished draft when one exists (the editor's working copy), otherwise the
// newest version it already owns.
func (s *Service) specForUnit(ctx context.Context, orgID, unitID string) (json.RawMessage, string, error) {
	var draft struct {
		Spec     json.RawMessage `bson:"spec"`
		ReportID string          `bson:"report_id"`
	}
	err := s.DB.Collection("bu_import_drafts").FindOne(ctx,
		bson.M{"org_id": orgID, "bu_id": unitID}).Decode(&draft)
	if err == nil && len(draft.Spec) > 0 {
		return draft.Spec, draft.ReportID, nil
	}
	if err != nil && !errors.Is(err, mongo.ErrNoDocuments) {
		return nil, "", err
	}
	var v Version
	verr := s.DB.Collection("bu_versions").FindOne(ctx,
		bson.M{"org_id": orgID, "bu_id": unitID},
		options.FindOne().SetSort(bson.M{"number": -1})).Decode(&v)
	if errors.Is(verr, mongo.ErrNoDocuments) {
		return nil, "", ErrNotFound
	}
	if verr != nil {
		return nil, "", verr
	}
	return v.Spec, v.ReportID, nil
}
