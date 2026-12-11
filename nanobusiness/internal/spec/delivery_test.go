package spec

import (
	"encoding/json"
	"testing"
)

func validateT(t *testing.T, d Document) *Report {
	t.Helper()
	raw, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	rep, err := Validate(raw)
	if err != nil {
		t.Fatalf("validate: %v", err)
	}
	return rep
}

// S-1 accepts exactly one optional key. Anything else is still refused.
func TestShape_DeliveryIsTheOnlyOptionalKey(t *testing.T) {
	d := baseDoc()
	d.BusinessUnit.Delivery = &Delivery{BranchPattern: "work/{workflow}/{task}"}
	if rep := validateT(t, d); !checkByID(t, rep, "S-1").OK {
		t.Fatalf("delivery was refused: %+v", checkByID(t, rep, "S-1"))
	}

	d = baseDoc()
	d.BusinessUnit.Roles[0].Name = "x"
	raw, _ := json.Marshal(d)
	var top map[string]json.RawMessage
	_ = json.Unmarshal(raw, &top)
	var bu map[string]json.RawMessage
	_ = json.Unmarshal(top["business_unit"], &bu)
	bu["extra"] = json.RawMessage(`true`)
	top["business_unit"], _ = json.Marshal(bu)
	raw, _ = json.Marshal(top)
	rep, err := Validate(raw)
	if err != nil {
		t.Fatal(err)
	}
	if checkByID(t, rep, "S-1").OK {
		t.Fatal("an unknown business_unit key passed S-1")
	}
}

// B-3 refuses a pattern that cannot name the task, an unknown placeholder, and a
// rendered value that is not a ref.
func TestDelivery_PatternChecks(t *testing.T) {
	cases := map[string]*Delivery{
		"no task placeholder": {BranchPattern: "task/{workflow}"},
		"unknown placeholder": {BranchPattern: "task/{workflow}/{who}"},
		"illegal ref":         {BranchPattern: "../{task}"},
		"missing builtin":     {GateRequired: []string{"exit_code", "commit"}},
		"unknown gate key":    {GateKeys: map[string]string{"coverage": "cov"}},
		"empty gate key":      {GateKeys: map[string]string{"exit_code": " "}},
	}
	for name, d := range cases {
		doc := baseDoc()
		doc.BusinessUnit.Delivery = d
		rep := validateT(t, doc)
		if c := checkByID(t, rep, "B-3"); c.OK {
			t.Fatalf("%s: B-3 passed", name)
		}
	}
	doc := baseDoc()
	doc.BusinessUnit.Delivery = &Delivery{BranchPattern: "work/{workflow}/{task}", GateRequired: DefaultGateRequired()}
	if rep := validateT(t, doc); !checkByID(t, rep, "B-3").OK {
		t.Fatalf("a valid delivery was refused: %+v", checkByID(t, rep, "B-3"))
	}
}

// The default render is byte-identical to what the engine wrote before the
// field existed.
func TestDelivery_DefaultRendersTheOldBranch(t *testing.T) {
	if got := RenderBranch(nil, "prd_delivery", "I1"); got != "task/prd_delivery-I1" {
		t.Fatalf("default render = %q", got)
	}
	got := RenderBranch(&Delivery{BranchPattern: "work/{workflow}/{task}"}, "prd_delivery", "I1")
	if got != "work/prd_delivery/I1" {
		t.Fatalf("declared render = %q", got)
	}
	if DefaultBranchPattern != "task/{workflow}-{task}" {
		t.Fatalf("default pattern moved: %q", DefaultBranchPattern)
	}
}

// B-4: an agent seat without a manual cannot be dispatched; a person's seat may
// be silent.
func TestChecks_AgentRoleNeedsAManual(t *testing.T) {
	d := baseDoc()
	d.BusinessUnit.Roles[0] = Role{ID: "r", Name: "机", Kind: "agent", Description: "做事"} // no manual
	rep := validateT(t, d)
	c := checkByID(t, rep, "B-4")
	if c.OK || len(c.IDs) != 1 || c.IDs[0] != "r" {
		t.Fatalf("B-4 = %+v", c)
	}

	// The old key still counts: existing definitions are not broken by a rename.
	d.BusinessUnit.Roles[0] = Role{ID: "r", Name: "机", Kind: "agent", Description: "做事", DefaultPrompt: "按职责完成"}
	if rep := validateT(t, d); !checkByID(t, rep, "B-4").OK {
		t.Fatalf("a default_prompt definition was refused: %+v", checkByID(t, rep, "B-4"))
	}

	// A human seat may be silent, in the check and in the schema alike.
	d.BusinessUnit.Roles[0] = Role{ID: "r", Name: "人", Kind: "human", Description: "做事"}
	if rep := validateT(t, d); !checkByID(t, rep, "B-4").OK {
		t.Fatal("a human role without a manual was refused")
	}
	// The schema says the same thing: the requirement is conditional on kind.
	if !schemaManualOnlyForAgents(t) {
		t.Fatal("roleSpec still requires a manual from every role, not only agents")
	}
}

// B-1 owns the negative cap.
func TestChecks_ReworkLimitMustNotBeNegative(t *testing.T) {
	d := baseDoc()
	neg := -1
	d.BusinessUnit.Workflows[0].Tasks[0].ReworkLimit = &neg
	rep := validateT(t, d)
	if checkByID(t, rep, "B-1").OK {
		t.Fatal("a negative rework_limit passed B-1")
	}
	zero := 0
	d.BusinessUnit.Workflows[0].Tasks[0].ReworkLimit = &zero
	if rep := validateT(t, d); !checkByID(t, rep, "B-1").OK {
		t.Fatal("zero is legal (first bounce goes to a person)")
	}
}

// role.rename rewrites every place a role id is written.
// schemaManualOnlyForAgents reads the embedded schema and answers whether the
// manual requirement is guarded by kind == agent.
func schemaManualOnlyForAgents(t *testing.T) bool {
	t.Helper()
	raw, err := schemaFS.ReadFile("schema.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Defs map[string]struct {
			AnyOf []any            `json:"anyOf"`
			AllOf []map[string]any `json:"allOf"`
		} `json:"$defs"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	role := doc.Defs["roleSpec"]
	if len(role.AnyOf) != 0 || len(role.AllOf) != 1 {
		return false
	}
	cond, _ := role.AllOf[0]["if"].(map[string]any)
	props, _ := cond["properties"].(map[string]any)
	kind, _ := props["kind"].(map[string]any)
	return kind["const"] == "agent" && role.AllOf[0]["then"] != nil
}

func TestApply_RoleRenameRewritesAllReferences(t *testing.T) {
	raw, err := json.Marshal(baseDoc())
	if err != nil {
		t.Fatal(err)
	}
	// Add an evaluator reference and a params.role to prove they move too.
	var root map[string]any
	_ = json.Unmarshal(raw, &root)
	bu := root["business_unit"].(map[string]any)
	task := bu["workflows"].([]any)[0].(map[string]any)["tasks"].([]any)[0].(map[string]any)
	task["intent"] = map[string]any{"evaluator": "human_signoff:r:1", "params": map[string]any{"role": "r"}}
	raw, _ = json.Marshal(root)

	out, err := Apply(raw, []PatchOp{{Kind: "role.rename", RoleID: "r", To: "engineer"}})
	if err != nil {
		t.Fatalf("rename: %v", err)
	}
	var after map[string]any
	_ = json.Unmarshal(out, &after)
	abu := after["business_unit"].(map[string]any)
	roles := abu["roles"].([]any)
	if roles[0].(map[string]any)["id"] != "engineer" {
		t.Fatalf("role id not renamed: %v", roles[0])
	}
	atask := abu["workflows"].([]any)[0].(map[string]any)["tasks"].([]any)[0].(map[string]any)
	if atask["grant"] != "role:engineer" {
		t.Fatalf("grant = %v", atask["grant"])
	}
	intent := atask["intent"].(map[string]any)
	if intent["evaluator"] != "human_signoff:engineer:1" {
		t.Fatalf("evaluator = %v", intent["evaluator"])
	}
	if intent["params"].(map[string]any)["role"] != "engineer" {
		t.Fatalf("params.role = %v", intent["params"])
	}
}

func TestApply_RoleRenameRefusesDuplicatesAndMissing(t *testing.T) {
	raw, _ := json.Marshal(baseDoc())
	if _, err := Apply(raw, []PatchOp{{Kind: "role.rename", RoleID: "nope", To: "x"}}); err == nil {
		t.Fatal("renaming a missing role succeeded")
	}
	doc := baseDoc()
	doc.BusinessUnit.Roles = append(doc.BusinessUnit.Roles, Role{ID: "other", Name: "o", Kind: "human", Description: "o"})
	raw, _ = json.Marshal(doc)
	if _, err := Apply(raw, []PatchOp{{Kind: "role.rename", RoleID: "r", To: "other"}}); err == nil {
		t.Fatal("renaming onto an existing id succeeded")
	}
}

func TestApply_DeliverySetAndClear(t *testing.T) {
	raw, _ := json.Marshal(baseDoc())
	out, err := Apply(raw, []PatchOp{{Kind: "delivery.set", Delivery: json.RawMessage(`{"branch_pattern":"work/{workflow}/{task}"}`)}})
	if err != nil {
		t.Fatal(err)
	}
	var doc Document
	if err := json.Unmarshal(out, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.BusinessUnit.Delivery == nil || doc.BusinessUnit.Delivery.BranchPattern != "work/{workflow}/{task}" {
		t.Fatalf("delivery = %+v", doc.BusinessUnit.Delivery)
	}
	out, err = Apply(out, []PatchOp{{Kind: "delivery.set", Delivery: json.RawMessage(`{}`)}})
	if err != nil {
		t.Fatal(err)
	}
	doc = Document{}
	if err := json.Unmarshal(out, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.BusinessUnit.Delivery != nil {
		t.Fatalf("delivery not cleared: %+v", doc.BusinessUnit.Delivery)
	}
}
