package service

import (
	"strings"
	"testing"
	"time"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
)

func ref(s string) spec.AssetRef { return spec.AssetRef{Asset: s} }

func testWorkflow() spec.Workflow {
	return spec.Workflow{
		ID: "w",
		Tasks: []spec.Task{
			{ID: "T1", Grant: "role:r", Writes: []spec.AssetRef{ref("request.md")}},
			{ID: "T2", Grant: "role:r", Reads: []spec.AssetRef{ref("request.md")}, Writes: []spec.AssetRef{ref("result.md")}},
		},
		Transitions: []spec.Transition{
			{ID: "t1", On: spec.EventPattern{Type: "workflow.started"}, Activate: "T1"},
			{ID: "t2", On: spec.EventPattern{Type: "task.completed", Node: "T1", Outcome: "done"}, Activate: "T2"},
		},
	}
}

func factsFor(rev map[string]int) TaskFacts {
	return TaskFacts{Revision: rev, Produced: map[string]map[string]bool{}, StartedAt: time.Now().Add(-time.Hour)}
}

// TestReasonFor pins the five codes the panels render. Each case is one row the
// design draws: the sentence changes, the internal code does not reach the UI.
func TestReasonFor(t *testing.T) {
	wf := testWorkflow()
	now := time.Now()

	// waiting_join: T2's only inbound transition has not arrived.
	waiting := &store.Task{ID: "i:T2", Key: "T2", State: store.TaskPending, JoinStrategy: "all"}
	if r := ReasonFor(waiting, &wf.Tasks[1], wf, factsFor(map[string]int{}), now); r == nil || r.Code != "waiting_join" {
		t.Fatalf("waiting_join: %+v", r)
	}

	// inputs_missing: the join arrived but request.md has no revision.
	arrived := &store.Task{ID: "i:T2", Key: "T2", State: store.TaskPending, Arrivals: []string{"t2"}, JoinStrategy: "all"}
	r := ReasonFor(arrived, &wf.Tasks[1], wf, factsFor(map[string]int{}), now)
	if r == nil || r.Code != "inputs_missing" || !strings.Contains(r.Text, "request.md") {
		t.Fatalf("inputs_missing: %+v", r)
	}

	// outputs_missing: claimed, nothing submitted yet.
	working := &store.Task{ID: "i:T2", Key: "T2", State: store.TaskInProgress}
	if r := ReasonFor(working, &wf.Tasks[1], wf, factsFor(map[string]int{"request.md": 1}), now); r == nil || r.Code != "outputs_missing" {
		t.Fatalf("outputs_missing: %+v", r)
	}

	// A delivered write clears the reason.
	facts := factsFor(map[string]int{"request.md": 1, "result.md": 1})
	facts.Produced["result.md"] = map[string]bool{"i:T2": true}
	if r := ReasonFor(working, &wf.Tasks[1], wf, facts, now); r != nil {
		t.Fatalf("a produced write must clear outputs_missing: %+v", r)
	}

	// commitment_breached: due two hours after the instance started, now later.
	dueTask := spec.Task{ID: "T2", Grant: "role:r", Commitment: &spec.Commit{Due: "PT2H", Escalation: []string{"role:boss"}}}
	facts2 := factsFor(map[string]int{})
	facts2.StartedAt = now.Add(-3 * time.Hour)
	if r := ReasonFor(working, &dueTask, wf, facts2, now); r == nil || r.Code != "commitment_breached" {
		t.Fatalf("commitment_breached: %+v", r)
	}

	// A completed task has no reason: nothing is judged after the fact.
	done := &store.Task{ID: "i:T2", Key: "T2", State: store.TaskCompleted}
	if r := ReasonFor(done, &spec.Task{ID: "T2", Grant: "role:r"}, wf, factsFor(nil), now); r != nil {
		t.Fatalf("completed task must have no reason: %+v", r)
	}

	// A ready task with nothing overdue is claimable: no reason.
	ready := &store.Task{ID: "i:T1", Key: "T1", State: store.TaskReady}
	if r := ReasonFor(ready, &wf.Tasks[0], wf, factsFor(nil), now); r != nil {
		t.Fatalf("ready task must have no reason: %+v", r)
	}
}

func TestParseDue(t *testing.T) {
	from := time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)
	cases := map[string]time.Duration{
		"PT2H":    2 * time.Hour,
		"PT30M":   30 * time.Minute,
		"P1D":     24 * time.Hour,
		"PT1H30M": 90 * time.Minute,
	}
	for in, want := range cases {
		got, ok := parseDue(in, from)
		if !ok {
			t.Fatalf("%s: not parsed", in)
		}
		if got.Sub(from) != want {
			t.Fatalf("%s: got %v, want %v", in, got.Sub(from), want)
		}
	}
	if _, ok := parseDue("soon", from); ok {
		t.Fatalf("garbage must not parse")
	}
}

func TestReasonFor_Stalled(t *testing.T) {
	wf := testWorkflow()
	now := time.Now()
	stalled := &store.Task{ID: "i:T1", Key: "T1", State: store.TaskInProgress, Assignee: "agent:a", Stalled: true, DispatchAttempts: 2}
	r := ReasonFor(stalled, &wf.Tasks[0], wf, factsFor(map[string]int{"request.md": 1}), now)
	if r == nil || r.Code != "stalled" {
		t.Fatalf("stalled = %+v, want code stalled", r)
	}
	if r.Params["remaining"] != 4 {
		t.Fatalf("remaining = %v, want 4", r.Params["remaining"])
	}
	if !strings.Contains(r.Text, "续派") {
		t.Fatalf("text = %q, want mention of resume", r.Text)
	}
	if got := ReasonAction("stalled"); got != "续派" {
		t.Fatalf("ReasonAction(stalled) = %q, want 续派", got)
	}
	exhausted := &store.Task{ID: "i:T1", Key: "T1", State: store.TaskInProgress, Assignee: "agent:a", Stalled: true, DispatchAttempts: 6}
	r = ReasonFor(exhausted, &wf.Tasks[0], wf, factsFor(map[string]int{"request.md": 1}), now)
	if r == nil || r.Code != "stalled" || r.Params["remaining"] != 0 {
		t.Fatalf("stalled exhausted = %+v", r)
	}
}

func TestReasonAction(t *testing.T) {
	for code, want := range map[string]string{
		"waiting_join": "查看上游", "inputs_missing": "去补资产",
		"outputs_missing":     "去提交",
		"commitment_breached": "升级 / 转派",
		"stalled":             "续派",
	} {
		if got := ReasonAction(code); got != want {
			t.Fatalf("%s: %q", code, got)
		}
	}
}
