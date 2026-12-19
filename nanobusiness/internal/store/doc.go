// Package store owns the module's documents and the one writing discipline the
// plan depends on: an event is appended first, a task is changed by compare-and-
// set second, and the event is marked applied last.
//
// The persistence port is deliberately small (Port). The in-memory implementation
// in this package is what the tests drive, including the concurrency case; the
// MongoDB implementation lands with the deployment wiring and has to satisfy the
// same tests. Keeping the compare-and-set protocol in Store, not in the port,
// means both backends exercise the same decision code.
package store

import (
	"time"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
)

// BU states, in the order they may move.
const (
	StateDraft    = "draft"
	StateActive   = "active"
	StatePaused   = "paused"
	StateDisabled = "disabled"
	StateClosed   = "closed"
	StateArchived = "archived"
)

// Task states. waiting_child is the sub-flow state; it is a task state, not a
// new node kind.
const (
	TaskPending  = "pending"
	TaskReady    = "ready"
	TaskAssigned = "assigned"
	// TaskAwaitingHuman is where an assigned task lands when nobody
	// acknowledged it in time: the agent's seat stopped answering, so the task
	// waits for a person instead of being handed back for another silent round.
	TaskAwaitingHuman    = "awaiting_human"
	TaskInProgress       = "in_progress"
	TaskAwaitingReview   = "awaiting_review"
	TaskAwaitingFeedback = "awaiting_feedback"
	TaskWaitingChild     = "waiting_child"
	TaskCompleted        = "completed"
	TaskFailed           = "failed"
	TaskSkipped          = "skipped"
)

// Outcomes a task may report.
const (
	OutcomeDone      = "done"
	OutcomeApproved  = "approved"
	OutcomeRevise    = "revise"
	OutcomeRejected  = "rejected"
	OutcomeExpired   = "expired"
	OutcomeCancelled = "cancelled"
)

// The two reasons a task waits for a person. They are rows, not events: the
// event type stays task.awaiting_human.
const (
	AwaitReworkLimit    = "rework_limit"
	AwaitAckTimeout     = "ack_timeout"
	AwaitStopped        = "stopped"
	AwaitSilenceTimeout = "silence_timeout"
	AwaitTurnFailed     = "turn_failed"
)

// BusinessUnit is the row that points at a version. The spec itself is never
// embedded here.
type BusinessUnit struct {
	OrgID          string `bson:"org_id" json:"org_id"`
	ID             string `bson:"id" json:"id"`
	Name           string `bson:"name" json:"name"`
	State          string `bson:"state" json:"state"`
	StateReason    string `bson:"state_reason,omitempty" json:"state_reason,omitempty"`
	CurrentVersion int    `bson:"current_version" json:"current_version"`
	VersionID      string `bson:"version_id" json:"version_id"`
	// SpecID and SpecNumber point at the definition this unit was created from
	// and the version number it currently follows. The unit keeps its own copy
	// of the spec (bu_versions); these two fields are the lineage, not a join.
	SpecID     string    `bson:"spec_id,omitempty" json:"spec_id,omitempty"`
	SpecNumber int       `bson:"spec_number,omitempty" json:"spec_number,omitempty"`
	CreatedBy  string    `bson:"created_by" json:"created_by"`
	CreatedAt  time.Time `bson:"created_at" json:"created_at"`
	UpdatedAt  time.Time `bson:"updated_at" json:"updated_at"`
	// DeletedAt is a soft delete: the unit disappears from the live list but
	// every document is kept and Restore clears it.
	DeletedAt *time.Time `bson:"deleted_at,omitempty" json:"deleted_at,omitempty"`

	// Derived, never stored: the newest published version's semver, author and
	// time. The library table needs them per row and a second query per unit
	// would be one round trip per line.
	SpecVersion       string     `bson:"-" json:"spec_version,omitempty"`
	LastPublishedBy   string     `bson:"-" json:"last_published_by,omitempty"`
	LastPublishedAt   *time.Time `bson:"-" json:"last_published_at,omitempty"`
	LastVersionNumber int        `bson:"-" json:"last_version_number,omitempty"`

	// Derived, never stored: the library table needs one row per unit and a
	// per-unit round trip would be fifty requests per poll. -1 means "not known"
	// (no check report yet), which the table renders as an em dash.
	CheckPass   int `bson:"-" json:"check_pass"`
	CheckBlock  int `bson:"-" json:"check_block"`
	CheckWarn   int `bson:"-" json:"check_warn"`
	CheckTotal  int `bson:"-" json:"check_total"`
	Tasks       int `bson:"-" json:"tasks"`
	Transitions int `bson:"-" json:"transitions"`
	Instances   int `bson:"-" json:"instances"`
}

// Workflow is one running instance. seq is the last applied event number.
type Workflow struct {
	ID             string     `bson:"_id" json:"id"`
	OrgID          string     `bson:"org_id" json:"org_id"`
	BUID           string     `bson:"bu_id" json:"bu_id"`
	WorkflowID     string     `bson:"workflow_id" json:"workflow_id"`
	VersionID      string     `bson:"version_id" json:"version_id"`
	State          string     `bson:"state" json:"state"`
	Seq            int64      `bson:"seq" json:"seq"`
	BlockedSince   *time.Time `bson:"blocked_since,omitempty" json:"blocked_since,omitempty"`
	CreatedBy      string     `bson:"created_by" json:"created_by"`
	IdempotencyKey string     `bson:"idempotency_key,omitempty" json:"idempotency_key,omitempty"`
	// Parameters is what the instance was started with, defaults filled. Retry
	// reads it back, so a re-run never falls back to a different set of values.
	Parameters map[string]any `bson:"parameters,omitempty" json:"parameters,omitempty"`
	// AssetBindings is the resolved binding set this run was started with. It is
	// frozen here on purpose: rebinding the unit later must not move the
	// addresses an instance already reads and writes.
	AssetBindings map[string]spec.AssetBinding `bson:"asset_bindings,omitempty" json:"asset_bindings,omitempty"`
	// RetryOf points at the instance this one re-runs. The old row is never
	// touched, so its history stays readable.
	RetryOf   string     `bson:"retry_of,omitempty" json:"retry_of,omitempty"`
	StartedAt time.Time  `bson:"started_at" json:"started_at"`
	EndedAt   *time.Time `bson:"ended_at,omitempty" json:"ended_at,omitempty"`
}

// TaskRound is one dispatch-to-delivery attempt of a task. Round 1 is the first
// implementation; a round is appended only when a transition re-opens a task
// that already completed. The array is never rewritten backwards, so "第几轮"
// and "两段耗时" survive a rework.
type TaskRound struct {
	Round        int        `bson:"round" json:"round"`
	Rework       bool       `bson:"rework,omitempty" json:"rework,omitempty"`
	StartedAt    time.Time  `bson:"started_at" json:"started_at"`
	CausedBy     string     `bson:"caused_by,omitempty" json:"caused_by,omitempty"`
	DispatchedAt *time.Time `bson:"dispatched_at,omitempty" json:"dispatched_at,omitempty"`
	AckedAt      *time.Time `bson:"acked_at,omitempty" json:"acked_at,omitempty"`
	DeliveredAt  *time.Time `bson:"delivered_at,omitempty" json:"delivered_at,omitempty"`
	Outcome      string     `bson:"outcome,omitempty" json:"outcome,omitempty"`
}

// Task is one work item. arrivals is a set of transition ids, not a count;
// reads_pinned freezes the versions a claim saw.
type Task struct {
	ID         string `bson:"_id" json:"id"`
	WorkflowID string `bson:"workflow_id" json:"workflow_id"`
	OrgID      string `bson:"org_id,omitempty" json:"org_id,omitempty"`
	BUID       string `bson:"bu_id,omitempty" json:"bu_id,omitempty"`
	Key        string `bson:"task_key" json:"task_key"`
	State      string `bson:"state" json:"state"`
	Outcome    string `bson:"outcome,omitempty" json:"outcome,omitempty"`
	Assignee   string `bson:"assignee,omitempty" json:"assignee,omitempty"`
	// Seat overrides the task's grant role for this row alone (role id, no
	// "role:" prefix). Empty falls back to the definition's grant.
	Seat string `bson:"seat,omitempty" json:"seat,omitempty"`
	// ReworkLimit overrides the definition's rework_limit for this row alone.
	// Nil means "use the definition".
	ReworkLimit  *int           `bson:"rework_limit,omitempty" json:"rework_limit,omitempty"`
	LeaseUntil   *time.Time     `bson:"lease_until,omitempty" json:"lease_until,omitempty"`
	Attempts     int            `bson:"attempts" json:"attempts"`
	Arrivals     []string       `bson:"arrivals" json:"arrivals"`
	JoinStrategy string         `bson:"join_strategy,omitempty" json:"join_strategy,omitempty"`
	JoinK        int            `bson:"join_k,omitempty" json:"join_k,omitempty"`
	ReadsPinned  map[string]int `bson:"reads_pinned,omitempty" json:"reads_pinned,omitempty"`
	// AckedAt is when the assignee confirmed it took the task. A task moves
	// ready -> assigned (the bus accepted the message) -> in_progress (the
	// assignee acknowledged) -> completed; nothing writes an asset before the
	// acknowledgement, so "in progress" always means somebody is working.
	AckedAt *time.Time `bson:"acked_at,omitempty" json:"acked_at,omitempty"`
	// Stalled marks a task that was acknowledged and then went quiet: its lease
	// ran out while it was in progress. It is a signal, not a transition - the
	// task keeps its owner, because taking work away from an agent that is
	// merely slow loses everything it has done so far.
	Stalled bool `bson:"stalled,omitempty" json:"stalled,omitempty"`
	// Dispatch is how a ready task reaches the agent that owns the seat:
	// DispatchedAt is set once the bus accepted the message, DispatchError keeps
	// the last failure so the panel can say "接单方不在线" instead of pretending.
	DispatchedAt  *time.Time `bson:"dispatched_at,omitempty" json:"dispatched_at,omitempty"`
	DispatchError string     `bson:"dispatch_error,omitempty" json:"dispatch_error,omitempty"`
	// DispatchAttempts counts the messages the bus accepted; a failed post is not
	// a delivery and must not eat the seat's re-post budget.
	DispatchAttempts int `bson:"dispatch_attempts,omitempty" json:"dispatch_attempts,omitempty"`
	// DispatchFailures counts bus failures for the same task. Retry is bounded by
	// this, so one outage cannot stop a task from ever being sent.
	DispatchFailures int `bson:"dispatch_failures,omitempty" json:"dispatch_failures,omitempty"`
	// DispatchID is the MessageID of the dispatch message this round is bound to.
	// A turn report must carry the same id, so a late report from an older
	// dispatch cannot move the task after it was sent again.
	DispatchID string `bson:"dispatch_id,omitempty" json:"dispatch_id,omitempty"`
	// LastActivityAt is the last time the task actually had movement (dispatch,
	// ack, asset write, submit, heartbeat, turn start/end, human action). The
	// silence transition and the stall mark deliberately do not write it.
	LastActivityAt *time.Time `bson:"last_activity_at,omitempty" json:"last_activity_at,omitempty"`
	// LastTurnID and TurnFailureCategory carry the newest runtime turn report.
	LastTurnID          string `bson:"last_turn_id,omitempty" json:"last_turn_id,omitempty"`
	TurnFailureCategory string `bson:"turn_failure_category,omitempty" json:"turn_failure_category,omitempty"`
	// BreachedAt records that the commitment's due date passed and the event was
	// written once; the sweep must never emit it a second time.
	BreachedAt *time.Time `bson:"breached_at,omitempty" json:"breached_at,omitempty"`
	// Rounds is one row per dispatch-to-delivery attempt. It is written in the
	// same CAS as the state, so a round and the state it describes cannot
	// disagree. A task created before this field existed has none; read paths
	// never fabricate one.
	Rounds []TaskRound `bson:"rounds,omitempty" json:"rounds,omitempty"`
	// AwaitingCause names why a task waits for a person: ack_timeout or
	// rework_limit. Empty for every other state. AwaitingBy/AwaitingAt answer
	// "who sent it here, and when" for the brake, which does not append a round:
	// without them the panel would show the previous bounce's author.
	AwaitingCause string     `bson:"awaiting_cause,omitempty" json:"awaiting_cause,omitempty"`
	AwaitingBy    string     `bson:"awaiting_by,omitempty" json:"awaiting_by,omitempty"`
	AwaitingAt    *time.Time `bson:"awaiting_at,omitempty" json:"awaiting_at,omitempty"`
	Seq           int64      `bson:"seq" json:"seq"`
	UpdatedAt     time.Time  `bson:"updated_at" json:"updated_at"`
}

// Event is the ledger row. Its id is derived from the content, so a replay of
// the same event collides instead of duplicating.
type Event struct {
	ID         string     `bson:"_id" json:"id"`
	OrgID      string     `bson:"org_id" json:"org_id"`
	WorkflowID string     `bson:"workflow_id" json:"workflow_id"`
	Seq        int64      `bson:"seq" json:"seq"`
	Type       string     `bson:"type" json:"type"`
	Node       string     `bson:"node,omitempty" json:"node,omitempty"`
	Outcome    string     `bson:"outcome,omitempty" json:"outcome,omitempty"`
	Cause      string     `bson:"cause,omitempty" json:"cause,omitempty"`
	Actor      string     `bson:"actor,omitempty" json:"actor,omitempty"`
	Dedupe     string     `bson:"dedupe,omitempty" json:"dedupe,omitempty"`
	At         time.Time  `bson:"at" json:"at"`
	Applied    bool       `bson:"applied" json:"applied"`
	AppliedAt  *time.Time `bson:"applied_at,omitempty" json:"applied_at,omitempty"`
}

// RoleAlias is the old → new answer for a renamed role. It is a table and not a
// field on the version because an instance pinned to the old version still says
// "dev" and must keep working.
type RoleAlias struct {
	OrgID string    `bson:"org_id" json:"org_id"`
	BUID  string    `bson:"bu_id" json:"bu_id"`
	OldID string    `bson:"old_id" json:"old_id"`
	NewID string    `bson:"new_id" json:"new_id"`
	Kind  string    `bson:"kind" json:"kind"`
	At    time.Time `bson:"at" json:"at"`
}
