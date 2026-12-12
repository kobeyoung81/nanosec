package service

import (
	"context"
	"errors"
	"strings"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/todo"
)

// TodoMembers lists the member table plus the implicit owner, so the page can
// answer "who can decide here" without a second call.
func (s *Service) TodoMembers(ctx context.Context, principal, orgID, buID string) ([]TodoMemberView, error) {
	repo := s.todosRepo()
	if repo == nil {
		return nil, problem("storage_unavailable", "the backlog has no storage", nil)
	}
	role, err := s.todoRole(ctx, principal, orgID, buID)
	if err != nil {
		return nil, err
	}
	if role == todo.RoleNone {
		return nil, todoNotFound()
	}
	rows, err := repo.Members(ctx, orgID, buID)
	if err != nil {
		return nil, err
	}
	out := make([]TodoMemberView, 0, len(rows)+1)
	out = append(out, TodoMemberView{Principal: orgID, IsOwner: true, Role: string(todo.RoleOwner)})
	for _, m := range rows {
		role := todo.RoleMember
		if m.IsOwner {
			role = todo.RoleOwner
		} else if m.IsTriage {
			role = todo.RoleTriage
		}
		out = append(out, TodoMemberView{
			Principal: m.Principal, IsOwner: m.IsOwner, IsTriage: m.IsTriage,
			Role: string(role), AddedBy: m.AddedBy, AddedAt: m.AddedAt,
		})
	}
	return out, nil
}

// TodoAddMember adds a member by user id. The creator is an implicit owner and
// has no row, so adding it back is invalid rather than a silent no-op (G-1: no
// e-mail to id resolution).
func (s *Service) TodoAddMember(ctx context.Context, principal, orgID, buID, target string) error {
	repo := s.todosRepo()
	role, err := s.todoRole(ctx, principal, orgID, buID)
	if err != nil {
		return err
	}
	if role != todo.RoleOwner {
		if role == todo.RoleNone {
			return todoNotFound()
		}
		return todoNotOwner()
	}
	target = strings.TrimSpace(target)
	if !isUserPrincipal(target) {
		// Only a platform user id is a member (G-1: no e-mail -> id lookup).
		return todoMemberInvalid("principal")
	}
	if target == orgID {
		return todoMemberInvalid("already_owner")
	}
	m, err := repo.Member(ctx, orgID, buID, target)
	if err == nil {
		if m.IsOwner {
			return todoMemberInvalid("already_owner")
		}
		return nil // already a member: adding again changes nothing
	}
	if !errors.Is(err, ErrNotFound) {
		return err
	}
	now := s.todoClock()
	return repo.PutMember(ctx, &store.TodoMember{
		ID: orgID + "/" + buID + "/" + target, OrgID: orgID, BUID: buID,
		Principal: target, AddedBy: principal, AddedAt: now,
	})
}

// TodoRemoveMember drops a row; the next request from that person answers like
// a missing todo, which is what "immediately invalid" means (AC-40).
func (s *Service) TodoRemoveMember(ctx context.Context, principal, orgID, buID, target string) error {
	repo := s.todosRepo()
	role, err := s.todoRole(ctx, principal, orgID, buID)
	if err != nil {
		return err
	}
	if role != todo.RoleOwner {
		if role == todo.RoleNone {
			return todoNotFound()
		}
		return todoNotOwner()
	}
	if strings.TrimSpace(target) == "" {
		return todoMemberInvalid("empty")
	}
	if target == orgID {
		return todoMemberInvalid("last_owner")
	}
	return repo.DeleteMember(ctx, orgID, buID, target)
}

// TodoSetTriage grants or revokes the triage seat.
func (s *Service) TodoSetTriage(ctx context.Context, principal, orgID, buID, target string, on bool) error {
	repo := s.todosRepo()
	role, err := s.todoRole(ctx, principal, orgID, buID)
	if err != nil {
		return err
	}
	if role != todo.RoleOwner {
		if role == todo.RoleNone {
			return todoNotFound()
		}
		return todoNotOwner()
	}
	target = strings.TrimSpace(target)
	if !isUserPrincipal(target) {
		return todoMemberInvalid("principal")
	}
	m, err := repo.Member(ctx, orgID, buID, target)
	if err != nil {
		if !errors.Is(err, ErrNotFound) {
			return err
		}
		if !on {
			return nil
		}
		now := s.todoClock()
		return repo.PutMember(ctx, &store.TodoMember{
			ID: orgID + "/" + buID + "/" + target, OrgID: orgID, BUID: buID,
			Principal: target, IsTriage: true, AddedBy: principal, AddedAt: now,
		})
	}
	m.IsTriage = on
	return repo.PutMember(ctx, m)
}

// isUserPrincipal is the member input's one rule: a platform user id ("u:<sub>"),
// never an e-mail or a free-form name (G-1).
func isUserPrincipal(principal string) bool {
	return strings.HasPrefix(principal, "u:") && len(principal) > 2
}
