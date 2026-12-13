package service

import (
	"errors"
	"testing"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
)

// checkWrites is the only completeness rule left: every required output must be
// delivered. Optional slots may stay empty.
func TestCheckWrites_RequiredMissingBlocks(t *testing.T) {
	s := &Service{}
	def := &spec.Task{
		ID:     "I1",
		Writes: []spec.AssetRef{{Asset: "design"}, {Asset: "notes", Required: boolRef(false)}},
	}
	err := s.checkWrites(&store.Workflow{}, def, []string{"notes"})
	if !errors.Is(err, ErrMissingWrite) {
		t.Fatalf("want outputs_missing, got %v", err)
	}
}

func TestCheckWrites_OptionalMissingPasses(t *testing.T) {
	s := &Service{}
	def := &spec.Task{
		ID:     "I1",
		Writes: []spec.AssetRef{{Asset: "design"}, {Asset: "notes", Required: boolRef(false)}},
	}
	if err := s.checkWrites(&store.Workflow{}, def, []string{"design"}); err != nil {
		t.Fatalf("an optional slot must not block: %v", err)
	}
}

func TestCheckWrites_EverythingDeliveredPasses(t *testing.T) {
	s := &Service{}
	def := &spec.Task{ID: "I1", Writes: []spec.AssetRef{{Asset: "design"}}}
	if err := s.checkWrites(&store.Workflow{}, def, []string{"design"}); err != nil {
		t.Fatalf("want pass, got %v", err)
	}
}

func boolRef(v bool) *bool { return &v }
