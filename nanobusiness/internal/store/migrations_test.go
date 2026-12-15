package store

import (
	"encoding/json"
	"path/filepath"
	"testing"
)

type index struct {
	Name    string  `json:"name"`
	Keys    [][]any `json:"keys"`
	Unique  bool    `json:"unique"`
	Expires *int32  `json:"expireAfterSeconds"`
}

type collection struct {
	Indexes []index `json:"indexes"`
}

type manifest struct {
	Collections map[string]collection `json:"collections"`
}

func loadMigrations(t *testing.T) map[string]collection {
	t.Helper()
	files, err := migrationsFS.ReadDir("migrations")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 12 {
		t.Fatalf("want 12 migration files, got %d", len(files))
	}
	all := map[string]collection{}
	for _, f := range files {
		if filepath.Ext(f.Name()) != ".json" {
			continue
		}
		raw, err := migrationsFS.ReadFile("migrations/" + f.Name())
		if err != nil {
			t.Fatal(err)
		}
		var m manifest
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatalf("%s: %v", f.Name(), err)
		}
		for name, coll := range m.Collections {
			// A later file may add indexes to an existing collection, but it may
			// not declare an index that is already there under the same name.
			if existing, ok := all[name]; ok {
				existing.Indexes = append(existing.Indexes, coll.Indexes...)
				all[name] = existing
				continue
			}
			all[name] = coll
		}
	}
	for name, coll := range all {
		seen := map[string]bool{}
		for _, ix := range coll.Indexes {
			if seen[ix.Name] {
				t.Fatalf("%s declares index %q twice", name, ix.Name)
			}
			seen[ix.Name] = true
		}
	}
	return all
}

func TestMigrations_CoverTheCard(t *testing.T) {
	all := loadMigrations(t)
	want := []string{
		"bu_business_units", "bu_versions", "bu_specs", "bu_spec_versions", "bu_role_bindings", "bu_asset_bindings", "bu_import_drafts",
		"bu_workflow_versions", "bu_workflows", "bu_tasks",
		"bu_assets", "bu_asset_revisions", "bu_approvals",
		"bu_events", "bu_check_reports", "bu_subscriptions", "bu_blobs",
		"bu_role_aliases",
		"bu_todos", "bu_todo_members", "bu_todo_batches", "bu_todo_counters",
		"bu_action_records",
	}
	if len(all) != len(want) {
		t.Fatalf("want %d collections, got %d", len(want), len(all))
	}
	for _, name := range want {
		coll, ok := all[name]
		if !ok {
			t.Fatalf("missing collection %s", name)
		}
		// The counter is addressed by its _id ("<org>/<bu>") alone; a second
		// index would only cost writes.
		if name == "bu_todo_counters" {
			continue
		}
		if len(coll.Indexes) == 0 {
			t.Fatalf("%s has no indexes", name)
		}
	}
}

func TestMigrations_KeyIndexes(t *testing.T) {
	all := loadMigrations(t)
	has := func(coll, name string, unique bool) {
		t.Helper()
		for _, ix := range all[coll].Indexes {
			if ix.Name == name {
				if ix.Unique != unique {
					t.Fatalf("%s.%s unique=%v, want %v", coll, name, ix.Unique, unique)
				}
				return
			}
		}
		t.Fatalf("%s.%s missing", coll, name)
	}
	has("bu_business_units", "org_id_id", true)
	has("bu_events", "wf_seq", true)
	has("bu_assets", "wf_asset", true)
	has("bu_asset_revisions", "asset_revision", true)
	has("bu_workflow_versions", "org_bu_wf_number", true)
	has("bu_tasks", "lease_until", false)
	has("bu_tasks", "org_bu_state_updated", false)
	has("bu_tasks", "org_assignee_state", false)
	has("bu_action_records", "org_object_at", false)
	has("bu_action_records", "org_action_at", false)
	has("bu_action_records", "org_at", false)
}

// The sweep reads one index per responsibility. Both are declared here because
// a missing index does not break correctness, it only puts the per-tick full
// collection scan back - and that is exactly the regression this batch removes.
func TestMigrations_SweepIndexes(t *testing.T) {
	all := loadMigrations(t)
	keys := func(coll, name string) [][]any {
		t.Helper()
		for _, ix := range all[coll].Indexes {
			if ix.Name == name {
				if ix.Unique {
					t.Fatalf("%s.%s is unique, a sweep index must not be", coll, name)
				}
				return ix.Keys
			}
		}
		t.Fatalf("%s.%s missing", coll, name)
		return nil
	}
	got := keys("bu_tasks", "sweep_state_updated")
	want := [][]any{{"state", 1.0}, {"updated_at", 1.0}}
	if !sameKeys(got, want) {
		t.Fatalf("bu_tasks.sweep_state_updated keys = %v, want %v", got, want)
	}
	got = keys("bu_workflows", "sweep_state")
	want = [][]any{{"state", 1.0}}
	if !sameKeys(got, want) {
		t.Fatalf("bu_workflows.sweep_state keys = %v, want %v", got, want)
	}
}

func sameKeys(got, want [][]any) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if len(got[i]) != 2 || len(want[i]) != 2 {
			return false
		}
		if got[i][0] != want[i][0] || got[i][1] != want[i][1] {
			return false
		}
	}
	return true
}

func TestMigrations_DraftsExpire(t *testing.T) {
	all := loadMigrations(t)
	for _, ix := range all["bu_import_drafts"].Indexes {
		if ix.Expires != nil {
			if *ix.Expires != 2592000 {
				t.Fatalf("draft ttl = %d, want 30d", *ix.Expires)
			}
			return
		}
	}
	t.Fatal("bu_import_drafts has no TTL index")
}
