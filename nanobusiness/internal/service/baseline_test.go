package service

import (
	"flag"
	"os"
	"path/filepath"
	"testing"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
)

var updateBriefGolden = flag.Bool("update", false, "rewrite testdata/regression/brief.txt")

// AC-17: a unit that declares no manual and no delivery gets the brief the
// engine wrote before those fields existed, byte for byte. The golden file is
// regenerated with -update; a diff here is a deliberate change to every brief.
func TestBaseline_BriefIsUnchangedByDefault(t *testing.T) {
	wf := &store.Workflow{ID: "wf_1", BUID: "bu", WorkflowID: "flow",
		AssetBindings: map[string]spec.AssetBinding{
			"req": {Asset: "req", Read: &spec.Locator{Type: "inline", Text: "x", MediaType: "text/plain"}},
		}}
	def := &spec.Task{
		ID: "T1", Title: "做事", Grant: "role:dev", Prompt: "只写关键决策",
		Intent: spec.Intent{Text: "做完"},
		Reads:  []spec.AssetRef{{Asset: "req"}},
		Writes: []spec.AssetRef{{Asset: "out"}},
	}
	got := renderTaskBrief(wf, &store.Task{ID: "wf_1:T1"}, def, spec.Workflow{},
		map[string]string{"req": "三条要点"}, "")

	path := filepath.Join("testdata", "regression", "brief.txt")
	if *updateBriefGolden {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("baseline missing (run with -update once): %v", err)
	}
	if string(want) != got {
		t.Fatalf("the default brief moved:\n--- want\n%s\n--- got\n%s", want, got)
	}
}
