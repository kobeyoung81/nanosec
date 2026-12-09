package service

import (
	"reflect"
	"testing"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
)

func TestRequiredGrantRoles(t *testing.T) {
	bu := spec.BusinessUnit{
		Workflows: []spec.Workflow{
			{Tasks: []spec.Task{{Grant: "role:reviewer"}, {Grant: "role:po"}}},
			{Tasks: []spec.Task{{Grant: "role:reviewer"}, {Grant: "not-a-role"}, {Grant: ""}}},
		},
	}
	got := requiredGrantRoles(bu)
	want := []string{"po", "reviewer"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("requiredGrantRoles = %v, want %v", got, want)
	}
}

func TestGrantRole(t *testing.T) {
	cases := map[string]struct {
		id string
		ok bool
	}{
		"role:po":        {"po", true},
		"role: reviewer": {"reviewer", true},
		"role:":          {"", false},
		"agent:x":        {"", false},
		"":               {"", false},
	}
	for in, want := range cases {
		id, ok := grantRole(in)
		if id != want.id || ok != want.ok {
			t.Fatalf("grantRole(%q) = %q,%v want %q,%v", in, id, ok, want.id, want.ok)
		}
	}
}
