package todo

import "testing"

// The machine is a table, so the test walks it: every pair that is not an edge
// must be refused. A missing case would otherwise silently allow a move.
func TestAllowed_OnlyTheDeclaredEdges(t *testing.T) {
	want := map[Status][]Status{
		StatusTriage:      {StatusTriaged},
		StatusTriaged:     {StatusSchedulable, StatusDeferred, StatusDeclined, StatusMerged, StatusDone},
		StatusDeferred:    {StatusTriage},
		StatusDeclined:    {StatusTriage},
		StatusSchedulable: {StatusDelivering, StatusDone},
		StatusDelivering:  {StatusDone, StatusSchedulable},
		StatusDone:        {StatusReviewed},
		StatusReviewed:    {StatusArchived},
	}
	for _, from := range AllStatuses() {
		for _, to := range AllStatuses() {
			got := Allowed(from, to)
			expected := false
			for _, w := range want[from] {
				if w == to {
					expected = true
				}
			}
			if got != expected {
				t.Fatalf("Allowed(%s,%s)=%v, want %v", from, to, got, expected)
			}
		}
	}
}

// TestNext_OnlyTheDeclaredEdges walks the action table the same way: every pair
// that is not an edge must report false.
func TestNext_OnlyTheDeclaredEdges(t *testing.T) {
	for _, from := range AllStatuses() {
		for _, a := range AllActions() {
			to, ok := Next(from, a)
			if !ok {
				if to != from {
					t.Fatalf("Next(%s,%s) refused but returned %s", from, a, to)
				}
				continue
			}
			if !Allowed(from, to) {
				t.Fatalf("Next(%s,%s)=%s, which Allowed refuses", from, a, to)
			}
		}
	}
}

func TestNext_HandActions(t *testing.T) {
	cases := []struct {
		from Status
		a    Action
		to   Status
		ok   bool
	}{
		{StatusTriage, ActionTriage, StatusTriaged, true},
		{StatusTriaged, ActionClose, StatusDone, true},
		{StatusSchedulable, ActionClose, StatusDone, true},
		{StatusTriage, ActionClose, StatusTriage, false},
		{StatusDone, ActionClose, StatusDone, false},
		{StatusTriaged, ActionSchedule, StatusSchedulable, true},
		{StatusTriaged, ActionDefer, StatusDeferred, true},
		{StatusTriaged, ActionDecline, StatusDeclined, true},
		{StatusTriaged, ActionMerge, StatusMerged, true},
		{StatusDeferred, ActionReopen, StatusTriage, true},
		{StatusDeclined, ActionReopen, StatusTriage, true},
		{StatusDone, ActionReview, StatusReviewed, true},
		{StatusReviewed, ActionArchive, StatusArchived, true},
		// "delivering" has no hand entrance and no hand exit.
		{StatusSchedulable, ActionSchedule, StatusSchedulable, false},
		{StatusDelivering, ActionReview, StatusDelivering, false},
		{StatusDelivering, ActionArchive, StatusDelivering, false},
		{StatusMerged, ActionArchive, StatusMerged, false},
		{StatusArchived, ActionArchive, StatusArchived, false},
		{StatusTriage, ActionSchedule, StatusTriage, false},
	}
	for _, c := range cases {
		to, ok := Next(c.from, c.a)
		if ok != c.ok || (ok && to != c.to) {
			t.Fatalf("Next(%s,%s)=(%s,%v), want (%s,%v)", c.from, c.a, to, ok, c.to, c.ok)
		}
	}
}

func TestIsBatchable_OnlyScheduled(t *testing.T) {
	for _, s := range AllStatuses() {
		if got := IsBatchable(s); got != (s == StatusSchedulable) {
			t.Fatalf("IsBatchable(%s)=%v", s, got)
		}
	}
	if !IsTerminal(StatusMerged) || !IsTerminal(StatusArchived) || IsTerminal(StatusDone) {
		t.Fatal("terminal set drifted")
	}
}

// Close is the one new way out of the middle of the machine: only a triaged or
// schedulable todo may be closed, and it lands in done.
func TestNext_Close(t *testing.T) {
	for _, from := range AllStatuses() {
		to, ok := Next(from, ActionClose)
		wantOK := from == StatusTriaged || from == StatusSchedulable
		if ok != wantOK {
			t.Fatalf("Next(%s,close) ok=%v, want %v", from, ok, wantOK)
		}
		if ok && to != StatusDone {
			t.Fatalf("Next(%s,close)=%s, want done", from, to)
		}
	}
}
