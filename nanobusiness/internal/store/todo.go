package store

import "time"

// Todo is one backlog item. Its whole history lives in the same document, so a
// state change and its audit record are one atomic write (the deployment has no
// replica set, hence no multi-document transactions).
type Todo struct {
	ID         string `bson:"_id" json:"id"`
	OrgID      string `bson:"org_id" json:"org_id"`
	BUID       string `bson:"bu_id" json:"bu_id"`
	Number     int    `bson:"number" json:"number"`
	Rev        int64  `bson:"rev" json:"rev"`
	Title      string `bson:"title" json:"title"`
	Problem    string `bson:"problem" json:"problem"`
	Type       string `bson:"type,omitempty" json:"type"`
	Source     string `bson:"source,omitempty" json:"source"`
	Assignee   string `bson:"assignee,omitempty" json:"assignee"`
	Details    string `bson:"details,omitempty" json:"details"`
	Status     string `bson:"status" json:"status"`
	Restricted bool   `bson:"restricted" json:"restricted"`
	// Priority has no omitempty on purpose: clearing it writes "", which is how
	// a new "unset" row stays distinguishable from a row that never had the
	// field (FR-9). Both read as unset (FR-15).
	Priority string `bson:"priority" json:"priority"`

	Deferral       *TodoDeferral     `bson:"deferral,omitempty" json:"deferral,omitempty"`
	Decline        *TodoReason       `bson:"decline,omitempty" json:"decline,omitempty"`
	Reopen         *TodoReason       `bson:"reopen,omitempty" json:"reopen,omitempty"`
	Triage         *TodoTriage       `bson:"triage,omitempty" json:"triage,omitempty"`
	Suggestions    []TodoSuggestion  `bson:"suggestions,omitempty" json:"suggestions,omitempty"`
	MergeCandidate *TodoCandidate    `bson:"merge_candidate,omitempty" json:"merge_candidate,omitempty"`
	MergedInto     *TodoTarget       `bson:"merged_into,omitempty" json:"merged_into,omitempty"`
	MergedFrom     []TodoMergeSource `bson:"merged_from,omitempty" json:"merged_from,omitempty"`
	Origin         *TodoOrigin       `bson:"origin,omitempty" json:"origin,omitempty"`
	Transfer       *TodoTransfer     `bson:"transfer,omitempty" json:"transfer,omitempty"`
	BatchID        string            `bson:"batch_id,omitempty" json:"batch_id,omitempty"`
	Delivery       *TodoDelivery     `bson:"delivery,omitempty" json:"delivery,omitempty"`

	DeletedAt *time.Time `bson:"deleted_at,omitempty" json:"deleted_at,omitempty"`
	DeletedBy string     `bson:"deleted_by,omitempty" json:"deleted_by,omitempty"`

	CreatedBy string    `bson:"created_by" json:"created_by"`
	CreatedAt time.Time `bson:"created_at" json:"created_at"`
	UpdatedBy string    `bson:"updated_by" json:"updated_by"`
	UpdatedAt time.Time `bson:"updated_at" json:"updated_at"`

	ChangeLog []TodoChange `bson:"change_log,omitempty" json:"change_log,omitempty"`
}

// TodoDeferral is the "not now" record: why, and under what condition to look
// again (AC-18/20).
type TodoDeferral struct {
	Reason          string `bson:"reason" json:"reason"`
	ReviewCondition string `bson:"review_condition" json:"review_condition"`
}

// TodoReason is a decision with a mandatory explanation (decline, reopen).
type TodoReason struct {
	Reason string    `bson:"reason" json:"reason"`
	At     time.Time `bson:"at" json:"at"`
	By     string    `bson:"by" json:"by"`
}

// TodoTriage is the pending triage request. A repeated request overwrites this
// object, so the triage view carries one row, not three (AC-17).
type TodoTriage struct {
	RequestedAt *time.Time `bson:"requested_at,omitempty" json:"requested_at,omitempty"`
	RequestedBy string     `bson:"requested_by,omitempty" json:"requested_by,omitempty"`
	Open        bool       `bson:"open" json:"open"`
}

// TodoSuggestion is what an agent (or a person) proposes. It never moves the
// item past "triaged": a suggestion is evidence, not a decision.
type TodoSuggestion struct {
	Seq       int            `bson:"seq" json:"seq"`
	By        string         `bson:"by" json:"by"`
	Kind      string         `bson:"kind,omitempty" json:"kind,omitempty"`
	Action    string         `bson:"action,omitempty" json:"action,omitempty"`
	Rationale string         `bson:"rationale,omitempty" json:"rationale,omitempty"`
	Evidence  []TodoEvidence `bson:"evidence,omitempty" json:"evidence,omitempty"`
	At        time.Time      `bson:"at" json:"at"`
	Adopted   bool           `bson:"adopted" json:"adopted"`
}

// TodoEvidence is one link or asset reference behind a suggestion.
type TodoEvidence struct {
	Kind string `bson:"kind,omitempty" json:"kind,omitempty"`
	Ref  string `bson:"ref" json:"ref"`
	Note string `bson:"note,omitempty" json:"note,omitempty"`
}

// TodoCandidate is a duplicate the agent proposes; a person confirms (AC-21).
type TodoCandidate struct {
	TargetID     string    `bson:"target_id" json:"target_id"`
	TargetNumber int       `bson:"target_number" json:"target_number"`
	Rationale    string    `bson:"rationale,omitempty" json:"rationale,omitempty"`
	By           string    `bson:"by" json:"by"`
	At           time.Time `bson:"at" json:"at"`
}

// TodoTarget names a todo from another document (merge target).
type TodoTarget struct {
	ID     string `bson:"id" json:"id"`
	OrgID  string `bson:"org_id" json:"org_id"`
	BUID   string `bson:"bu_id" json:"bu_id"`
	Number int    `bson:"number" json:"number"`
}

// TodoMergeSource is what a merged target carries from one absorbed item: its
// number, its title/source and its evidence (AC-22/23).
type TodoMergeSource struct {
	ID       string         `bson:"id" json:"id"`
	Number   int            `bson:"number" json:"number"`
	Title    string         `bson:"title,omitempty" json:"title,omitempty"`
	Source   string         `bson:"source,omitempty" json:"source,omitempty"`
	Evidence []TodoEvidence `bson:"evidence,omitempty" json:"evidence,omitempty"`
	MergedAt time.Time      `bson:"merged_at" json:"merged_at"`
}

// TodoOrigin records where an accepted todo came from: its old unit and number
// stay addressable (AC-25/48).
type TodoOrigin struct {
	OrgID      string    `bson:"org_id" json:"org_id"`
	BUID       string    `bson:"bu_id" json:"bu_id"`
	Number     int       `bson:"number" json:"number"`
	AcceptedAt time.Time `bson:"accepted_at" json:"accepted_at"`
	AcceptedBy string    `bson:"accepted_by" json:"accepted_by"`
}

// TodoTransfer is the hand-over state machine: pending -> accepted|returned.
type TodoTransfer struct {
	State          string    `bson:"state" json:"state"`
	SourceOrg      string    `bson:"source_org" json:"source_org"`
	SourceBU       string    `bson:"source_bu" json:"source_bu"`
	TargetOrg      string    `bson:"target_org" json:"target_org"`
	TargetBU       string    `bson:"target_bu" json:"target_bu"`
	BeforeStatus   string    `bson:"before_status" json:"before_status"`
	Reason         string    `bson:"reason,omitempty" json:"reason,omitempty"`
	Actor          string    `bson:"actor" json:"actor"`
	At             time.Time `bson:"at" json:"at"`
	ReturnedReason string    `bson:"returned_reason,omitempty" json:"returned_reason,omitempty"`
}

// TodoDelivery links a todo to the run that is delivering it.
type TodoDelivery struct {
	InstanceID string     `bson:"instance_id" json:"instance_id"`
	WorkflowID string     `bson:"workflow_id" json:"workflow_id"`
	StartedAt  time.Time  `bson:"started_at" json:"started_at"`
	SettledAt  *time.Time `bson:"settled_at,omitempty" json:"settled_at,omitempty"`
}

// TodoChange is one audit row. It is appended in the same update that changes
// the state, which is what makes "a status change has exactly one row" true by
// construction.
type TodoChange struct {
	Seq    int            `bson:"seq" json:"seq"`
	Kind   string         `bson:"kind" json:"kind"`
	Action string         `bson:"action,omitempty" json:"action,omitempty"`
	Actor  string         `bson:"actor" json:"actor"`
	At     time.Time      `bson:"at" json:"at"`
	Reason string         `bson:"reason,omitempty" json:"reason,omitempty"`
	From   string         `bson:"from,omitempty" json:"from,omitempty"`
	To     string         `bson:"to,omitempty" json:"to,omitempty"`
	Detail map[string]any `bson:"detail,omitempty" json:"detail,omitempty"`
}

// TodoMember is one person's standing in a unit's backlog. The unit creator is
// an implicit owner and has no row, so an empty table still has someone who can
// decide.
type TodoMember struct {
	ID        string    `bson:"_id" json:"id"`
	OrgID     string    `bson:"org_id" json:"org_id"`
	BUID      string    `bson:"bu_id" json:"bu_id"`
	Principal string    `bson:"principal" json:"principal"`
	IsOwner   bool      `bson:"is_owner" json:"is_owner"`
	IsTriage  bool      `bson:"is_triage" json:"is_triage"`
	AddedBy   string    `bson:"added_by" json:"added_by"`
	AddedAt   time.Time `bson:"added_at" json:"added_at"`
}

// TodoBatchMember is the frozen snapshot of one member: a later edit of the
// todo must not change what the batch launched.
type TodoBatchMember struct {
	ID     string `bson:"id" json:"id"`
	Number int    `bson:"number" json:"number"`
	Title  string `bson:"title,omitempty" json:"title,omitempty"`
}

// TodoBatch is a frozen set of scheduled todos and, once started, the run that
// delivers them.
type TodoBatch struct {
	ID         string            `bson:"_id" json:"id"`
	OrgID      string            `bson:"org_id" json:"org_id"`
	BUID       string            `bson:"bu_id" json:"bu_id"`
	Name       string            `bson:"name" json:"name"`
	State      string            `bson:"state" json:"state"`
	Rev        int64             `bson:"rev" json:"rev"`
	Members    []TodoBatchMember `bson:"members,omitempty" json:"members,omitempty"`
	FrozenAt   *time.Time        `bson:"frozen_at,omitempty" json:"frozen_at,omitempty"`
	FrozenBy   string            `bson:"frozen_by,omitempty" json:"frozen_by,omitempty"`
	WorkflowID string            `bson:"workflow_id,omitempty" json:"workflow_id,omitempty"`
	Parameters map[string]any    `bson:"parameters,omitempty" json:"parameters,omitempty"`
	InstanceID string            `bson:"instance_id,omitempty" json:"instance_id,omitempty"`
	StartedBy  string            `bson:"started_by,omitempty" json:"started_by,omitempty"`
	StartedAt  *time.Time        `bson:"started_at,omitempty" json:"started_at,omitempty"`
	SettledAt  *time.Time        `bson:"settled_at,omitempty" json:"settled_at,omitempty"`
	EndReason  string            `bson:"end_reason,omitempty" json:"end_reason,omitempty"`
	CreatedBy  string            `bson:"created_by" json:"created_by"`
	CreatedAt  time.Time         `bson:"created_at" json:"created_at"`
	UpdatedAt  time.Time         `bson:"updated_at" json:"updated_at"`
	ChangeLog  []TodoChange      `bson:"change_log,omitempty" json:"change_log,omitempty"`
}

// TodoCounter is the per-unit number source. $inc is atomic, and a deleted
// number is never handed out again.
type TodoCounter struct {
	ID   string `bson:"_id" json:"id"`
	Next int64  `bson:"next" json:"next"`
}
