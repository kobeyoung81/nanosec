package service

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
)

// countingPort counts the two kinds of read a sweep can make. Everything else is
// the real in-memory backend, promoted from the embedded pointer.
type countingPort struct {
	*store.MemPort
	mu             sync.Mutex
	listTasksCalls int
	sweepCalls     int
	pageMax        int
}

func (p *countingPort) ListTasks(match func(*store.Task) bool) []*store.Task {
	p.mu.Lock()
	p.listTasksCalls++
	p.mu.Unlock()
	return p.MemPort.ListTasks(match)
}

func (p *countingPort) SweepTasks(q store.TaskSweep) ([]*store.Task, error) {
	p.mu.Lock()
	p.sweepCalls++
	p.mu.Unlock()
	return p.MemPort.SweepTasks(q)
}

// SweepTasksAfter is the bounded page the commitment sweep uses now; it counts
// as one sweep read so the "one read per responsibility" guard still holds.
func (p *countingPort) SweepTasksAfter(q store.TaskSweep, afterID string, limit int) ([]*store.Task, error) {
	p.mu.Lock()
	p.sweepCalls++
	p.mu.Unlock()
	rows, err := p.MemPort.SweepTasksAfter(q, afterID, limit)
	p.mu.Lock()
	if len(rows) > p.pageMax {
		p.pageMax = len(rows)
	}
	p.mu.Unlock()
	return rows, err
}

func (p *countingPort) counts() (list, sweep int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.listTasksCalls, p.sweepCalls
}

// tickScaleFixture builds `instances` running workflows with ten tasks each. The
// point is the shape, not the content: if any sweep goes back to reading every
// task, the counts below move with the instance count.
func tickScaleFixture(t *testing.T, instances int) (*Service, *countingPort) {
	t.Helper()
	now := time.Date(2026, 12, 13, 8, 0, 0, 0, time.UTC)
	port := &countingPort{MemPort: store.NewMemPort()}
	st := store.New(port).WithClock(func() time.Time { return now })
	svc := (&Service{Now: func() time.Time { return now }}).WithPort(port)
	svc.Store.WithClock(func() time.Time { return now })
	states := []string{store.TaskPending, store.TaskReady, store.TaskCompleted}
	running := make([]*store.Workflow, 0, instances)
	for i := 0; i < instances; i++ {
		id := fmt.Sprintf("wf_%d", i)
		wf := &store.Workflow{
			ID: id, OrgID: "u:1", BUID: "bu", WorkflowID: "flow",
			VersionID: "v1", State: "running", StartedAt: now.Add(-24 * time.Hour),
		}
		if err := st.CreateWorkflow(wf); err != nil {
			t.Fatal(err)
		}
		running = append(running, wf)
		for j := 0; j < 10; j++ {
			task := &store.Task{
				ID: fmt.Sprintf("%s:T%d", id, j), WorkflowID: id,
				Key: fmt.Sprintf("T%d", j), State: states[j%len(states)], UpdatedAt: now,
			}
			if err := st.CreateTask(task); err != nil {
				t.Fatal(err)
			}
		}
	}
	svc.instances = func(context.Context) ([]*store.Workflow, error) { return running, nil }
	svc.seams = &seams{
		Spec: func(context.Context, *store.Workflow) (spec.Workflow, error) {
			return spec.Workflow{ID: "flow", Tasks: []spec.Task{{ID: "T0", Grant: "role:worker"}}}, nil
		},
	}
	return svc, port
}

// The regression guard: a tick must not read the task table to filter in Go.
// Reverting breachCommitments to ListTasks makes listTasksCalls jump to the
// instance count.
func TestTick_DoesNotScanTheTaskTable(t *testing.T) {
	svc, port := tickScaleFixture(t, 40)

	svc.Tick(context.Background())

	list, sweep := port.counts()
	if list != 0 {
		t.Fatalf("Tick read the whole task table %d times, want 0", list)
	}
	// two lease scans + commitment candidates + dispatch retry
	if sweep != 4 {
		t.Fatalf("Tick made %d sweep reads, want 4", sweep)
	}
}

// The sweep count must not follow the number of running instances either: that
// is the multiplication the batch removes.
func TestTick_SweepCountIsIndependentOfInstances(t *testing.T) {
	small, smallPort := tickScaleFixture(t, 40)
	big, bigPort := tickScaleFixture(t, 80)

	small.Tick(context.Background())
	big.Tick(context.Background())

	_, smallSweeps := smallPort.counts()
	_, bigSweeps := bigPort.counts()
	if smallSweeps != 4 || bigSweeps != 4 {
		t.Fatalf("sweep reads = %d (40 instances) and %d (80 instances), want 4 and 4", smallSweeps, bigSweeps)
	}
	if list, _ := bigPort.counts(); list != 0 {
		t.Fatalf("80-instance tick read the whole task table %d times, want 0", list)
	}
}

// The candidate set is walked in pages: one tick hands on the cursor and leaves
// the rest to the next, so a 5 s window never carries the whole backlog.
func TestTick_BreachBatchesItsCandidates(t *testing.T) {
	svc, port := tickScaleFixture(t, 3)
	// 3 instances x 10 tasks plus enough extras to cross sweepBatch, so a single
	// tick cannot consume the set whatever order the ids come back in.
	for i := 0; i < sweepBatch+50; i++ {
		if err := svc.Store.CreateTask(&store.Task{
			ID: fmt.Sprintf("wf_0:X%04d", i), WorkflowID: "wf_0",
			Key: fmt.Sprintf("X%04d", i), State: store.TaskPending, UpdatedAt: svc.Now(),
		}); err != nil {
			t.Fatal(err)
		}
	}

	svc.Tick(context.Background())
	if svc.breachCursor == "" {
		t.Fatalf("one tick consumed the whole set; expected a cursor (page size %d)", sweepBatch)
	}
	ticks := 1
	for svc.breachCursor != "" && ticks < 20 {
		svc.Tick(context.Background())
		ticks++
	}
	if svc.breachCursor != "" {
		t.Fatalf("the cursor never wrapped after %d ticks", ticks)
	}
	port.mu.Lock()
	page := port.pageMax
	sweeps := port.sweepCalls
	port.mu.Unlock()
	if page > sweepBatch {
		t.Fatalf("one page returned %d rows, want <= %d", page, sweepBatch)
	}
	if sweeps < ticks {
		t.Fatalf("sweep reads = %d for %d ticks", sweeps, ticks)
	}
}
