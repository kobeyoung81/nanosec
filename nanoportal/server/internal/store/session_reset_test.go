package store

import (
	"context"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// A rebuilt agent has no in-flight turn, so every turn_running it left in the
// projection is stale. The reset is scoped to one agent and must not touch
// another agent's rows.
func TestResetTurnRunning_ClearsOnlyThatAgentsSessions(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	coll := st.DB().Collection(sessionsCollection)
	now := time.Now().UTC()

	rows := []any{
		bson.D{{Key: "_id", Value: "web:a:v1"}, {Key: "agent_id", Value: "agent-1"}, {Key: "turn_running", Value: true}, {Key: "turn_updated_at", Value: now}, {Key: "updated_at", Value: now}},
		bson.D{{Key: "_id", Value: "web:b:v1"}, {Key: "agent_id", Value: "agent-1"}, {Key: "turn_running", Value: true}, {Key: "turn_updated_at", Value: now}, {Key: "updated_at", Value: now}},
		bson.D{{Key: "_id", Value: "web:c:v1"}, {Key: "agent_id", Value: "agent-1"}, {Key: "turn_running", Value: false}, {Key: "updated_at", Value: now}},
		bson.D{{Key: "_id", Value: "web:d:v1"}, {Key: "agent_id", Value: "agent-2"}, {Key: "turn_running", Value: true}, {Key: "turn_updated_at", Value: now}, {Key: "updated_at", Value: now}},
	}
	if _, err := coll.InsertMany(ctx, rows); err != nil {
		t.Fatalf("insert: %v", err)
	}

	n, err := st.ResetTurnRunning(ctx, "agent-1")
	if err != nil {
		t.Fatalf("reset: %v", err)
	}
	if n != 2 {
		t.Fatalf("reset = %d rows, want 2", n)
	}

	running, err := coll.CountDocuments(ctx, bson.D{{Key: "agent_id", Value: "agent-1"}, {Key: "turn_running", Value: true}})
	if err != nil {
		t.Fatalf("count: %v", err)
	}
	if running != 0 {
		t.Fatalf("agent-1 still has %d running sessions", running)
	}

	other, err := coll.CountDocuments(ctx, bson.D{{Key: "agent_id", Value: "agent-2"}, {Key: "turn_running", Value: true}})
	if err != nil {
		t.Fatalf("count other: %v", err)
	}
	if other != 1 {
		t.Fatalf("agent-2 running = %d, want 1 (untouched)", other)
	}
}

func TestResetTurnRunning_RequiresAnAgent(t *testing.T) {
	st := testStore(t)
	if _, err := st.ResetTurnRunning(context.Background(), ""); err == nil {
		t.Fatal("empty agent id was accepted")
	}
}
