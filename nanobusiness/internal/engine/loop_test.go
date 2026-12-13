package engine

import (
	"os"
	"testing"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
)

func loadFixture(t *testing.T, name string) spec.BusinessUnit {
	t.Helper()
	raw, err := os.ReadFile("../spec/testdata/" + name + ".bu.json")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := spec.Decode(raw)
	if err != nil {
		t.Fatal(err)
	}
	return doc.BusinessUnit
}

func TestLoop_MinimalReachesEndAndIsMet(t *testing.T) {
	bu := loadFixture(t, "minimal")
	loop := NewLoop(bu.Workflows[0])
	events, err := loop.Run("cli")
	if err != nil {
		t.Fatal(err)
	}
	if !loop.Completed() {
		t.Fatalf("not completed; events %+v", events)
	}
	want := []string{"workflow.started", "task.ready", "task.completed", "workflow.completed"}
	if len(events) != len(want) {
		t.Fatalf("want %d events, got %d: %+v", len(want), len(events), events)
	}
	for i, typ := range want {
		if events[i].Type != typ {
			t.Fatalf("event %d is %s, want %s", i, events[i].Type, typ)
		}
	}
	if !loop.Completed() {
		t.Fatal("the run did not reach the end")
	}
}

func TestLoop_JoinAllWaitsForEveryArrival(t *testing.T) {
	wf := spec.Workflow{
		ID: "j", Name: "j", Description: "j",
		Tasks: []spec.Task{
			{ID: "A", Grant: "role:r"},
			{ID: "B", Grant: "role:r"},
			{ID: "T", Grant: "role:r", Join: &spec.Join{Strategy: "all"}},
		},
		Transitions: []spec.Transition{
			{ID: "start", On: spec.EventPattern{Type: "workflow.started"}, Activate: "A"},
			{ID: "start2", On: spec.EventPattern{Type: "workflow.started"}, Activate: "B"},
			{ID: "a", On: spec.EventPattern{Type: "task.completed", Node: "A", Outcome: "done"}, Activate: "T"},
			{ID: "b", On: spec.EventPattern{Type: "task.completed", Node: "B", Outcome: "done"}, Activate: "T"},
			{ID: "end", On: spec.EventPattern{Type: "task.completed", Node: "T", Outcome: "done"}, Activate: spec.End},
		},
	}
	l := NewLoop(wf)
	l.append("workflow.started", "", "", "start", "t")

	l.tasks["A"].state = store.TaskInProgress
	l.append("task.completed", "A", "done", "A", "t")
	if l.tasks["T"].state != store.TaskPending {
		t.Fatalf("T became %s after one arrival", l.tasks["T"].state)
	}
	l.tasks["B"].state = store.TaskInProgress
	l.append("task.completed", "B", "done", "B", "t")
	if l.tasks["T"].state != store.TaskReady {
		t.Fatalf("T is %s after both arrivals", l.tasks["T"].state)
	}
}
