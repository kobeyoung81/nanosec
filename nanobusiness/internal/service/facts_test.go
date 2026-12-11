package service

import (
	"testing"
	"time"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/engine"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
)

// zeroFacts answers "nothing is there yet", which is exactly what an instance
// looks like the first time it reaches $end without evidence.
type zeroFacts struct{}

func (zeroFacts) AssetRevision(string) int                             { return 0 }
func (zeroFacts) ApprovalCount(string, bool) int                       { return 0 }
func (zeroFacts) HumanSignoffs(string) int                             { return 0 }
func (zeroFacts) EventCount(string, time.Duration, string, string) int { return 0 }
func (zeroFacts) TaskDoneBeforeDue(string) (bool, bool)                { return false, false }
func (zeroFacts) AssetContent(string) (string, bool)                   { return "", false }
func (zeroFacts) GateKey(semantic string) string                       { return semantic }

// TestGoalVerdict_NoEvaluatorEnds pins the compatibility rule: every shipped
// template uses a text intent, so those instances must keep completing exactly
// as before.
func TestGoalVerdict_NoEvaluatorEnds(t *testing.T) {
	v, reason := goalVerdict(spec.Workflow{Intent: spec.Intent{Text: "跑完就行"}}, zeroFacts{})
	if v != engine.Met || reason != "" {
		t.Fatalf("text intent: %s %q, want met", v, reason)
	}
}

func TestGoalVerdict_EvaluatorDecides(t *testing.T) {
	wf := spec.Workflow{Intent: spec.Intent{Evaluator: "asset_exists:request.md"}}
	if v, _ := goalVerdict(wf, zeroFacts{}); v != engine.NotMet {
		t.Fatalf("missing asset: %s, want not_met", v)
	}
	// An unregistered evaluator is unknown, never a pass.
	wf.Intent.Evaluator = "no_such_evaluator:request.md"
	if v, _ := goalVerdict(wf, zeroFacts{}); v != engine.Unknown {
		t.Fatalf("unknown evaluator: %s, want unknown", v)
	}
}

// TestTaskDoneBeforeDue_NoCommitmentIsUnknown keeps the evaluator honest for the
// tasks the templates ship: no commitment means the question cannot be answered.
func TestTaskDoneBeforeDue_NoCommitmentIsUnknown(t *testing.T) {
	f := dbFacts{def: spec.Workflow{Tasks: []spec.Task{{ID: "T1"}}}}
	if done, ok := f.TaskDoneBeforeDue("T1"); ok || done {
		t.Fatalf("no commitment: done=%v ok=%v, want false,false", done, ok)
	}
	if _, ok := f.TaskDoneBeforeDue("missing"); ok {
		t.Fatalf("unknown task reported as answerable")
	}
}
