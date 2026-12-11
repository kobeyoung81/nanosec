package service

// A gate report only means something if the repository agrees with it. These
// tests pin the judgement itself (a pure function, so no Mongo and no network),
// the two readings of a missing branch, and the wiring that makes each one
// reachable: author submit blocks, review submit sees a merge as normal, and
// completion re-checks a report that was fine when it was written.

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/engine"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
)

const (
	shaA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	shaB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

func ptrInt(n int) *int { return &n }

func TestCommitShape(t *testing.T) {
	good := shaA
	cases := []struct {
		in   string
		want bool
	}{
		{good, true},
		{"abc", false},
		{strings.ToUpper(good), false},
		{good[:39], false},
		{good + "0", false},
		{"", false},
	}
	for _, c := range cases {
		if got := commitShape(c.in); got != c.want {
			t.Fatalf("commitShape(%q) = %v, want %v", c.in, got, c.want)
		}
	}
}

func TestValidGateRef(t *testing.T) {
	cases := []struct {
		in   string
		want bool
	}{
		{"task/prd_delivery-I1", true},
		{"-x", false},
		{"a..b", false},
		{"a b", false},
		{"a;rm", false},
		{strings.Repeat("a", 200), true}, // 200 chars is the documented limit
		{strings.Repeat("a", 201), false},
	}
	for _, c := range cases {
		if got := validGateRef(c.in); got != c.want {
			t.Fatalf("validGateRef(%q) = %v, want %v", c.in, got, c.want)
		}
	}
}

func TestPRNumber(t *testing.T) {
	cases := []struct {
		in   string
		want int
		ok   bool
	}{
		{"https://github.com/o/r/pull/28", 28, true},
		{"https://gitlab.com/o/r/-/merge_requests/7", 7, true},
		{"29", 29, true},
		{"https://github.com/o/r/issues/3", 0, false},
		{"", 0, false},
	}
	for _, c := range cases {
		got, ok := prNumber(c.in)
		if got != c.want || ok != c.ok {
			t.Fatalf("prNumber(%q) = (%d,%v), want (%d,%v)", c.in, got, ok, c.want, c.ok)
		}
	}
}

func fullReport() *gateReport {
	return &gateReport{ExitCode: ptrInt(0), Commit: shaA, Branch: "task/flow-I1", PR: "https://github.com/o/r/pull/28"}
}

func TestGateDecisionAuthor(t *testing.T) {
	okHead := HeadResult{SHA: shaA, Exists: true}
	okPR := HeadResult{SHA: shaA, Exists: true}
	boom := errors.New("boom")

	cases := []struct {
		name   string
		mutate func(*gateReport)
		nilOne bool
		report *gateReport
		head   HeadResult
		headE  error
		prHead HeadResult
		prE    error
		want   string
	}{
		{name: "pass", mutate: func(*gateReport) {}, head: okHead, prHead: okPR},
		{name: "unreadable", nilOne: true, want: "gate_report_unreadable"},
		{name: "exit nonzero", mutate: func(r *gateReport) { r.ExitCode = ptrInt(1) }, head: okHead, want: "gate_report_exit_nonzero"},
		{name: "commit missing", mutate: func(r *gateReport) { r.Commit = "abc" }, head: okHead, want: "gate_report_commit_missing"},
		{name: "branch missing", mutate: func(r *gateReport) { r.Branch = "" }, head: okHead, want: "gate_report_branch_missing"},
		{name: "head error", head: okHead, headE: boom, want: "gate_report_head_unknown"},
		{name: "branch gone", head: HeadResult{Exists: false}, want: "gate_report_head_unknown"},
		{name: "commit mismatch", head: HeadResult{SHA: shaB, Exists: true}, want: "gate_report_commit_mismatch"},
		{name: "pr absent is fine", mutate: func(r *gateReport) { r.PR = "" }, head: okHead},
		{name: "pr unparsable", mutate: func(r *gateReport) { r.PR = "https://github.com/o/r/issues/3" }, head: okHead, want: "gate_report_pr_unresolved"},
		{name: "pr unresolved", head: okHead, prHead: HeadResult{Exists: false}, want: "gate_report_pr_unresolved"},
		{name: "pr mismatch", head: okHead, prHead: HeadResult{SHA: shaB, Exists: true}, want: "gate_report_pr_mismatch"},
	}
	for _, c := range cases {
		r := fullReport()
		if c.nilOne {
			r = nil
		} else if c.mutate != nil {
			c.mutate(r)
		}
		got := gateDecision("gate-report", r, "0", "", gateAuthorSubmit, nil, c.head, c.headE, c.prHead, c.prE)
		if c.want == "" {
			if got != nil {
				t.Fatalf("%s: unexpected %s", c.name, got.Code)
			}
			continue
		}
		if got == nil || got.Code != c.want {
			t.Fatalf("%s: got %v, want %s", c.name, got, c.want)
		}
	}
}

func TestGateDecisionReadAndCompletion(t *testing.T) {
	// A merged branch is not a stale report: the squash merge deleted it.
	if got := gateDecision("gate-report", fullReport(), "0", "", gateReadSubmit, nil,
		HeadResult{Exists: false}, nil, HeadResult{}, nil); got != nil {
		t.Fatalf("a gone branch was treated as %s", got.Code)
	}
	if got := gateDecision("gate-report", fullReport(), "0", "", gateCompletion, nil,
		HeadResult{Exists: false}, nil, HeadResult{}, nil); got != nil {
		t.Fatalf("completion treated a merged branch as %s", got.Code)
	}
	// A moved head is stale, and the sentence carries both shas.
	r := fullReport()
	got := gateDecision("gate-report", r, "0", "", gateReadSubmit, nil,
		HeadResult{SHA: shaB, Exists: true}, nil, HeadResult{}, nil)
	if got == nil || got.Code != "gate_report_stale" {
		t.Fatalf("got %v, want gate_report_stale", got)
	}
	if !strings.Contains(got.Text, short(shaA)) || !strings.Contains(got.Text, short(shaB)) {
		t.Fatalf("stale sentence lost a sha: %s", got.Text)
	}
	// An unreadable commit on the read side is "invalid", not "missing".
	bad := fullReport()
	bad.Commit = "nope"
	if got := gateDecision("gate-report", bad, "0", "", gateReadSubmit, nil,
		HeadResult{Exists: false}, nil, HeadResult{}, nil); got == nil || got.Code != "gate_report_invalid" {
		t.Fatalf("got %v, want gate_report_invalid", got)
	}
	// Completion never asks for a PR.
	if got := gateDecision("gate-report", fullReport(), "0", "", gateCompletion, nil,
		HeadResult{SHA: shaA, Exists: true}, nil, HeadResult{}, errors.New("boom")); got != nil {
		t.Fatalf("completion judged the PR: %s", got.Code)
	}
	// A non-zero exit is refused on the read side too.
	nonZero := fullReport()
	nonZero.ExitCode = ptrInt(2)
	if got := gateDecision("gate-report", nonZero, "0", "", gateReadSubmit, nil,
		HeadResult{Exists: false}, nil, HeadResult{}, nil); got == nil || got.Code != "gate_report_exit_nonzero" {
		t.Fatalf("got %v, want gate_report_exit_nonzero", got)
	}
}

type fakeHeads struct {
	mu      sync.Mutex
	head    map[string]HeadResult
	pr      map[int]HeadResult
	headErr error
	calls   int
}

func (f *fakeHeads) Head(_ context.Context, _, ref string) (HeadResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.headErr != nil {
		return HeadResult{}, f.headErr
	}
	return f.head[ref], nil
}

func (f *fakeHeads) PRHead(_ context.Context, _ string, number int) (HeadResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	return f.pr[number], nil
}

func repoWorkflow() *store.Workflow {
	return &store.Workflow{
		ID: "wf_1", OrgID: "u:1", BUID: "bu", WorkflowID: "flow", State: "running",
		AssetBindings: map[string]spec.AssetBinding{
			"gate-report": {Asset: "gate-report", Write: &spec.Locator{Type: "repo", Repo: &spec.RepoRef{URL: "https://github.com/o/r"}}},
		},
	}
}

func gateTask() *spec.Task {
	return &spec.Task{
		ID: "I1", Grant: "role:engineer",
		Intent: spec.Intent{Evaluator: "run_exit_code:gate-report:0"},
		Writes: []spec.AssetRef{{Asset: "gate-report"}},
	}
}

func gateService(body string) *Service {
	svc := &Service{Now: func() time.Time { return time.Now().UTC() }}
	svc.bodyFn = func(context.Context, string, string) (string, string, bool) {
		return body, "wf_1:I1", body != ""
	}
	return svc
}

// gateCode reads the refusal code; Error() is the sentence, not the code.
func gateCode(err error) string {
	var gp *GateProblem
	if errors.As(err, &gp) {
		return gp.Code
	}
	return ""
}

func TestCheckAuthorGate(t *testing.T) {
	heads := &fakeHeads{head: map[string]HeadResult{"task/flow-I1": {SHA: shaA, Exists: true}},
		pr: map[int]HeadResult{28: {SHA: shaA, Exists: true}}}
	good := `{"exit_code":0,"commit":"` + shaA + `","branch":"task/flow-I1","pr":"https://github.com/o/r/pull/28"}`

	svc := gateService(good)
	svc.Heads = heads
	if err := svc.checkAuthorGate(context.Background(), repoWorkflow(), gateTask()); err != nil {
		t.Fatalf("a correct report was refused: %v", err)
	}

	// No revision at all: unreadable, never a pass.
	empty := gateService("")
	empty.Heads = heads
	if err := empty.checkAuthorGate(context.Background(), repoWorkflow(), gateTask()); gateCode(err) != "gate_report_unreadable" {
		t.Fatalf("empty body gave %v", err)
	}

	// Fenced report: unreadable.
	fenced := gateService("```json\n" + good + "\n```")
	fenced.Heads = heads
	if err := fenced.checkAuthorGate(context.Background(), repoWorkflow(), gateTask()); gateCode(err) != "gate_report_unreadable" {
		t.Fatalf("fenced body gave %v", err)
	}

	// A missing commit is refused before any network call.
	legacy := gateService(`{"exit_code":0}`)
	legacy.Heads = heads
	if err := legacy.checkAuthorGate(context.Background(), repoWorkflow(), gateTask()); gateCode(err) != "gate_report_commit_missing" {
		t.Fatalf("legacy body gave %v", err)
	}
}

func TestCheckReviewGatesRejectsStale(t *testing.T) {
	stale := `{"exit_code":0,"commit":"` + shaA + `","branch":"task/flow-I1"}`
	svc := &Service{Now: time.Now}
	svc.Heads = &fakeHeads{head: map[string]HeadResult{"task/flow-I1": {SHA: shaB, Exists: true}}}
	svc.bodyFn = func(_ context.Context, _ string, asset string) (string, string, bool) {
		switch asset {
		case "standards":
			return "# 规范", "", true // not a gate report: skipped
		case "gate-report":
			return stale, "wf_1:I1", true
		}
		return "", "", false
	}
	def := &spec.Task{ID: "I2", Preset: "review",
		Reads: []spec.AssetRef{{Asset: "standards"}, {Asset: "gate-report"}}}

	err := svc.checkReviewGates(context.Background(), repoWorkflow(), def)
	if gateCode(err) != "gate_report_stale" {
		t.Fatalf("stale review report gave %v", err)
	}

	// The same report with the branch merged is normal.
	svc.Heads = &fakeHeads{head: map[string]HeadResult{"task/flow-I1": {Exists: false}}}
	if err := svc.checkReviewGates(context.Background(), repoWorkflow(), def); err != nil {
		t.Fatalf("merged branch refused the review: %v", err)
	}
}

func TestBlockOnStaleGates(t *testing.T) {
	svc := &Service{Now: time.Now, Heads: &fakeHeads{head: map[string]HeadResult{"task/flow-I1": {SHA: shaB, Exists: true}}}}
	svc.bodyFn = func(context.Context, string, string) (string, string, bool) {
		return `{"exit_code":0,"commit":"` + shaA + `","branch":"task/flow-I1"}`, "wf_1:I1", true
	}
	wfSpec := spec.Workflow{Tasks: []spec.Task{*gateTask()}}
	reason, stale := svc.blockOnStaleGates(context.Background(), repoWorkflow(), wfSpec)
	if !stale || !strings.Contains(reason, short(shaA)) || !strings.Contains(reason, short(shaB)) {
		t.Fatalf("stale=%v reason=%q", stale, reason)
	}

	// A legacy report has no claim to check: no retroactive block.
	svc.bodyFn = func(context.Context, string, string) (string, string, bool) {
		return `{"exit_code":0}`, "wf_1:I1", true
	}
	if _, stale := svc.blockOnStaleGates(context.Background(), repoWorkflow(), wfSpec); stale {
		t.Fatal("a legacy report blocked completion")
	}
}

func TestGateFindingsOnTaskDetail(t *testing.T) {
	port := store.NewMemPort()
	st := store.New(port)
	wf := repoWorkflow()
	if err := st.CreateWorkflow(wf); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err := st.CreateTask(&store.Task{
		ID: "wf_1:I1", WorkflowID: "wf_1", OrgID: "u:1", BUID: "bu", Key: "I1",
		State: store.TaskCompleted, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	svc := (&Service{Now: func() time.Time { return now }}).WithPort(port)
	svc.Heads = &fakeHeads{head: map[string]HeadResult{"task/flow-I1": {SHA: shaB, Exists: true}}}
	svc.bodyFn = func(context.Context, string, string) (string, string, bool) {
		return `{"exit_code":0,"commit":"` + shaA + `","branch":"task/flow-I1"}`, "wf_1:I1", true
	}
	found := svc.gateFindings(context.Background(), wf, spec.Workflow{Tasks: []spec.Task{*gateTask()}})
	if got := found["I1"]; got.Code != "gate_report_stale" {
		t.Fatalf("finding = %+v, want gate_report_stale", got)
	}

	svc.bodyFn = func(context.Context, string, string) (string, string, bool) {
		return `{"exit_code":0}`, "wf_1:I1", true
	}
	found = svc.gateFindings(context.Background(), wf, spec.Workflow{Tasks: []spec.Task{*gateTask()}})
	if got := found["I1"]; got.Code != "gate_report_invalid" {
		t.Fatalf("legacy finding = %+v, want gate_report_invalid", got)
	}
}

func TestIntentParamsShared(t *testing.T) {
	id, params := engine.IntentParams(spec.Intent{Evaluator: "run_exit_code:gate-report:0"})
	if id != "run_exit_code" || params["asset"] != "gate-report" || params["want"] != "0" {
		t.Fatalf("IntentParams = (%q,%v)", id, params)
	}
	id, params = engine.IntentParams(spec.Intent{Evaluator: "run_exit_code", Params: map[string]any{"asset": "x", "want": "0"}})
	if id != "run_exit_code" || params["asset"] != "x" {
		t.Fatalf("params did not override: (%q,%v)", id, params)
	}
}

func TestHeadCacheAndTimeout(t *testing.T) {
	g := &gitHeads{cache: map[string]headEntry{}, busy: map[string]*sync.Mutex{}}
	var calls int
	g.execFn = func(_ context.Context, _ string, refspecs []string) (map[string]string, error) {
		calls++
		out := map[string]string{}
		for _, r := range refspecs {
			out[r] = shaA
		}
		return out, nil
	}
	if _, err := g.Head(context.Background(), "https://github.com/o/r", "task/flow-I1"); err != nil {
		t.Fatal(err)
	}
	if _, err := g.Head(context.Background(), "https://github.com/o/r", "task/flow-I1"); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("two judgements inside the TTL ran git %d times, want 1", calls)
	}
	// Crossing the TTL calls again.
	g.mu.Lock()
	for k, e := range g.cache {
		e.at = e.at.Add(-2 * headCacheTTL)
		g.cache[k] = e
	}
	g.mu.Unlock()
	if _, err := g.Head(context.Background(), "https://github.com/o/r", "task/flow-I1"); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("after the TTL git ran %d times, want 2", calls)
	}

	// A stuck exec is unknown, and a different key is not blocked behind it.
	stuck := &gitHeads{cache: map[string]headEntry{}, busy: map[string]*sync.Mutex{}}
	release := make(chan struct{})
	stuck.execFn = func(ctx context.Context, _ string, refspecs []string) (map[string]string, error) {
		if strings.Contains(refspecs[0], "slow") {
			<-release
			return nil, ErrHeadUnknown
		}
		return map[string]string{refspecs[0]: shaA}, nil
	}
	go func() { _, _ = stuck.Head(context.Background(), "https://github.com/o/r", "slow") }()
	done := make(chan struct{})
	go func() {
		_, _ = stuck.Head(context.Background(), "https://github.com/o/r", "fast")
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("a slow key blocked an unrelated one")
	}
	close(release)
}

func TestReasonActionGateCodes(t *testing.T) {
	if got := ReasonAction("gate_report_stale"); got != "重新出报告" {
		t.Fatalf("stale action = %q", got)
	}
	if got := ReasonAction("gate_report_invalid"); got != "补充报告" {
		t.Fatalf("invalid action = %q", got)
	}
	if got := ReasonAction("something_else"); got != "去处理" {
		t.Fatalf("unknown action = %q", got)
	}
}

func TestPRHeadUsesBothNamespaces(t *testing.T) {
	g := &gitHeads{cache: map[string]headEntry{}, busy: map[string]*sync.Mutex{}}
	var seen []string
	g.execFn = func(_ context.Context, _ string, refspecs []string) (map[string]string, error) {
		seen = append(seen, refspecs...)
		return map[string]string{"refs/merge-requests/7/head": shaB}, nil
	}
	got, err := g.PRHead(context.Background(), "https://gitlab.com/o/r", 7)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Exists || got.SHA != shaB {
		t.Fatalf("PRHead = %+v, want the merge request head", got)
	}
	if len(seen) != 2 {
		t.Fatalf("asked for %v, want both namespaces", seen)
	}

	// Neither namespace: not an error, just gone.
	g2 := &gitHeads{cache: map[string]headEntry{}, busy: map[string]*sync.Mutex{}}
	g2.execFn = func(context.Context, string, []string) (map[string]string, error) { return map[string]string{}, nil }
	if got, err := g2.PRHead(context.Background(), "https://github.com/o/r", 9); err != nil || got.Exists {
		t.Fatalf("PRHead (missing) = %+v, %v", got, err)
	}
}

func TestScrubCredentials(t *testing.T) {
	in := "fatal: could not read from https://user:secret@github.com/o/r.git"
	got := scrubCredentials(in)
	if strings.Contains(got, "secret") || !strings.Contains(got, "https://***@github.com/o/r.git") {
		t.Fatalf("scrubbed = %q", got)
	}
	if out := scrubCredentials("plain message"); out != "plain message" {
		t.Fatalf("plain message changed: %q", out)
	}
}

// The evaluator and the gate read the same row: facts delegate to the one
// revision reader.
func TestFactsAssetContentDelegates(t *testing.T) {
	calls := 0
	svc := &Service{}
	svc.bodyFn = func(_ context.Context, workflowID, asset string) (string, string, bool) {
		calls++
		return workflowID + "/" + asset, "", true
	}
	content, ok := dbFacts{s: svc, wf: &store.Workflow{ID: "wf_1"}}.AssetContent("gate-report")
	if !ok || content != "wf_1/gate-report" || calls != 1 {
		t.Fatalf("AssetContent = %q ok=%v calls=%d", content, ok, calls)
	}
}

// gateSubmitFixture is the smallest instance a submission can run against
// without Mongo: one in-progress task that writes a repo-bound gate-report, a
// body the test controls and a head resolver the test controls.
func gateSubmitFixture(t *testing.T, body string, heads HeadResolver) *ackFixture {
	t.Helper()
	now := time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)
	port := store.NewMemPort()
	st := store.New(port).WithClock(func() time.Time { return now })
	wf := &store.Workflow{
		ID: "wf_1", OrgID: "u:1", BUID: "bu", WorkflowID: "flow",
		VersionID: "v1", State: "running", StartedAt: now,
		AssetBindings: map[string]spec.AssetBinding{
			"gate-report": {Asset: "gate-report",
				Write: &spec.Locator{Type: "repo", Repo: &spec.RepoRef{URL: "https://github.com/o/r"}}},
		},
	}
	if err := st.CreateWorkflow(wf); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateTask(&store.Task{
		ID: "wf_1:T1", WorkflowID: "wf_1", OrgID: "u:1", BUID: "bu", Key: "T1",
		State: store.TaskInProgress, Assignee: "agent:a", UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	svc := (&Service{Now: func() time.Time { return now }}).WithPort(port)
	svc.Store.WithClock(func() time.Time { return now })
	svc.seams = &seams{
		Spec: func(context.Context, *store.Workflow) (spec.Workflow, error) {
			return spec.Workflow{ID: "flow", Tasks: []spec.Task{{
				ID: "T1", Grant: "role:engineer", Preset: "execute",
				Intent: spec.Intent{Evaluator: "run_exit_code:gate-report:0"},
				Writes: []spec.AssetRef{{Asset: "gate-report"}},
			}}}, nil
		},
		Roles: func(context.Context, string, string) (map[string]string, error) {
			return map[string]string{"engineer": "agent"}, nil
		},
		Agents: func(context.Context, string, string, string) ([]string, error) {
			return []string{"a"}, nil
		},
	}
	svc.Heads = heads
	svc.bodyFn = func(context.Context, string, string) (string, string, bool) {
		return body, "wf_1:T1", body != ""
	}
	return &ackFixture{port: port, st: st, wf: wf, svc: svc, now: now}
}

// TestSubmitRejectsGateReportBeforeTheFallback pins the order inside SubmitTask:
// the judgement runs before the revision fallback, so a refused report leaves
// the task in progress and writes nothing. Moving the call after the loop makes
// this test panic on the nil DB (hasRevision), which is the mutation check.
func TestSubmitRejectsGateReportBeforeTheFallback(t *testing.T) {
	heads := &fakeHeads{head: map[string]HeadResult{"task/flow-T1": {SHA: shaB, Exists: true}}}
	body := `{"exit_code":0,"commit":"` + shaA + `","branch":"task/flow-T1","pr":"https://github.com/o/r/pull/28"}`
	f := gateSubmitFixture(t, body, heads)
	before, _ := f.st.LoadTask("wf_1:T1")

	_, err := f.svc.SubmitTask(context.Background(), "u:1", "wf_1:T1", "agent:a",
		store.OutcomeDone, []string{"gate-report"}, "", "")
	if gateCode(err) != "gate_report_commit_mismatch" {
		t.Fatalf("SubmitTask gave %v, want gate_report_commit_mismatch", err)
	}
	after, _ := f.st.LoadTask("wf_1:T1")
	if after.State != store.TaskInProgress {
		t.Fatalf("a refused report moved the task to %q", after.State)
	}
	if after.Seq != before.Seq || after.Outcome != "" {
		t.Fatalf("a refused report changed the row: seq %d -> %d outcome %q", before.Seq, after.Seq, after.Outcome)
	}
}

// TestSubmitRejectsUnreadableGateReport: no JSON body at all is unreadable, and
// the same ordering keeps the task untouched.
func TestSubmitRejectsUnreadableGateReport(t *testing.T) {
	f := gateSubmitFixture(t, "", &fakeHeads{head: map[string]HeadResult{}})
	_, err := f.svc.SubmitTask(context.Background(), "u:1", "wf_1:T1", "agent:a",
		store.OutcomeDone, []string{"gate-report"}, "", "")
	if gateCode(err) != "gate_report_unreadable" {
		t.Fatalf("SubmitTask gave %v, want gate_report_unreadable", err)
	}
	if got, _ := f.st.LoadTask("wf_1:T1"); got.State != store.TaskInProgress {
		t.Fatalf("state = %q, want in_progress", got.State)
	}
}

// The report has to name this task's own branch. Otherwise a green build from a
// sibling workflow (T2 reproduced it with task/wt-workflow and an unrelated PR)
// proves nothing about the commit being delivered.
func TestGateReportMustNameTheTaskBranch(t *testing.T) {
	// Author side: any branch but task/<workflow>-<task> is refused, and the
	// refusal names the expected prefix.
	r := fullReport()
	r.Branch = "task/wt-workflow"
	got := gateDecision("gate-report", r, "0", "task/prd_delivery-I1", gateAuthorSubmit, nil,
		HeadResult{SHA: shaA, Exists: true}, nil, HeadResult{SHA: shaA, Exists: true}, nil)
	if got == nil || got.Code != "gate_report_branch_mismatch" {
		t.Fatalf("got %v, want gate_report_branch_mismatch", got)
	}
	if got.Params["expected"] != "task/prd_delivery-I1" || got.Params["actual"] != "task/wt-workflow" {
		t.Fatalf("params = %v", got.Params)
	}

	// A suffixed form is still this task's branch (a retry or a scoped name).
	for _, branch := range []string{"task/prd_delivery-I1", "task/prd_delivery-I1-r3", "task/prd_delivery-I1-selfhost"} {
		r := fullReport()
		r.Branch = branch
		if got := gateDecision("gate-report", r, "0", "task/prd_delivery-I1", gateAuthorSubmit, nil,
			HeadResult{SHA: shaA, Exists: true}, nil, HeadResult{SHA: shaA, Exists: true}, nil); got != nil {
			t.Fatalf("%s was refused: %s", branch, got.Code)
		}
	}

	// Read side: the same report is "invalid", not a working claim.
	r = fullReport()
	r.Branch = "task/wt-workflow"
	if got := gateDecision("gate-report", r, "0", "task/prd_delivery-I1", gateReadSubmit, nil,
		HeadResult{SHA: shaA, Exists: true}, nil, HeadResult{}, nil); got == nil || got.Code != "gate_report_invalid" {
		t.Fatalf("read side got %v, want gate_report_invalid", got)
	}
}

// TestSubmitRejectsForeignBranchReport is T2's exploit, now refused: a report
// whose commit and PR are internally consistent but belong to another branch.
func TestSubmitRejectsForeignBranchReport(t *testing.T) {
	heads := &fakeHeads{
		head: map[string]HeadResult{"task/wt-workflow": {SHA: shaA, Exists: true}},
		pr:   map[int]HeadResult{11: {SHA: shaA, Exists: true}},
	}
	body := `{"exit_code":0,"commit":"` + shaA + `","branch":"task/wt-workflow","pr":"https://github.com/o/r/pull/11"}`
	f := gateSubmitFixture(t, body, heads)

	_, err := f.svc.SubmitTask(context.Background(), "u:1", "wf_1:T1", "agent:a",
		store.OutcomeDone, []string{"gate-report"}, "", "")
	if gateCode(err) != "gate_report_branch_mismatch" {
		t.Fatalf("SubmitTask gave %v, want gate_report_branch_mismatch", err)
	}
	if got, _ := f.st.LoadTask("wf_1:T1"); got.State != store.TaskInProgress {
		t.Fatalf("state = %q, want in_progress", got.State)
	}
}

// A legacy report (no commit) cannot block a review for ever: the read side
// skips it, exactly like completion does.
func TestLegacyReportDoesNotBlockReview(t *testing.T) {
	svc := &Service{Now: time.Now}
	svc.Heads = &fakeHeads{head: map[string]HeadResult{}}
	svc.bodyFn = func(context.Context, string, string) (string, string, bool) {
		return `{"exit_code":0}`, "wf_1:I1", true
	}
	def := &spec.Task{ID: "I2", Preset: "review", Reads: []spec.AssetRef{{Asset: "gate-report"}}}
	if err := svc.checkReviewGates(context.Background(), repoWorkflow(), def); err != nil {
		t.Fatalf("a legacy report blocked the review: %v", err)
	}
}

// A PR is checked when the report carries one, never demanded: the engineer's
// container has no GitHub credential, so a mandatory PR would refuse every
// submission it can never satisfy (T3 F7).
func TestAuthorGateAcceptsAReportWithoutPR(t *testing.T) {
	heads := &fakeHeads{head: map[string]HeadResult{"task/flow-I1": {SHA: shaA, Exists: true}}}
	body := `{"exit_code":0,"commit":"` + shaA + `","branch":"task/flow-I1"}`
	svc := gateService(body)
	svc.Heads = heads
	if err := svc.checkAuthorGate(context.Background(), repoWorkflow(), gateTask()); err != nil {
		t.Fatalf("a report without a PR was refused: %v", err)
	}
}

// The repository's own manual and scripts/wt.sh print lowercase task ids. A
// branch built from that text must not be refused (T3 F8).
func TestBranchOwnershipIgnoresCase(t *testing.T) {
	for _, branch := range []string{"task/prd_delivery-i1", "task/PRD_DELIVERY-I1", "task/prd_delivery-i1-r3"} {
		r := fullReport()
		r.Branch = branch
		r.PR = ""
		if got := gateDecision("gate-report", r, "0", "task/prd_delivery-I1", gateAuthorSubmit, nil,
			HeadResult{SHA: shaA, Exists: true}, nil, HeadResult{}, nil); got != nil {
			t.Fatalf("%s was refused: %s", branch, got.Code)
		}
	}
	// A different task (or workflow) still fails, whatever the case.
	r := fullReport()
	r.Branch = "task/wt-workflow"
	r.PR = ""
	if got := gateDecision("gate-report", r, "0", "task/prd_delivery-I1", gateAuthorSubmit, nil,
		HeadResult{SHA: shaA, Exists: true}, nil, HeadResult{}, nil); got == nil || got.Code != "gate_report_branch_mismatch" {
		t.Fatalf("foreign branch got %v", got)
	}
}

// A revision with no produced_by_task cannot name a task, but it still has to
// name this workflow: the fallback is the workflow prefix, never "no check"
// (T3 F9).
func TestUnknownProducerUsesTheWorkflowBranch(t *testing.T) {
	foreign := &Service{Now: time.Now, Heads: &fakeHeads{head: map[string]HeadResult{}}}
	foreign.bodyFn = func(context.Context, string, string) (string, string, bool) {
		return `{"exit_code":0,"commit":"` + shaA + `","branch":"task/wt-workflow"}`, "", true
	}
	def := &spec.Task{ID: "I2", Preset: "review", Reads: []spec.AssetRef{{Asset: "gate-report"}}}
	if err := foreign.checkReviewGates(context.Background(), repoWorkflow(), def); gateCode(err) != "gate_report_invalid" {
		t.Fatalf("unknown producer + foreign branch gave %v, want gate_report_invalid", err)
	}

	same := &Service{Now: time.Now, Heads: &fakeHeads{head: map[string]HeadResult{"task/flow-other": {Exists: false}}}}
	same.bodyFn = foreign.bodyFn
	same.bodyFn = func(context.Context, string, string) (string, string, bool) {
		return `{"exit_code":0,"commit":"` + shaA + `","branch":"task/flow-other"}`, "", true
	}
	if err := same.checkReviewGates(context.Background(), repoWorkflow(), def); err != nil {
		t.Fatalf("same-workflow branch was refused: %v", err)
	}
}
