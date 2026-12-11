package service

import (
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
)

// AssetBudget is the verdict recorded on one revision. It is stored on the
// revision, so a definition edited later cannot rewrite what was judged then.
type AssetBudget struct {
	Unit        string `json:"unit"` // bytes | lines
	LimitBytes  int    `json:"limit_bytes,omitempty"`
	LimitLines  int    `json:"limit_lines,omitempty"`
	ActualBytes int    `json:"actual_bytes,omitempty"`
	ActualLines int    `json:"actual_lines,omitempty"`
	Over        bool   `json:"over"`
	Source      string `json:"source"` // task | workflow | unit
}

// budgetFor is pure: the same limit and the same bytes always answer the same.
// content == "" means the delivery is a locator with no body: nil, no verdict.
func budgetFor(limit spec.BudgetLimit, source, content string) *AssetBudget {
	if content == "" || limit.Limit <= 0 {
		return nil
	}
	actual := spec.Measure(limit.Unit, content)
	out := &AssetBudget{Unit: limit.Unit, Source: source, Over: actual > limit.Limit}
	switch limit.Unit {
	case "lines":
		out.LimitLines = limit.Limit
		out.ActualLines = actual
	default:
		out.LimitBytes = limit.Limit
		out.ActualBytes = actual
	}
	return out
}
