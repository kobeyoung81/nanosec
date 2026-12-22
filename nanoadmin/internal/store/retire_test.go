package store

import (
	"context"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/kobeyoung81/nanosec/nanoprotocol"
)

func TestSyncBuiltinTools_Retired(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()

	// A row an older binary announced stays until sync notices it.
	if _, err := s.DB().Collection(builtinToolsCollection).InsertOne(ctx, bson.D{
		{Key: "_id", Value: "goal_report"}, {Key: "description", Value: "old"},
	}); err != nil {
		t.Fatalf("seed retired row: %v", err)
	}
	// A per-agent override and a type belt carrying the retired tool.
	if _, err := s.DB().Collection(agentTypeOverridesCollection).InsertOne(ctx, bson.D{
		{Key: "agent_id", Value: "agent-1"}, {Key: "type_id", Value: "build"},
		{Key: "capabilities", Value: bson.A{
			bson.D{{Key: "kind", Value: "builtin_tool"}, {Key: "ref", Value: "goal_report"}, {Key: "enabled", Value: true}},
			bson.D{{Key: "kind", Value: "builtin_tool"}, {Key: "ref", Value: "read"}, {Key: "enabled", Value: true}},
		}},
	}); err != nil {
		t.Fatalf("seed override: %v", err)
	}
	if _, err := s.DB().Collection(agentTypesCollection).InsertOne(ctx, bson.D{
		{Key: "_id", Value: "type-with-retired"},
		{Key: "capabilities", Value: bson.A{
			bson.D{{Key: "kind", Value: "builtin_tool"}, {Key: "ref", Value: "goal_report"}, {Key: "default_enabled", Value: true}},
			bson.D{{Key: "kind", Value: "builtin_tool"}, {Key: "ref", Value: "read"}, {Key: "default_enabled", Value: true}},
		}},
	}); err != nil {
		t.Fatalf("seed type: %v", err)
	}

	// Announcing the retired tool must not resurrect it, and deletes the old row.
	if err := s.SyncBuiltinTools([]nanoprotocol.BuiltinToolDef{
		{ID: "goal_report", Description: "still announced by an old container", DefaultEnabled: true},
		{ID: "goal_intake_answer", Description: "old", DefaultEnabled: true},
		{ID: "read", Description: "read", DefaultEnabled: true},
	}); err != nil {
		t.Fatalf("SyncBuiltinTools: %v", err)
	}
	tools, err := s.ListBuiltinTools()
	if err != nil {
		t.Fatalf("ListBuiltinTools: %v", err)
	}
	for _, tool := range tools {
		if tool.ID == "goal_report" || tool.ID == "goal_intake_answer" {
			t.Fatalf("retired tool %q was written back", tool.ID)
		}
	}

	if n, err := s.RetireBuiltinTools([]string{"goal_report", "goal_intake_answer"}); err != nil {
		t.Fatalf("RetireBuiltinTools: %v", err)
	} else if n != 0 {
		t.Fatalf("RetireBuiltinTools deleted %d rows after sync already removed them", n)
	}
	for _, tc := range []struct {
		coll, field string
	}{
		{agentTypeOverridesCollection, "capabilities"},
		{agentTypesCollection, "capabilities"},
	} {
		var doc bson.M
		if err := s.DB().Collection(tc.coll).FindOne(ctx, bson.D{}).Decode(&doc); err != nil {
			t.Fatalf("%s read: %v", tc.coll, err)
		}
		caps, _ := doc["capabilities"].(bson.A)
		for _, c := range caps {
			m, _ := c.(bson.M)
			if m["ref"] == "goal_report" || m["ref"] == "goal_intake_answer" {
				t.Fatalf("%s still carries retired capability %v", tc.coll, m)
			}
		}
		if len(caps) == 0 {
			t.Fatalf("%s lost its other capabilities too", tc.coll)
		}
	}
}

func TestRetireBuiltinTools(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	if _, err := s.DB().Collection(builtinToolsCollection).InsertMany(ctx, []any{
		bson.D{{Key: "_id", Value: "goal_report"}, {Key: "description", Value: "x"}},
		bson.D{{Key: "_id", Value: "goal_intake_answer"}, {Key: "description", Value: "y"}},
		bson.D{{Key: "_id", Value: "read"}, {Key: "description", Value: "keep"}},
	}); err != nil {
		t.Fatalf("seed: %v", err)
	}
	n, err := s.RetireBuiltinTools([]string{"goal_report", "goal_intake_answer"})
	if err != nil || n != 2 {
		t.Fatalf("RetireBuiltinTools = %d, %v, want 2", n, err)
	}
	tools, err := s.ListBuiltinTools()
	if err != nil {
		t.Fatalf("ListBuiltinTools: %v", err)
	}
	if len(tools) != 1 || tools[0].ID != "read" {
		t.Fatalf("tools after retire = %v, want only read", tools)
	}
}

func TestDeleteConfigItem(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	if err := s.SetConfigItemTyped("agent", "goal.enabled", "false", "bool", "retired"); err != nil {
		t.Fatalf("set: %v", err)
	}
	deleted, err := s.DeleteConfigItem("agent", "goal.enabled")
	if err != nil || !deleted {
		t.Fatalf("DeleteConfigItem = %v, %v, want true", deleted, err)
	}
	if _, ok, err := s.GetConfigItem("agent", "goal.enabled"); err != nil || ok {
		t.Fatalf("item still present after delete (ok=%v err=%v)", ok, err)
	}
	if _, err := s.DB().Collection(configItemsCollection).CountDocuments(ctx,
		bson.D{{Key: "config_key", Value: "goal.enabled"}}); err != nil {
		t.Fatalf("count: %v", err)
	}
	// Deleting a missing row is a no-op, not an error.
	if deleted, err := s.DeleteConfigItem("agent", "goal.enabled"); err != nil || deleted {
		t.Fatalf("second delete = %v, %v", deleted, err)
	}
}

func TestRetireAgentTypesDeletesSeeded(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	if _, err := s.SeedAgentTypes([]nanoprotocol.AgentTypeDef{{
		ID: "role_goal_judge", Role: "goal_judge", Name: "Goal judge", Seeded: true,
	}}); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if _, err := s.SeedAgentTypes([]nanoprotocol.AgentTypeDef{{
		ID: "build", Name: "Build", Seeded: true,
	}}); err != nil {
		t.Fatalf("seed build: %v", err)
	}
	cleared := ""
	s.SetTypeRefClearer(func(typeID string) error {
		cleared = typeID
		return nil
	})
	n, err := s.RetireAgentTypes([]string{"role_goal_judge"})
	if err != nil || n != 1 {
		t.Fatalf("RetireAgentTypes = %d, %v, want 1", n, err)
	}
	if cleared != "role_goal_judge" {
		t.Fatalf("clearTypeRefs got %q, want role_goal_judge", cleared)
	}
	got, err := s.GetAgentType("role_goal_judge")
	if err != nil || got != nil {
		t.Fatalf("retired type still present: %v, %v", got, err)
	}
	// A seeded type that is not retired survives.
	if kept, err := s.GetAgentType("build"); err != nil || kept == nil {
		t.Fatalf("build type lost: %v, %v", kept, err)
	}
	if _, err := s.DB().Collection(agentTypesCollection).CountDocuments(ctx,
		bson.D{{Key: "_id", Value: "role_goal_judge"}}); err != nil {
		t.Fatalf("count: %v", err)
	}
}

// AC-36 (sync half): cron_admin is an ordinary builtin-tool catalog row, written
// by SyncBuiltinTools with its declared default (false), so the capability
// plane can carry a per-agent override for it.
func TestSyncBuiltinTools_CronAdminDefaultOff(t *testing.T) {
	s := testStore(t)
	if err := s.SyncBuiltinTools([]nanoprotocol.BuiltinToolDef{
		{ID: "cron", Description: "Schedule jobs", DefaultEnabled: true},
		{ID: "cron_admin", Description: "Manage every scheduled task of this account", DefaultEnabled: false},
	}); err != nil {
		t.Fatalf("SyncBuiltinTools: %v", err)
	}
	tools, err := s.ListBuiltinTools()
	if err != nil {
		t.Fatalf("ListBuiltinTools: %v", err)
	}
	found := false
	for _, tool := range tools {
		if tool.ID != "cron_admin" {
			continue
		}
		found = true
		if tool.DefaultEnabled {
			t.Fatal("cron_admin default_enabled = true, want false")
		}
	}
	if !found {
		t.Fatal("cron_admin is not in admin_builtin_tools after a sync that announced it")
	}
}
