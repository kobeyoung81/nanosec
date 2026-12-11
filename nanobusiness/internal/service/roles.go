package service

import (
	"context"
	"encoding/json"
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

// roleRows is the three operations a rename needs on bu_role_bindings. The Mongo
// implementation is the default; a unit test injects a map so the migration order
// (copy → alias → delete) is provable without a database.
type roleRows interface {
	List(ctx context.Context, orgID, buID string) ([]Binding, error)
	Upsert(ctx context.Context, orgID, buID string, b Binding) error
	DeleteRole(ctx context.Context, orgID, buID, role string) (int64, error)
}

// roleRowsOf returns the injected table or the database one.
func (s *Service) roleRowsOf() roleRows {
	if s.rows != nil {
		return s.rows
	}
	return mongoRoleRows{db: s.DB, now: s.Now}
}

type mongoRoleRows struct {
	db  *mongo.Database
	now func() time.Time
}

// List reads the unit's bindings sorted by role id.
func (m mongoRoleRows) List(ctx context.Context, orgID, buID string) ([]Binding, error) {
	cur, err := m.db.Collection("bu_role_bindings").Find(ctx,
		bson.M{"org_id": orgID, "bu_id": buID}, options.Find().SetSort(bson.M{"role_id": 1}))
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	out := []Binding{}
	for cur.Next(ctx) {
		var row Binding
		if err := cur.Decode(&row); err == nil && row.Role != "" {
			out = append(out, row)
		}
	}
	return out, cur.Err()
}

// Upsert writes one binding row directly. It deliberately skips SetBindings: that
// path validates the role's kind against the editable definition, and a rename
// has to copy a row to the id the draft just introduced — using the thing being
// migrated to validate the migration would refuse it.
func (m mongoRoleRows) Upsert(ctx context.Context, orgID, buID string, b Binding) error {
	_, err := m.db.Collection("bu_role_bindings").UpdateOne(ctx,
		bson.M{"org_id": orgID, "bu_id": buID, "role_id": b.Role, "principal": b.Principal},
		bson.M{"$set": bson.M{"org_id": orgID, "bu_id": buID, "role_id": b.Role,
			"principal": b.Principal, "updated_at": m.now()}},
		options.UpdateOne().SetUpsert(true))
	return err
}

// DeleteRole removes every row of one role id.
func (m mongoRoleRows) DeleteRole(ctx context.Context, orgID, buID, role string) (int64, error) {
	res, err := m.db.Collection("bu_role_bindings").DeleteMany(ctx,
		bson.M{"org_id": orgID, "bu_id": buID, "role_id": role})
	if err != nil {
		return 0, err
	}
	return res.DeletedCount, nil
}

// roleAliases is the old → new table, keyed by old id.
func (s *Service) roleAliases(ctx context.Context, orgID, buID string) (map[string]store.RoleAlias, error) {
	if s.seams != nil && s.seams.Aliases != nil {
		return s.seams.Aliases(ctx, orgID, buID)
	}
	out := map[string]store.RoleAlias{}
	if s.DB == nil {
		return out, nil
	}
	cur, err := s.DB.Collection("bu_role_aliases").Find(ctx, bson.M{"org_id": orgID, "bu_id": buID})
	if err != nil {
		return out, err
	}
	defer cur.Close(ctx)
	for cur.Next(ctx) {
		var a store.RoleAlias
		if err := cur.Decode(&a); err == nil && a.OldID != "" {
			out[a.OldID] = a
		}
	}
	return out, cur.Err()
}

// putRoleAlias writes one alias row; the write itself is idempotent.
func (s *Service) putRoleAlias(ctx context.Context, a store.RoleAlias) error {
	if s.DB == nil {
		return nil
	}
	_, err := s.DB.Collection("bu_role_aliases").UpdateOne(ctx,
		bson.M{"org_id": a.OrgID, "bu_id": a.BUID, "old_id": a.OldID},
		bson.M{"$set": a}, options.UpdateOne().SetUpsert(true))
	return err
}

// resolveRole maps a role id as an instance wrote it (its pinned version's grant)
// to the id the unit uses now, plus the kind that id has. The alias table answers
// both, which is why an old instance keeps working after a rename without a
// per-instance version snapshot.
func (s *Service) resolveRole(ctx context.Context, orgID, buID, role string) (canonical, kind string) {
	canonical, kind = role, ""
	aliases, err := s.roleAliases(ctx, orgID, buID)
	if err != nil || len(aliases) == 0 {
		return canonical, s.roleKindOf(ctx, orgID, buID, canonical)
	}
	seen := map[string]bool{}
	for i := 0; i < 8; i++ {
		a, ok := aliases[canonical]
		if !ok || seen[canonical] {
			break
		}
		seen[canonical] = true
		if kind == "" {
			kind = a.Kind // the kind at rename time: the answer a pinned version needs
		}
		canonical = a.NewID
	}
	if kind == "" {
		kind = s.roleKindOf(ctx, orgID, buID, canonical)
	}
	return canonical, kind
}

// roleKindOf is the current version's answer, through the existing seam.
func (s *Service) roleKindOf(ctx context.Context, orgID, buID, role string) string {
	kinds, err := s.roleKinds(ctx, orgID, buID)
	if err != nil {
		return ""
	}
	return kinds[role]
}

// roleKindsForEdit reads the role table the *edit* is judged against: the draft
// when one exists, otherwise the current version. Without it, binding a role the
// draft just added is refused (the role is not in the current version yet), while
// Activate refuses to run without that binding — a chicken and egg.
func (s *Service) roleKindsForEdit(ctx context.Context, orgID, buID string) (map[string]string, error) {
	raw, _, err := s.specForUnit(ctx, orgID, buID)
	if err != nil {
		return map[string]string{}, err
	}
	doc, err := spec.Decode(raw)
	if err != nil {
		return map[string]string{}, err
	}
	out := make(map[string]string, len(doc.BusinessUnit.Roles))
	for _, r := range doc.BusinessUnit.Roles {
		out[r.ID] = r.Kind
	}
	return out, nil
}

// liveGrants lists the roles referenced by instances that can still dispatch:
// those grants come from the *pinned* version and must survive a draft edit.
// Roles are resolved, so a renamed role is protected under its new id too.
func (s *Service) liveGrants(ctx context.Context, orgID, buID string) ([]string, error) {
	if s.DB == nil {
		return nil, nil
	}
	cur, err := s.DB.Collection("bu_workflows").Find(ctx, bson.M{
		"org_id": orgID, "bu_id": buID,
		"state": bson.M{"$in": []string{"running", "blocked"}},
	})
	if err != nil {
		return nil, err
	}
	var versionIDs []string
	for cur.Next(ctx) {
		var row struct {
			VersionID string `bson:"version_id"`
		}
		if err := cur.Decode(&row); err == nil && row.VersionID != "" {
			versionIDs = append(versionIDs, row.VersionID)
		}
	}
	if err := cur.Err(); err != nil {
		return nil, err
	}
	if len(versionIDs) == 0 {
		return nil, nil
	}
	vcur, err := s.DB.Collection("bu_workflow_versions").Find(ctx,
		bson.M{"_id": bson.M{"$in": versionIDs}})
	if err != nil {
		return nil, err
	}
	defer vcur.Close(ctx)
	seen := map[string]bool{}
	for vcur.Next(ctx) {
		var row struct {
			Spec json.RawMessage `bson:"spec"`
		}
		if err := vcur.Decode(&row); err != nil {
			continue
		}
		var wf spec.Workflow
		if err := json.Unmarshal(row.Spec, &wf); err != nil {
			continue
		}
		for _, t := range wf.Tasks {
			role := strings.TrimPrefix(t.Grant, "role:")
			if role == "" {
				continue
			}
			canonical, _ := s.resolveRole(ctx, orgID, buID, role)
			seen[canonical] = true
		}
	}
	out := make([]string, 0, len(seen))
	for r := range seen {
		out = append(out, r)
	}
	sort.Strings(out)
	return out, nil
}

// guardAliasTarget refuses a *rename target* that is an old id: an alias row for
// it would make the chain ambiguous (dev→engineer→dev). The stricter rule is
// deliberate; there is no cleanup entry this round.
func (s *Service) guardAliasTarget(ctx context.Context, orgID, buID, to string) error {
	aliases, err := s.roleAliases(ctx, orgID, buID)
	if err != nil {
		return nil // an unreadable alias table must not block the rename
	}
	if _, ok := aliases[to]; ok {
		return fmt.Errorf("%w: role id %q 曾被改名占用，请换一个 id", ErrBadBody, to)
	}
	return nil
}

// guardAliasReuse refuses a draft that re-declares an old id. The rule is
// deliberately strict: an alias is a one-way edge, so the chain can never loop.
func (s *Service) guardAliasReuse(ctx context.Context, orgID, buID string, raw json.RawMessage) error {
	doc, err := spec.Decode(raw)
	if err != nil {
		return nil // the validation that follows owns a broken document
	}
	aliases, aerr := s.roleAliases(ctx, orgID, buID)
	if aerr != nil || len(aliases) == 0 {
		return nil
	}
	for _, r := range doc.BusinessUnit.Roles {
		a, ok := aliases[r.ID]
		if !ok {
			continue
		}
		where := ""
		if live, err := s.liveGrants(ctx, orgID, buID); err == nil {
			for _, g := range live {
				if g == r.ID {
					where = "；运行中的实例仍在用它"
					break
				}
			}
		}
		return fmt.Errorf("%w: 角色 id %s 已被改名为 %s，不能重新声明%s", ErrBadBody, r.ID, a.NewID, where)
	}
	return nil
}

// RenameRole renames a role id in the draft and moves its bindings. The rename is
// the only entry that migrates anything: "delete one role and add another" is a
// different edit and must not touch bindings.
func (s *Service) RenameRole(ctx context.Context, orgID, buID, from, to, expectedChecksum string) (*Draft, error) {
	from, to = strings.TrimSpace(from), strings.TrimSpace(to)
	if from == "" || to == "" {
		return nil, fmt.Errorf("%w: role and to are required", ErrBadBody)
	}
	if from == to {
		return s.BusinessDraft(ctx, orgID, buID) // idempotent
	}
	if err := s.guardAliasTarget(ctx, orgID, buID, to); err != nil {
		return nil, err
	}
	return s.renameRole(from, to,
		func(ops []spec.PatchOp, keep []string) (*Draft, error) {
			return s.patchDraft(ctx, orgID, buID, ops, expectedChecksum, keep)
		},
		func() error { return s.migrateRoleBindings(ctx, orgID, buID, from, to) })
}

// renameRole is the two halves a rename is made of, in the only order that keeps
// the data: rewrite the definition while telling the prune to keep the old id
// (its rows are what the migration copies), then copy → alias → delete. It takes
// the two steps as functions so the composition is provable without a database.
func (s *Service) renameRole(from, to string,
	rewrite func([]spec.PatchOp, []string) (*Draft, error),
	migrate func() error) (*Draft, error) {
	d, err := rewrite([]spec.PatchOp{{Kind: "role.rename", RoleID: from, To: to}}, []string{from})
	if err != nil {
		return nil, err
	}
	if err := migrate(); err != nil {
		return d, err // the draft changed: return it so the caller sees the half-done state
	}
	return d, nil
}

// migrateRoleBindings is ordered so a crash at any point leaves a working unit:
// copy first (both ids resolve), then the alias (old id now points at the new
// row), then delete. The reverse order has a window where a pinned instance has
// no binding at all: maybeDispatch returns silently and the task sits in ready.
func (s *Service) migrateRoleBindings(ctx context.Context, orgID, buID, from, to string) error {
	kind := s.roleKindOf(ctx, orgID, buID, from)
	rows := s.roleRowsOf()
	list, err := rows.List(ctx, orgID, buID)
	if err != nil {
		return err
	}
	for _, r := range list {
		if r.Role != from {
			continue
		}
		if err := rows.Upsert(ctx, orgID, buID, Binding{Role: to, Principal: r.Principal}); err != nil {
			return err
		}
	}
	if err := s.putRoleAlias(ctx, store.RoleAlias{
		OrgID: orgID, BUID: buID, OldID: from, NewID: to, Kind: kind, At: s.Now(),
	}); err != nil {
		return err
	}
	_, err = rows.DeleteRole(ctx, orgID, buID, from)
	return err
}
