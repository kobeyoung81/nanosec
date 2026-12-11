package service

import (
	"strings"
	"testing"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
)

// The brief carries the role manual and one line of delivery rules; a unit that
// declares no delivery gets no section at all, which is what keeps the default
// brief byte-identical.
func TestBrief_CarriesManualAndDelivery(t *testing.T) {
	wf := &store.Workflow{ID: "wf_1", BUID: "bu", WorkflowID: "flow",
		Delivery: &spec.Delivery{BranchPattern: "work/{workflow}/{task}"}}
	def := &spec.Task{ID: "T1", Title: "做事", Grant: "role:dev", Prompt: "只写关键决策",
		Intent: spec.Intent{Text: "做完"}, Reads: []spec.AssetRef{{Asset: "req"}}}
	out := renderTaskBrief(wf, &store.Task{ID: "wf_1:T1"}, def, spec.Workflow{}, nil,
		"先读需求，再写实现。\n每段一行。")
	for _, want := range []string{"角色手册：", "先读需求，再写实现。", "交付要求：", "work/{workflow}/{task}", "本任务要求："} {
		if !strings.Contains(out, want) {
			t.Fatalf("brief lost %q:\n%s", want, out)
		}
	}
	// Section order: the manual after 本任务要求 and before 上游要点.
	if strings.Index(out, "本任务要求") > strings.Index(out, "角色手册") ||
		strings.Index(out, "角色手册") > strings.Index(out, "交付要求") {
		t.Fatalf("sections out of order:\n%s", out)
	}

	wf.Delivery = nil
	out = renderTaskBrief(wf, &store.Task{ID: "wf_1:T1"}, def, spec.Workflow{}, nil, "")
	if strings.Contains(out, "交付要求") || strings.Contains(out, "角色手册") {
		t.Fatalf("a default brief grew a section:\n%s", out)
	}
}

// A report written with the project's own key names is read through the same
// mapping the evaluator uses.
func TestParseGateReport_UsesDeclaredKeys(t *testing.T) {
	d := &spec.Delivery{GateKeys: map[string]string{
		"exit_code": "code", "commit": "commit_sha", "branch": "branch", "pr": "pull_request",
	}}
	keys := keysOfDelivery(d)
	if keys.key("exit_code") != "code" {
		t.Fatalf("mapping = %v", keys)
	}
	body := `{"code":0,"commit_sha":"` + strings.Repeat("a", 40) + `","branch":"work/flow/T1"}`
	r, problem := parseGateReport(body, keys)
	if problem != nil {
		t.Fatalf("mapped report refused: %+v", problem)
	}
	if r.ExitCode == nil || *r.ExitCode != 0 || r.Branch != "work/flow/T1" || len(r.Commit) != 40 {
		t.Fatalf("report = %+v", r)
	}
	// The three built-ins keep their own refusal codes: a missing mapped exit
	// code is still "unreadable", and the sentence names the project's key.
	_, problem = parseGateReport(`{"commit_sha":"x"}`, keys)
	if problem == nil || problem.Code != "gate_report_unreadable" || !strings.Contains(problem.Text, "code") {
		t.Fatalf("problem = %+v", problem)
	}
	// Nothing declared is the identity mapping.
	if keysOfDelivery(nil).key("exit_code") != "exit_code" {
		t.Fatal("default mapping is not identity")
	}
}

// Declared extras are a new refusal code; the built-in three never reach it.
func TestExtraGateKeys_OnlyDeclaredExtras(t *testing.T) {
	present := presentKeys(`{"exit_code":0,"commit":"x","branch":"b"}`)
	if missing := extraGateKeys(present, spec.DefaultGateRequired()); len(missing) != 0 {
		t.Fatalf("the default three were reported missing: %v", missing)
	}
	// A report that lacks a built-in key is refused by its own dedicated code
	// before this runs; the exclusion is what keeps that code set unchanged.
	partial := presentKeys(`{"exit_code":0}`)
	if missing := extraGateKeys(partial, spec.DefaultGateRequired()); len(missing) != 0 {
		t.Fatalf("a built-in key was reported as a missing extra: %v", missing)
	}
	req := append(spec.DefaultGateRequired(), "mutants")
	missing := extraGateKeys(present, req)
	if len(missing) != 1 || missing[0] != "mutants" {
		t.Fatalf("missing = %v", missing)
	}
}

// A pattern-declared branch is accepted through the wildcard predicate, and the
// predicate still refuses another task's branch.
func TestGateDecision_WildcardBranch(t *testing.T) {
	wf := &store.Workflow{ID: "wf_1", WorkflowID: "flow",
		Delivery: &spec.Delivery{BranchPattern: "work/{workflow}/{task}"}}
	want, onBranch := (&Service{}).wantsBranch(wf, "")
	if onBranch == nil {
		t.Fatal("an unrecorded producer got no predicate")
	}
	if want != "work/flow/<task>" {
		t.Fatalf("sample = %q", want)
	}
	sha := strings.Repeat("a", 40)
	base := func(branch string) *gateReport {
		code := 0
		return &gateReport{ExitCode: &code, Commit: sha, Branch: branch}
	}
	if got := gateDecision("gate-report", base("work/flow/T1"), "0", want, gateReadSubmit, onBranch,
		HeadResult{SHA: sha, Exists: true}, nil, HeadResult{}, nil); got != nil {
		t.Fatalf("declared branch refused: %s", got.Code)
	}
	if got := gateDecision("gate-report", base("work/flow/T2"), "0", want, gateReadSubmit, onBranch,
		HeadResult{SHA: sha, Exists: true}, nil, HeadResult{}, nil); got != nil {
		t.Fatalf("a sibling task branch was accepted: %s", got.Code)
	}
	// A known producer has no predicate: the exact branch is compared.
	gotWant, gotPred := (&Service{}).wantsBranch(wf, "T1")
	if gotPred != nil || gotWant != "work/flow/T1" {
		t.Fatalf("known producer = %q, predicate set = %v", gotWant, gotPred != nil)
	}
}
