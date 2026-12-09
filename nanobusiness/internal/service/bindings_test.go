package service

import (
	"errors"
	"testing"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
)

func TestValidateDraftBinding(t *testing.T) {
	kinds := map[string]string{
		"po":     "human",
		"helper": "agent",
	}
	cases := []struct {
		name      string
		role      string
		principal string
		want      error
	}{
		{"human with a person", "po", "u:1", nil},
		{"agent with an agent", "helper", "agent:a1", nil},
		{"agent with its operator", "helper", "u:1", nil},
		{"human with an agent", "po", "agent:a1", ErrBindingKind},
		{"unknown role", "ghost", "u:1", ErrBadBody},
		{"missing role", "", "u:1", ErrBadBody},
		{"missing principal", "po", "", ErrBadBody},
		{"bad prefix", "po", "bob", ErrBadBody},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := validateDraftBinding(kinds, c.role, c.principal)
			if c.want == nil {
				if err != nil {
					t.Fatalf("want nil, got %v", err)
				}
				return
			}
			if !errors.Is(err, c.want) {
				t.Fatalf("want %v, got %v", c.want, err)
			}
		})
	}
}

func TestMissingForStart(t *testing.T) {
	uri := func(s string) *spec.Locator { return &spec.Locator{Type: "uri", URI: s} }
	needs := []spec.BindingNeed{
		{Asset: "repo", Scope: "unit"},
		{Asset: "ticket", Scope: "workflow"},
	}
	t.Run("unit default covers a unit need", func(t *testing.T) {
		defaults := map[string]spec.AssetBinding{"repo": {Asset: "repo", Read: uri("https://x/repo")}}
		got := MissingForStart(needs, defaults, nil)
		if len(got) != 1 || got[0] != "ticket(workflow)" {
			t.Fatalf("got %v", got)
		}
	})
	t.Run("unit default does not cover a run input", func(t *testing.T) {
		defaults := map[string]spec.AssetBinding{
			"repo":   {Asset: "repo", Read: uri("https://x/repo")},
			"ticket": {Asset: "ticket", Read: uri("https://x/ticket")},
		}
		got := MissingForStart(needs, defaults, nil)
		if len(got) != 1 || got[0] != "ticket(workflow)" {
			t.Fatalf("a unit default must not satisfy a run input, got %v", got)
		}
	})
	t.Run("run override covers everything", func(t *testing.T) {
		overrides := map[string]spec.AssetBinding{
			"ticket": {Asset: "ticket", Read: uri("https://x/t")},
		}
		defaults := map[string]spec.AssetBinding{"repo": {Asset: "repo", Read: uri("https://x/r")}}
		if got := MissingForStart(needs, defaults, overrides); len(got) != 0 {
			t.Fatalf("got %v", got)
		}
	})
	t.Run("an override can replace a unit default", func(t *testing.T) {
		overrides := map[string]spec.AssetBinding{
			"repo":   {Asset: "repo", Read: uri("https://x/other")},
			"ticket": {Asset: "ticket", Read: uri("https://x/t")},
		}
		if got := MissingForStart(needs, nil, overrides); len(got) != 0 {
			t.Fatalf("got %v", got)
		}
	})
}

func TestBindingScopeError(t *testing.T) {
	scopes := map[string]string{"repo": "unit", "ticket": "workflow", "note": "task"}
	if err := bindingScopeError(scopes, "repo"); err != nil {
		t.Fatalf("unit asset rejected: %v", err)
	}
	if err := bindingScopeError(scopes, "ticket"); !errors.Is(err, ErrBindingScope) {
		t.Fatalf("workflow asset: %v", err)
	}
	if err := bindingScopeError(scopes, "note"); !errors.Is(err, ErrBindingScope) {
		t.Fatalf("task asset: %v", err)
	}
	if err := bindingScopeError(scopes, "ghost"); !errors.Is(err, ErrBindingInvalid) {
		t.Fatalf("unknown asset: %v", err)
	}
}
