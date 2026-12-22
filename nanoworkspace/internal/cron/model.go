// Package cron is the platform half of scheduled tasks: the task model, its
// storage, validation and the dispatcher that turns a due row into one inbound
// message for the target agent's own conversation.
//
// A task used to live in the agent container's agent/cron.json and was fired by
// a loop inside that container. It now lives in workspace_cron_tasks, owned by
// this service, so a container restart or upgrade cannot lose a schedule and at
// most one replica can fire a trigger point.
package cron

import (
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/kobeyoung81/nanosec/nanoprotocol"
)

// Schedule kinds.
const (
	KindEvery = "every"
	KindCron  = "cron"
	KindAt    = "at"
)

// TaskChatPrefix marks the chat id of a task's own conversation: every run of
// one task appends to the same conversation.
const TaskChatPrefix = "task-"

// Task modes: empty follows the agent's setting (then the platform default).
const (
	ModeFollow = ""
	ModeBuild  = "build"
	ModePlan   = "plan"
)

// Schedule is when a task fires. The JSON names are the frozen contract (C-02).
type Schedule struct {
	Kind    string `bson:"kind" json:"kind"`
	EveryMS *int64 `bson:"every_ms,omitempty" json:"every_ms,omitempty"`
	Expr    string `bson:"expr,omitempty" json:"expr,omitempty"`
	AtMS    *int64 `bson:"at_ms,omitempty" json:"at_ms,omitempty"`
}

// State is what the scheduler has done with the task so far. Milliseconds,
// matching the old agent/cron.json and the API contract (C-01).
type State struct {
	NextRunAtMS *int64 `bson:"next_run_at_ms,omitempty" json:"next_run_at_ms,omitempty"`
	LastRunAtMS *int64 `bson:"last_run_at_ms,omitempty" json:"last_run_at_ms,omitempty"`
	LastStatus  string `bson:"last_status,omitempty" json:"last_status,omitempty"`
	LastError   string `bson:"last_error,omitempty" json:"last_error,omitempty"`
}

// Task is one scheduled task. user_id is the owning account and is never part of
// the browser/tool JSON view (the caller already knows whose account it is).
type Task struct {
	ID        string    `bson:"_id" json:"id"`
	UserID    string    `bson:"user_id" json:"-"`
	AgentID   string    `bson:"agent_id" json:"agent_id"`
	Name      string    `bson:"name" json:"name"`
	Message   string    `bson:"message" json:"message"`
	Channel   string    `bson:"channel" json:"channel"`
	ChatID    string    `bson:"chat_id" json:"chat_id"`
	Schedule  Schedule  `bson:"schedule" json:"schedule"`
	Mode      string    `bson:"mode" json:"mode"`
	Enabled   bool      `bson:"enabled" json:"enabled"`
	State     State     `bson:"state" json:"state"`
	CreatedAt time.Time `bson:"created_at" json:"created_at"`
	UpdatedAt time.Time `bson:"updated_at" json:"updated_at"`
}

// NewTaskID mints the id of a task created through the API or a tool (C-10).
func NewTaskID() string { return "cron-" + uuid.NewString()[:8] }

// NewTaskChatID mints the chat id naming one task's own conversation (C-10).
func NewTaskChatID() string { return TaskChatPrefix + uuid.NewString()[:8] }

// ModeNames are the agent modes a task may run in; "" means "follow".
var ModeNames = map[string]bool{ModeFollow: true, ModeBuild: true, ModePlan: true}

// TaskFraming tells the model that this turn was started by a scheduler rather
// than by a person: nothing is waiting for an answer, so it must execute and
// report instead of asking a question back. Same meaning as the agent-side
// framing that used to frame these turns (design §2.4, C-09).
func TaskFraming(name string) string {
	return "(Sent automatically by the scheduled task " + quote(name) + ". No user is waiting for this run: " +
		"execute the task now, report the result in this conversation, and do not ask questions.)"
}

func quote(s string) string {
	return `"` + strings.ReplaceAll(s, `"`, `\"`) + `"`
}

// InboundFor maps a due task onto the inbound message that starts its run
// (C-09). The session id is channel:chat_id: one conversation per task.
func InboundFor(task *Task, mode string, now time.Time) nanoprotocol.InboundMessage {
	return nanoprotocol.InboundMessage{
		UserID:    task.UserID,
		AgentID:   task.AgentID,
		SessionID: task.Channel + ":" + task.ChatID,
		Channel:   task.Channel,
		ChatID:    task.ChatID,
		SenderID:  "cron",
		MessageID: uuid.NewString(),
		Content:   task.Message + "\n\n" + TaskFraming(task.Name),
		Metadata: map[string]any{
			"source":     "cron",
			"cron_job":   task.ID,
			"cron_name":  task.Name,
			"agent_mode": mode,
		},
		Timestamp: now,
	}
}
