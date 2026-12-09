package service

import (
	"errors"
	"testing"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
)

// The draft lock: what the caller read must still be what is stored.
func TestChecksumGate(t *testing.T) {
	if err := checksumGate("", "sha256:abc"); err != nil {
		t.Fatalf("an empty expectation must skip the check: %v", err)
	}
	if err := checksumGate("sha256:abc", "sha256:abc"); err != nil {
		t.Fatalf("equal digests must pass: %v", err)
	}
	err := checksumGate("sha256:abc", "sha256:def")
	if !errors.Is(err, ErrStaleDraft) {
		t.Fatalf("want ErrStaleDraft, got %v", err)
	}
}

// A unit's document carries the id of the definition it came from, which is not
// the unit's own id whenever the id was chosen by hand.
func TestDocIDMatches(t *testing.T) {
	cases := []struct {
		name    string
		docID   string
		specID  string
		unitID  string
		wantErr bool
	}{
		{"derived unit keeps the definition id", "software-dev", "software-dev", "qa-mcp-1", false},
		{"legacy unit compares with its own id", "software-dev", "", "software-dev", false},
		{"writing another definition is refused", "other-def", "software-dev", "qa-mcp-1", true},
		{"legacy unit with a foreign id is refused", "other-def", "", "software-dev", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := docIDMatches(tc.docID, tc.specID, tc.unitID)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err=%v wantErr=%v", err, tc.wantErr)
			}
			if err != nil && !errors.Is(err, ErrBadBody) {
				t.Fatalf("want ErrBadBody, got %v", err)
			}
		})
	}
}

// Only flows that disappeared count: reordering and adding must not look like a
// removal, or a harmless edit would be refused for a running instance.
func TestRemovedWorkflows(t *testing.T) {
	before := spec.BusinessUnit{Workflows: []spec.Workflow{{ID: "a"}, {ID: "b"}}}
	after := spec.BusinessUnit{Workflows: []spec.Workflow{{ID: "b"}, {ID: "c"}}}
	got := removedWorkflows(before, after)
	if len(got) != 1 || got[0] != "a" {
		t.Fatalf("want [a], got %v", got)
	}
	if got := removedWorkflows(before, before); len(got) != 0 {
		t.Fatalf("identical documents must remove nothing, got %v", got)
	}
}
