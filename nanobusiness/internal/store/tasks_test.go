package store

import (
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestTaskFilterDoc_ScopesByOrgAndBU(t *testing.T) {
	doc := taskFilterDoc(TaskFilter{OrgID: "u:1", BUID: "bu-a"})
	if doc["org_id"] != "u:1" || doc["bu_id"] != "bu-a" {
		t.Fatalf("filter = %#v", doc)
	}
	if _, ok := doc["state"]; ok {
		t.Fatalf("empty states should not add a clause: %#v", doc)
	}
}

func TestTaskFilterDoc_StatesAssigneeOverdue(t *testing.T) {
	doc := taskFilterDoc(TaskFilter{
		OrgID:    "u:1",
		States:   []string{TaskReady, TaskInProgress},
		Assignee: "u:2",
		Overdue:  true,
	})
	states, ok := doc["state"].(bson.M)
	if !ok {
		t.Fatalf("state clause = %#v", doc["state"])
	}
	list, ok := states["$in"].([]string)
	if !ok || len(list) != 2 {
		t.Fatalf("$in = %#v", states["$in"])
	}
	if doc["assignee"] != "u:2" {
		t.Fatalf("assignee = %#v", doc["assignee"])
	}
	if _, ok := doc["breached_at"]; !ok {
		t.Fatalf("overdue did not add breached_at: %#v", doc)
	}
}

func TestNormalizeTaskLimit(t *testing.T) {
	cases := []struct{ in, want int }{{0, 50}, {-1, 50}, {10, 10}, {200, 200}, {201, 200}, {9999, 200}}
	for _, c := range cases {
		if got := NormalizeTaskLimit(c.in); got != c.want {
			t.Fatalf("NormalizeTaskLimit(%d) = %d, want %d", c.in, got, c.want)
		}
	}
}

func TestTaskFilterDoc_QuotesTheSearch(t *testing.T) {
	doc := taskFilterDoc(TaskFilter{OrgID: "u:1", Q: "R3.*"})
	clauses, ok := doc["$or"].([]bson.M)
	if !ok || len(clauses) != 2 {
		t.Fatalf("$or = %#v", doc["$or"])
	}
	pattern, _ := clauses[0]["task_key"].(bson.M)
	if pattern["$regex"] != `R3\.\*` {
		t.Fatalf("regex = %#v, want the needle quoted", pattern["$regex"])
	}
	if pattern["$options"] != "i" {
		t.Fatalf("options = %#v", pattern["$options"])
	}
}
