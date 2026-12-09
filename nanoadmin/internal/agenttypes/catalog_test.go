package agenttypes

import (
	"testing"

	"github.com/kobeyoung81/nanosec/nanoprotocol"
)

// TestGoalJudgeIsAOneShotWithNoTools pins the shape the judge's safety rests on:
// it is a one-shot utility with no context and no tools, and its temperature is
// pinned to 0. A judge that could search or run would be able to manufacture the
// evidence it is supposed to weigh.
func TestGoalJudgeIsAOneShotWithNoTools(t *testing.T) {
	var def nanoprotocol.AgentTypeDef
	found := false
	for _, d := range Definitions() {
		if d.ID == "role_goal_judge" {
			def, found = d, true
			break
		}
	}
	if !found {
		t.Fatal("role_goal_judge is not in the catalog")
	}
	if def.Strategy != nanoprotocol.StrategyOneshot {
		t.Errorf("strategy = %q, want oneshot", def.Strategy)
	}
	if def.Context != nanoprotocol.ContextNone {
		t.Errorf("context = %q, want none: the judge sees only what the tool hands it", def.Context)
	}
	if def.Output != nanoprotocol.OutputCaller {
		t.Errorf("output = %q, want caller", def.Output)
	}
	if def.SessionBinding != nanoprotocol.SessionBindingScratch {
		t.Errorf("binding = %q, want scratch", def.SessionBinding)
	}
	if got := def.Settings["judge_temperature"]; got != "0" {
		t.Errorf("judge_temperature = %q, want \"0\"", got)
	}
	if len(def.Capabilities) != 0 {
		t.Errorf("the judge declares %d capabilities; its belt is the empty list in CompleteBelts", len(def.Capabilities))
	}
}

// TestGoalJudgeHasAnEmptyBelt keeps "no tools" true at the belt level too.
// Absent means the catalog default, and the catalog default is on, so a role
// that wants nothing has to say so explicitly.
func TestGoalJudgeHasAnEmptyBelt(t *testing.T) {
	found := false
	for _, belt := range CompleteBelts() {
		if belt.TypeID != "role_goal_judge" {
			continue
		}
		found = true
		if len(belt.BuiltinTools) != 0 {
			t.Errorf("builtin tools = %v, want none", belt.BuiltinTools)
		}
		if belt.McpEnabled {
			t.Error("the judge must not reach an MCP server")
		}
	}
	if !found {
		t.Fatal("role_goal_judge has no belt entry: it would inherit every tool")
	}
}

// TestBeltsScopeAgentTools pins the scope of the six account-management tools:
// build (the built-in agent's type) has them, plan is read-only and does not, and
// the restricted roles never list them — completeRestrictedBelts writes "off" for
// every tool a belt does not name, so an omission there is the decision.
func TestBeltsScopeAgentTools(t *testing.T) {
	tools := []string{"agent_list", "agent_info", "agent_create", "agent_update", "agent_delete", "agent_message"}
	want := map[string]bool{"build": true, "plan": false}

	seen := map[string]bool{}
	for _, def := range Definitions() {
		expect, checked := want[def.ID]
		if !checked {
			continue
		}
		seen[def.ID] = true
		got := map[string]bool{}
		for _, capability := range def.Capabilities {
			if capability.Kind == "builtin_tool" {
				got[capability.Ref] = capability.DefaultEnabled
			}
		}
		for _, tool := range tools {
			enabled, listed := got[tool]
			if expect {
				if !listed || !enabled {
					t.Errorf("%s: %s should be enabled (listed=%v enabled=%v)", def.ID, tool, listed, enabled)
				}
				continue
			}
			if listed && enabled {
				t.Errorf("%s: %s must not be enabled", def.ID, tool)
			}
		}
	}
	for id := range want {
		if !seen[id] {
			t.Errorf("type %q not in the catalog", id)
		}
	}

	// Restricted roles inherit "off" by omission; naming one would turn it on.
	for _, belt := range CompleteBelts() {
		for _, ref := range belt.BuiltinTools {
			for _, tool := range tools {
				if ref == tool {
					t.Errorf("%s's belt names %s; restricted roles must not manage agents", belt.TypeID, tool)
				}
			}
		}
	}
}
