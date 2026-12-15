package todo

import (
	"fmt"
	"strings"
)

// Action is one thing a person or an agent asks a todo to do.
type Action string

const (
	ActionTriage        Action = "triage"         // triage -> triaged: a person confirms the request
	ActionSchedule      Action = "schedule"       // triaged -> schedulable
	ActionDefer         Action = "defer"          // triaged -> deferred (reason + review condition)
	ActionDecline       Action = "decline"        // triaged -> declined (reason)
	ActionMerge         Action = "merge"          // triaged -> merged (target)
	ActionClose         Action = "close"          // triaged|schedulable -> done (reason)
	ActionReopen        Action = "reopen"         // deferred|declined -> triage (reason)
	ActionReview        Action = "review"         // done -> reviewed
	ActionArchive       Action = "archive"        // reviewed -> archived
	ActionRestrict      Action = "restrict"       // visibility of a restricted todo
	ActionTransfer      Action = "transfer"       // hand the todo to another unit
	ActionAccept        Action = "accept"         // target unit takes it over
	ActionReturn        Action = "return"         // target unit sends it back (reason)
	ActionRequestTriage Action = "request_triage" // a member asks the triage queue to look at it
	ActionSuggest       Action = "suggest"        // an agent (or a person) files a suggestion
	ActionCandidate     Action = "candidate"      // an agent proposes a duplicate
	ActionBatchAdd      Action = "batch_add"
	ActionCreate        Action = "create"
	ActionEdit          Action = "edit"
	ActionDelete        Action = "delete"
	ActionView          Action = "view"
	ActionHistory       Action = "history"
	ActionMember        Action = "member"
)

// AllActions is every action a role can be asked about.
func AllActions() []Action {
	return []Action{
		ActionTriage, ActionSchedule, ActionDefer, ActionDecline, ActionMerge,
		ActionClose, ActionReopen, ActionReview, ActionArchive, ActionRestrict, ActionTransfer,
		ActionAccept, ActionReturn, ActionRequestTriage, ActionSuggest, ActionCandidate, ActionBatchAdd,
		ActionCreate, ActionEdit, ActionDelete, ActionView, ActionHistory, ActionMember,
	}
}

// DecisionActions are the six moves a person owns. An agent asking for one is
// refused with agent_not_allowed rather than "no such entry": the refusal is
// the contract (AC-13).
func DecisionActions() []Action {
	return []Action{ActionSchedule, ActionDefer, ActionDecline, ActionMerge, ActionTransfer, ActionBatchAdd}
}

// IsDecision reports whether an action belongs to the six-person set.
func IsDecision(a Action) bool {
	for _, d := range DecisionActions() {
		if a == d {
			return true
		}
	}
	return false
}

// Field is a required input of an action. The API reports it in params.field,
// so a client can focus the empty control instead of printing the sentence.
type Field string

const (
	FieldReason          Field = "reason"
	FieldReviewCondition Field = "review_condition"
	FieldTitle           Field = "title"
	FieldProblem         Field = "problem"
	FieldTarget          Field = "target_number"
	FieldUnit            Field = "target_unit"
	FieldEvidence        Field = "evidence"
	FieldName            Field = "name"
	FieldAssignee        Field = "assignee"
	FieldBatch           Field = "batch_id"
)

// RequiredFields is what an action cannot run without. Text actions are checked
// after trimming; a candidate needs a target number; a suggestion needs at
// least one piece of evidence.
func RequiredFields(a Action) []Field {
	switch a {
	case ActionDefer:
		return []Field{FieldReason, FieldReviewCondition}
	case ActionClose:
		return []Field{FieldReason}
	case ActionDecline, ActionReopen, ActionReturn:
		return []Field{FieldReason}
	case ActionTransfer:
		return []Field{FieldReason, FieldUnit}
	case ActionBatchAdd:
		return []Field{FieldBatch}
	case ActionMerge:
		return []Field{FieldTarget}
	case ActionCandidate:
		return []Field{FieldTarget}
	case ActionSuggest:
		return []Field{FieldEvidence}
	}
	return nil
}

// Input carries every field an action may read. One struct, because the API and
// the MCP bridge both build it and a second shape would drift.
type Input struct {
	Reason          string
	ReviewCondition string
	TargetNumber    int
	TargetUnit      string
	BatchID         string
	Rationale       string
	Evidence        []Evidence
	SuggestedAction string
	Restricted      *bool
}

// Evidence is one piece of proof behind a suggestion or a merge candidate.
type Evidence struct {
	Kind string `bson:"kind" json:"kind"`
	Ref  string `bson:"ref" json:"ref"`
	Note string `bson:"note,omitempty" json:"note,omitempty"`
}

// Validate checks the required inputs and names the first missing one.
func Validate(a Action, in Input) (Field, error) {
	for _, f := range RequiredFields(a) {
		switch f {
		case FieldReason:
			if strings.TrimSpace(in.Reason) == "" {
				return f, fmt.Errorf("%w: %s", ErrReasonRequired, f)
			}
		case FieldReviewCondition:
			if strings.TrimSpace(in.ReviewCondition) == "" {
				return f, fmt.Errorf("%w: %s", ErrReasonRequired, f)
			}
		case FieldTarget:
			if in.TargetNumber <= 0 {
				return f, fmt.Errorf("%w: %s", ErrFieldRequired, f)
			}
		case FieldUnit:
			if strings.TrimSpace(in.TargetUnit) == "" {
				return f, fmt.Errorf("%w: %s", ErrFieldRequired, f)
			}
		case FieldBatch:
			if strings.TrimSpace(in.BatchID) == "" {
				return f, fmt.Errorf("%w: %s", ErrFieldRequired, f)
			}
		case FieldEvidence:
			n := 0
			for _, ev := range in.Evidence {
				if strings.TrimSpace(ev.Ref) != "" || strings.TrimSpace(ev.Note) != "" {
					n++
				}
			}
			if n == 0 {
				return f, fmt.Errorf("%w: %s", ErrFieldRequired, f)
			}
		}
	}
	return "", nil
}
