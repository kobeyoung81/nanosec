package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// Principal prefixes. A person is u:<user_id>; an agent is agent:<agent_id>.
// Keeping the kind in the string is what lets the engine answer "may this
// principal take this role" without a second lookup.
const (
	PrincipalUser  = "u:"
	PrincipalAgent = "agent:"
)

// IsAgent says whether a principal is an agent.
func IsAgent(principal string) bool { return strings.HasPrefix(principal, PrincipalAgent) }

// ActCheck is the pure permission question asked before a claim or a submit.
// Binding itself is checked by the caller; this decides whether the principal's
// kind may hold the role.
//
// Who may close a review is decided by the role's kind, not by the preset: a
// "human" seat admits only people, so a machine approval can only happen where
// the definition granted the task to an agent seat. Holding a second rule for
// "a review is a person's job" would make a code-review agent impossible, which
// is a legitimate shape (the boundary is the grant, not the preset).
func ActCheck(roleKind, principal, preset string, submit bool) error {
	if roleKind == "" {
		return nil
	}
	agent := IsAgent(principal)
	switch roleKind {
	case "agent":
		if !agent {
			// A person may operate an agent seat; the engine records them as a
			// person, so the record never claims an agent did the work.
			return nil
		}
	case "human":
		if agent {
			return fmt.Errorf("%w: role is human, principal %q is an agent", ErrRoleKind, principal)
		}
	}
	return nil
}

// ErrRoleKind is a principal whose kind cannot hold the seat at all.
var ErrRoleKind = errors.New("role kind does not admit this principal")

// authorized checks that the principal is bound to the task's grant role and
// that its kind may act. It returns ErrForbidden for "not bound" and a wrapped
// ErrRoleKind when the seat does not admit the principal.
func (s *Service) authorized(ctx context.Context, orgID, buID, role, principal, preset string, submit bool) error {
	if role == "" || s.DB == nil {
		return nil
	}
	// The grant an instance carries may name an id the unit renamed since; the
	// binding and the kind live under the canonical one.
	canonical, kind := s.resolveRole(ctx, orgID, buID, role)
	if canonical != "" {
		role = canonical
	}
	bound, err := s.isBound(ctx, orgID, buID, role, principal)
	if err != nil {
		return err
	}
	if !bound {
		return fmt.Errorf("%w: role %s", ErrForbidden, role)
	}
	if err := ActCheck(kind, principal, preset, submit); err != nil {
		return err
	}
	return nil
}

func (s *Service) isBound(ctx context.Context, orgID, buID, role, principal string) (bool, error) {
	if s.seams != nil && s.seams.Bound != nil {
		return s.seams.Bound(ctx, orgID, buID, role, principal)
	}
	n, err := s.DB.Collection("bu_role_bindings").CountDocuments(ctx, bson.M{
		"org_id": orgID, "bu_id": buID, "role_id": role, "principal": principal,
	})
	return n > 0, err
}

// agentBindings lists the agents bound to one role, sorted so the first one is
// stable across calls.
func (s *Service) agentBindings(ctx context.Context, orgID, buID, role string) ([]string, error) {
	if s.seams != nil && s.seams.Agents != nil {
		return s.seams.Agents(ctx, orgID, buID, role)
	}
	if canonical, _ := s.resolveRole(ctx, orgID, buID, role); canonical != "" {
		role = canonical
	}
	cur, err := s.DB.Collection("bu_role_bindings").Find(ctx, bson.M{
		"org_id": orgID, "bu_id": buID, "role_id": role,
	})
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	var out []string
	seen := map[string]bool{}
	for cur.Next(ctx) {
		var row struct {
			Principal string `bson:"principal"`
		}
		if err := cur.Decode(&row); err != nil {
			continue
		}
		if !strings.HasPrefix(row.Principal, PrincipalAgent) {
			continue
		}
		id := strings.TrimPrefix(row.Principal, PrincipalAgent)
		if id != "" && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	if len(out) > 1 {
		sortStrings(out)
	}
	return out, nil
}

func sortStrings(in []string) {
	for i := 1; i < len(in); i++ {
		for j := i; j > 0 && in[j] < in[j-1]; j-- {
			in[j], in[j-1] = in[j-1], in[j]
		}
	}
}
