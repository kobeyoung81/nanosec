package store

import (
	"reflect"
	"sort"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// The two implementations must select the same rows: Doc builds the predicate
// Mongo answers from an index, Match applies it to one in-memory task. A field
// that appears in one and not the other is a silent behaviour split between
// production and the tests, so every case below asserts both.
func TestTaskSweep_Doc(t *testing.T) {
	at := time.Date(2026, 12, 13, 8, 0, 0, 0, time.UTC)
	cases := []struct {
		name string
		q    TaskSweep
		want bson.M
	}{
		{
			name: "states",
			q:    TaskSweep{States: []string{"ready", "pending"}},
			want: bson.M{"state": bson.M{"$in": []string{"ready", "pending"}}},
		},
		{
			name: "no state matches nothing",
			q:    TaskSweep{},
			want: bson.M{"state": bson.M{"$in": []string{}}},
		},
		{
			name: "lease bound",
			q:    TaskSweep{States: []string{"assigned"}, LeaseBefore: &at},
			want: bson.M{
				"state":       bson.M{"$in": []string{"assigned"}},
				"lease_until": bson.M{"$lte": at},
			},
		},
		{
			name: "stalled not set",
			q:    TaskSweep{States: []string{"in_progress"}, StalledNotSet: true},
			want: bson.M{
				"state":   bson.M{"$in": []string{"in_progress"}},
				"stalled": bson.M{"$ne": true},
			},
		},
		{
			name: "no breach yet",
			q:    TaskSweep{States: []string{"ready"}, NoBreach: true},
			want: bson.M{
				"state":       bson.M{"$in": []string{"ready"}},
				"breached_at": nil,
			},
		},
		{
			name: "not dispatched",
			q:    TaskSweep{States: []string{"ready"}, NotDispatched: true},
			want: bson.M{
				"state":         bson.M{"$in": []string{"ready"}},
				"dispatched_at": nil,
			},
		},
		{
			name: "dispatch error is a non-empty string",
			q:    TaskSweep{States: []string{"ready"}, DispatchError: true},
			want: bson.M{
				"state":          bson.M{"$in": []string{"ready"}},
				"dispatch_error": bson.M{"$type": "string", "$ne": ""},
			},
		},
		{
			name: "failures below",
			q:    TaskSweep{States: []string{"ready"}, FailuresBelow: 5},
			want: bson.M{
				"state":             bson.M{"$in": []string{"ready"}},
				"dispatch_failures": bson.M{"$not": bson.M{"$gte": 5}},
			},
		},
		{
			name: "updated before",
			q:    TaskSweep{States: []string{"ready"}, UpdatedBefore: &at},
			want: bson.M{
				"state":      bson.M{"$in": []string{"ready"}},
				"updated_at": bson.M{"$lte": at},
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.q.Doc(); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("Doc() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestTaskSweep_Match(t *testing.T) {
	at := time.Date(2026, 12, 13, 8, 0, 0, 0, time.UTC)
	before := at.Add(-time.Minute)
	after := at.Add(time.Minute)
	// full is every field the sweeps can ask about, in the state least likely to
	// match: no clause may be satisfied by accident.
	full := func() *Task {
		lease := after
		breached := before
		dispatched := before
		return &Task{
			State:            TaskReady,
			LeaseUntil:       &lease,
			Stalled:          true,
			BreachedAt:       &breached,
			DispatchedAt:     &dispatched,
			DispatchError:    "",
			DispatchFailures: 5,
			UpdatedAt:        after,
		}
	}

	cases := []struct {
		name string
		q    TaskSweep
		task *Task
		want bool
	}{
		{"state in", TaskSweep{States: []string{"ready"}}, full(), true},
		{"state out", TaskSweep{States: []string{"pending"}}, full(), false},
		{"no state matches nothing", TaskSweep{}, full(), false},
		{
			"lease due", TaskSweep{States: []string{"ready"}, LeaseBefore: &at},
			func() *Task { x := full(); x.LeaseUntil = &before; return x }(), true,
		},
		{
			"lease still running", TaskSweep{States: []string{"ready"}, LeaseBefore: &at},
			func() *Task { x := full(); x.LeaseUntil = &after; return x }(), false,
		},
		{
			"lease missing", TaskSweep{States: []string{"ready"}, LeaseBefore: &at},
			func() *Task { x := full(); x.LeaseUntil = nil; return x }(), false,
		},
		{
			"stalled false passes the not-set clause", TaskSweep{States: []string{"ready"}, StalledNotSet: true},
			func() *Task { x := full(); x.Stalled = false; return x }(), true,
		},
		{"stalled true fails it", TaskSweep{States: []string{"ready"}, StalledNotSet: true}, full(), false},
		{
			"no breach passes when breached_at is nil", TaskSweep{States: []string{"ready"}, NoBreach: true},
			func() *Task { x := full(); x.BreachedAt = nil; return x }(), true,
		},
		{"breached already", TaskSweep{States: []string{"ready"}, NoBreach: true}, full(), false},
		{
			"not dispatched passes when dispatched_at is nil", TaskSweep{States: []string{"ready"}, NotDispatched: true},
			func() *Task { x := full(); x.DispatchedAt = nil; return x }(), true,
		},
		{"already dispatched", TaskSweep{States: []string{"ready"}, NotDispatched: true}, full(), false},
		{
			"empty dispatch error does not pass", TaskSweep{States: []string{"ready"}, DispatchError: true}, full(), false,
		},
		{
			"non-empty dispatch error passes", TaskSweep{States: []string{"ready"}, DispatchError: true},
			func() *Task { x := full(); x.DispatchError = "agent offline"; return x }(), true,
		},
		{
			"failures below the bound passes", TaskSweep{States: []string{"ready"}, FailuresBelow: 5},
			func() *Task { x := full(); x.DispatchFailures = 4; return x }(), true,
		},
		{"failures at the bound fails", TaskSweep{States: []string{"ready"}, FailuresBelow: 5}, full(), false},
		{
			"failures zero counts as below", TaskSweep{States: []string{"ready"}, FailuresBelow: 5},
			func() *Task { x := full(); x.DispatchFailures = 0; return x }(), true,
		},
		{
			"updated just before the bound passes", TaskSweep{States: []string{"ready"}, UpdatedBefore: &at},
			func() *Task { x := full(); x.UpdatedAt = before; return x }(), true,
		},
		{"updated after the bound fails", TaskSweep{States: []string{"ready"}, UpdatedBefore: &at}, full(), false},
		{"updated equal passes", TaskSweep{States: []string{"ready"}, UpdatedBefore: &at},
			func() *Task { x := full(); x.UpdatedAt = at; return x }(), true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.q.Match(tc.task); got != tc.want {
				t.Fatalf("Match() = %v, want %v", got, tc.want)
			}
		})
	}
}

// Four production shapes, one fixture: each query selects what the old Go
// predicate selected, and nothing else. The overlap between the silence scan and
// the commitment candidates is real (an in-progress task with a due commitment
// is both) and is asserted here rather than papered over.
func TestMemPort_SweepTasks_FourProductionShapes(t *testing.T) {
	now := time.Date(2026, 12, 13, 8, 0, 0, 0, time.UTC)
	past := now.Add(-time.Minute)
	breached := past
	port := NewMemPort()
	insert := func(t *testing.T, id, state string, mutate func(*Task)) {
		t.Helper()
		task := &Task{ID: id, WorkflowID: "wf_1", Key: id, State: state, UpdatedAt: past.Add(-time.Hour)}
		if mutate != nil {
			mutate(task)
		}
		if err := port.InsertTask(task); err != nil {
			t.Fatal(err)
		}
	}
	insert(t, "ack", TaskAssigned, func(x *Task) { x.LeaseUntil = &past })
	insert(t, "silent", TaskInProgress, func(x *Task) { x.LeaseUntil = &past })
	insert(t, "marked", TaskInProgress, func(x *Task) {
		x.LeaseUntil = &past
		x.Stalled = true
	})
	insert(t, "open", TaskPending, nil)
	insert(t, "breached", TaskReady, func(x *Task) { x.BreachedAt = &breached })
	insert(t, "retry", TaskReady, func(x *Task) {
		x.DispatchError = "agent offline"
		x.DispatchFailures = 1
		x.UpdatedAt = now.Add(-31 * time.Second)
	})

	ids := func(q TaskSweep) []string {
		t.Helper()
		tasks, err := port.SweepTasks(q)
		if err != nil {
			t.Fatal(err)
		}
		out := make([]string, 0, len(tasks))
		for _, task := range tasks {
			out = append(out, task.ID)
		}
		sort.Strings(out)
		return out
	}

	cases := []struct {
		name string
		q    TaskSweep
		want []string
	}{
		{
			"receipt timeout",
			TaskSweep{States: []string{TaskAssigned}, LeaseBefore: &now},
			[]string{"ack"},
		},
		{
			"silence",
			TaskSweep{States: []string{TaskInProgress}, LeaseBefore: &now, StalledNotSet: true},
			[]string{"silent"},
		},
		{
			"commitment candidates",
			TaskSweep{States: []string{TaskReady, TaskInProgress, TaskPending, TaskAwaitingHuman}, NoBreach: true},
			[]string{"marked", "open", "retry", "silent"},
		},
		{
			"dispatch retry",
			TaskSweep{
				States: []string{TaskReady}, NotDispatched: true, DispatchError: true,
				FailuresBelow: 5, UpdatedBefore: ptrTime(now.Add(-30 * time.Second)),
			},
			[]string{"retry"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ids(tc.q); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("selected %v, want %v", got, tc.want)
			}
		})
	}
}

func ptrTime(t time.Time) *time.Time { return &t }
