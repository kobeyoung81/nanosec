package engine

import (
	"testing"
	"time"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
)

// fakeFacts is the table the three new evaluators are judged against. Every
// number is supplied by the test, so a passing case cannot be an accident of an
// empty map.
type fakeFacts struct {
	rev       map[string]int
	approvals map[string]int
	signoffs  map[string]int
	events    map[string]int
	commit    map[string]bool
	content   map[string]string
}

func (f fakeFacts) AssetRevision(asset string) int        { return f.rev[asset] }
func (f fakeFacts) ApprovalCount(task string, _ bool) int { return f.approvals[task] }
func (f fakeFacts) HumanSignoffs(role string) int         { return f.signoffs[role] }
func (f fakeFacts) GateKey(semantic string) string        { return semantic }

func (f fakeFacts) AssetContent(asset string) (string, bool) {
	v, ok := f.content[asset]
	return v, ok
}
func (f fakeFacts) TaskDoneBeforeDue(taskKey string) (bool, bool) {
	done, ok := f.commit[taskKey]
	return done, ok
}
func (f fakeFacts) EventCount(typ string, _ time.Duration, outcome, node string) int {
	key := typ
	if outcome != "" {
		key += "|" + outcome
	}
	if node != "" {
		key += "@" + node
	}
	return f.events[key]
}

func TestEvaluate_EventSeen(t *testing.T) {
	f := fakeFacts{events: map[string]int{"task.completed": 2}}
	if v, _ := Evaluate(spec.Intent{Evaluator: "event_seen:task.completed:PT5M"}, f); v != Met {
		t.Fatalf("with events: %s, want met", v)
	}
	empty := fakeFacts{events: map[string]int{}}
	if v, _ := Evaluate(spec.Intent{Evaluator: "event_seen:task.completed:PT5M"}, empty); v != NotMet {
		t.Fatalf("without events: %s, want not_met", v)
	}
	// A missing or unparsable window is unknown: guessing "all time" would pass
	// an intent nobody checked.
	if v, _ := Evaluate(spec.Intent{Evaluator: "event_seen:task.completed"}, f); v != Unknown {
		t.Fatalf("without window: %s, want unknown", v)
	}
	if v, _ := Evaluate(spec.Intent{Evaluator: "event_seen:task.completed:soon"}, f); v != Unknown {
		t.Fatalf("bad window: %s, want unknown", v)
	}
}

func TestEvaluate_CountWhere(t *testing.T) {
	f := fakeFacts{events: map[string]int{"task.completed|approved": 2}}
	intent := spec.Intent{
		Evaluator: "count_where",
		Params:    map[string]any{"type": "task.completed", "outcome": "approved", "n": float64(2), "within": "PT1H"},
	}
	if v, _ := Evaluate(intent, f); v != Met {
		t.Fatalf("two approvals: %s, want met", v)
	}
	intent.Params["n"] = float64(3)
	if v, _ := Evaluate(intent, f); v != NotMet {
		t.Fatalf("three wanted: %s, want not_met", v)
	}
	delete(intent.Params, "n")
	if v, _ := Evaluate(intent, f); v != Unknown {
		t.Fatalf("no n: %s, want unknown", v)
	}
}

func TestEvaluate_CommitmentMet(t *testing.T) {
	f := fakeFacts{commit: map[string]bool{"T2": true, "T3": false}}
	if v, _ := Evaluate(spec.Intent{Evaluator: "commitment_met:T2"}, f); v != Met {
		t.Fatalf("on time: %s, want met", v)
	}
	if v, _ := Evaluate(spec.Intent{Evaluator: "commitment_met:T3"}, f); v != NotMet {
		t.Fatalf("late: %s, want not_met", v)
	}
	// A task with no commitment cannot be judged: unknown, never met.
	if v, _ := Evaluate(spec.Intent{Evaluator: "commitment_met:T4"}, f); v != Unknown {
		t.Fatalf("no commitment: %s, want unknown", v)
	}
}

// TestDurOf_Spellings pins the two accepted duration shapes and rejects the rest.
func TestDurOf_Spellings(t *testing.T) {
	cases := []struct {
		in   any
		want time.Duration
		ok   bool
	}{
		{"2h30m", 2*time.Hour + 30*time.Minute, true},
		{"PT2H30M", 2*time.Hour + 30*time.Minute, true},
		{"P1D", 24 * time.Hour, true},
		{"PT30S", 30 * time.Second, true},
		{"", 0, false},
		{"soon", 0, false},
		{"PT", 0, true},
	}
	for _, tc := range cases {
		got, ok := durOf(tc.in)
		if ok != tc.ok || got != tc.want {
			t.Fatalf("durOf(%v) = %v,%v want %v,%v", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

// run_exit_code is the bridge from "the executor ran the gate" to "the gate
// passed". It reads a report, never a command: the executor owns the run, the
// definition owns the threshold.
func TestEvaluate_RunExitCode(t *testing.T) {
	f := fakeFacts{content: map[string]string{
		"gate-report": `{"exit_code":0,"build":"ok","vet":"ok","test":"ok"}`,
		"gate-failed": `{"exit_code":1,"test":"failed"}`,
		"gate-prose":  "构建过了，测试也过了",
		"gate-nokey":  `{"build":"ok"}`,
	}}
	if v, _ := Evaluate(spec.Intent{Evaluator: "run_exit_code:gate-report:0"}, f); v != Met {
		t.Fatalf("exit 0: %s, want met", v)
	}
	if v, _ := Evaluate(spec.Intent{Evaluator: "run_exit_code:gate-failed:0"}, f); v != NotMet {
		t.Fatalf("exit 1 against want 0: %s, want not_met", v)
	}
	// A report that is absent, external, prose, or lacks the key is unknown.
	// Every one of these used to be able to pass as "the asset exists".
	for _, c := range []struct{ intent, why string }{
		{"run_exit_code:missing:0", "absent asset"},
		{"run_exit_code:gate-prose:0", "not json"},
		{"run_exit_code:gate-nokey:0", "no exit_code key"},
		{"run_exit_code:gate-report", "no want argument"},
	} {
		if v, _ := Evaluate(spec.Intent{Evaluator: c.intent}, f); v != Unknown {
			t.Fatalf("%s: %s, want unknown", c.why, v)
		}
	}
}

// keyedFacts renames the report key the project uses; the evaluator must read
// through the same mapping the gate does.
type keyedFacts struct {
	fakeFacts
	keys map[string]string
}

func (f keyedFacts) GateKey(semantic string) string {
	if k := f.keys[semantic]; k != "" {
		return k
	}
	return semantic
}

func TestRunExitCode_UsesTheDeclaredKey(t *testing.T) {
	f := keyedFacts{
		fakeFacts: fakeFacts{content: map[string]string{"gate-report": `{"code":0}`}},
		keys:      map[string]string{"exit_code": "code"},
	}
	if v, why := Evaluate(spec.Intent{Evaluator: "run_exit_code", Params: map[string]any{"asset": "gate-report", "want": "0"}}, f); v != Met {
		t.Fatalf("verdict = %s (%s)", v, why)
	}
	// The literal key must no longer be readable for this project.
	g := keyedFacts{
		fakeFacts: fakeFacts{content: map[string]string{"gate-report": `{"exit_code":0}`}},
		keys:      map[string]string{"exit_code": "code"},
	}
	if v, _ := Evaluate(spec.Intent{Evaluator: "run_exit_code", Params: map[string]any{"asset": "gate-report", "want": "0"}}, g); v != Unknown {
		t.Fatalf("a report with the wrong key was judged %s", v)
	}
}
