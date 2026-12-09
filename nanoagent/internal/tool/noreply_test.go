package tool

import (
	"context"
	"strings"
	"testing"
)

func TestNoReplyShape(t *testing.T) {
	n := NewNoReplyTool()
	if n.Name() != "no_reply" {
		t.Fatalf("name = %q", n.Name())
	}
	if !strings.Contains(n.Description(), "mention") {
		t.Errorf("the description must keep the mention rule visible: %q", n.Description())
	}
	out, err := n.Execute(context.Background(), map[string]any{"reason": "already said"})
	if err != nil || !strings.Contains(out, "already said") {
		t.Fatalf("execute = (%q, %v)", out, err)
	}
	if out, _ := n.Execute(context.Background(), nil); out != "silent" {
		t.Fatalf("no reason = %q, want silent", out)
	}
}
