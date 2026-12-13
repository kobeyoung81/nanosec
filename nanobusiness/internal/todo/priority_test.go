package todo

import (
	"errors"
	"testing"
)

func TestParsePriority_Table(t *testing.T) {
	cases := map[string]struct {
		want Priority
		ok   bool
	}{
		"P0":   {PriorityP0, true},
		"P1":   {PriorityP1, true},
		"P2":   {PriorityP2, true},
		"P3":   {PriorityP3, true},
		"p1":   {PriorityP1, true},
		" p2 ": {PriorityP2, true},
		"":     {PriorityUnset, true},
		"  ":   {PriorityUnset, true},
		"紧急":   {PriorityUnset, false},
		"P4":   {PriorityUnset, false},
		"P10":  {PriorityUnset, false},
	}
	for raw, tc := range cases {
		got, ok := ParsePriority(raw)
		if ok != tc.ok || got != tc.want {
			t.Fatalf("ParsePriority(%q) = %q,%v want %q,%v", raw, got, ok, tc.want, tc.ok)
		}
	}
}

// The Mongo $switch mirrors these numbers one for one; changing one side alone
// would put unset rows in the middle of the list (FR-11).
func TestPriorityRank_UnsetIsLast(t *testing.T) {
	want := map[Priority]int{
		PriorityP0: 0, PriorityP1: 1, PriorityP2: 2, PriorityP3: 3,
		PriorityUnset: 4, Priority("P9"): 4,
	}
	for p, rank := range want {
		if got := PriorityRank(p); got != rank {
			t.Fatalf("PriorityRank(%q) = %d, want %d", p, got, rank)
		}
	}
}

func TestParsePriorityFilter_UnsetToken(t *testing.T) {
	got, err := ParsePriorityFilter([]string{"P1", "unset", "p1", ""})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"P1", ""}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("filter = %v, want %v", got, want)
	}
	if _, err := ParsePriorityFilter([]string{"urgent"}); !errors.Is(err, ErrPriorityInvalid) {
		t.Fatalf("unknown value = %v", err)
	}
}

func TestParseSort_TwoValues(t *testing.T) {
	if s, ok := ParseSort(""); !ok || s != SortDefault {
		t.Fatalf("empty sort = %q,%v", s, ok)
	}
	if s, ok := ParseSort("priority"); !ok || s != SortPriority {
		t.Fatalf("priority sort = %q,%v", s, ok)
	}
	if _, ok := ParseSort("priority_desc"); ok {
		t.Fatal("an unknown sort must be refused")
	}
}
