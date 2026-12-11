package service

import (
	"testing"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
)

// The verdict is a comparison, not a guess: equal is inside the budget, one byte
// over is not, and the source records which definition layer answered.
func TestBudgetFor_Verdicts(t *testing.T) {
	got := budgetFor(spec.BudgetLimit{Unit: "bytes", Limit: 2048}, "workflow", repeat("x", 36557))
	if got == nil || !got.Over || got.LimitBytes != 2048 || got.ActualBytes != 36557 || got.Source != "workflow" {
		t.Fatalf("over-budget verdict: %+v", got)
	}
	if got.Unit != "bytes" {
		t.Fatalf("unit = %q", got.Unit)
	}

	exact := budgetFor(spec.BudgetLimit{Unit: "bytes", Limit: 2048}, "unit", repeat("x", 2048))
	if exact == nil || exact.Over || exact.ActualBytes != 2048 {
		t.Fatalf("equal-length verdict: %+v", exact)
	}

	lines := budgetFor(spec.BudgetLimit{Unit: "lines", Limit: 3}, "task", "a\nb\nc\nd")
	if lines == nil || !lines.Over || lines.LimitLines != 3 || lines.ActualLines != 4 || lines.Source != "task" {
		t.Fatalf("line verdict: %+v", lines)
	}
	if lines.LimitBytes != 0 || lines.ActualBytes != 0 {
		t.Fatalf("line verdict carries byte fields: %+v", lines)
	}
}

// A locator with no body has nothing to measure; writing a verdict of 0/0 would
// claim the delivery is empty.
func TestBudgetFor_LocatorHasNoVerdict(t *testing.T) {
	if got := budgetFor(spec.BudgetLimit{Unit: "bytes", Limit: 2048}, "workflow", ""); got != nil {
		t.Fatalf("locator got a verdict: %+v", got)
	}
}

func repeat(s string, n int) string {
	out := make([]byte, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, s[0])
	}
	return string(out)
}
