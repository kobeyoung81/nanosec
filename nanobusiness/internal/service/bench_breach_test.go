package service

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
)

// benchBreachFixture builds `instances` running workflows with `perInstance`
// tasks each, all unfinished and unbreached: the shape the commitment sweep
// walks on a dev-sized backlog (3 924 tasks / 775 instances at the last
// measurement).
func benchBreachFixture(b *testing.B, instances, perInstance int) *Service {
	b.Helper()
	now := time.Date(2026, 12, 13, 8, 0, 0, 0, time.UTC)
	port := store.NewMemPort()
	st := store.New(port).WithClock(func() time.Time { return now })
	svc := (&Service{Now: func() time.Time { return now }}).WithPort(port)
	svc.Store.WithClock(func() time.Time { return now })
	running := make([]*store.Workflow, 0, instances)
	states := []string{store.TaskPending, store.TaskReady, store.TaskInProgress, store.TaskAwaitingHuman}
	for i := 0; i < instances; i++ {
		id := fmt.Sprintf("wf_%04d", i)
		wf := &store.Workflow{
			ID: id, OrgID: "u:1", BUID: "bu", WorkflowID: "flow",
			VersionID: "v1", State: "running", StartedAt: now.Add(-24 * time.Hour),
		}
		if err := st.CreateWorkflow(wf); err != nil {
			b.Fatal(err)
		}
		running = append(running, wf)
		for j := 0; j < perInstance; j++ {
			task := &store.Task{
				ID: fmt.Sprintf("%s:T%03d", id, j), WorkflowID: id,
				Key: fmt.Sprintf("T%03d", j), State: states[j%len(states)],
				UpdatedAt: now, Assignee: "agent:a",
			}
			if err := st.CreateTask(task); err != nil {
				b.Fatal(err)
			}
		}
	}
	svc.instances = func(context.Context) ([]*store.Workflow, error) { return running, nil }
	svc.seams = &seams{
		Spec: func(context.Context, *store.Workflow) (spec.Workflow, error) {
			return spec.Workflow{ID: "flow", Tasks: []spec.Task{{ID: "T000", Grant: "role:worker"}}}, nil
		},
	}
	return svc
}

// BenchmarkBreachCommitments measures one commitment pass over the dev-sized
// backlog. The number that matters for AC-1 is B/op: the pass used to decode
// every candidate and every instance on each tick, which is what produced the
// spike the review measured.
func BenchmarkBreachCommitments(b *testing.B) {
	svc := benchBreachFixture(b, 775, 5) // 3 875 tasks, 775 instances
	ctx := context.Background()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		svc.breachCommitments(ctx)
	}
}

// BenchmarkBreachCommitmentsLarge is the same pass over twice the backlog. The
// bounded page means B/op must stay in the same band as the smaller run; a
// per-tick full read would double it with the data.
func BenchmarkBreachCommitmentsLarge(b *testing.B) {
	svc := benchBreachFixture(b, 1550, 5) // 7 750 tasks, 1 550 instances
	ctx := context.Background()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		svc.breachCommitments(ctx)
	}
}
