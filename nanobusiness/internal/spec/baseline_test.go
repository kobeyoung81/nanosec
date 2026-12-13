package spec

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"testing"
)

// updateGolden rewrites the pinned files instead of comparing them.
var updateGolden = flag.Bool("update", false, "rewrite testdata/regression golden files")

// row is the part of a check the baseline pins: identity, level and outcome.
// Hints and ids are prose and ids of the moment; a regression gate cares whether
// the same checks still pass.
type row struct {
	ID    string `json:"id"`
	Level Level  `json:"level"`
	OK    bool   `json:"ok"`
}

func rowsOf(rep *Report) []row {
	out := make([]row, 0, len(rep.Checks))
	for _, c := range rep.Checks {
		out = append(out, row{ID: c.ID, Level: c.Level, OK: c.OK})
	}
	return out
}

// AC-20: the sixteen rows the card already had keep their identity, order and
// level; B-4 is the new seventeenth row. A reordering or a level change is a
// behaviour change and has to be seen here.
func TestBaseline_CheckRowsDoNotRegress(t *testing.T) {
	doc, err := readFixture()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	rep, err := Validate(raw)
	if err != nil {
		t.Fatal(err)
	}
	got := rowsOf(rep)
	path := filepath.Join("testdata", "regression", "checks.json")
	if *updateGolden {
		b, _ := json.MarshalIndent(got, "", "  ")
		if err := os.WriteFile(path, append(b, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	rawBase, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("baseline missing (run with -update once): %v", err)
	}
	var want []row
	if err := json.Unmarshal(rawBase, &want); err != nil {
		t.Fatal(err)
	}
	if len(got) != len(want) {
		t.Fatalf("check count moved: %d -> %d", len(want), len(got))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("check %d moved: %+v -> %+v", i, want[i], got[i])
		}
	}
	// B-4 sits where the card puts it: immediately after B-3 and before W-1.
	// The position is looked up rather than hard-coded, so removing a check
	// elsewhere does not pretend the order changed.
	at := map[string]int{}
	for i, r := range got {
		at[r.ID] = i
	}
	if at["B-4"] != at["B-3"]+1 || at["B-4"] != at["W-1"]-1 {
		t.Fatalf("B-4 is not in the card's position: %v", []string{got[at["B-3"]].ID, got[at["B-4"]].ID, got[at["W-1"]].ID})
	}
}
