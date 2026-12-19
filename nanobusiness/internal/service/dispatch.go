package service

import (
	"context"
	"fmt"
	"log/slog"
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

// defaultAckLease is the receipt window when the deployment configures none. It
// only bounds the receipt: an agent that never picks the message up hands the
// task back, and the seat stays exactly as the definition bound it.
const defaultAckLease = 5 * time.Minute

// defaultWorkLease bounds a task that was acknowledged. Every asset write, turn
// heartbeat and turn report renews it, so it measures silence, not effort: a
// long job stays alive by working. The runtime heartbeats at one third of it.
const defaultWorkLease = 15 * time.Minute

// ackLease is the effective receipt window. One accessor, so no caller can read
// the zero field and wait five microseconds.
func (s *Service) ackLease() time.Duration {
	if s.AckLease > 0 {
		return s.AckLease
	}
	return defaultAckLease
}

// workLease is the effective silence window; zero means defaultWorkLease.
func (s *Service) workLease() time.Duration {
	if s.WorkLease > 0 {
		return s.WorkLease
	}
	return defaultWorkLease
}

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
	task, ok := s.Store.LoadTask(wf.ID + ":" + key)
	if !ok || task.State != store.TaskReady || task.DispatchedAt != nil {
		return
	}
	role := seatOf(def, task)
	agents, err := s.agentBindings(ctx, wf.OrgID, wf.BUID, role)
	if err != nil || len(agents) == 0 {
		return
	}
	if task.DispatchFailures >= dispatchMaxAttempts {
		return
	}
	// Round-robin over the seat's agents instead of always the first one: with two
	// agents bound to a role, the second never received anything.
	agentID := agents[int(task.Seq)%len(agents)]
	attempt := task.DispatchAttempts + 1
	msg := s.buildTaskMessage(wf, task, def,
		renderTaskBrief(wf, task, def, wfSpec, s.upstreamSummaries(ctx, wf, def), s.roleManual(ctx, wf.OrgID, wf.BUID, role)),
		attempt, s.Now())
	msg.AgentID = agentID
	now := s.Now()
	perr := s.Bus.PostInbound(ctx, msg)
	err = s.Store.UpdateTask(task.ID, store.TaskReady, task.Seq, func(cur *store.Task) {
		cur.UpdatedAt = now
		if perr == nil {
			cur.DispatchedAt = &now
			cur.DispatchError = ""
			// Only a delivery counts as a dispatch: a bus outage must not eat the
			// seat's budget for reaching the agent.
			cur.DispatchAttempts++
			cur.DispatchFailures = 0
			if r := lastRound(cur); r != nil {
				r.DispatchedAt = &now
			}
			return
		}
		cur.DispatchError = perr.Error()
		cur.DispatchFailures++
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
	assigned, aerr := s.Store.Assign(task.ID, PrincipalAgent+agentID, s.ackLease(), msg.MessageID)
	if aerr != nil {
		// Somebody moved the task between the post and the assignment; the next
		// sweep sees the new state and does the right thing.
		return
	}
	if _, e := s.emit(ctx, wf.OrgID, wf, "task.assigned", key, "", assigned.Assignee, "engine"); e != nil {
		return
	}
}

// reportURL is the base the runtime reports turn state to. The config
// default matches the in-container service name so an unset variable still
// gives the agent a reachable address.
func (s *Service) reportURL() string {
	base := strings.TrimRight(strings.TrimSpace(s.PublicURL), "/")
	if base == "" {
		return "http://nanobusiness:8080"
	}
	return base
}

// heartbeatSeconds is the interval the runtime should use: one third of the
// silence window, floored to whole seconds.
func (s *Service) heartbeatSeconds() int {
	return int(s.workLease() / (3 * time.Second))
}

// buMetadata is the one shape every bu message carries. report_url and
// dispatch_id are what let the runtime renew the lease and report a failed
// turn without asking the model to call a tool.
func (s *Service) buMetadata(wf *store.Workflow, task *store.Task, messageID string, ackRequired, resumed bool) map[string]any {
	bu := map[string]any{
		"bu_id":             wf.BUID,
		"workflow_id":       wf.ID,
		"workflow":          wf.WorkflowID,
		"task_id":           task.ID,
		"task_key":          task.Key,
		"ack_required":      ackRequired,
		"report_url":        s.reportURL(),
		"dispatch_id":       messageID,
		"heartbeat_seconds": s.heartbeatSeconds(),
	}
	if resumed {
		bu["resumed"] = true
	}
	return bu
}

// buildTaskMessage is the one place a bu message is shaped: the first brief and
// the redispatch note differ in content and id, nothing else.
func (s *Service) buildTaskMessage(wf *store.Workflow, task *store.Task, def *spec.Task, content string, attempt int, now time.Time) dispatch.Message {
	id := fmt.Sprintf("bu:%s:%d:a%d", task.ID, task.Seq, attempt)
	return dispatch.Message{
		UserID:    strings.TrimPrefix(wf.OrgID, PrincipalUser),
		Channel:   "bu",
		ChatID:    task.ID,
		SessionID: "bu:" + wf.ID + ":" + task.ID,
		SenderID:  "bu:" + wf.BUID,
		MessageID: id,
		Content:   content,
		Metadata: map[string]any{
			"source":           "bu",
			"agent_mode":       "build",
			"dispatch_attempt": attempt,
			"bu":               s.buMetadata(wf, task, id, true, false),
		},
		Timestamp: now,
	}
}

// buildResumeMessage is the continue note a stalled task gets: same shape as a
// dispatch message, but it does not ask for task_ack and carries its own id.
func (s *Service) buildResumeMessage(wf *store.Workflow, task *store.Task, def *spec.Task, content string, attempt int, now time.Time) dispatch.Message {
	id := fmt.Sprintf("bu:%s:%d:r%d", task.ID, task.Seq, attempt)
	return dispatch.Message{
		UserID:    strings.TrimPrefix(wf.OrgID, PrincipalUser),
		Channel:   "bu",
		ChatID:    task.ID,
		SessionID: "bu:" + wf.ID + ":" + task.ID,
		SenderID:  "bu:" + wf.BUID,
		MessageID: id,
		Content:   content,
		Metadata: map[string]any{
			"source":           "bu",
			"agent_mode":       "build",
			"dispatch_attempt": attempt,
			"bu":               s.buMetadata(wf, task, id, false, true),
		},
		Timestamp: now,
	}
}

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

// retryDispatch re-posts tasks whose last dispatch failed and whose attempt is
// old enough. It runs from the sweep, never from a request.
func (s *Service) retryDispatch(ctx context.Context, now time.Time) {
	old := now.Add(-dispatchRetry)
	tasks, err := s.Store.SweepTasks(store.TaskSweep{
		States:        []string{store.TaskReady},
		NotDispatched: true,
		DispatchError: true,
		FailuresBelow: dispatchMaxAttempts,
		UpdatedBefore: &old,
	})
	if err != nil {
		slog.Error("sweep dispatch retry", "error", err)
		return
	}
	for _, t := range tasks {
		wf, ok := s.Store.LoadWorkflow(t.WorkflowID)
		if !ok {
			continue
		}
		s.maybeDispatch(ctx, wf, t.Key)
	}
}
