package templates

import (
	"encoding/json"
	"testing"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
)

// TestCatalog is the gate the empty state relies on: every offered template must
// pass the seventeen checks with zero blocking problems, or one-click install
// would create a unit nobody can enable.
func TestCatalog(t *testing.T) {
	rows, err := Catalog()
	if err != nil {
		t.Fatalf("catalog: %v", err)
	}
	if len(rows) != 4 {
		t.Fatalf("want 4 templates, got %d", len(rows))
	}
	seen := map[string]bool{}
	for _, row := range rows {
		if seen[row.ID] {
			t.Fatalf("duplicate template id %q", row.ID)
		}
		seen[row.ID] = true

		_, raw, err := Get(row.ID)
		if err != nil {
			t.Fatalf("%s: %v", row.ID, err)
		}
		rep, err := spec.Validate(raw)
		if err != nil {
			t.Fatalf("%s: validate: %v", row.ID, err)
		}
		if rep.Summary.Block != 0 {
			t.Fatalf("%s: %d blocking checks: %v", row.ID, rep.Summary.Block, rep.Failed())
		}
		if rep.Summary.Pass != len(rep.Checks) {
			t.Fatalf("%s: %d/%d pass (want a clean report): %v", row.ID, rep.Summary.Pass, len(rep.Checks), rep.Failed())
		}

		var doc struct {
			BusinessUnit struct {
				ID    string `json:"id"`
				Roles []struct {
					Kind string `json:"kind"`
				} `json:"roles"`
				Workflows []struct {
					Tasks       []struct{ ID string } `json:"tasks"`
					Transitions []struct{ ID string } `json:"transitions"`
				} `json:"workflows"`
			} `json:"business_unit"`
		}
		if err := json.Unmarshal(raw, &doc); err != nil {
			t.Fatalf("%s: decode: %v", row.ID, err)
		}
		if doc.BusinessUnit.ID != row.ID {
			t.Fatalf("%s: document id %q", row.ID, doc.BusinessUnit.ID)
		}
		if len(doc.BusinessUnit.Workflows) != 1 {
			t.Fatalf("%s: want one workflow, got %d", row.ID, len(doc.BusinessUnit.Workflows))
		}
		if got := len(doc.BusinessUnit.Workflows[0].Tasks); got != row.Steps {
			t.Fatalf("%s: catalog says %d steps, document has %d tasks", row.ID, row.Steps, got)
		}
		// The participants array is what the picker prints; it must line up with
		// the roles' kinds so the card cannot claim something the flow is not.
		if len(row.Participants) != row.Steps {
			t.Fatalf("%s: %d participants for %d steps", row.ID, len(row.Participants), row.Steps)
		}
		kinds := map[string]bool{}
		for _, r := range doc.BusinessUnit.Roles {
			kinds[r.Kind] = true
		}
		for _, p := range row.Participants {
			if p != "human" && p != "agent" {
				t.Fatalf("%s: unknown participant %q", row.ID, p)
			}
			if !kinds[p] {
				t.Fatalf("%s: participant %q has no role of that kind", row.ID, p)
			}
		}
	}
}

func TestGetUnknown(t *testing.T) {
	if _, _, err := Get("nope"); err == nil {
		t.Fatalf("want an error for an unknown template")
	}
}
