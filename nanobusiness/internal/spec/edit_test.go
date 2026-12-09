package spec

import (
	"encoding/json"
	"strings"
	"testing"
)

// editDoc is a small but structurally complete definition: two workflows (one
// calling the other), a unit asset, a workflow asset, a task asset, a role in a
// grant and an evaluator, and a parameter used by a dynamic call.
const editDoc = `{
  "business_unit": {
    "id": "bu",
    "name": "BU",
    "version": "1.0.0",
    "description": "d",
    "parameters": [{"id": "sla", "type": "number", "required": false}],
    "roles": [
      {"id": "dev", "name": "Dev", "kind": "agent", "description": "d", "default_prompt": ""},
      {"id": "owner", "name": "Owner", "kind": "human", "description": "d", "default_prompt": ""}
    ],
    "assets": [{"id": "brief", "name": "Brief", "description": "d", "scope": "unit"}],
    "workflows": [
      {
        "id": "flow", "name": "Flow", "description": "d",
        "intent": {"desired": "x", "acceptance": "y"},
        "assets": [{"id": "req", "name": "Req", "description": "d", "scope": "workflow"}],
        "tasks": [
          {
            "id": "T1", "grant": "role:dev",
            "intent": {"desired": "a", "acceptance": "b", "evaluator": "human_signoff:owner:1"},
            "reads": [{"asset": "req"}],
            "writes": [{"asset": "out"}],
            "assets": [{"id": "out", "name": "Out", "description": "d", "scope": "task"}],
            "call": {"workflow": "sub", "outputs": ["req"]},
            "guard": "untouched"
          }
        ],
        "transitions": [{"id": "s1", "on": {"type": "workflow.started"}, "activate": "T1"}]
      },
      {
        "id": "sub", "name": "Sub", "description": "d",
        "intent": {"desired": "x", "acceptance": "y"},
        "tasks": [
          {"id": "T1", "grant": "role:dev", "intent": {"desired": "a", "acceptance": "b"},
           "parameters": []}
        ],
        "transitions": [{"id": "s1", "on": {"type": "workflow.started"}, "activate": "T1"}]
      }
    ]
  }
}`

func applyOps(t *testing.T, ops ...PatchOp) map[string]any {
	t.Helper()
	out, err := Apply([]byte(editDoc), ops)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	var root map[string]any
	if err := json.Unmarshal(out, &root); err != nil {
		t.Fatalf("result is not json: %v", err)
	}
	return root
}

func applyErr(t *testing.T, ops ...PatchOp) error {
	t.Helper()
	if _, err := Apply([]byte(editDoc), ops); err == nil {
		t.Fatalf("want an error, got none")
	} else {
		return err
	}
	return nil
}

func buOf(t *testing.T, root map[string]any) map[string]any {
	t.Helper()
	bu, ok := root["business_unit"].(map[string]any)
	if !ok {
		t.Fatal("business_unit missing")
	}
	return bu
}

func raw(t *testing.T, v any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func count(owner map[string]any, key string) int { return len(rows(owner, key)) }

func TestApply_TaskUpsertReplacesInPlaceThenAppends(t *testing.T) {
	root := applyOps(t, PatchOp{Kind: "task.upsert", Workflow: "flow", Task: raw(t,
		map[string]any{"id": "T1", "title": "Renamed", "grant": "role:dev", "intent": "done"})})
	wf, _ := findIn(buOf(t, root), "workflows", "flow")
	if got := count(wf, "tasks"); got != 1 {
		t.Fatalf("replace must not append, got %d tasks", got)
	}
	task, _ := findIn(wf, "tasks", "T1")
	if stringField(task, "title") != "Renamed" {
		t.Fatalf("title not replaced: %v", task["title"])
	}

	root = applyOps(t, PatchOp{Kind: "task.upsert", Workflow: "flow", Task: raw(t,
		map[string]any{"id": "T9", "grant": "role:dev", "intent": "done"})})
	wf, _ = findIn(buOf(t, root), "workflows", "flow")
	if got := count(wf, "tasks"); got != 2 {
		t.Fatalf("append expected, got %d tasks", got)
	}
	if task, _ := findIn(wf, "tasks", "T9"); task == nil {
		t.Fatal("T9 missing")
	}
}

func TestApply_TransitionUpsertAndDelete(t *testing.T) {
	root := applyOps(t, PatchOp{Kind: "transition.upsert", Workflow: "flow", Transition: raw(t,
		map[string]any{"id": "s1", "on": map[string]any{"type": "workflow.started"}, "activate": "$end"})})
	wf, _ := findIn(buOf(t, root), "workflows", "flow")
	tr, _ := findIn(wf, "transitions", "s1")
	if stringField(tr, "activate") != End {
		t.Fatalf("activate not replaced: %v", tr["activate"])
	}
	root = applyOps(t, PatchOp{Kind: "transition.delete", Workflow: "flow", TransitionID: "s1"})
	wf, _ = findIn(buOf(t, root), "workflows", "flow")
	if count(wf, "transitions") != 0 {
		t.Fatal("transition not removed")
	}
}

func TestApply_AssetUpsertHonoursEachScope(t *testing.T) {
	root := applyOps(t,
		PatchOp{Kind: "asset.upsert", Scope: "unit", Asset: raw(t,
			map[string]any{"id": "brief", "name": "Brief v2", "description": "d", "scope": "unit"})},
		PatchOp{Kind: "asset.upsert", Scope: "workflow", Workflow: "sub", Asset: raw(t,
			map[string]any{"id": "spec", "name": "Spec", "description": "d", "scope": "workflow"})},
		PatchOp{Kind: "asset.upsert", Scope: "task", Workflow: "flow", TaskID: "T1", Asset: raw(t,
			map[string]any{"id": "note", "name": "Note", "description": "d", "scope": "task"})},
	)
	bu := buOf(t, root)
	if a, _ := findIn(bu, "assets", "brief"); stringField(a, "name") != "Brief v2" {
		t.Fatal("unit asset not replaced")
	}
	sub, _ := findIn(bu, "workflows", "sub")
	if a, _ := findIn(sub, "assets", "spec"); a == nil {
		t.Fatal("workflow asset not added")
	}
	flow, _ := findIn(bu, "workflows", "flow")
	task, _ := findIn(flow, "tasks", "T1")
	if a, _ := findIn(task, "assets", "note"); a == nil {
		t.Fatal("task asset not added")
	}
}

func TestApply_AssetUpsertFallsBackToTheElementsOwnScope(t *testing.T) {
	root := applyOps(t, PatchOp{Kind: "asset.upsert", Asset: raw(t,
		map[string]any{"id": "glossary", "name": "G", "description": "d", "scope": "unit"})})
	if a, _ := findIn(buOf(t, root), "assets", "glossary"); a == nil {
		t.Fatal("scope on the element was ignored")
	}
}

func TestApply_RoleAndParameterUpsert(t *testing.T) {
	root := applyOps(t,
		PatchOp{Kind: "role.upsert", Role: raw(t,
			map[string]any{"id": "qa", "name": "QA", "kind": "agent", "description": "d"})},
		PatchOp{Kind: "parameter.upsert", Scope: "unit", Parameter: raw(t,
			map[string]any{"id": "sla", "type": "number", "required": false, "default": 48})},
		PatchOp{Kind: "parameter.upsert", Scope: "workflow", Workflow: "flow", Parameter: raw(t,
			map[string]any{"id": "batch", "type": "number", "required": false})},
	)
	bu := buOf(t, root)
	if r, _ := findIn(bu, "roles", "qa"); r == nil {
		t.Fatal("role not added")
	}
	if p, _ := findIn(bu, "parameters", "sla"); p == nil || p["default"] != float64(48) {
		t.Fatalf("parameter not replaced: %v", p)
	}
	wf, _ := findIn(bu, "workflows", "flow")
	if p, _ := findIn(wf, "parameters", "batch"); p == nil {
		t.Fatal("workflow parameter not added")
	}
}

func TestApply_WorkflowUpsertByID(t *testing.T) {
	root := applyOps(t, PatchOp{Kind: "workflow.upsert", WorkflowSpec: raw(t, map[string]any{
		"id": "flow", "name": "Flow v2", "description": "d",
		"intent":      map[string]any{"desired": "x", "acceptance": "y"},
		"tasks":       []any{map[string]any{"id": "T1", "grant": "role:dev", "intent": "done"}},
		"transitions": []any{map[string]any{"id": "s1", "on": map[string]any{"type": "workflow.started"}, "activate": "T1"}},
	})})
	bu := buOf(t, root)
	if count(bu, "workflows") != 2 {
		t.Fatalf("replace must not append, got %d", count(bu, "workflows"))
	}
	if wf, _ := findIn(bu, "workflows", "flow"); stringField(wf, "name") != "Flow v2" {
		t.Fatal("workflow not replaced")
	}
}

func TestApply_DeletesThatAreStillReferenced(t *testing.T) {
	cases := []struct {
		name string
		op   PatchOp
		want string
	}{
		{"role in a grant", PatchOp{Kind: "role.delete", RoleID: "dev"}, "role \"dev\""},
		{"role in an evaluator", PatchOp{Kind: "role.delete", RoleID: "owner"}, "intent.evaluator"},
		{"asset read by a task", PatchOp{Kind: "asset.delete", Scope: "workflow", Workflow: "flow", AssetID: "req"}, "reads"},
		{"asset written by a task", PatchOp{Kind: "asset.delete", Scope: "task", Workflow: "flow", TaskID: "T1", AssetID: "out"}, "writes"},
		{"asset in call.outputs", PatchOp{Kind: "asset.delete", Scope: "workflow", Workflow: "flow", AssetID: "req"}, "reads"},
		{"task activated by a transition", PatchOp{Kind: "task.delete", Workflow: "flow", TaskID: "T1"}, "transition s1"},
		{"workflow called by a task", PatchOp{Kind: "workflow.delete", Workflow: "sub"}, "call.workflow"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := applyErr(t, tc.op)
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %q does not mention %q", err, tc.want)
			}
		})
	}
}

func TestApply_DeleteUnreferenced(t *testing.T) {
	root := applyOps(t,
		PatchOp{Kind: "transition.delete", Workflow: "sub", TransitionID: "s1"},
		PatchOp{Kind: "task.upsert", Workflow: "flow", Task: raw(t, map[string]any{
			"id": "T1", "grant": "role:dev", "intent": "done",
			"assets": []any{map[string]any{"id": "out", "name": "Out", "description": "d", "scope": "task"}},
		})},
		PatchOp{Kind: "asset.delete", Scope: "task", Workflow: "flow", TaskID: "T1", AssetID: "out"},
	)
	bu := buOf(t, root)
	sub, _ := findIn(bu, "workflows", "sub")
	if count(sub, "transitions") != 0 {
		t.Fatal("transition not deleted")
	}
	flow, _ := findIn(bu, "workflows", "flow")
	task, _ := findIn(flow, "tasks", "T1")
	if count(task, "assets") != 0 {
		t.Fatal("asset not deleted")
	}
}

func TestApply_OrderIsSignificant(t *testing.T) {
	deleteTask := PatchOp{Kind: "task.delete", Workflow: "flow", TaskID: "T1"}
	deleteTransition := PatchOp{Kind: "transition.delete", Workflow: "flow", TransitionID: "s1"}

	err := applyErr(t, deleteTask, deleteTransition)
	if !strings.Contains(err.Error(), "op 0") {
		t.Fatalf("the first op must be the failing one: %v", err)
	}
	root := applyOps(t, deleteTransition, deleteTask)
	wf, _ := findIn(buOf(t, root), "workflows", "flow")
	if count(wf, "tasks") != 0 || count(wf, "transitions") != 0 {
		t.Fatal("reversed order must succeed")
	}
}

func TestApply_RejectsBadOps(t *testing.T) {
	cases := []struct {
		name string
		op   PatchOp
		want string
	}{
		{"unknown kind", PatchOp{Kind: "task.patch"}, "unknown kind"},
		{"missing workflow", PatchOp{Kind: "task.upsert", Task: raw(t, map[string]any{"id": "T2"})}, "workflow is required"},
		{"unknown workflow", PatchOp{Kind: "task.delete", Workflow: "nope", TaskID: "T1"}, "not found"},
		{"missing task_id", PatchOp{Kind: "task.delete", Workflow: "flow"}, "task_id is required"},
		{"missing element", PatchOp{Kind: "role.upsert"}, "role is required"},
		{"delete unknown id", PatchOp{Kind: "transition.delete", Workflow: "flow", TransitionID: "nope"}, "not found"},
		{"scope required", PatchOp{Kind: "parameter.upsert", Parameter: raw(t, map[string]any{"id": "x", "type": "string"}), Scope: "bogus"}, "unknown scope"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := applyErr(t, tc.op)
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %q does not mention %q", err, tc.want)
			}
		})
	}
}

// A definition may carry keys this package does not model (schema.json allows
// task.guard). Editing through generic JSON is what keeps them.
func TestApply_KeepsFieldsTheGoTypesDoNotModel(t *testing.T) {
	out, err := Apply([]byte(editDoc), []PatchOp{
		{Kind: "role.upsert", Role: raw(t, map[string]any{"id": "qa", "name": "QA", "kind": "agent", "description": "d"})},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), `"guard": "untouched"`) {
		t.Fatalf("task.guard was dropped:\n%s", out)
	}
}

// The result must round-trip through the same decoder activation uses.
func TestApply_ResultDecodes(t *testing.T) {
	out, err := Apply([]byte(editDoc), []PatchOp{
		{Kind: "task.upsert", Workflow: "flow", Task: raw(t, map[string]any{
			"id": "T1", "grant": "role:dev", "intent": "approvals >= 1",
		})},
	})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := Decode(out)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	wf := doc.BusinessUnit.Workflows[0]
	if wf.Tasks[0].Intent.Text != "approvals >= 1" {
		t.Fatalf("intent did not survive: %+v", wf.Tasks[0].Intent)
	}
}
