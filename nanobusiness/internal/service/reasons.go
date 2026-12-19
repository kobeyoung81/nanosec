package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
)

// BlockReason is the machine shape of "why this task cannot move". The panels
// turn Code + Params into one sentence from the shell's locales, so the internal
// code never reaches the screen; Text is the same sentence for API consumers
// (logs, the agent brief) that have no locale.
type BlockReason struct {
	Code   string         `json:"code"`
	Params map[string]any `json:"params,omitempty"`
	Text   string         `json:"text"`
}

// TaskFacts is what a reason needs beyond the task row: asset revisions in this
// instance, and which of them this task produced.
type TaskFacts struct {
	Revision map[string]int             // asset -> highest revision in the instance
	Produced map[string]map[string]bool // asset -> task id -> produced a revision
	// Bound marks the assets this instance has a read address for. An input
	// asset with no produced revision is still readable through it (revision 0),
	// which is what keeps a "read the existing PRD" task from being blocked.
	Bound     map[string]bool
	StartedAt time.Time
	// AckLease is the deployment's receipt window; zero falls back to the
	// default so a TaskFacts{} built by an old test keeps today's text.
	AckLease time.Duration
}

// ackWindow is the receipt window this reason should quote.
func (f TaskFacts) ackWindow() time.Duration {
	if f.AckLease > 0 {
		return f.AckLease
	}
	return defaultAckLease
}

// humanDuration renders a lease for a sentence: 5s -> "5 秒", 5m -> "5 分钟",
// 90s -> "1 分 30 秒", 2h -> "2 小时". Both reason sentences use it.
func humanDuration(d time.Duration) string {
	if d < time.Minute {
		return fmt.Sprintf("%d 秒", int(d/time.Second))
	}
	if d%time.Hour == 0 {
		return fmt.Sprintf("%d 小时", int(d/time.Hour))
	}
	if d%time.Minute == 0 {
		return fmt.Sprintf("%d 分钟", int(d/time.Minute))
	}
	minutes := int(d / time.Minute)
	seconds := int((d % time.Minute) / time.Second)
	return fmt.Sprintf("%d 分 %d 秒", minutes, seconds)
}

// ReasonFor answers why a task is where it is. It returns nil when the task is
// claimable (ready, nothing overdue) or finished: "no reason" is not an error.
func ReasonFor(t *store.Task, def *spec.Task, wf spec.Workflow, facts TaskFacts, now time.Time) *BlockReason {
	if t == nil || def == nil {
		return nil
	}
	if t.State == store.TaskCompleted || t.State == store.TaskFailed || t.State == store.TaskSkipped {
		return nil
	}
	if r := breachReason(t, def, facts, now); r != nil {
		return r
	}
	switch t.State {
	case store.TaskReady:
		return nil
	case store.TaskInProgress:
		if t.Stalled {
			return stalledReason(t)
		}
		if r := outputsReason(t, def, facts); r != nil {
			return r
		}
		return nil
	case store.TaskAssigned:
		attempts := t.DispatchAttempts
		if attempts < 1 {
			attempts = 1
		}
		return &BlockReason{
			Code:   "awaiting_ack",
			Params: map[string]any{"attempts": attempts, "window_seconds": int(facts.ackWindow() / time.Second)},
			Text:   fmt.Sprintf("已派发，等待接手（第 %d 次派发，%s内）", attempts, humanDuration(facts.ackWindow())),
		}
	case store.TaskAwaitingHuman:
		return awaitingHumanReason(t, def, facts)
	}
	// Everything else is pending: either the join is not complete or the reads
	// are not there yet.
	if r := joinReason(t, wf); r != nil {
		return r
	}
	if r := inputsReason(t, def, facts); r != nil {
		return r
	}
	return &BlockReason{Code: "waiting_join", Params: map[string]any{"upstream": []string{}},
		Text: "在等：上游任务"}
}

// awaitingHumanReason is the one sentence the panel, the MCP tool and the API
// read: how many messages were sent, and how many a person may still send. A
// task braked by the rework cap says so instead: it has plenty of dispatches
// left and no more automatic rounds.
func awaitingHumanReason(t *store.Task, def *spec.Task, facts TaskFacts) *BlockReason {
	// Silence timeout lands here with the stall mark; the legacy in-progress stall
	// keeps the same sentence (AC-35).
	if t.Stalled || t.AwaitingCause == store.AwaitSilenceTimeout {
		return stalledReason(t)
	}
	if t.AwaitingCause == store.AwaitTurnFailed {
		category := t.TurnFailureCategory
		if category == "" {
			category = "internal"
		}
		label := turnFailureLabel(category)
		return &BlockReason{
			Code:   store.AwaitTurnFailed,
			Params: map[string]any{"category": category, "label": label},
			Text:   fmt.Sprintf("上次回合失败（%s），请重新派发或改派", label),
		}
	}
	if t.AwaitingCause == store.AwaitStopped {
		return &BlockReason{Code: "stopped", Params: map[string]any{}, Text: "任务已叫停，等待重新派发或改派"}
	}
	if t.AwaitingCause == store.AwaitReworkLimit {
		rework, limit := reworkCount(t), 0
		if l, capped := reworkCapOf(def, t); capped {
			limit = l
		}
		return &BlockReason{
			Code:   store.AwaitReworkLimit,
			Params: map[string]any{"rework": rework, "limit": limit},
			Text:   fmt.Sprintf("返工已达上限（%d/%d），请重新派发或结束流程", rework, limit),
		}
	}
	attempts := t.DispatchAttempts
	if attempts < 1 {
		attempts = 1
	}
	remaining := redispatchMax - (attempts - 1)
	if remaining <= 0 {
		return &BlockReason{
			Code:   "awaiting_human",
			Params: map[string]any{"attempts": attempts, "remaining": 0, "exhausted": true},
			Text:   "已重派 5 次，请改派或结束流程",
		}
	}
	return &BlockReason{
		Code: "awaiting_human",
		Params: map[string]any{"attempts": attempts, "remaining": remaining,
			"window_seconds": int(facts.ackWindow() / time.Second)},
		Text: fmt.Sprintf("已转人工：%s内无人接手（第 %d 次派发），最多再重派 %d 次",
			humanDuration(facts.ackWindow()), attempts, remaining),
	}
}

func evaluatorID(expr string) string {
	if i := strings.IndexByte(expr, ':'); i > 0 {
		return expr[:i]
	}
	return expr
}

// turnFailureLabel is the Chinese category label the panel and the API text
// show for a failed turn. Unknown categories fall back to the raw value so a
// new runtime category is still readable.
func turnFailureLabel(category string) string {
	switch category {
	case "request_timeout":
		return "超时"
	case "provider_unavailable":
		return "上游不可用"
	case "rate_limited":
		return "限流"
	case "provider_auth":
		return "上游认证失败"
	case "provider_not_found":
		return "模型不存在"
	case "context_too_long":
		return "上下文超长"
	case "tool_call_incomplete":
		return "工具调用不完整"
	case "max_iterations":
		return "超出最大回合数"
	case "stopped":
		return "已停止"
	case "internal":
		return "内部错误"
	}
	return category
}

func breachReason(t *store.Task, def *spec.Task, facts TaskFacts, now time.Time) *BlockReason {
	if def.Commitment == nil || def.Commitment.Due == "" {
		return nil
	}
	due, ok := parseDue(def.Commitment.Due, facts.StartedAt)
	if !ok || now.Before(due) {
		return nil
	}
	hours := int(now.Sub(due).Hours())
	owner := "负责人"
	if len(def.Commitment.Escalation) > 0 {
		owner = strings.TrimPrefix(def.Commitment.Escalation[0], "role:")
	}
	return &BlockReason{
		Code:   "commitment_breached",
		Params: map[string]any{"hours": hours, "owner": owner},
		Text:   fmt.Sprintf("已超期 %d 小时，已通知 %s", hours, owner),
	}
}

// joinReason reports an incomplete join. `all` is the default, which is what the
// design's deadlock warning is about: a task with a revise inbound and join=all
// waits forever.
func joinReason(t *store.Task, wf spec.Workflow) *BlockReason {
	var inbound []string
	for _, tr := range wf.Transitions {
		if tr.Activate == t.Key {
			inbound = append(inbound, tr.ID)
		}
	}
	if len(inbound) == 0 {
		return nil
	}
	arrived := map[string]bool{}
	for _, id := range t.Arrivals {
		arrived[id] = true
	}
	need := len(inbound)
	if t.JoinStrategy == "any" {
		if len(arrived) > 0 {
			return nil
		}
		need = 1
	}
	if t.JoinStrategy == "n_of" && t.JoinK > 0 {
		need = t.JoinK
	} else if t.JoinStrategy == "n_of" {
		need = 1
	}
	if len(arrived) >= need {
		return nil
	}
	var missing []string
	for _, tr := range wf.Transitions {
		if tr.Activate != t.Key || arrived[tr.ID] {
			continue
		}
		if tr.On.Node != "" {
			missing = append(missing, tr.On.Node)
		}
	}
	for _, s := range t.Arrivals {
		_ = s
	}
	if len(missing) == 0 {
		missing = []string{"上游"}
	}
	return &BlockReason{Code: "waiting_join", Params: map[string]any{"upstream": missing},
		Text: "在等：" + strings.Join(missing, "、")}
}

func inputsReason(t *store.Task, def *spec.Task, facts TaskFacts) *BlockReason {
	for _, ref := range def.Reads {
		if ref.Required != nil && !*ref.Required {
			continue
		}
		// A pinned revision means "this run must produce at least that number";
		// without one, a bound starting point or any produced revision is enough.
		if ref.Revision != nil && *ref.Revision > 0 {
			if facts.Revision[ref.Asset] < *ref.Revision {
				return &BlockReason{Code: "inputs_missing",
					Params: map[string]any{"asset": ref.Asset, "version": *ref.Revision},
					Text:   fmt.Sprintf("缺 %s（要求第 %d 版以上）", ref.Asset, *ref.Revision)}
			}
			continue
		}
		if facts.Bound[ref.Asset] || facts.Revision[ref.Asset] > 0 {
			continue
		}
		return &BlockReason{Code: "inputs_missing",
			Params: map[string]any{"asset": ref.Asset, "version": 1},
			Text:   fmt.Sprintf("缺 %s（还没有内容，也没有绑定）", ref.Asset)}
	}
	return nil
}

func outputsReason(t *store.Task, def *spec.Task, facts TaskFacts) *BlockReason {
	var missing []string
	for _, ref := range def.Writes {
		if ref.Required != nil && !*ref.Required {
			continue
		}
		if !facts.Produced[ref.Asset][t.ID] {
			missing = append(missing, ref.Asset)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	return &BlockReason{Code: "outputs_missing", Params: map[string]any{"assets": missing},
		Text: "还差 " + strings.Join(missing, "、") + " 未提交"}
}

// stalledReason is why an in-progress task reads "stalled": its lease ran out
// with no asset written, so a person may resume it in place.
func stalledReason(t *store.Task) *BlockReason {
	attempts := t.DispatchAttempts
	if attempts < 1 {
		attempts = 1
	}
	remaining := redispatchMax - (attempts - 1)
	if remaining <= 0 {
		return &BlockReason{
			Code:   "stalled",
			Params: map[string]any{"assignee": t.Assignee, "attempts": attempts, "remaining": 0, "exhausted": true},
			Text:   "已停摆且续派 5 次已用完，请改派或结束流程",
		}
	}
	return &BlockReason{
		Code:   "stalled",
		Params: map[string]any{"assignee": t.Assignee, "attempts": attempts, "remaining": remaining},
		Text:   fmt.Sprintf("已停摆：%s 超出租约没有产出，可续派或改派（还可续派 %d 次）", t.Assignee, remaining),
	}
}

// ReasonAction is the one word the row's button carries for a reason.
func ReasonAction(code string) string {
	switch code {
	case "waiting_join":
		return "查看上游"
	case "inputs_missing":
		return "去补资产"
	case "outputs_missing":
		return "去提交"
	case "commitment_breached":
		return "升级 / 转派"
	case "awaiting_ack":
		return "确认接手"
	case "awaiting_human":
		return "重新派发"
	case "rework_limit":
		return "重新派发"
	case "stalled":
		return "续派"
	case "turn_failed":
		return "重新派发"
	}
	return "去处理"
}

// parseDue reads the ISO-8601 duration the spec allows (P1D, PT2H, PT1H30M).
func parseDue(in string, from time.Time) (time.Time, bool) {
	if from.IsZero() {
		from = time.Now().UTC()
	}
	offset, ok := parseDueOffset(in)
	if !ok {
		return time.Time{}, false
	}
	return from.Add(offset), true
}

// parseDueOffset is parseDue without the anchor: the sweep caches the duration
// per version and adds each instance's own start time, so the definition is read
// once instead of per instance. One parser, so the two readers cannot disagree.
func parseDueOffset(in string) (time.Duration, bool) {
	s := strings.TrimSpace(strings.ToUpper(in))
	if s == "" {
		return 0, false
	}
	days := 0
	rest := s
	if strings.HasPrefix(s, "P") {
		rest = s[1:]
		if i := strings.Index(rest, "T"); i >= 0 {
			days = leadingNumber(rest[:i])
			rest = rest[i+1:]
		} else {
			days = leadingNumber(rest)
			rest = ""
		}
	}
	hours := 0
	minutes := 0
	for rest != "" {
		n := leadingNumber(rest)
		unit := ""
		for i, r := range rest {
			if r < '0' || r > '9' {
				unit = string(r)
				rest = rest[i+1:]
				break
			}
			if i == len(rest)-1 {
				rest = ""
			}
		}
		switch unit {
		case "H":
			hours = n
		case "M":
			minutes = n
		case "S":
			// seconds do not change a sentence that says "hours"
		default:
			return 0, false
		}
	}
	if days == 0 && hours == 0 && minutes == 0 {
		return 0, false
	}
	return time.Duration(days)*24*time.Hour + time.Duration(hours)*time.Hour + time.Duration(minutes)*time.Minute, true
}

func leadingNumber(s string) int {
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	n, _ := strconv.Atoi(s[:i])
	return n
}

// factsFor reads one instance's asset ledger into the shape ReasonFor wants.
func (s *Service) factsFor(ctx context.Context, wf *store.Workflow) (TaskFacts, error) {
	out := TaskFacts{
		Revision: map[string]int{}, Produced: map[string]map[string]bool{},
		Bound: map[string]bool{}, StartedAt: wf.StartedAt,
		AckLease: s.ackLease(),
	}
	for asset, b := range wf.AssetBindings {
		if b.Read != nil {
			out.Bound[asset] = true
		}
	}
	rows, err := s.revisions(ctx, wf.ID)
	if err != nil {
		return out, err
	}
	for _, r := range rows {
		if r.Revision > out.Revision[r.Asset] {
			out.Revision[r.Asset] = r.Revision
		}
		if out.Produced[r.Asset] == nil {
			out.Produced[r.Asset] = map[string]bool{}
		}
		out.Produced[r.Asset][r.Task] = true
	}
	return out, nil
}

// workflowSpec loads the definition an instance is pinned to.
func (s *Service) workflowSpec(ctx context.Context, wf *store.Workflow) (spec.Workflow, error) {
	var wfSpec spec.Workflow
	if wf.VersionID == "" {
		return wfSpec, ErrNotPublished
	}
	if s.seams != nil && s.seams.Spec != nil {
		return s.seams.Spec(ctx, wf)
	}
	var v WorkflowVersion
	if s.DB == nil {
		return wfSpec, ErrNotPublished
	}
	if err := s.DB.Collection("bu_workflow_versions").FindOne(ctx, bson.M{"_id": wf.VersionID}).Decode(&v); err != nil {
		return wfSpec, err
	}
	if err := json.Unmarshal(v.Spec, &wfSpec); err != nil {
		return wfSpec, err
	}
	return wfSpec, nil
}
