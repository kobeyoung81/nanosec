package service

import (
	"errors"
	"testing"
)

// TestActCheck pins the rule the definition decides: an agent cannot hold a
// human seat, and a person may operate an agent seat. Whether a review may be
// closed by a machine follows from the role's kind — a code-review agent is a
// legitimate grant, so the preset is not a second gate.
func TestActCheck(t *testing.T) {
	cases := []struct {
		name      string
		roleKind  string
		principal string
		preset    string
		submit    bool
		want      error
	}{
		{"agent in agent seat", "agent", "agent:a1", "execute", false, nil},
		{"agent claims human seat", "human", "agent:a1", "execute", false, ErrRoleKind},
		{"person operates agent seat", "agent", "u:u1", "execute", false, nil},
		{"person in human seat", "human", "u:u1", "execute", false, nil},
		{"agent submits review in an agent seat", "agent", "agent:a1", "review", true, nil},
		{"agent claims review (allowed)", "agent", "agent:a1", "review", false, nil},
		{"person submits review", "human", "u:u1", "review", true, nil},
		{"agent cannot submit into a human review seat", "human", "agent:a1", "review", true, ErrRoleKind},
		{"agent submits execute", "agent", "agent:a1", "execute", true, nil},
	}
	for _, c := range cases {
		got := ActCheck(c.roleKind, c.principal, c.preset, c.submit)
		if !errors.Is(got, c.want) && !(got == nil && c.want == nil) {
			t.Fatalf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

func TestCheckBindingKind(t *testing.T) {
	cases := []struct {
		roleKind, principal string
		ok                  bool
	}{
		{"human", "u:u1", true},
		{"human", "agent:a1", false},
		{"agent", "agent:a1", true},
		{"agent", "u:u1", true}, // a person may operate an agent seat
	}
	for _, c := range cases {
		err := CheckBindingKind(c.roleKind, c.principal)
		if c.ok && err != nil {
			t.Fatalf("%s/%s: %v", c.roleKind, c.principal, err)
		}
		if !c.ok && !errors.Is(err, ErrBindingKind) {
			t.Fatalf("%s/%s: want ErrBindingKind, got %v", c.roleKind, c.principal, err)
		}
	}
}

func TestIsAgent(t *testing.T) {
	if !IsAgent("agent:x") || IsAgent("u:x") {
		t.Fatalf("principal prefix is how the kind is read")
	}
}
