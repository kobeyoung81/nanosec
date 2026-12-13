package todo

import (
	"errors"
	"strings"
)

// ErrPriorityInvalid is the pure domain's refusal; the service wraps it in a
// Problem so both entrances answer with the same code (FR-9).
var ErrPriorityInvalid = errors.New("the priority is not one of P0..P3 or empty")

// Priority is a backlog item's weight. An empty value is "unset": a row created
// before the field existed reads exactly like a new row saved without one
// (FR-8, FR-15).
type Priority string

const (
	PriorityP0    Priority = "P0"
	PriorityP1    Priority = "P1"
	PriorityP2    Priority = "P2"
	PriorityP3    Priority = "P3"
	PriorityUnset Priority = "" // unset: a missing field and "" are the same thing
)

// ParsePriority trims and upper-cases, so "p1" stores as "P1" (FR-9). An empty
// string is valid and means unset; anything else outside the four steps is an
// error.
func ParsePriority(raw string) (Priority, bool) {
	p := Priority(strings.ToUpper(strings.TrimSpace(raw)))
	switch p {
	case PriorityP0, PriorityP1, PriorityP2, PriorityP3, PriorityUnset:
		return p, true
	}
	return PriorityUnset, false
}

// PriorityRank is the sort step: P0=0 … P3=3, unset and anything unknown=4 so
// unset always sits last (FR-11). The Mongo pipeline's $switch must match these
// values one for one.
func PriorityRank(p Priority) int {
	switch p {
	case PriorityP0:
		return 0
	case PriorityP1:
		return 1
	case PriorityP2:
		return 2
	case PriorityP3:
		return 3
	}
	return 4
}

// ParsePriorityFilter turns the list's values into the stored ones; "unset"
// (or an empty piece) becomes "", the value a legacy row matches too (FR-10).
func ParsePriorityFilter(values []string) ([]string, error) {
	out := make([]string, 0, len(values))
	seen := map[string]bool{}
	for _, raw := range values {
		raw = strings.TrimSpace(raw)
		if raw == "" || strings.EqualFold(raw, "unset") {
			if !seen[""] {
				seen[""] = true
				out = append(out, "")
			}
			continue
		}
		p, ok := ParsePriority(raw)
		if !ok {
			return nil, ErrPriorityInvalid
		}
		if !seen[string(p)] {
			seen[string(p)] = true
			out = append(out, string(p))
		}
	}
	return out, nil
}

// normalizePriority is the in-process twin of ParsePriorityFilter for a Filter
// constructed by code rather than by a query string: unknown values are dropped
// rather than failing a read.
func normalizePriority(values []string) []string {
	out := make([]string, 0, len(values))
	seen := map[string]bool{}
	for _, raw := range values {
		raw = strings.TrimSpace(raw)
		if raw == "" || strings.EqualFold(raw, "unset") {
			if !seen[""] {
				seen[""] = true
				out = append(out, "")
			}
			continue
		}
		p, ok := ParsePriority(raw)
		if !ok || seen[string(p)] {
			continue
		}
		seen[string(p)] = true
		out = append(out, string(p))
	}
	return out
}

// Sort is the list's order. The empty value is the order the list always had
// (updated_at desc, number desc); "priority" groups by rank first (FR-11).
type Sort string

const (
	SortDefault  Sort = ""
	SortPriority Sort = "priority"
)

// ParseSort accepts the two settled values and refuses everything else.
func ParseSort(raw string) (Sort, bool) {
	switch Sort(strings.TrimSpace(raw)) {
	case SortDefault, SortPriority:
		return Sort(strings.TrimSpace(raw)), true
	}
	return SortDefault, false
}
