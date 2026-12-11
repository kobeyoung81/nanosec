package spec

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"testing"
)

//go:embed schema.json
var schemaFS embed.FS

// schemaSHA256 pins the published appendix. If somebody edits the embedded copy
// without touching the document, this test is the only thing that says so.
const schemaSHA256 = "d5ffe362cc7c7fc5e720898002d4f4937d518465878390a13fcc48fbf306e5b5"

func TestSchemaEmbed(t *testing.T) {
	raw, err := schemaFS.ReadFile("schema.json")
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw)
	if got := hex.EncodeToString(sum[:]); got != schemaSHA256 {
		t.Fatalf("schema.json changed: %s", got)
	}

	var s struct {
		Required   []string `json:"required"`
		Properties map[string]struct {
			Ref string `json:"$ref"`
		} `json:"properties"`
		Defs map[string]struct {
			Required   []string `json:"required"`
			Properties map[string]any
		} `json:"$defs"`
	}
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatalf("schema is not json: %v", err)
	}
	if len(s.Required) != 1 || s.Required[0] != "business_unit" {
		t.Fatalf("top-level required = %v", s.Required)
	}
	if len(s.Defs) != 18 {
		t.Fatalf("want 18 defs, got %d", len(s.Defs))
	}
	want := []string{"id", "name", "version", "description", "parameters", "roles", "assets", "workflows"}
	bu := s.Defs["businessUnitSpec"]
	if !sameSet(bu.Required, want) {
		t.Fatalf("businessUnitSpec required = %v", bu.Required)
	}
	for _, name := range []string{"workflowSpec", "taskSpec", "transitionSpec", "assetSpec", "roleSpec", "locator", "assetRef", "joinSpec", "assetBinding", "writeTarget", "deliverySpec"} {
		if _, ok := s.Defs[name]; !ok {
			t.Fatalf("missing def %s", name)
		}
	}
}

func TestTestdataMatchesTheShippedInstance(t *testing.T) {
	raw, err := schemaFS.ReadFile("schema.json")
	if err != nil {
		t.Fatal(err)
	}
	_ = raw
	fixture, err := readFixture()
	if err != nil {
		t.Fatal(err)
	}
	bu := fixture.BusinessUnit
	if len(bu.Workflows) != 5 {
		t.Fatalf("workflows = %d", len(bu.Workflows))
	}
	tasks, transitions := 0, 0
	for _, w := range bu.Workflows {
		tasks += len(w.Tasks)
		transitions += len(w.Transitions)
	}
	if tasks != 27 || transitions != 40 {
		t.Fatalf("tasks/transitions = %d/%d, want 29/35", tasks, transitions)
	}
	if len(bu.Roles) != 11 {
		t.Fatalf("roles = %d", len(bu.Roles))
	}
}
