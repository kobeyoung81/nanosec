package spec

import (
	"encoding/json"
	"testing"
)

// A definition no longer carries an intent or a delivery block: the form says
// what to do and what to hand in, and the reviewers judge the content.
func TestValidate_DefinitionWithoutIntentOrDelivery(t *testing.T) {
	doc := map[string]any{
		"business_unit": map[string]any{
			"id": "u", "name": "u", "version": "1.0.0", "description": "u",
			"parameters": []any{},
			"roles":      []any{map[string]any{"id": "dev", "name": "dev", "kind": "agent", "description": "d", "manual": "写完了交"}},
			"assets": []any{
				map[string]any{"id": "out", "name": "out", "description": "o", "scope": "workflow"},
				map[string]any{"id": "notes", "name": "notes", "description": "n", "scope": "workflow"},
			},
			"workflows": []any{map[string]any{
				"id": "w", "name": "w", "description": "w",
				"tasks": []any{
					map[string]any{
						"id": "T1", "grant": "role:dev",
						"writes": []any{
							map[string]any{"asset": "out", "required": true},
							map[string]any{"asset": "notes", "required": false},
						},
					},
					map[string]any{"id": "T2", "grant": "role:dev", "preset": "review"},
				},
				"transitions": []any{
					map[string]any{"id": "start", "on": map[string]any{"type": "workflow.started"}, "activate": "T1"},
					map[string]any{"id": "next", "on": map[string]any{"type": "task.completed", "node": "T1", "outcome": "done"}, "activate": "T2"},
					map[string]any{"id": "end", "on": map[string]any{"type": "task.completed", "node": "T2", "outcome": "approved"}, "activate": "$end"},
				},
			}},
		},
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	rep, err := Validate(raw)
	if err != nil {
		t.Fatalf("validate: %v", err)
	}
	for _, c := range rep.Checks {
		if !c.OK && c.Level == Block {
			t.Fatalf("%s blocked a definition with no intent: %v", c.ID, c.IDs)
		}
	}
}

// writes may say which outputs are optional; before this change the check
// refused the flag outright.
func TestChecks_WritesMayMarkOptional(t *testing.T) {
	doc := baseDoc()
	T1 := &doc.BusinessUnit.Workflows[0].Tasks[0]
	T1.Writes = []AssetRef{{Asset: T1.Writes[0].Asset, Required: boolPtr(false)}}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	rep, err := Validate(raw)
	if err != nil {
		t.Fatalf("validate: %v", err)
	}
	for _, c := range rep.Checks {
		for _, id := range c.IDs {
			if id == T1.ID && !c.OK {
				t.Fatalf("%s refused an optional write: %v", c.ID, c.IDs)
			}
		}
	}
}

func boolPtr(v bool) *bool { return &v }
