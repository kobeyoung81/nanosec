package spec

import (
	"encoding/json"
	"os"
	"testing"
)

// baseDoc is the smallest definition that clears every blocking check: one role
// per workflow, one task each, a start and an end transition. Mutations are made
// against it so a failure names exactly one check.
func baseDoc() Document {
	role := Role{ID: "r", Name: "执行者", Kind: "human", Description: "做事的", DefaultPrompt: "按职责完成"}
	return Document{BusinessUnit: BusinessUnit{
		ID: "tiny", Name: "最小", Version: "1.0.0", Description: "测试用",
		Parameters: []Parameter{},
		Roles:      []Role{role},
		Assets: []Asset{
			{ID: "a", Name: "A", Description: "A", Scope: "unit"},
			{ID: "b", Name: "B", Description: "B", Scope: "unit"},
		},
		Workflows: []Workflow{
			{
				ID: "W1", Name: "一", Description: "一", Intent: Intent{Text: "完成一"},
				Tasks: []Task{{
					ID: "T1", Title: "做事", Preset: "execute", Grant: "role:r",
					Intent: Intent{Text: "做完"}, Writes: []AssetRef{{Asset: "a"}},
				}},
				Transitions: []Transition{
					{ID: "x1", On: EventPattern{Type: "workflow.started"}, Activate: "T1"},
					{ID: "x2", On: EventPattern{Type: "task.completed", Node: "T1", Outcome: "done"}, Activate: End},
				},
			},
			{
				ID: "W2", Name: "二", Description: "二", Intent: Intent{Text: "完成二"},
				Tasks: []Task{{
					ID: "T2", Title: "做事", Preset: "execute", Grant: "role:r",
					Intent: Intent{Text: "做完"}, Writes: []AssetRef{{Asset: "b"}},
				}},
				Transitions: []Transition{
					{ID: "y1", On: EventPattern{Type: "workflow.started"}, Activate: "T2"},
					{ID: "y2", On: EventPattern{Type: "task.completed", Node: "T2", Outcome: "done"}, Activate: End},
				},
			},
		},
	}}
}

func readFixture() (Document, error) {
	raw, err := os.ReadFile("testdata/software-team.bu.json")
	if err != nil {
		return Document{}, err
	}
	var d Document
	if err := json.Unmarshal(raw, &d); err != nil {
		return Document{}, err
	}
	return d, nil
}

func clone(d Document) Document {
	b, _ := json.Marshal(d)
	var out Document
	_ = json.Unmarshal(b, &out)
	return out
}

func validateDoc(t *testing.T, d Document) *Report {
	t.Helper()
	b, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	rep, err := Validate(b)
	if err != nil {
		t.Fatalf("validate: %v", err)
	}
	if len(rep.Checks) != 16 {
		t.Fatalf("want 16 checks, got %d", len(rep.Checks))
	}
	return rep
}

func checkByID(t *testing.T, rep *Report, id string) Check {
	t.Helper()
	for _, c := range rep.Checks {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("check %s missing", id)
	return Check{}
}

func mustFail(t *testing.T, rep *Report, id string) Check {
	t.Helper()
	c := checkByID(t, rep, id)
	if c.OK {
		t.Fatalf("%s passed, want a failure", id)
	}
	return c
}

func TestChecks_BaseDefinitionIsClean(t *testing.T) {
	rep := validateDoc(t, baseDoc())
	if rep.Summary.Block != 0 {
		t.Fatalf("base definition has blocks: %+v", rep)
	}
}

// TestChecks_SoftwareTeam is the shipped example: 4 workflows, 29 tasks, 35
// transitions. It must stay enable-able; warnings are allowed.
func TestChecks_SoftwareTeam(t *testing.T) {
	raw, err := os.ReadFile("testdata/software-team.bu.json")
	if err != nil {
		t.Fatal(err)
	}
	rep, err := Validate(raw)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Summary.Block != 0 {
		t.Fatalf("software team must not block, got %+v", rep)
	}
	if rep.TargetID != "product_line_a" {
		t.Fatalf("target id %q", rep.TargetID)
	}
}

func TestChecks_EachCheckCatchesItsOwnCase(t *testing.T) {
	t.Run("S-1 extra top key", func(t *testing.T) {
		raw := []byte(`{"business_unit":{"id":"x"},"extra":1}`)
		rep, err := Validate(raw)
		if err != nil {
			t.Fatal(err)
		}
		mustFail(t, rep, "S-1")
	})

	t.Run("B-1 duplicate workflow id", func(t *testing.T) {
		d := clone(baseDoc())
		d.BusinessUnit.Workflows[1].ID = "W1"
		mustFail(t, validateDoc(t, d), "B-1")
	})

	t.Run("B-2 dangling grant", func(t *testing.T) {
		d := clone(baseDoc())
		d.BusinessUnit.Workflows[0].Tasks[0].Grant = "role:nobody"
		mustFail(t, validateDoc(t, d), "B-2")
	})

	t.Run("B-2 write pins a revision", func(t *testing.T) {
		d := clone(baseDoc())
		n := 2
		d.BusinessUnit.Workflows[0].Tasks[0].Writes[0].Revision = &n
		mustFail(t, validateDoc(t, d), "B-2")
	})

	t.Run("W-1 unknown target", func(t *testing.T) {
		d := clone(baseDoc())
		d.BusinessUnit.Workflows[0].Transitions[1].Activate = "NOPE"
		mustFail(t, validateDoc(t, d), "W-1")
	})

	t.Run("W-2 unreachable task", func(t *testing.T) {
		d := clone(baseDoc())
		w := &d.BusinessUnit.Workflows[0]
		w.Tasks = append(w.Tasks, Task{ID: "Z", Grant: "role:r", Intent: Intent{Text: "孤岛"}})
		w.Transitions = append(w.Transitions, Transition{ID: "z1", On: EventPattern{Type: "task.completed", Node: "NOPE"}, Activate: "Z"})
		mustFail(t, validateDoc(t, d), "W-2")
	})

	t.Run("W-3 revise inbound with join all", func(t *testing.T) {
		d := clone(baseDoc())
		w := &d.BusinessUnit.Workflows[0]
		w.Transitions = append(w.Transitions, Transition{ID: "x3", On: EventPattern{Type: "task.completed", Node: "T1", Outcome: "revise"}, Activate: "T1"})
		w.Tasks[0].Join = &Join{Strategy: "all"}
		mustFail(t, validateDoc(t, d), "W-3")
	})

	t.Run("W-4 impossible outcome", func(t *testing.T) {
		d := clone(baseDoc())
		w := &d.BusinessUnit.Workflows[0]
		w.Transitions[1].On.Outcome = "approved" // an execute task never approves
		mustFail(t, validateDoc(t, d), "W-4")
	})

	t.Run("W-5 write without reader", func(t *testing.T) {
		d := clone(baseDoc())
		w := &d.BusinessUnit.Workflows[0]
		w.Assets = []Asset{{ID: "w", Name: "W", Description: "produced, never read", Scope: "workflow"}}
		w.Tasks[0].Writes = append(w.Tasks[0].Writes, AssetRef{Asset: "w"})
		// T1 must have a successor, otherwise its output is a final deliverable.
		w.Tasks = append(w.Tasks, Task{ID: "T9", Title: "收尾", Preset: "execute", Grant: "role:r", Intent: Intent{Text: "收尾"}})
		w.Transitions = append(w.Transitions,
			Transition{ID: "x3", On: EventPattern{Type: "task.completed", Node: "T1", Outcome: "done"}, Activate: "T9"},
			Transition{ID: "x4", On: EventPattern{Type: "task.completed", Node: "T9", Outcome: "done"}, Activate: End},
		)
		c := mustFail(t, validateDoc(t, d), "W-5")
		if c.Level != Warn {
			t.Fatalf("W-5 must be a warning, got %s", c.Level)
		}
	})

	t.Run("W-6 evaluator is the executor", func(t *testing.T) {
		d := clone(baseDoc())
		task := &d.BusinessUnit.Workflows[0].Tasks[0]
		task.Intent = Intent{Text: "做完", Evaluator: "role:r"}
		mustFail(t, validateDoc(t, d), "W-6")
	})

	t.Run("C-1 unknown call target", func(t *testing.T) {
		d := clone(baseDoc())
		d.BusinessUnit.Workflows[0].Tasks[0].Call = &Call{Workflow: "nope"}
		mustFail(t, validateDoc(t, d), "C-1")
	})

	t.Run("C-2 returns do not close", func(t *testing.T) {
		d := clone(baseDoc())
		d.BusinessUnit.Workflows[0].Tasks[0].Call = &Call{
			Workflow: "W2",
			Returns:  map[string]string{"approved": "$end"},
		}
		mustFail(t, validateDoc(t, d), "C-2")
	})

	t.Run("C-3 output not declared", func(t *testing.T) {
		d := clone(baseDoc())
		d.BusinessUnit.Workflows[0].Tasks[0].Call = &Call{Workflow: "W2", Outputs: []string{"ghost"}}
		mustFail(t, validateDoc(t, d), "C-3")
	})

	t.Run("C-4 literal cycle", func(t *testing.T) {
		d := clone(baseDoc())
		d.BusinessUnit.Workflows[0].Tasks[0].Call = &Call{Workflow: "W2"}
		d.BusinessUnit.Workflows[1].Tasks[0].Call = &Call{Workflow: "W1"}
		mustFail(t, validateDoc(t, d), "C-4")
	})

	t.Run("C-5 dynamic target is only a warning", func(t *testing.T) {
		d := clone(baseDoc())
		d.BusinessUnit.Workflows[0].Tasks[0].Call = &Call{Workflow: "param:sub"}
		rep := validateDoc(t, d)
		c := mustFail(t, rep, "C-5")
		if c.Level != Warn {
			t.Fatalf("C-5 must be a warning, got %s", c.Level)
		}
		if rep.Summary.Block != 0 {
			t.Fatalf("dynamic target must not block: %+v", rep.Summary)
		}
	})
}

func TestChecks_B3RejectsInstanceFields(t *testing.T) {
	t.Run("address in the definition", func(t *testing.T) {
		d := clone(baseDoc())
		d.BusinessUnit.Assets[0].LegacyLocator = json.RawMessage(`{"type":"uri","uri":"https://example.com/a.md"}`)
		c := mustFail(t, validateDoc(t, d), "B-3")
		if len(c.IDs) != 1 || c.IDs[0] != "a" {
			t.Fatalf("B-3 must name the asset, got %v", c.IDs)
		}
	})
	t.Run("representation in the definition", func(t *testing.T) {
		d := clone(baseDoc())
		d.BusinessUnit.Assets[1].LegacyFormat = json.RawMessage(`"markdown"`)
		c := mustFail(t, validateDoc(t, d), "B-3")
		if len(c.IDs) != 1 || c.IDs[0] != "b" {
			t.Fatalf("B-3 must name the asset, got %v", c.IDs)
		}
	})
	t.Run("clean definition passes", func(t *testing.T) {
		if c := checkByID(t, validateDoc(t, baseDoc()), "B-3"); !c.OK {
			t.Fatalf("B-3 must pass on a clean definition: %+v", c)
		}
	})
}

func TestBindingNeeds(t *testing.T) {
	// baseDoc writes "a" and reads nothing.
	if got := BindingNeeds(baseDoc().BusinessUnit, baseDoc().BusinessUnit.Workflows[0]); len(got) != 0 {
		t.Fatalf("a produced asset must need no binding, got %v", got)
	}
	d := clone(baseDoc())
	task := &d.BusinessUnit.Workflows[0].Tasks[0]
	task.Reads = []AssetRef{{Asset: "b"}}
	got := BindingNeeds(d.BusinessUnit, d.BusinessUnit.Workflows[0])
	if len(got) != 1 || got[0].Asset != "b" || got[0].Scope != "unit" {
		t.Fatalf("a unit asset must be a unit need, got %+v", got)
	}
	task.Writes = append(task.Writes, AssetRef{Asset: "b"})
	if got := BindingNeeds(d.BusinessUnit, d.BusinessUnit.Workflows[0]); len(got) != 0 {
		t.Fatalf("a written asset must not be required, got %v", got)
	}
	no := false
	task.Writes = nil
	task.Reads = []AssetRef{{Asset: "b", Required: &no}}
	if got := BindingNeeds(d.BusinessUnit, d.BusinessUnit.Workflows[0]); len(got) != 0 {
		t.Fatalf("an optional read must not be required, got %v", got)
	}
	// A workflow-scope input belongs to the run, not the unit.
	d2 := clone(baseDoc())
	d2.BusinessUnit.Workflows[0].Assets = []Asset{{ID: "c", Name: "C", Description: "C", Scope: "workflow"}}
	d2.BusinessUnit.Workflows[0].Tasks[0].Reads = []AssetRef{{Asset: "c"}}
	got = BindingNeeds(d2.BusinessUnit, d2.BusinessUnit.Workflows[0])
	if len(got) != 1 || got[0].Asset != "c" || got[0].Scope != "workflow" {
		t.Fatalf("a workflow asset must be a run input, got %+v", got)
	}
}

func TestRequiredBindingsInReport(t *testing.T) {
	d := clone(baseDoc())
	d.BusinessUnit.Workflows[0].Tasks[0].Reads = []AssetRef{{Asset: "b"}}
	rep := validateDoc(t, d)
	got := rep.RequiredBindings["W1"]
	if len(got) != 1 || got[0] != "b" {
		t.Fatalf("report.required_bindings = %v", got)
	}
}

func TestChecks_B1RejectsDuplicateAssetIDs(t *testing.T) {
	d := clone(baseDoc())
	d.BusinessUnit.Workflows[0].Assets = []Asset{{ID: "a", Name: "A2", Description: "在流程里重名", Scope: "workflow"}}
	c := mustFail(t, validateDoc(t, d), "B-1")
	found := false
	for _, id := range c.IDs {
		if id == "a" {
			found = true
		}
	}
	if !found {
		t.Fatalf("B-1 must name the duplicated asset, got %v", c.IDs)
	}
}

func TestChecks_W5OnlyLooksAtProducedFlowAssets(t *testing.T) {
	// A read without a writer is a run input or a unit record, never a defect.
	d := clone(baseDoc())
	d.BusinessUnit.Assets = append(d.BusinessUnit.Assets,
		Asset{ID: "input", Name: "Input", Description: "run input", Scope: "workflow"},
		Asset{ID: "ledger", Name: "Ledger", Description: "unit record", Scope: "unit"},
	)
	w := &d.BusinessUnit.Workflows[0]
	w.Tasks[0].Reads = []AssetRef{{Asset: "input"}}
	w.Tasks[0].Writes = append(w.Tasks[0].Writes, AssetRef{Asset: "ledger"})
	// A unit record is written by a task that still has a successor; a terminal
	// writer is exempt for a different reason.
	w.Tasks = append(w.Tasks, Task{ID: "T9", Title: "收尾", Preset: "execute", Grant: "role:r", Intent: Intent{Text: "收尾"}})
	w.Transitions = append(w.Transitions,
		Transition{ID: "x3", On: EventPattern{Type: "task.completed", Node: "T1", Outcome: "done"}, Activate: "T9"},
		Transition{ID: "x4", On: EventPattern{Type: "task.completed", Node: "T9", Outcome: "done"}, Activate: End},
	)
	c := checkByID(t, validateDoc(t, d), "W-5")
	for _, id := range c.IDs {
		if id == "input" || id == "ledger" {
			t.Fatalf("W-5 must ignore run inputs and unit records, got %v", c.IDs)
		}
	}
	// An optional read is explicitly optional.
	no := false
	d2 := clone(baseDoc())
	d2.BusinessUnit.Assets = append(d2.BusinessUnit.Assets, Asset{ID: "seed", Name: "Seed", Description: "optional", Scope: "workflow"})
	d2.BusinessUnit.Workflows[0].Tasks[0].Reads = []AssetRef{{Asset: "seed", Required: &no}}
	c2 := checkByID(t, validateDoc(t, d2), "W-5")
	for _, id := range c2.IDs {
		if id == "seed" {
			t.Fatalf("W-5 must ignore optional reads, got %v", c2.IDs)
		}
	}
}

func TestChecks_MissingStartTransition(t *testing.T) {
	d := clone(baseDoc())
	w := &d.BusinessUnit.Workflows[0]
	w.Transitions = w.Transitions[1:] // drop workflow.started
	c := mustFail(t, validateDoc(t, d), "W-2")
	found := false
	for _, id := range c.IDs {
		if id == "W1" {
			found = true
		}
	}
	if !found {
		t.Fatalf("W-2 must name the workflow without a start, got %v", c.IDs)
	}
}

// S-2 closes the gap the schema left open: JSON Schema said intent was
// required, but the runtime never read the schema, so a task could be shipped
// with no acceptance at all and still pass every other check.
func TestChecks_S2RequiresTaskIntent(t *testing.T) {
	d := baseDoc()
	d.BusinessUnit.Workflows[0].Tasks[0].Intent = Intent{}
	c := mustFail(t, validateDoc(t, d), "S-2")
	if len(c.IDs) != 1 || c.IDs[0] != "T1" {
		t.Fatalf("S-2 must name the task with no intent, got %v", c.IDs)
	}
	if c.Level != Block {
		t.Fatalf("S-2 must block, got %s", c.Level)
	}
}

func TestChecks_S2RequiresWorkflowIntent(t *testing.T) {
	d := baseDoc()
	d.BusinessUnit.Workflows[1].Intent = Intent{}
	c := mustFail(t, validateDoc(t, d), "S-2")
	found := false
	for _, id := range c.IDs {
		if id == "W2" {
			found = true
		}
	}
	if !found {
		t.Fatalf("S-2 must name the workflow with no intent, got %v", c.IDs)
	}
}
