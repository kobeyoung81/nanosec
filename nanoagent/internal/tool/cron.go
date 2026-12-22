package tool

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/kobeyoung81/nanosec/nanoagent/internal/provider"
)

// cronTool is the shared implementation of the `cron` tool (self scope) and the
// `cron_admin` tool (every task of the account). Both expose the same seven
// actions; `cron_admin` adds `agent_id` (C-11/C-12).
type cronTool struct {
	api   CronAPI
	admin bool
	mu    sync.RWMutex
	// channel is the conversation channel a new task's conversation is created
	// on (the caller's current session).
	channel string
}

// CronTool lets an agent manage its own scheduled tasks. Tasks are stored and
// fired by the platform, not by a file in the container.
type CronTool struct{ cronTool }

// NewCronTool creates the self-scope tool.
func NewCronTool(api CronAPI) *CronTool {
	return &CronTool{cronTool{api: api, channel: "web"}}
}

// SetContext implements ContextualTool: the channel is what a new task's
// conversation is created on.
func (t *CronTool) SetContext(channel, _ string) { t.setChannel(channel) }

func (t *CronTool) Name() string                         { return "cron" }
func (t *CronTool) Description() string                  { return t.cronTool.Description() }
func (t *CronTool) Parameters() provider.ParameterSchema { return t.cronTool.Parameters() }
func (t *CronTool) Execute(ctx context.Context, params map[string]any) (string, error) {
	return t.cronTool.Execute(ctx, params)
}

func (t *cronTool) setChannel(channel string) {
	channel = strings.TrimSpace(channel)
	if channel == "" {
		return
	}
	t.mu.Lock()
	t.channel = channel
	t.mu.Unlock()
	if setter, ok := t.api.(interface{ SetChannel(string) }); ok {
		setter.SetChannel(channel)
	}
}

func (t *cronTool) screenName() string {
	if t.admin {
		return "cron_admin"
	}
	return "cron"
}

func (t *cronTool) Description() string {
	scope := "your own scheduled tasks"
	if t.admin {
		scope = "every scheduled task of this account (managing other agents' tasks)"
	}
	return `Manage scheduled tasks (` + scope + `). A task starts a real turn in its own ` +
		`conversation when it fires and runs unattended: no user is waiting, so execute ` +
		`it and report instead of asking questions. ` +
		`Actions: list, get, add, update, remove, enable, disable. ` +
		`Schedule: every_seconds (interval, >= 1), cron_expr (5 fields, e.g. "0 9 * * *") ` +
		`or at (RFC3339 one-shot in the future).`
}

func (t *cronTool) Parameters() provider.ParameterSchema {
	props := map[string]provider.PropertySchema{
		"action": {
			Type:        "string",
			Description: `Action to perform: "list", "get", "add", "update", "remove", "enable", "disable"`,
		},
		"task_id": {
			Type:        "string",
			Description: "Task id (required for get, update, remove, enable and disable)",
		},
		"name": {
			Type:        "string",
			Description: "Short task name (defaults to the first 40 characters of message on add)",
		},
		"message": {
			Type:        "string",
			Description: "What the task must do when it fires; this text starts the turn, so write it as an instruction",
		},
		"mode": {
			Type:        "string",
			Description: `Agent mode the task's turns run in: "follow" (use the agent setting), "build" or "plan"`,
		},
		"every_seconds": {
			Type:        "number",
			Description: "Interval in seconds for a recurring task (>= 1; mutually exclusive with cron_expr and at)",
		},
		"cron_expr": {
			Type:        "string",
			Description: `5-field cron expression, e.g. "0 9 * * *" for 9 am daily (mutually exclusive with every_seconds and at)`,
		},
		"at": {
			Type:        "string",
			Description: "One-shot time in RFC3339, in the future (mutually exclusive with every_seconds and cron_expr)",
		},
	}
	required := []string{"action"}
	if t.admin {
		props["agent_id"] = provider.PropertySchema{
			Type:        "string",
			Description: "Target agent id: required for add, optional on update to move the task",
		}
	}
	return provider.ParameterSchema{Type: "object", Properties: props, Required: required}
}

func (t *cronTool) Execute(ctx context.Context, params map[string]any) (string, error) {
	action, _ := params["action"].(string)
	switch action {
	case "list":
		return t.list(ctx)
	case "get":
		return t.get(ctx, params)
	case "add":
		return t.add(ctx, params)
	case "update":
		return t.update(ctx, params)
	case "remove":
		return t.remove(ctx, params)
	case "enable":
		return t.toggle(ctx, params, true)
	case "disable":
		return t.toggle(ctx, params, false)
	default:
		return "", fmt.Errorf("unknown cron action %q; valid: list, get, add, update, remove, enable, disable", action)
	}
}

// cronMode maps the tool's mode argument onto the API value: "follow" means
// "leave it to the agent setting" and is sent as the empty string (C-11).
func cronMode(raw string) (string, error) {
	switch strings.TrimSpace(raw) {
	case "", "follow":
		return "", nil
	case "build", "plan":
		return strings.TrimSpace(raw), nil
	default:
		return "", fmt.Errorf("unknown mode %q; valid: follow, build, plan", raw)
	}
}

func scheduleFromParams(params map[string]any) (*CronSchedule, error) {
	if ev, ok := params["every_seconds"].(float64); ok && ev > 0 {
		ms := int64(ev * 1000)
		return &CronSchedule{Kind: "every", EveryMS: &ms}, nil
	}
	if expr, ok := params["cron_expr"].(string); ok && strings.TrimSpace(expr) != "" {
		return &CronSchedule{Kind: "cron", Expr: strings.TrimSpace(expr)}, nil
	}
	if raw, ok := params["at"].(string); ok && strings.TrimSpace(raw) != "" {
		parsed, err := time.Parse(time.RFC3339, strings.TrimSpace(raw))
		if err != nil {
			return nil, fmt.Errorf("at must be RFC3339, e.g. 2026-12-31T09:00:00+08:00: %w", err)
		}
		ms := parsed.UnixMilli()
		return &CronSchedule{Kind: "at", AtMS: &ms}, nil
	}
	return nil, nil
}

func (t *cronTool) add(ctx context.Context, params map[string]any) (string, error) {
	message := stringParam(params, "message")
	if message == "" {
		return "", fmt.Errorf("message is required for cron add")
	}
	sched, err := scheduleFromParams(params)
	if err != nil {
		return "", err
	}
	if sched == nil {
		return "", fmt.Errorf("one of every_seconds, cron_expr or at is required for cron add")
	}
	mode, err := cronMode(stringParam(params, "mode"))
	if err != nil {
		return "", err
	}
	name := stringParam(params, "name")
	if name == "" {
		name = message
		if utf8.RuneCountInString(name) > 40 {
			name = string([]rune(name)[:40])
		}
	}
	in := CronCreate{Name: name, Message: message, Schedule: *sched, Mode: mode}
	if t.admin {
		in.AgentID = stringParam(params, "agent_id")
		if in.AgentID == "" {
			return "", fmt.Errorf("agent_id is required for cron_admin add")
		}
	}
	task, err := t.api.Create(ctx, in)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("Scheduled task '%s' (id: %s, agent: %s, rule: %s, conversation: %s:%s). It will start a turn of its own when it fires.",
		task.Name, task.ID, task.AgentID, describeSchedule(task.Schedule), task.Channel, task.ChatID), nil
}

func (t *cronTool) list(ctx context.Context) (string, error) {
	tasks, err := t.api.List(ctx)
	if err != nil {
		return "", err
	}
	if len(tasks) == 0 {
		return "No scheduled tasks.", nil
	}
	var sb strings.Builder
	sb.WriteString("Scheduled tasks:\n")
	for _, task := range tasks {
		sb.WriteString(formatCronTask(&task, t.admin))
	}
	return sb.String(), nil
}

func (t *cronTool) get(ctx context.Context, params map[string]any) (string, error) {
	id := stringParam(params, "task_id")
	if id == "" {
		return "", fmt.Errorf("task_id is required for cron get")
	}
	task, err := t.api.Get(ctx, id)
	if err != nil {
		return "", err
	}
	return formatCronTask(task, t.admin), nil
}

func (t *cronTool) update(ctx context.Context, params map[string]any) (string, error) {
	id := stringParam(params, "task_id")
	if id == "" {
		return "", fmt.Errorf("task_id is required for cron update")
	}
	var patch CronUpdate
	if raw := stringParam(params, "name"); raw != "" {
		patch.Name = &raw
	}
	if raw := stringParam(params, "message"); raw != "" {
		patch.Message = &raw
	}
	if _, present := params["mode"]; present {
		mapped, err := cronMode(stringParam(params, "mode"))
		if err != nil {
			return "", err
		}
		patch.Mode = &mapped
	}
	if sched, err := scheduleFromParams(params); err != nil {
		return "", err
	} else if sched != nil {
		patch.Schedule = sched
	}
	if t.admin {
		if raw := stringParam(params, "agent_id"); raw != "" {
			patch.AgentID = &raw
		}
	}
	if patch.Name == nil && patch.Message == nil && patch.Mode == nil && patch.Schedule == nil && patch.AgentID == nil {
		return "", fmt.Errorf("nothing to update: give at least one of name, message, mode, every_seconds, cron_expr, at%s", adminAgentHint(t.admin))
	}
	task, err := t.api.Update(ctx, id, patch)
	if err != nil {
		return "", err
	}
	return "Updated " + formatCronTask(task, t.admin), nil
}

func adminAgentHint(admin bool) string {
	if admin {
		return ", agent_id"
	}
	return ""
}

func (t *cronTool) remove(ctx context.Context, params map[string]any) (string, error) {
	id := stringParam(params, "task_id")
	if id == "" {
		return "", fmt.Errorf("task_id is required for cron remove")
	}
	if err := t.api.Remove(ctx, id); err != nil {
		return "", err
	}
	return fmt.Sprintf("Removed scheduled task %s.", id), nil
}

func (t *cronTool) toggle(ctx context.Context, params map[string]any, enabled bool) (string, error) {
	id := stringParam(params, "task_id")
	if id == "" {
		return "", fmt.Errorf("task_id is required for cron %s", map[bool]string{true: "enable", false: "disable"}[enabled])
	}
	task, err := t.api.SetEnabled(ctx, id, enabled)
	if err != nil {
		return "", err
	}
	return "Updated " + formatCronTask(task, t.admin), nil
}

func describeSchedule(s CronSchedule) string {
	switch s.Kind {
	case "every":
		if s.EveryMS != nil {
			return "every " + (time.Duration(*s.EveryMS) * time.Millisecond).String()
		}
		return "every"
	case "cron":
		return "cron(" + s.Expr + ")"
	case "at":
		if s.AtMS != nil {
			return "at " + time.UnixMilli(*s.AtMS).Format(time.RFC3339)
		}
		return "one-shot"
	default:
		return s.Kind
	}
}

func formatCronTask(task *CronTask, admin bool) string {
	next := "never"
	if task.State.NextRunAtMS != nil {
		next = time.UnixMilli(*task.State.NextRunAtMS).Format(time.RFC3339)
	}
	mode := task.Mode
	if mode == "" {
		mode = "follow"
	}
	state := "disabled"
	if task.Enabled {
		state = "enabled"
	}
	agent := ""
	if admin {
		agent = " agent: " + task.AgentID
	}
	return fmt.Sprintf("- [%s] %s | %s | mode: %s | %s |%s next: %s | conversation: %s:%s\n",
		task.ID, task.Name, describeSchedule(task.Schedule), mode, state, agent, next, task.Channel, task.ChatID)
}
