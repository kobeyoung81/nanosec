package todo

import (
	"errors"
	"testing"
)

// The role matrix is the authorization contract, so it is written out rather
// than inferred: 6 representative actions × 5 roles.
func TestCan_MemberOwnerTriageAgent(t *testing.T) {
	type row struct {
		role Role
		a    Action
		ok   bool
		code error
	}
	rows := []row{
		{RoleOwner, ActionSchedule, true, nil},
		{RoleOwner, ActionTransfer, true, nil},
		{RoleOwner, ActionMember, true, nil},
		{RoleTriage, ActionTriage, false, ErrForbidden}, // FR-10: only the owner confirms triage
		{RoleTriage, ActionSuggest, true, nil},
		{RoleTriage, ActionSchedule, false, ErrForbidden},
		{RoleTriage, ActionTransfer, false, ErrForbidden},
		{RoleMember, ActionView, true, nil},
		{RoleMember, ActionCreate, true, nil},
		{RoleMember, ActionEdit, true, nil},
		{RoleMember, ActionTriage, false, ErrForbidden},
		{RoleMember, ActionRequestTriage, true, nil},
		{RoleTriage, ActionRequestTriage, true, nil},
		{RoleMember, ActionSchedule, false, ErrForbidden},
		{RoleAgent, ActionView, true, nil},
		{RoleAgent, ActionCreate, true, nil},
		{RoleAgent, ActionEdit, true, nil},
		{RoleAgent, ActionDelete, false, ErrAgentNotAllowed},
		{RoleAgent, ActionSuggest, true, nil},
		{RoleAgent, ActionCandidate, true, nil},
		{RoleAgent, ActionSchedule, false, ErrAgentNotAllowed},
		{RoleAgent, ActionDefer, false, ErrAgentNotAllowed},
		{RoleAgent, ActionDecline, false, ErrAgentNotAllowed},
		{RoleAgent, ActionMerge, false, ErrAgentNotAllowed},
		{RoleAgent, ActionTransfer, false, ErrAgentNotAllowed},
		{RoleAgent, ActionBatchAdd, false, ErrAgentNotAllowed},
		{RoleNone, ActionView, false, ErrForbidden},
	}
	for _, r := range rows {
		err := Can(r.role, r.a)
		if r.ok && err != nil {
			t.Fatalf("%s may not %s: %v", r.role, r.a, err)
		}
		if !r.ok && !errors.Is(err, r.code) {
			t.Fatalf("%s %s = %v, want %v", r.role, r.a, err, r.code)
		}
	}
}

func TestCan_Operator(t *testing.T) {
	allowed := []Action{
		ActionView, ActionHistory, ActionClose, ActionReopen, ActionTriage,
		ActionSchedule, ActionDefer, ActionDecline, ActionMerge, ActionTransfer, ActionBatchAdd,
	}
	for _, a := range allowed {
		if err := Can(RoleOperator, a); err != nil {
			t.Fatalf("operator may not %s: %v", a, err)
		}
	}
	denied := []Action{
		ActionEdit, ActionCreate, ActionSuggest, ActionCandidate, ActionRestrict, ActionDelete,
		ActionRequestTriage, ActionReview, ActionArchive, ActionMember, ActionAccept, ActionReturn,
	}
	for _, a := range denied {
		if err := Can(RoleOperator, a); !errors.Is(err, ErrForbidden) {
			t.Fatalf("operator %s = %v, want ErrForbidden", a, err)
		}
	}
}

func TestVisible_RestrictedOnlyOwnerAndTriage(t *testing.T) {
	cases := map[Role]bool{
		RoleOwner: true, RoleTriage: true, RoleMember: false, RoleAgent: false, RoleOperator: false, RoleNone: false,
	}
	for role, want := range cases {
		if got := Visible(true, role); got != want {
			t.Fatalf("Visible(restricted,%s)=%v", role, got)
		}
		if !Visible(false, role) {
			t.Fatalf("an unrestricted todo must be visible to %s", role)
		}
	}
}
