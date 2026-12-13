package agent

import (
	"regexp"
	"strings"
	"testing"
)

var subagentLabelShape = regexp.MustCompile(`^[A-Za-z0-9._:-]{8,128}$`)

func TestNewSubagentSession_Shape(t *testing.T) {
	sess := newSubagentSession("web:abc")
	if !strings.HasPrefix(sess.ID, "sub:") {
		t.Fatalf("child session %q does not use the sub: namespace", sess.ID)
	}
	if !subagentLabelShape.MatchString(sess.ID) {
		t.Fatalf("child session %q violates the label shape", sess.ID)
	}
	if len(sess.ID) != len("sub:")+36 {
		t.Fatalf("child session %q is %d characters, want 40", sess.ID, len(sess.ID))
	}
	if sess.ParentID != "web:abc" {
		t.Fatalf("parent = %q, want the caller's value", sess.ParentID)
	}
	if sess.ID == sess.ParentID {
		t.Fatalf("child session equals its parent: %q", sess.ID)
	}
}

func TestNewSubagentSession_Unique10k(t *testing.T) {
	seen := make(map[string]struct{}, 10000)
	for i := 0; i < 10000; i++ {
		sess := newSubagentSession("web:abc")
		if _, dup := seen[sess.ID]; dup {
			t.Fatalf("child session %q repeated after %d samples", sess.ID, i)
		}
		seen[sess.ID] = struct{}{}
	}
}

func TestNewSubagentSession_EmptyParent(t *testing.T) {
	sess := newSubagentSession("")
	if sess.ParentID != "" {
		t.Fatalf("parent = %q, want empty", sess.ParentID)
	}
	if sess.ID == "" || !strings.HasPrefix(sess.ID, "sub:") {
		t.Fatalf("child session = %q, want its own value even without a parent", sess.ID)
	}
}
