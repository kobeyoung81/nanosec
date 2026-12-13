package service

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
)

// specCalls counts definition reads and can return an error, which is what the
// cache tests need: "one load per version" and "a load error is retried".
type specCalls struct {
	calls atomic.Int64
	spec  spec.Workflow
	err   error
}

func (c *specCalls) load(context.Context, *store.Workflow) (spec.Workflow, error) {
	c.calls.Add(1)
	return c.spec, c.err
}

// commitmentFixture is `instances` running workflows sharing one version, each
// with one pending task, so the sweep has candidates and a version to read.
func commitmentFixture(t *testing.T, wfSpec spec.Workflow, instances int) (*Service, *specCalls) {
	t.Helper()
	now := time.Date(2026, 12, 13, 8, 0, 0, 0, time.UTC)
	port := store.NewMemPort()
	st := store.New(port).WithClock(func() time.Time { return now })
	svc := (&Service{Now: func() time.Time { return now }}).WithPort(port)
	svc.Store.WithClock(func() time.Time { return now })
	running := make([]*store.Workflow, 0, instances)
	for i := 0; i < instances; i++ {
		id := fmt.Sprintf("wf_%d", i)
		wf := &store.Workflow{
			ID: id, OrgID: "u:1", BUID: "bu", WorkflowID: "flow",
			VersionID: "v1", State: "running", StartedAt: now.Add(-time.Hour),
		}
		if err := st.CreateWorkflow(wf); err != nil {
			t.Fatal(err)
		}
		running = append(running, wf)
		if err := st.CreateTask(&store.Task{
			ID: id + ":T1", WorkflowID: id, Key: "T1",
			State: store.TaskPending, UpdatedAt: now,
		}); err != nil {
			t.Fatal(err)
		}
	}
	svc.instances = func(context.Context) ([]*store.Workflow, error) { return running, nil }
	calls := &specCalls{spec: wfSpec}
	svc.seams = &seams{Spec: calls.load}
	return svc, calls
}

func TestCommitmentTables_LoadsEachVersionOnce(t *testing.T) {
	svc, calls := commitmentFixture(t, spec.Workflow{
		ID:    "flow",
		Tasks: []spec.Task{{ID: "T1", Grant: "role:worker", Commitment: &spec.Commit{Due: "PT1M"}}},
	}, 3)
	// Three instances, one shared version: the definition must be read once, even
	// across two ticks.
	svc.breachCommitments(context.Background())
	svc.breachCommitments(context.Background())
	if got := calls.calls.Load(); got != 1 {
		t.Fatalf("definition reads = %d, want 1 (three instances, one version)", got)
	}
}

func TestCommitmentTables_NegativeResultIsCached(t *testing.T) {
	svc, calls := commitmentFixture(t, spec.Workflow{}, 2)
	calls.err = ErrNotPublished
	svc.breachCommitments(context.Background())
	svc.breachCommitments(context.Background())
	if got := calls.calls.Load(); got != 1 {
		t.Fatalf("definition reads = %d, want 1: a version that does not exist is a cacheable answer", got)
	}
}

func TestCommitmentTables_LoadErrorIsNotCached(t *testing.T) {
	svc, calls := commitmentFixture(t, spec.Workflow{}, 1)
	calls.err = errors.New("mongo is down")
	svc.breachCommitments(context.Background())
	if got := calls.calls.Load(); got != 1 {
		t.Fatalf("definition reads = %d, want 1", got)
	}
	// The second tick must try again: an error is not an answer.
	calls.err = nil
	calls.spec = spec.Workflow{ID: "flow"}
	svc.breachCommitments(context.Background())
	if got := calls.calls.Load(); got != 2 {
		t.Fatalf("definition reads = %d, want 2: a load error must not be cached", got)
	}
}

func TestVersionCommitments_EvictsOldest(t *testing.T) {
	cache := newVersionCommitments(2)
	first := tableOf(spec.Workflow{Tasks: []spec.Task{{ID: "T1", Commitment: &spec.Commit{Due: "PT1M"}}}})
	cache.put("v1", first)
	cache.put("v2", nil)
	if _, ok := cache.get("v1"); !ok {
		t.Fatal("v1 evicted too early")
	}
	cache.put("v3", nil)
	if _, ok := cache.get("v1"); ok {
		t.Fatal("v1 is still cached: the oldest entry must be the one evicted")
	}
	for _, id := range []string{"v2", "v3"} {
		if _, ok := cache.get(id); !ok {
			t.Fatalf("%s missing after the eviction of v1", id)
		}
	}
	// A negative entry stays a negative entry.
	if table, ok := cache.get("v2"); !ok || table != nil {
		t.Fatalf("v2 = (%v, %v), want (nil, true)", table, ok)
	}
}

func TestCommitmentTable_SkipsUnparsableDue(t *testing.T) {
	table := tableOf(spec.Workflow{Tasks: []spec.Task{
		{ID: "A", Commitment: &spec.Commit{Due: "soon"}},
		{ID: "B", Commitment: &spec.Commit{}},
		{ID: "C"},
		{ID: "D", Commitment: &spec.Commit{Due: "PT1M"}},
	}})
	if len(table.due) != 1 {
		t.Fatalf("table has %d entries, want only the parsable one: %v", len(table.due), table.due)
	}
	if _, ok := table.due["D"]; !ok {
		t.Fatalf("D missing: %v", table.due)
	}
}

func TestCommitmentTable_BreachedAnchorsOnTheInstanceStart(t *testing.T) {
	table := tableOf(spec.Workflow{Tasks: []spec.Task{{ID: "T1", Commitment: &spec.Commit{Due: "PT1M"}}}})
	start := time.Date(2026, 12, 13, 8, 0, 0, 0, time.UTC)
	if table.breached("T1", start, start.Add(30*time.Second)) {
		t.Fatal("breached before the due date")
	}
	if !table.breached("T1", start, start.Add(time.Minute)) {
		t.Fatal("not breached at the due date")
	}
	if table.breached("T2", start, start.Add(time.Hour)) {
		t.Fatal("a key without a commitment can never breach")
	}
	if table.breached("T1", time.Time{}, start.Add(time.Hour)) {
		t.Fatal("a zero start never breaches: parseDue re-anchors on now")
	}
	var none *commitmentTable
	if none.breached("T1", start, start.Add(time.Hour)) {
		t.Fatal("a nil table (version unknown) must not breach")
	}
}

// Extracting the duration must not change what parseDue answers, including the
// cases it rejects.
func TestParseDueOffset_MatchesParseDue(t *testing.T) {
	from := time.Date(2026, 12, 13, 8, 0, 0, 0, time.UTC)
	for _, in := range []string{"P1D", "PT1M", "PT1H30M", "1天", "0", "soon", "", "PT0S", "P2DT3H"} {
		t.Run(in, func(t *testing.T) {
			offset, ok := parseDueOffset(in)
			want, wantOK := parseDue(in, from)
			if ok != wantOK {
				t.Fatalf("ok = %v, want %v", ok, wantOK)
			}
			if !ok {
				return
			}
			if got := from.Add(offset); !got.Equal(want) {
				t.Fatalf("from+offset = %v, want %v", got, want)
			}
		})
	}
}

// A Service built as a literal (every test fixture does this) may reach the
// cache before New/WithPort initialised it. A nil cache must behave like a miss
// on read and a no-op on write, not panic.
func TestVersionCommitments_NilCacheIsInert(t *testing.T) {
	var cache *versionCommitments
	cache.put("v1", nil)
	if _, ok := cache.get("v1"); ok {
		t.Fatal("a nil cache must not answer a hit")
	}
	svc := &Service{}
	if svc.commitments != nil {
		t.Fatal("fixture is wrong")
	}
	if svc.commitmentCache() == nil {
		t.Fatal("commitmentCache must build the cache on first use")
	}
}

// The candidate query is the union of four states, and dropping any one of them
// silently disables commitment breaches for it. Table-driven over the states so
// the union cannot shrink unnoticed.
func TestTick_BreachCoversEveryUnfinishedState(t *testing.T) {
	now := time.Date(2026, 12, 13, 8, 0, 0, 0, time.UTC)
	states := map[string]string{
		"T_ready":    store.TaskReady,
		"T_progress": store.TaskInProgress,
		"T_pending":  store.TaskPending,
		"T_human":    store.TaskAwaitingHuman,
	}
	port := store.NewMemPort()
	st := store.New(port).WithClock(func() time.Time { return now })
	wf := &store.Workflow{
		ID: "wf_1", OrgID: "u:1", BUID: "bu", WorkflowID: "flow",
		VersionID: "v1", State: "running", StartedAt: now.Add(-time.Hour),
	}
	if err := st.CreateWorkflow(wf); err != nil {
		t.Fatal(err)
	}
	defs := make([]spec.Task, 0, len(states))
	for key, state := range states {
		if err := st.CreateTask(&store.Task{
			ID: "wf_1:" + key, WorkflowID: "wf_1", Key: key,
			State: state, UpdatedAt: now,
		}); err != nil {
			t.Fatal(err)
		}
		defs = append(defs, spec.Task{ID: key, Grant: "role:worker", Commitment: &spec.Commit{Due: "PT1M"}})
	}
	svc := (&Service{Now: func() time.Time { return now }}).WithPort(port)
	svc.Store.WithClock(func() time.Time { return now })
	svc.instances = func(context.Context) ([]*store.Workflow, error) {
		return []*store.Workflow{wf}, nil
	}
	svc.seams = &seams{
		Spec: func(context.Context, *store.Workflow) (spec.Workflow, error) {
			return spec.Workflow{ID: "flow", Tasks: defs}, nil
		},
	}

	svc.breachCommitments(context.Background())

	hit := map[string]int{}
	for _, ev := range st.Events("wf_1") {
		if ev.Type == "commitment.breached" {
			hit[ev.Node]++
		}
	}
	for key := range states {
		if hit[key] != 1 {
			t.Fatalf("%s: commitment.breached events = %d, want 1 (all four unfinished states are candidates)", key, hit[key])
		}
	}
	if len(hit) != len(states) {
		t.Fatalf("breached nodes = %v, want exactly %d", hit, len(states))
	}
}
