package spec

import (
	"regexp"
	"strconv"
	"strings"
)

// BudgetLimit is one ceiling a schema_hint declares.
type BudgetLimit struct {
	Unit  string // "bytes" | "lines"
	Limit int
}

var (
	// Bytes: ≤3KB, ≤ 2 KiB, ≤2048字节. The marker sits anywhere in the sentence,
	// because a hint is prose ("模块与文件 / …。≤3KB，不贴长代码。").
	budgetBytes = regexp.MustCompile(`≤\s*(\d{1,7})\s*(KiB|KB|kB|K|字节)`)
	// Lines: ≤80 行.
	budgetLines = regexp.MustCompile(`≤\s*(\d{1,7})\s*行`)
)

// ParseSchemaBudget reads the one ceiling a hint declares. The hint is a
// sentence, so the pattern may sit anywhere; the first match wins. ok=false means
// "nothing declared", not 0 — a hint that says "尽量短" has no number to enforce.
func ParseSchemaBudget(hint string) (BudgetLimit, bool) {
	bi := budgetBytes.FindStringSubmatchIndex(hint)
	li := budgetLines.FindStringSubmatchIndex(hint)
	switch {
	case bi == nil && li == nil:
		return BudgetLimit{}, false
	case li == nil, bi != nil && bi[0] <= li[0]:
		n, err := strconv.Atoi(hint[bi[2]:bi[3]])
		if err != nil {
			return BudgetLimit{}, false
		}
		unit := hint[bi[4]:bi[5]]
		if unit == "字节" {
			return BudgetLimit{Unit: "bytes", Limit: n}, true
		}
		return BudgetLimit{Unit: "bytes", Limit: n * 1024}, true
	default:
		n, err := strconv.Atoi(hint[li[2]:li[3]])
		if err != nil {
			return BudgetLimit{}, false
		}
		return BudgetLimit{Unit: "lines", Limit: n}, true
	}
}

// Measure answers how much of one unit the content uses. Lines count what a
// reader sees: one line per break, and a trailing newline does not open a new one.
func Measure(unit, content string) int {
	switch unit {
	case "lines":
		if content == "" {
			return 0
		}
		// The last newline ends the last line; it does not open another one.
		return strings.Count(strings.TrimSuffix(content, "\n"), "\n") + 1
	default:
		return len(content)
	}
}
