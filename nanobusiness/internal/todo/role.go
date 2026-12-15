package todo

import "errors"

// The domain's own sentinels. The service wraps them in a *Problem so the HTTP
// layer can answer with the settled code and the MCP layer with the same code
// in a message.
var (
	ErrForbidden       = errors.New("the caller may not do this")
	ErrAgentNotAllowed = errors.New("this identity may not perform that action")
	ErrFieldRequired   = errors.New("a required field is empty")
	ErrReasonRequired  = errors.New("a reason is required")
	ErrIllegal         = errors.New("the state machine does not allow that move")
)

// Role is the caller's standing in one unit's backlog.
type Role string

const (
	RoleOwner    Role = "owner"    // decides, schedules, batches, maintains members
	RoleTriage   Role = "triage"   // sees restricted items, files suggestions, triages
	RoleMember   Role = "member"   // reads and adds
	RoleAgent    Role = "agent"    // reads, adds, suggests; never decides
	RoleOperator Role = "operator" // a surface agent acting for a person on the action surface
	RoleNone     Role = "none"
)

// Can answers whether a role may run an action. The order matters: an agent's
// decision is refused as agent_not_allowed, not as a generic denial, because
// AC-13 reads that code.
func Can(r Role, a Action) error {
	if r == RoleAgent {
		switch a {
		// FR-2: an agent edits what it can see. Visibility and the hand-over
		// rules are resolved before the role check, so this grants no reach.
		case ActionView, ActionHistory, ActionCreate, ActionEdit, ActionSuggest, ActionCandidate, ActionMember:
			return nil
		}
		return ErrAgentNotAllowed
	}
	switch r {
	case RoleOwner:
		return nil
	case RoleTriage:
		switch a {
		case ActionView, ActionHistory, ActionCreate, ActionEdit, ActionRequestTriage, ActionSuggest, ActionCandidate, ActionMember:
			return nil
		}
		return ErrForbidden
	case RoleMember:
		switch a {
		case ActionView, ActionHistory, ActionCreate, ActionEdit, ActionRequestTriage:
			return nil
		}
		return ErrForbidden
	case RoleOperator:
		switch a {
		case ActionView, ActionHistory, ActionClose, ActionReopen, ActionTriage,
			ActionSchedule, ActionDefer, ActionDecline, ActionMerge, ActionTransfer, ActionBatchAdd:
			return nil
		}
		return ErrForbidden
	case RoleNone:
		return ErrForbidden
	}
	return ErrForbidden
}

// Visible reports whether a role sees a restricted todo. The assignee field is
// deliberately absent: it is a note, not a permission.
func Visible(restricted bool, r Role) bool {
	if !restricted {
		return true
	}
	return r == RoleOwner || r == RoleTriage
}
