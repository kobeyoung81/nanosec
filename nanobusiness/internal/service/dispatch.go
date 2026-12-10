package service

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/dispatch"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
)

// SetBus installs the dispatch client. Without it the engine still runs; tasks
// bound to an agent simply wait for a person to pick them up.
func (s *Service) SetBus(p *dispatch.Poster) {
	if p == nil {
		s.Bus = nil
		return
	}
	s.Bus = p
}

// dispatchRetry is how long the sweep waits before re-posting a failed dispatch.
const dispatchRetry = 30 * time.Second

// dispatchMaxAttempts stops re-posting a task whose agent never comes online.
const dispatchMaxAttempts = 5

// ackLease is how long a dispatched task waits for its assignee to acknowledge.
// It only bounds the receipt: an agent that never picks the message up hands the
// task back, and the seat stays exactly as the definition bound it.
const ackLease = 5 * time.Minute

// workLease bounds a task that was acknowledged. Every asset write renews it, so
// it measures silence, not effort: a long job stays alive by working.
const workLease = 2 * time.Hour

// maybeDispatch sends one ready task to the first agent bound to its seat. It is
// idempotent: a task that already reached the bus is not posted twice.
func (s *Service) maybeDispatch(ctx context.Context, wf *store.Workflow, key string) {
	if s.Bus == nil || wf == nil {
		return
	}
	def, wfSpec, err := s.taskDefinition(ctx, wf, key)
	if err != nil || def == nil {
		return
	}
	role := strings.TrimPrefix(def.Grant, "role:")
	agents, err := s.agentBindings(ctx, wf.OrgID, wf.BUID, role)
	if err != nil || len(agents) == 0 {
		return
	}
	task, ok := s.Store.LoadTask(wf.ID + ":" + key)
	if !ok || task.State != store.TaskReady || task.DispatchedAt != nil {
		return
	}
	if task.DispatchAttempts >= dispatchMaxAttempts {
		return
	}
	// Round-robin over the seat's agents instead of always the first one: with two
	// agents bound to a role, the second never received anything.
	agentID := agents[int(task.Seq)%len(agents)]
	msg := dispatch.Message{
		UserID:    strings.TrimPrefix(wf.OrgID, PrincipalUser),
		AgentID:   agentID,
		Channel:   "bu",
		ChatID:    task.ID,
		SessionID: "bu:" + wf.ID + ":" + task.ID,
		SenderID:  "bu:" + wf.BUID,
		MessageID: "bu:" + task.ID + ":" + fmt.Sprint(task.Seq),
		Content:   renderTaskBrief(wf, task, def, wfSpec, s.upstreamSummaries(ctx, wf, def)),
		Metadata: map[string]any{
			"source":     "bu",
			"agent_mode": "build",
			"bu": map[string]any{
				"bu_id":        wf.BUID,
				"workflow_id":  wf.ID,
				"workflow":     wf.WorkflowID,
				"task_id":      task.ID,
				"task_key":     task.Key,
				"ack_required": true,
			},
		},
		Timestamp: s.Now(),
	}
	now := s.Now()
	perr := s.Bus.PostInbound(ctx, msg)
	err = s.Store.UpdateTask(task.ID, store.TaskReady, task.Seq, func(cur *store.Task) {
		cur.DispatchAttempts++
		cur.UpdatedAt = now
		if perr == nil {
			cur.DispatchedAt = &now
			cur.DispatchError = ""
			return
		}
		cur.DispatchError = perr.Error()
	})
	if err != nil {
		return
	}
	if perr != nil {
		if _, e := s.emit(ctx, wf.OrgID, wf, "task.dispatch_failed", key, "", "dispatch", "engine"); e != nil {
			return
		}
		return
	}
	if _, e := s.emit(ctx, wf.OrgID, wf, "task.dispatched", key, "", "dispatch", "engine"); e != nil {
		return
	}
	// Delivery is assignment: the seat already decided who works this task, so
	// the engine writes the owner and starts the receipt clock. The assignee
	// acknowledges next; nobody has to compete for it.
	assigned, aerr := s.Store.Assign(task.ID, PrincipalAgent+agentID, ackLease)
	if aerr != nil {
		// Somebody moved the task between the post and the assignment; the next
		// sweep sees the new state and does the right thing.
		return
	}
	if _, e := s.emit(ctx, wf.OrgID, wf, "task.assigned", key, "", assigned.Assignee, "engine"); e != nil {
		return
	}
}

// renderTaskBrief is the paragraph the agent reads. It names the task id and says
// that task_submit is the only way to finish, because a model that answers "done"
// in prose leaves the task untouched.
func renderTaskBrief(wf *store.Workflow, task *store.Task, def *spec.Task, wfSpec spec.Workflow, upstream map[string]string) string {
	var b strings.Builder
	title := def.Title
	if title == "" {
		title = def.ID
	}
	fmt.Fprintf(&b, "【业务单元任务】%s · %s · %s %s\n", wf.BUID, wf.WorkflowID, def.ID, title)
	b.WriteString("任务已派给你（task_id=" + task.ID + "）。先调用 task_ack 确认接手，再开始；完成后用 task_submit 提交。\n")
	if len(def.Reads) > 0 {
		var names []string
		for _, r := range def.Reads {
			names = append(names, r.Asset)
		}
		b.WriteString("要读：" + strings.Join(names, "、") + "\n")
	}
	if len(def.Writes) > 0 {
		var names []string
		for _, w := range def.Writes {
			names = append(names, w.Asset)
		}
		b.WriteString("要写：" + strings.Join(names, "、") + "（先 asset_put，再 task_submit）\n")
	}
	if text := intentText(def.Intent); text != "" {
		b.WriteString("完成条件：" + text + "\n")
	}

	// What this task is for, in the definition's own words. An empty prompt is
	// the difference between "do the task" and "do it the way this project
	// expects", which is exactly what a new agent has no way to know.
	if p := strings.TrimSpace(def.Prompt); p != "" {
		b.WriteString("\n本任务要求：\n" + p + "\n")
	}

	// What each upstream delivery says to its consumer. Without this the agent
	// has to read every input in full just to find the two lines that matter.
	if len(upstream) > 0 {
		ids := make([]string, 0, len(upstream))
		for id := range upstream {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		b.WriteString("\n上游要点：\n")
		for _, id := range ids {
			fmt.Fprintf(&b, "- %s：%s\n", id, upstream[id])
		}
	}

	// Fixed inputs bound to the unit: read them before starting. Listing the
	// addresses (not their names) is what makes this work for any domain pack —
	// nothing here assumes which assets a project keeps.
	if len(wf.AssetBindings) > 0 {
		ids := make([]string, 0, len(wf.AssetBindings))
		for id := range wf.AssetBindings {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		var lines []string
		for _, id := range ids {
			if loc := wf.AssetBindings[id].Read; loc != nil {
				lines = append(lines, fmt.Sprintf("- %s：%s（开工前先看）", id, describeLocator(*loc)))
			}
		}
		if len(lines) > 0 {
			b.WriteString("\n固定输入：\n" + strings.Join(lines, "\n") + "\n")
		}
	}

	b.WriteString("\n完成任务的唯一方式是调用 task_submit；只回复一句话不会改变任务状态。")
	_ = wfSpec

	out := b.String()
	if len(out) > briefMaxBytes {
		cut := briefMaxBytes
		for cut > 0 && !utf8.RuneStart(out[cut]) {
			cut--
		}
		out = out[:cut] + "\n（简报已截断）"
	}
	return out
}

// briefMaxBytes keeps one task message readable. Beyond this the model spends
// its attention on the brief instead of the work.
const briefMaxBytes = 4 << 10

// upstreamSummaries collects the "给下游的摘要" section of each input's newest
// revision. A delivery without that section contributes nothing: the engine does
// not invent a summary from prose it cannot judge.
func (s *Service) upstreamSummaries(ctx context.Context, wf *store.Workflow, def *spec.Task) map[string]string {
	out := map[string]string{}
	if s.DB == nil || wf == nil || def == nil {
		return out
	}
	for _, r := range def.Reads {
		var row struct {
			Content string `bson:"content"`
		}
		err := s.DB.Collection("bu_asset_revisions").FindOne(ctx,
			bson.M{"workflow_id": wf.ID, "asset_id": r.Asset},
			options.FindOne().SetSort(bson.D{{Key: "revision", Value: -1}})).Decode(&row)
		if err != nil {
			continue
		}
		if sum := extractSummary(row.Content); sum != "" {
			out[r.Asset] = sum
		}
	}
	return out
}

// extractSummary returns the body of a "给下游的摘要" section, capped at 200
// characters. Both heading spellings are accepted so a delivery does not have to
// guess which one the engine reads.
func extractSummary(content string) string {
	// Only a heading counts. A delivery that merely mentions "给下游的摘要" in a
	// sentence — a requirement describing the convention, for instance — must not
	// be summarised from that sentence: the first version of this function did
	// exactly that and pulled a brief's own examples into its summary.
	markers := map[string]bool{"给下游的摘要": true, "给下游的要点": true}
	lines := strings.Split(content, "\n")
	start := -1
	for i, line := range lines {
		text := strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(line), "#"))
		text = strings.TrimSuffix(strings.TrimSpace(text), "：")
		text = strings.TrimSuffix(text, ":")
		if markers[text] {
			start = i
			break
		}
	}
	if start < 0 {
		return ""
	}
	body := strings.Join(lines[start+1:], "\n")
	if next := strings.Index(body, "\n## "); next >= 0 {
		body = body[:next]
	}
	body = strings.TrimSpace(body)
	body = strings.Trim(body, "*#- ")
	body = strings.Join(strings.Fields(body), " ")
	if body == "" {
		return ""
	}
	if utf8.RuneCountInString(body) > 200 {
		body = string([]rune(body)[:200]) + "…"
	}
	return body
}

// describeLocator renders one binding address for the brief. It names the shape
// rather than the tool: an agent needs to know "this is a repository at ref X",
// not which connector produced it.
func describeLocator(l spec.Locator) string {
	switch l.Type {
	case "inline":
		if strings.TrimSpace(l.Text) != "" {
			return "内联文本"
		}
		return "内联（空）"
	case "artifact":
		if l.Artifact != nil {
			return fmt.Sprintf("作品库 %s（seq %d）", l.Artifact.ID, l.Artifact.Seq)
		}
		return "作品库"
	case "repo":
		if l.Repo != nil {
			ref := l.Repo.Ref
			if ref == "" {
				ref = "默认分支"
			}
			return fmt.Sprintf("仓库 %s @ %s", l.Repo.URL, ref)
		}
		return "仓库"
	case "uri":
		return l.URI
	}
	return l.Type
}

func intentText(in spec.Intent) string {
	if in.Text != "" {
		return in.Text
	}
	if in.Acceptance != "" {
		return in.Acceptance
	}
	return in.Desired
}

// retryDispatch re-posts tasks whose last dispatch failed and whose attempt is
// old enough. It runs from the sweep, never from a request.
func (s *Service) retryDispatch(ctx context.Context, now time.Time) {
	for _, t := range s.Store.ListTasks(func(t *store.Task) bool {
		return t.State == store.TaskReady && t.DispatchedAt == nil && t.DispatchError != "" &&
			t.DispatchAttempts < dispatchMaxAttempts && now.Sub(t.UpdatedAt) >= dispatchRetry
	}) {
		wf, ok := s.Store.LoadWorkflow(t.WorkflowID)
		if !ok {
			continue
		}
		s.maybeDispatch(ctx, wf, t.Key)
	}
}
