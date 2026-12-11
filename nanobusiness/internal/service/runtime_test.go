package service

import (
	"context"
	"errors"
	"testing"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
)

// "Not yours" and "not yet" are different answers. An agent writing before it
// acknowledged used to be told "not yours", which sent it looking for a task it
// already owned.
func TestCanWrite_AssignedIsNotAcknowledged(t *testing.T) {
	svc := &Service{}
	wf := &store.Workflow{ID: "wf_1", OrgID: "u:1"}
	task := &store.Task{ID: "wf_1:T1", State: store.TaskAssigned, Assignee: "agent:a"}

	err := svc.canWrite(context.Background(), "u:1", wf, task, "agent:a")
	if !errors.Is(err, ErrNotAcknowledged) {
		t.Fatalf("writing while assigned = %v, want not_acknowledged", err)
	}
	if errors.Is(err, ErrForbidden) {
		t.Fatalf("not_acknowledged also reports not_yours: %v", err)
	}

	err = svc.canWrite(context.Background(), "u:1", wf, task, "agent:b")
	if !errors.Is(err, ErrForbidden) {
		t.Fatalf("somebody else's task = %v, want forbidden", err)
	}
	if errors.Is(err, ErrNotAcknowledged) {
		t.Fatalf("not_yours also reports not_acknowledged: %v", err)
	}
}
