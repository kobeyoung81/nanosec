package service

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
)

// memRoleRows is the in-memory table a rename migrates. failOnUpsert makes the
// migration stop halfway, which is the case the order has to survive.
type memRoleRows struct {
	rows         map[string]Binding // "role|principal"
	failOnUpsert int
	upserts      int
}

func newMemRoleRows(in ...Binding) *memRoleRows {
	m := &memRoleRows{rows: map[string]Binding{}}
	for _, b := range in {
		m.rows[b.Role+"|"+b.Principal] = b
	}
	return m
}

func (m *memRoleRows) List(context.Context, string, string) ([]Binding, error) {
	out := make([]Binding, 0, len(m.rows))
	for _, b := range m.rows {
		out = append(out, b)
	}
	return out, nil
}

func (m *memRoleRows) Upsert(_ context.Context, _, _ string, b Binding) error {
	m.upserts++
	if m.failOnUpsert > 0 && m.upserts == m.failOnUpsert {
		return errors.New("boom")
	}
	m.rows[b.Role+"|"+b.Principal] = b
	return nil
}

func (m *memRoleRows) DeleteRole(_ context.Context, _, _, role string) (int64, error) {
	var n int64
	for k, b := range m.rows {
		if b.Role == role {
			delete(m.rows, k)
			n++
		}
	}
	return n, nil
}

func (m *memRoleRows) count(role string) int {
	n := 0
	for _, b := range m.rows {
		if b.Role == role {
			n++
		}
	}
	return n
}

// resolveRole walks the chain and answers the kind at the rename that made it.
func TestResolveRole_ChainKindAndCycle(t *testing.T) {
	svc := &Service{Now: func() time.Time { return time.Now() }}
	svc.seams = &seams{
		Roles: func(context.Context, string, string) (map[string]string, error) {
			return map[string]string{"sr": "agent", "dev": "human"}, nil
		},
		Aliases: func(context.Context, string, string) (map[string]store.RoleAlias, error) {
			return map[string]store.RoleAlias{
				"dev":      {OldID: "dev", NewID: "engineer", Kind: "human"},
				"engineer": {OldID: "engineer", NewID: "sr", Kind: "human"},
				"loop":     {OldID: "loop", NewID: "loop", Kind: "agent"},
			}, nil
		},
	}
	canonical, kind := svc.resolveRole(context.Background(), "u:1", "bu", "dev")
	if canonical != "sr" || kind != "human" {
		t.Fatalf("resolve = %s/%s, want sr/human (the kind at rename time)", canonical, kind)
	}
	// A self-loop must terminate and keep the id.
	canonical, kind = svc.resolveRole(context.Background(), "u:1", "bu", "loop")
	if canonical != "loop" || kind != "agent" {
		t.Fatalf("loop resolve = %s/%s", canonical, kind)
	}
	// An unknown id keeps its own name and reads the current version's kind.
	canonical, _ = svc.resolveRole(context.Background(), "u:1", "bu", "sr")
	if canonical != "sr" {
		t.Fatalf("unknown resolve = %s", canonical)
	}
}

// migrateRoleBindings copies first, then writes the alias, then deletes: a
// failure at any point leaves a usable unit.
func TestMigrateRoleBindings_OrderAndHalfFailure(t *testing.T) {
	svc := &Service{Now: func() time.Time { return time.Now() }}
	svc.seams = &seams{
		Roles: func(context.Context, string, string) (map[string]string, error) {
			return map[string]string{"dev": "agent"}, nil
		},
	}
	rows := newMemRoleRows(
		Binding{Role: "dev", Principal: "agent:a"},
		Binding{Role: "dev", Principal: "agent:b"},
		Binding{Role: "other", Principal: "agent:c"},
	)
	svc.rows = rows
	if err := svc.migrateRoleBindings(context.Background(), "u:1", "bu", "dev", "engineer"); err != nil {
		t.Fatal(err)
	}
	if rows.count("engineer") != 2 || rows.count("dev") != 0 || rows.count("other") != 1 {
		t.Fatalf("rows after migrate: %d/%d/%d", rows.count("engineer"), rows.count("dev"), rows.count("other"))
	}

	// Halfway failure: the second upsert dies. The old rows must still be there.
	rows = newMemRoleRows(
		Binding{Role: "dev", Principal: "agent:a"},
		Binding{Role: "dev", Principal: "agent:b"},
	)
	rows.failOnUpsert = 2
	svc.rows = rows
	if err := svc.migrateRoleBindings(context.Background(), "u:1", "bu", "dev", "engineer"); err == nil {
		t.Fatal("a failing upsert was ignored")
	}
	if rows.count("dev") != 2 {
		t.Fatalf("old rows were deleted before the copy finished: %d", rows.count("dev"))
	}
	// Retrying converges without duplicates.
	rows.failOnUpsert = 0
	if err := svc.migrateRoleBindings(context.Background(), "u:1", "bu", "dev", "engineer"); err != nil {
		t.Fatal(err)
	}
	if rows.count("engineer") != 2 || rows.count("dev") != 0 {
		t.Fatalf("retry did not converge: %d/%d", rows.count("engineer"), rows.count("dev"))
	}
}

// An old id is never a rename target, and a draft may not re-declare one.
func TestRoleGuards_RefuseOldIDs(t *testing.T) {
	svc := &Service{Now: func() time.Time { return time.Now() }}
	svc.seams = &seams{
		Aliases: func(context.Context, string, string) (map[string]store.RoleAlias, error) {
			return map[string]store.RoleAlias{
				"dev": {OldID: "dev", NewID: "engineer", Kind: "agent"},
			}, nil
		},
	}
	if err := svc.guardAliasTarget(context.Background(), "u:1", "bu", "dev"); err == nil {
		t.Fatal("an old id was accepted as a rename target")
	}
	if err := svc.guardAliasTarget(context.Background(), "u:1", "bu", "qa"); err != nil {
		t.Fatalf("a fresh id was refused: %v", err)
	}

	doc := map[string]any{"business_unit": map[string]any{
		"roles": []any{map[string]any{"id": "dev", "name": "d", "kind": "agent", "description": "d", "manual": "m"}},
	}}
	raw, _ := json.Marshal(doc)
	if err := svc.guardAliasReuse(context.Background(), "u:1", "bu", raw); err == nil {
		t.Fatal("a draft re-declared an old id")
	}
	doc = map[string]any{"business_unit": map[string]any{
		"roles": []any{map[string]any{"id": "engineer", "name": "e", "kind": "agent", "description": "e", "manual": "m"}},
	}}
	raw, _ = json.Marshal(doc)
	if err := svc.guardAliasReuse(context.Background(), "u:1", "bu", raw); err != nil {
		t.Fatalf("the new id was refused: %v", err)
	}
}

// F1: the rename hands the prune the old id, and the migration runs after the
// rewrite. Dropping the keep list deletes the rows the migration is about to
// copy, so the unit loses its bindings while the call still answers 200.
func TestRenameRole_KeepsTheOldIDAndMigratesAfterTheRewrite(t *testing.T) {
	svc := &Service{Now: func() time.Time { return time.Now() }}
	var order []string
	var gotOps []spec.PatchOp
	d, err := svc.renameRole("dev", "engineer",
		func(ops []spec.PatchOp) (*Draft, error) {
			order = append(order, "rewrite")
			gotOps = ops
			return &Draft{DraftID: "d"}, nil
		},
		func() error {
			order = append(order, "migrate")
			return nil
		})
	if err != nil || d == nil {
		t.Fatalf("rename = %v, %v", d, err)
	}
	if len(gotOps) != 1 || gotOps[0].Kind != "role.rename" || gotOps[0].RoleID != "dev" || gotOps[0].To != "engineer" {
		t.Fatalf("ops = %+v", gotOps)
	}
	// The prune's keep list is derived from the op, so the rewrite cannot drop it.
	if keep := keepFromOps(gotOps); len(keep) != 1 || keep[0] != "dev" {
		t.Fatalf("the rename op does not protect the old id from the prune: %v", keep)
	}
	if len(order) != 2 || order[0] != "rewrite" || order[1] != "migrate" {
		t.Fatalf("order = %v", order)
	}

	// A failed rewrite must not migrate anything: nothing was copied yet.
	order = nil
	if _, err := svc.renameRole("dev", "engineer",
		func([]spec.PatchOp) (*Draft, error) {
			order = append(order, "rewrite")
			return nil, errors.New("boom")
		},
		func() error { order = append(order, "migrate"); return nil }); err == nil {
		t.Fatal("a failed rewrite was reported as success")
	}
	if len(order) != 1 || order[0] != "rewrite" {
		t.Fatalf("migration ran after a failed rewrite: %v", order)
	}
}
