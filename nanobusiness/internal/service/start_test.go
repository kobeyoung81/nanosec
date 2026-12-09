package service

import (
	"reflect"
	"testing"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
)

// TestStartTasks pins both shapes: a definition that names its entry with a
// workflow.started transition, and an older one that relies on "no inbound edge".
func TestStartTasks(t *testing.T) {
	explicit := spec.Workflow{
		Tasks: []spec.Task{{ID: "T1"}, {ID: "T2"}},
		Transitions: []spec.Transition{
			{ID: "t1", On: spec.EventPattern{Type: "workflow.started"}, Activate: "T1"},
			{ID: "t2", On: spec.EventPattern{Type: "task.completed", Node: "T1", Outcome: "done"}, Activate: "T2"},
			{ID: "t3", On: spec.EventPattern{Type: "task.completed", Node: "T2", Outcome: "approved"}, Activate: spec.End},
		},
	}
	if got := startTasks(explicit); !reflect.DeepEqual(got, []string{"T1"}) {
		t.Fatalf("explicit entry = %v", got)
	}

	implicit := spec.Workflow{
		Tasks: []spec.Task{{ID: "A"}, {ID: "B"}},
		Transitions: []spec.Transition{
			{ID: "x", On: spec.EventPattern{Type: "task.completed", Node: "A", Outcome: "done"}, Activate: "B"},
		},
	}
	if got := startTasks(implicit); !reflect.DeepEqual(got, []string{"A"}) {
		t.Fatalf("implicit entry = %v", got)
	}
}
