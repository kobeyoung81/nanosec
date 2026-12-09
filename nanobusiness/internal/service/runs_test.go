package service

import (
	"reflect"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestRunFilterDoc_State(t *testing.T) {
	cases := []struct {
		name  string
		state string
		want  any
		set   bool
	}{
		{"running is neither finished nor cancelled", "running", bson.M{"$nin": []string{"completed", "cancelled"}}, true},
		{"completed exact", "completed", "completed", true},
		{"cancelled exact", "cancelled", "cancelled", true},
		{"empty means all", "", nil, false},
		{"all means all", "all", nil, false},
		{"bogus means all", "bogus", nil, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			doc := runFilterDoc(RunsQuery{OrgID: "u:1", State: c.state})
			got, ok := doc["state"]
			if ok != c.set {
				t.Fatalf("state set = %v, want %v (%#v)", ok, c.set, got)
			}
			if !c.set {
				return
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Fatalf("state = %#v, want %#v", got, c.want)
			}
		})
	}
}

func TestRunFilterDoc_KeepsSearchWithState(t *testing.T) {
	doc := runFilterDoc(RunsQuery{OrgID: "u:1", State: "running", Q: "wf_1"})
	if _, ok := doc["state"]; !ok {
		t.Fatalf("state filter dropped when q is set: %#v", doc)
	}
	clauses, ok := doc["$or"].([]bson.M)
	if !ok || len(clauses) != 3 {
		t.Fatalf("$or = %#v", doc["$or"])
	}
}

func TestRunFilterDoc_QuotesTheSearch(t *testing.T) {
	doc := runFilterDoc(RunsQuery{OrgID: "u:1", Q: "wf.*"})
	clauses, ok := doc["$or"].([]bson.M)
	if !ok || len(clauses) != 3 {
		t.Fatalf("$or = %#v", doc["$or"])
	}
	pattern, _ := clauses[0]["_id"].(bson.M)
	if pattern["$regex"] != `wf\.\*` {
		t.Fatalf("regex = %#v", pattern["$regex"])
	}
}

func TestNormalizeRunsLimit(t *testing.T) {
	if got := NormalizeRunsLimit(0); got != 50 {
		t.Fatalf("default = %d", got)
	}
	if got := NormalizeRunsLimit(20); got != 20 {
		t.Fatalf("page = %d", got)
	}
	if got := NormalizeRunsLimit(1000); got != 100 {
		t.Fatalf("ceiling = %d", got)
	}
}
