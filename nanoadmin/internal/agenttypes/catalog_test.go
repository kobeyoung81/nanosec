package agenttypes

import (
	"testing"
)

// TestNoGoalJudge pins the retirement of the long-running goal judge: the
// built-in catalog no longer ships the type or its belt, and the retired list
// names it so the seeder deletes rows in an existing database.
func TestNoGoalJudge(t *testing.T) {
	for _, d := range Definitions() {
		if d.ID == "role_goal_judge" {
			t.Fatal("Definitions() still ships role_goal_judge")
		}
	}
	for _, belt := range CompleteBelts() {
		if belt.TypeID == "role_goal_judge" {
			t.Fatal("CompleteBelts() still has role_goal_judge")
		}
	}
	if !contains(RetiredTypes(), "role_goal_judge") {
		t.Fatalf("RetiredTypes() = %v, want role_goal_judge", RetiredTypes())
	}
}

// TestRetiredBuiltinTools pins the two goal tools in the retired list (C-20).
func TestRetiredBuiltinTools(t *testing.T) {
	retired := RetiredBuiltinTools()
	for _, want := range []string{"goal_report", "goal_intake_answer"} {
		if !contains(retired, want) {
			t.Fatalf("RetiredBuiltinTools() = %v, want %s", retired, want)
		}
	}
}

// TestPlanBeltHasCronAdminOff pins the plan belt: scheduled-task administration
// is a write, so plan names cron_admin explicitly off (C-34); build does not
// enable it either (it inherits the catalog default, which is off).
func TestPlanBeltHasCronAdminOff(t *testing.T) {
	for _, d := range Definitions() {
		switch d.ID {
		case "plan":
			found := false
			for _, c := range d.Capabilities {
				if c.Kind == "builtin_tool" && c.Ref == "cron_admin" {
					found = true
					if c.DefaultEnabled {
						t.Fatal("plan enables cron_admin")
					}
				}
				if c.Kind == "builtin_tool" && c.Ref == "cron" && c.DefaultEnabled {
					t.Fatal("plan enables cron")
				}
			}
			if !found {
				t.Fatal("plan belt does not name cron_admin explicitly off")
			}
		case "build":
			for _, c := range d.Capabilities {
				if c.Kind == "builtin_tool" && c.Ref == "cron_admin" && c.DefaultEnabled {
					t.Fatal("build enables cron_admin by default")
				}
			}
		}
	}
}

func contains(list []string, want string) bool {
	for _, item := range list {
		if item == want {
			return true
		}
	}
	return false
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
