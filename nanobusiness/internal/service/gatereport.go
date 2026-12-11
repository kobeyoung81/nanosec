package service

// A gate report is the delivery's own claim: "these bytes built green, on this
// commit, on this branch". The evaluator only ever read exit_code, which proves
// a report exists, not that it belongs to the commit being delivered — the
// failure that let two rounds pass on a stale report. This file turns the claim
// into something the repository can confirm, and refuses the submission before
// anything (including the revision fallback) is written.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/engine"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
)

// gateReport is the machine part of a gate-report body. Commit and Branch are
// what makes the report prove a delivery; PR is required when the task writes a
// repo-bound asset.
type gateReport struct {
	ExitCode *int   `json:"exit_code"`
	Commit   string `json:"commit"`
	Branch   string `json:"branch"`
	PR       string `json:"pr"`
}

// GateProblem is a refused report. Code is what the panels translate; Params is
// what the sentence needs; Text is the same sentence for callers with no locale
// (MCP, logs, the agent brief).
type GateProblem struct {
	Code   string         `json:"code"`
	Text   string         `json:"text"`
	Params map[string]any `json:"params,omitempty"`
}

func (p *GateProblem) Error() string { return p.Text }

// Unwrap lets errors.Is(err, ErrGateBlocked) classify every refusal without
// giving the sentinel a second meaning.
func (p *GateProblem) Unwrap() error { return ErrGateBlocked }

// ErrGateBlocked is the classification sentinel; the code comes from GateProblem.
var ErrGateBlocked = errors.New("gate report does not prove a commit")

func gateProblem(code, text string, params map[string]any) *GateProblem {
	return &GateProblem{Code: code, Text: text, Params: params}
}

// gateKeys is the project's semantic -> report-key mapping.
type gateKeys map[string]string

func (k gateKeys) key(semantic string) string {
	if v := strings.TrimSpace(k[semantic]); v != "" {
		return v
	}
	return semantic
}

// keysOfDelivery is the mapping a unit declares, defaulted to identity.
func keysOfDelivery(d *spec.Delivery) gateKeys {
	out := gateKeys{}
	for _, s := range []string{"exit_code", "commit", "branch", "pr"} {
		out[s] = d.Key(s)
	}
	return out
}

// parseGateReport reads the body the way the platform will: inline JSON only.
// The keys are the project's, so a report is read through the same mapping the
// evaluator uses.
func parseGateReport(body string, keys gateKeys) (*gateReport, *GateProblem) {
	trimmed := strings.TrimSpace(body)
	if trimmed == "" {
		return nil, gateProblem("gate_report_unreadable", "gate-report 不是合格的门禁报告（正文为空）", nil)
	}
	if strings.HasPrefix(trimmed, "```") {
		return nil, gateProblem("gate_report_unreadable", "gate-report 不是合格的门禁报告（不要包 Markdown 代码块）", nil)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal([]byte(trimmed), &raw); err != nil {
		return nil, gateProblem("gate_report_unreadable", "gate-report 不是合格的门禁报告（不是 JSON）", nil)
	}
	var r gateReport
	if v, ok := raw[keys.key("exit_code")]; ok {
		var n int
		if err := json.Unmarshal(v, &n); err == nil {
			r.ExitCode = &n
		}
	}
	if r.ExitCode == nil {
		return nil, gateProblem("gate_report_unreadable", "gate-report 缺少 "+keys.key("exit_code"), nil)
	}
	r.Commit = rawString(raw, keys.key("commit"))
	r.Branch = rawString(raw, keys.key("branch"))
	r.PR = rawString(raw, keys.key("pr"))
	return &r, nil
}

// rawString reads one key as a string; a non-string value reads as empty, which
// the shape checks then refuse.
func rawString(raw map[string]json.RawMessage, key string) string {
	v, ok := raw[key]
	if !ok {
		return ""
	}
	var s string
	if err := json.Unmarshal(v, &s); err != nil {
		return ""
	}
	return s
}

// presentKeys is the report's key set, which is what "declared field present"
// means: the key exists, whatever its value.
func presentKeys(body string) map[string]bool {
	var raw map[string]json.RawMessage
	out := map[string]bool{}
	if err := json.Unmarshal([]byte(strings.TrimSpace(body)), &raw); err != nil {
		return out
	}
	for k := range raw {
		out[k] = true
	}
	return out
}

// extraGateKeys lists declared-required keys the report does not carry. The
// three built-in ones are excluded on purpose: each already has its own refusal
// code, and that code set is part of the published behaviour.
func extraGateKeys(present map[string]bool, required []string) []string {
	builtin := map[string]bool{"exit_code": true, "commit": true, "branch": true}
	var missing []string
	for _, sem := range required {
		if builtin[sem] || present[sem] {
			continue
		}
		missing = append(missing, sem)
	}
	sort.Strings(missing)
	return missing
}

// gateReportHasField separates "no commit at all" (a legacy report) from
// "commit: ”".
func gateReportHasField(body, field string) bool {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal([]byte(strings.TrimSpace(body)), &obj); err != nil {
		return false
	}
	_, ok := obj[field]
	return ok
}

// gateMode decides which of the two readings applies; see §5.1 for the order.
type gateMode int

const (
	gateAuthorSubmit gateMode = iota // the task wrote the report: the branch must exist
	gateReadSubmit                   // a review task reads it: a gone branch is merged
	gateCompletion                   // the instance is ending: same as read
)

var commitRE = regexp.MustCompile(`^[0-9a-f]{40}$`)

func commitShape(commit string) bool { return commitRE.MatchString(commit) }

// validGateRef keeps a report-supplied ref from becoming an argument:
// ^[A-Za-z0-9][A-Za-z0-9._/-]{0,199}$ , no ".." . The rule lives in spec because
// a branch pattern is judged by the same one.
func validGateRef(ref string) bool { return spec.ValidRef(ref) }

// prNumber accepts a URL or a bare number:
// https://github.com/o/r/pull/28 , https://gitlab.com/o/r/-/merge_requests/28 , "28".
func prNumber(pr string) (int, bool) {
	pr = strings.TrimSpace(pr)
	if n, err := strconv.Atoi(pr); err == nil && n > 0 {
		return n, true
	}
	for _, marker := range []string{"/pull/", "/merge_requests/"} {
		if i := strings.Index(pr, marker); i >= 0 {
			rest := strings.TrimSuffix(pr[i+len(marker):], "/")
			if n, err := strconv.Atoi(rest); err == nil && n > 0 {
				return n, true
			}
		}
	}
	return 0, false
}

// branchFor is the branch a task delivers on, rendered from the unit's declared
// pattern. No declaration renders task/<workflow>-<task>, exactly as before.
func branchFor(wf *store.Workflow, key string) string {
	return spec.RenderBranch(wf.Delivery, wf.WorkflowID, key)
}

// branchWildcard is the pattern with the task placeholder unknown: the halves a
// branch must have. It keeps today's "any task of this workflow" relaxation for
// a producer nobody recorded.
func branchWildcard(wf *store.Workflow) (left, right string) {
	p := wf.Delivery.Pattern()
	i := strings.Index(p, "{task}")
	if i < 0 {
		i = len(p)
	}
	left = strings.ReplaceAll(p[:i], "{workflow}", wf.WorkflowID)
	right = strings.ReplaceAll(p[i+len("{task}"):], "{workflow}", wf.WorkflowID)
	return left, right
}

func branchMatchesWildcard(branch, left, right string) bool {
	b := strings.ToLower(branch)
	return b == strings.ToLower(left+right) ||
		(strings.HasPrefix(b, strings.ToLower(left)) && strings.HasSuffix(b, strings.ToLower(right)))
}

// wantsBranch answers the branch a report must be on, plus the predicate to use
// when the producer was not recorded. A known producer gets its exact branch and
// a nil predicate (gateDecision falls back to branchOfTask); an unknown one gets
// the pattern's wildcard and a message-only sample.
func (s *Service) wantsBranch(wf *store.Workflow, key string) (want string, onBranch func(string) bool) {
	if key != "" {
		return branchFor(wf, key), nil
	}
	left, right := branchWildcard(wf)
	return left + "<task>" + right, func(b string) bool { return branchMatchesWildcard(b, left, right) }
}

// branchOfTask accepts the task's own branch and a suffixed form of it (a retry
// or a scoped name), never a sibling task's branch. The comparison ignores case:
// git is case-sensitive, but the repository's own manual and scripts/wt.sh show
// lowercase task ids (task/prd_delivery-i1), and refusing the spelling the
// handbook prints would be a trap, not a safeguard.
func branchOfTask(branch, want string) bool {
	b, w := strings.ToLower(branch), strings.ToLower(want)
	return b == w || strings.HasPrefix(b, w+"-")
}

// taskKeyOf turns a produced_by id ("wf_1:I1") into its task key.
func taskKeyOf(id string) string {
	if i := strings.LastIndex(id, ":"); i >= 0 {
		return id[i+1:]
	}
	return id
}

func short(sha string) string {
	if len(sha) > 12 {
		return sha[:12]
	}
	return sha
}

// gateDecision is the judgement as a pure function: fields in, verdict out.
// Head and PR results come from the caller, so a test never needs git or Mongo.
func gateDecision(asset string, r *gateReport, want, wantBranch string, mode gateMode,
	onBranch func(string) bool, head HeadResult, headErr error, prHead HeadResult, prErr error) *GateProblem {
	if r == nil || r.ExitCode == nil {
		if mode == gateAuthorSubmit {
			return gateProblem("gate_report_unreadable", "gate-report 不是合格的门禁报告（缺 exit_code）", map[string]any{"asset": asset})
		}
		return nil
	}
	if strconv.Itoa(*r.ExitCode) != want {
		return gateProblem("gate_report_exit_nonzero",
			fmt.Sprintf("gate-report 的 exit_code 是 %d，要求 %s", *r.ExitCode, want),
			map[string]any{"asset": asset, "expected": want, "actual": strconv.Itoa(*r.ExitCode)})
	}
	if !commitShape(r.Commit) {
		if mode == gateAuthorSubmit {
			return gateProblem("gate_report_commit_missing",
				"gate-report 没有 commit（40 位小写十六进制）", map[string]any{"asset": asset})
		}
		return gateProblem("gate_report_invalid",
			asset+" 不是合格的门禁报告（缺 commit 或格式不对）", map[string]any{"asset": asset})
	}
	if !validGateRef(r.Branch) {
		if mode == gateAuthorSubmit {
			return gateProblem("gate_report_branch_missing", "gate-report 没有 branch", map[string]any{"asset": asset})
		}
		return gateProblem("gate_report_invalid",
			asset+" 不是合格的门禁报告（分支名不合法）", map[string]any{"asset": asset})
	}
	// The report only proves a delivery on the task's own branch: a report
	// fetched from anywhere else (a sibling workflow, an unrelated branch) can
	// build green and prove nothing about this seat's commit.
	mismatch := false
	switch {
	case onBranch != nil:
		mismatch = !onBranch(r.Branch)
	case wantBranch != "":
		mismatch = !branchOfTask(r.Branch, wantBranch)
	}
	if mismatch {
		if mode == gateAuthorSubmit {
			return gateProblem("gate_report_branch_mismatch",
				fmt.Sprintf("gate-report 的分支 %s 不是本任务的交付分支（应以 %s 开头）", r.Branch, wantBranch),
				map[string]any{"asset": asset, "expected": wantBranch, "actual": r.Branch})
		}
		return gateProblem("gate_report_invalid",
			asset+" 不是合格的门禁报告（分支不属于产生它的任务）", map[string]any{"asset": asset})
	}
	if headErr != nil {
		return gateProblem("gate_report_head_unknown",
			fmt.Sprintf("无法解析分支 %s 的头，报告不能自证", r.Branch),
			map[string]any{"asset": asset, "branch": r.Branch})
	}
	if !head.Exists {
		if mode == gateAuthorSubmit {
			return gateProblem("gate_report_head_unknown",
				fmt.Sprintf("分支 %s 不存在，报告不能自证", r.Branch),
				map[string]any{"asset": asset, "branch": r.Branch})
		}
		// The branch is gone because the squash merge deleted it.
		return nil
	}
	if head.SHA != r.Commit {
		if mode == gateAuthorSubmit {
			return gateProblem("gate_report_commit_mismatch",
				fmt.Sprintf("gate-report 的 commit 是 %s，分支 %s 的头是 %s", short(r.Commit), r.Branch, short(head.SHA)),
				map[string]any{"asset": asset, "expected": short(r.Commit), "actual": short(head.SHA)})
		}
		return gateProblem("gate_report_stale",
			fmt.Sprintf("%s 与分支头不一致：报告对应 %s，分支头 %s", asset, short(r.Commit), short(head.SHA)),
			map[string]any{"asset": asset, "expected": short(r.Commit), "actual": short(head.SHA)})
	}
	// A PR is validated when the report carries one, never demanded: the spec
	// has no "this task declares a PR" field, and the engineer's container has
	// no GitHub credential, so a mandatory PR would make the gate refuse every
	// submission it can never satisfy.
	if pr := strings.TrimSpace(r.PR); pr != "" && mode != gateCompletion {
		number, ok := prNumber(pr)
		if !ok {
			return gateProblem("gate_report_pr_unresolved",
				"无法解析 PR 的提交："+pr, map[string]any{"asset": asset, "pr": pr})
		}
		if prErr != nil || !prHead.Exists {
			return gateProblem("gate_report_pr_unresolved",
				"无法解析 PR 的提交："+pr, map[string]any{"asset": asset, "pr": pr})
		}
		if prHead.SHA != r.Commit {
			return gateProblem("gate_report_pr_mismatch",
				fmt.Sprintf("PR 的提交是 %s，与报告的 %s 不同", short(prHead.SHA), short(r.Commit)),
				map[string]any{"asset": asset, "expected": short(r.Commit), "actual": short(prHead.SHA)})
		}
		_ = number
	}
	return nil
}

// exitCodeGate reads the run_exit_code evaluator's asset and wanted code. It
// shares the argument rules with engine.Evaluate (params beat positional args).
func exitCodeGate(def *spec.Task) (asset, want string, ok bool) {
	id, params := engine.IntentParams(def.Intent)
	if id != "run_exit_code" {
		return "", "", false
	}
	asset, _ = params["asset"].(string)
	switch v := params["want"].(type) {
	case string:
		want = v
	case int:
		want = strconv.Itoa(v)
	case float64:
		want = strconv.Itoa(int(v))
	}
	if asset == "" || want == "" {
		return "", "", false
	}
	return asset, want, true
}

// taskRepo returns the repository of the repo-bound asset this task writes. It
// deliberately does not know the asset's name: a platform rule, not a project's.
// No repo write means the task does not deliver code, so it is not gate-judged.
func (s *Service) taskRepo(wf *store.Workflow, def *spec.Task) (string, bool) {
	for _, ref := range def.Writes {
		b, ok := wf.AssetBindings[ref.Asset]
		if !ok {
			continue
		}
		for _, loc := range []*spec.Locator{b.Write, b.Read} {
			if loc != nil && loc.Repo != nil && strings.TrimSpace(loc.Repo.URL) != "" {
				return loc.Repo.URL, true
			}
		}
	}
	return "", false
}

// workflowRepo is the read side's repository: the first repo-typed binding in
// the instance (sorted by asset id, so the choice is deterministic).
func (s *Service) workflowRepo(wf *store.Workflow) (string, bool) {
	assets := make([]string, 0, len(wf.AssetBindings))
	for asset := range wf.AssetBindings {
		assets = append(assets, asset)
	}
	sort.Strings(assets)
	for _, asset := range assets {
		b := wf.AssetBindings[asset]
		for _, loc := range []*spec.Locator{b.Read, b.Write} {
			if loc != nil && loc.Repo != nil && strings.TrimSpace(loc.Repo.URL) != "" {
				return loc.Repo.URL, true
			}
		}
	}
	return "", false
}

// latestAssetBody is the one reader of a report's bytes. facts.AssetContent
// delegates here, so the evaluator and the gate read the same row.
func (s *Service) latestAssetBody(ctx context.Context, workflowID, asset string) (string, bool) {
	content, _, ok := s.latestAssetRow(ctx, workflowID, asset)
	return content, ok
}

// latestAssetRow also names the task that produced the row, which is what makes
// "is this branch this task's branch" answerable on the read side.
func (s *Service) latestAssetRow(ctx context.Context, workflowID, asset string) (content, producedBy string, ok bool) {
	if s.bodyFn != nil {
		return s.bodyFn(ctx, workflowID, asset)
	}
	if s.DB == nil {
		return "", "", false
	}
	return s.assetRow(ctx, workflowID, asset)
}

// checkGates dispatches on what the task is: a gate producer is judged on its
// own report, a review task on every gate report it reads.
func (s *Service) checkGates(ctx context.Context, wf *store.Workflow, def *spec.Task) error {
	if def == nil {
		return nil
	}
	if def.Preset == "review" {
		return s.checkReviewGates(ctx, wf, def)
	}
	if _, _, ok := exitCodeGate(def); !ok {
		return nil
	}
	if _, ok := s.taskRepo(wf, def); !ok {
		return nil
	}
	return s.checkAuthorGate(ctx, wf, def)
}

// checkAuthorGate is the author-side judgement for a run_exit_code task.
func (s *Service) checkAuthorGate(ctx context.Context, wf *store.Workflow, def *spec.Task) error {
	asset, want, ok := exitCodeGate(def)
	if !ok {
		return nil
	}
	repo, ok := s.taskRepo(wf, def)
	if !ok {
		return nil
	}
	body, ok := s.latestAssetBody(ctx, wf.ID, asset)
	if !ok {
		return gateProblem("gate_report_unreadable",
			asset+" 还没有可读的正文，门禁报告不能自证", map[string]any{"asset": asset})
	}
	keys := keysOfDelivery(wf.Delivery)
	r, problem := parseGateReport(body, keys)
	if problem != nil {
		if problem.Params == nil {
			problem.Params = map[string]any{"asset": asset}
		}
		s.logRejected(problem.Code, wf, def, asset)
		return problem
	}
	// Declared extras are judged here: the three built-ins keep their own codes.
	if missing := extraGateKeys(presentKeys(body), wf.Delivery.Required()); len(missing) > 0 {
		problem = gateProblem("gate_report_missing_field",
			asset+" 的门禁报告缺字段："+strings.Join(missing, "、"),
			map[string]any{"asset": asset, "missing": missing})
		s.logRejected(problem.Code, wf, def, asset)
		return problem
	}
	var head HeadResult
	var headErr error
	if validGateRef(r.Branch) {
		head, headErr = s.headResolver().Head(ctx, repo, r.Branch)
	}
	var prHead HeadResult
	var prErr error
	if n, ok := prNumber(r.PR); ok {
		prHead, prErr = s.headResolver().PRHead(ctx, repo, n)
	}
	problem = gateDecision(asset, r, want, branchFor(wf, def.ID), gateAuthorSubmit, nil, head, headErr, prHead, prErr)
	if problem == nil {
		return nil
	}
	if problem.Params == nil {
		problem.Params = map[string]any{"asset": asset}
	}
	s.logRejected(problem.Code, wf, def, asset)
	return problem
}

// checkReviewGates is the read-side judgement for a preset=review task.
func (s *Service) checkReviewGates(ctx context.Context, wf *store.Workflow, def *spec.Task) error {
	repo, ok := s.workflowRepo(wf)
	if !ok {
		return nil
	}
	keys := keysOfDelivery(wf.Delivery)
	for _, asset := range s.reviewGateAssets(ctx, wf, def) {
		body, producedBy, ok := s.latestAssetRow(ctx, wf.ID, asset)
		if !ok {
			continue
		}
		r, problem := parseGateReport(body, keys)
		if problem != nil || r == nil {
			continue // not a gate report: a design, the standards
		}
		// A legacy report (no commit) was written under the old rules: it cannot
		// prove a commit, and refusing every review of it would block the flow
		// forever. Completion skips it too, so the two readings agree. The test
		// uses the mapped key, or a unit with its own names would skip every
		// report it writes.
		if !gateReportHasField(body, keys.key("commit")) {
			continue
		}
		if missing := extraGateKeys(presentKeys(body), wf.Delivery.Required()); len(missing) > 0 {
			problem := gateProblem("gate_report_missing_field",
				asset+" 的门禁报告缺字段："+strings.Join(missing, "、"),
				map[string]any{"asset": asset, "missing": missing})
			s.logRejected(problem.Code, wf, def, asset)
			return problem
		}
		wantBranch, onBranch := s.wantsBranch(wf, taskKeyOf(producedBy))
		var head HeadResult
		var headErr error
		if !validGateRef(r.Branch) {
			// gateDecision reports the malformed branch without a network call.
			headErr = nil
		} else {
			head, headErr = s.headResolver().Head(ctx, repo, r.Branch)
		}
		var prHead HeadResult
		var prErr error
		if n, ok := prNumber(r.PR); ok {
			prHead, prErr = s.headResolver().PRHead(ctx, repo, n)
		}
		if problem := gateDecision(asset, r, "0", wantBranch, gateReadSubmit, onBranch, head, headErr, prHead, prErr); problem != nil {
			s.logRejected(problem.Code, wf, def, asset)
			return problem
		}
	}
	return nil
}

// reviewGateAssets lists the read assets of a review task whose newest inline
// body is a gate report. Anything else it reads is skipped, not an error.
func (s *Service) reviewGateAssets(ctx context.Context, wf *store.Workflow, def *spec.Task) []string {
	out := []string{}
	keys := keysOfDelivery(wf.Delivery)
	for _, ref := range def.Reads {
		body, ok := s.latestAssetBody(ctx, wf.ID, ref.Asset)
		if !ok {
			continue
		}
		if r, problem := parseGateReport(body, keys); problem == nil && r != nil {
			out = append(out, ref.Asset)
		}
	}
	return out
}

// blockOnStaleGates is the completion-time judgement over completed
// run_exit_code tasks. It returns the sentence to emit when one is stale.
func (s *Service) blockOnStaleGates(ctx context.Context, wf *store.Workflow, wfSpec spec.Workflow) (string, bool) {
	repo, ok := s.workflowRepo(wf)
	if !ok {
		return "", false
	}
	for _, def := range wfSpec.Tasks {
		asset, _, ok := exitCodeGate(&def)
		if !ok {
			continue
		}
		body, producedBy, ok := s.latestAssetRow(ctx, wf.ID, asset)
		if !ok {
			continue
		}
		keys := keysOfDelivery(wf.Delivery)
		if !gateReportHasField(body, keys.key("commit")) {
			continue // a legacy report: no claim to check, no retroactive block
		}
		r, problem := parseGateReport(body, keys)
		if problem != nil || r == nil {
			continue
		}
		if missing := extraGateKeys(presentKeys(body), wf.Delivery.Required()); len(missing) > 0 {
			problem := gateProblem("gate_report_missing_field",
				asset+" 的门禁报告缺字段："+strings.Join(missing, "、"),
				map[string]any{"asset": asset, "missing": missing})
			s.logRejected(problem.Code, wf, &def, asset)
			return problem.Text, true
		}
		wantBranch, onBranch := s.wantsBranch(wf, taskKeyOf(producedBy))
		head, headErr := s.headResolver().Head(ctx, repo, r.Branch)
		if problem := gateDecision(asset, r, "0", wantBranch, gateCompletion, onBranch, head, headErr, HeadResult{}, nil); problem != nil {
			s.logRejected(problem.Code, wf, &def, asset)
			return problem.Text, true
		}
	}
	return "", false
}

// gateFindings is the task-detail projection: for a completed run_exit_code
// task whose branch moved on, one reason. Branch only (no PR) and cached, so a
// page view costs at most one git call per 30s.
func (s *Service) gateFindings(ctx context.Context, wf *store.Workflow, wfSpec spec.Workflow) map[string]BlockReason {
	out := map[string]BlockReason{}
	repo, ok := s.workflowRepo(wf)
	if !ok {
		return out
	}
	for _, def := range wfSpec.Tasks {
		asset, _, ok := exitCodeGate(&def)
		if !ok {
			continue
		}
		t, ok := s.Store.LoadTask(wf.ID + ":" + def.ID)
		if !ok || t.State != store.TaskCompleted {
			continue
		}
		body, ok := s.latestAssetBody(ctx, wf.ID, asset)
		if !ok {
			continue
		}
		keys := keysOfDelivery(wf.Delivery)
		r, problem := parseGateReport(body, keys)
		if problem != nil || r == nil {
			continue
		}
		if !gateReportHasField(body, keys.key("commit")) {
			out[def.ID] = BlockReason{Code: "gate_report_invalid",
				Params: map[string]any{"asset": asset},
				Text:   asset + " 不是合格的门禁报告（缺 commit 或格式不对）"}
			continue
		}
		if !commitShape(r.Commit) || !validGateRef(r.Branch) {
			out[def.ID] = BlockReason{Code: "gate_report_invalid",
				Params: map[string]any{"asset": asset},
				Text:   asset + " 不是合格的门禁报告（缺 commit 或格式不对）"}
			continue
		}
		if !branchOfTask(r.Branch, branchFor(wf, def.ID)) {
			out[def.ID] = BlockReason{Code: "gate_report_invalid",
				Params: map[string]any{"asset": asset},
				Text:   asset + " 不是合格的门禁报告（分支不属于产生它的任务）"}
			continue
		}
		head, headErr := s.headResolver().Head(ctx, repo, r.Branch)
		if headErr != nil || !head.Exists {
			continue // unknown or merged: nothing to show
		}
		if head.SHA != r.Commit {
			out[def.ID] = BlockReason{Code: "gate_report_stale",
				Params: map[string]any{"asset": asset, "expected": short(r.Commit), "actual": short(head.SHA)},
				Text: fmt.Sprintf("%s 与分支头不一致：报告对应 %s，分支头 %s",
					asset, short(r.Commit), short(head.SHA))}
		}
	}
	return out
}

// assetContent is the one query behind a report's bytes: the newest revision of
// one asset inside one instance.
func (s *Service) assetRow(ctx context.Context, workflowID, asset string) (string, string, bool) {
	var row struct {
		Content    string `bson:"content"`
		ProducedBy string `bson:"produced_by_task"`
	}
	if err := s.DB.Collection("bu_asset_revisions").FindOne(ctx,
		bson.M{"workflow_id": workflowID, "asset_id": asset},
		options.FindOne().SetSort(bson.D{{Key: "revision", Value: -1}})).Decode(&row); err != nil {
		return "", "", false
	}
	if strings.TrimSpace(row.Content) == "" {
		return "", "", false
	}
	return row.Content, row.ProducedBy, true
}

func (s *Service) logRejected(code string, wf *store.Workflow, def *spec.Task, asset string) {
	slog.Debug("gate: report rejected", "code", code, "workflow", wf.ID, "task", def.ID, "asset", asset)
}
