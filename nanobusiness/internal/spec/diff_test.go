package spec

import (
	"testing"
)

func TestDiff_AddRemoveChange(t *testing.T) {
	oldDoc := baseDoc()
	newDoc := clone(oldDoc)

	// change a task, add a role, remove one transition
	newDoc.BusinessUnit.Workflows[0].Tasks[0].Title = "改过的标题"
	newDoc.BusinessUnit.Roles = append(newDoc.BusinessUnit.Roles, Role{
		ID: "r2", Name: "第二个", Kind: "agent", Description: "agent", DefaultPrompt: "做",
	})
	newDoc.BusinessUnit.Workflows[1].Transitions = newDoc.BusinessUnit.Workflows[1].Transitions[:1]

	d := Compare(oldDoc.BusinessUnit, newDoc.BusinessUnit)

	if len(d.Added) != 1 || d.Added[0] != "role/r2" {
		t.Fatalf("added = %v", d.Added)
	}
	if len(d.Removed) != 1 || d.Removed[0] != "transition/W2/y2" {
		t.Fatalf("removed = %v", d.Removed)
	}
	var sawTask bool
	for _, ch := range d.Changed {
		if ch.Kind == "task" && ch.ID == "W1/T1" {
			sawTask = true
		}
		if ch.Kind == "workflow" && ch.ID == "W1" {
			t.Fatalf("parent workflow must not be reported for a task edit: %+v", ch)
		}
	}
	if !sawTask {
		t.Fatalf("task change missing: %+v", d.Changed)
	}
}

func TestDiff_SameDefinitionIsEmpty(t *testing.T) {
	bu := baseDoc().BusinessUnit
	d := Compare(bu, bu)
	if len(d.Added) != 0 || len(d.Removed) != 0 || len(d.Changed) != 0 {
		t.Fatalf("identical definitions differ: %+v", d)
	}
}

func TestDiff_OrderIsStable(t *testing.T) {
	oldDoc := baseDoc()
	newDoc := clone(oldDoc)
	newDoc.BusinessUnit.Roles = append(newDoc.BusinessUnit.Roles,
		Role{ID: "z", Name: "z", Kind: "human", Description: "z", DefaultPrompt: "z"},
		Role{ID: "a2", Name: "a", Kind: "human", Description: "a", DefaultPrompt: "a"},
	)
	d := Compare(oldDoc.BusinessUnit, newDoc.BusinessUnit)
	if len(d.Added) != 2 || d.Added[0] != "role/a2" || d.Added[1] != "role/z" {
		t.Fatalf("added not sorted: %v", d.Added)
	}
}
