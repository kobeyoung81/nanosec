package todo

import "testing"

func item(number int, mutate func(*Item)) Item {
	it := Item{ID: "td", OrgID: "u:a", BUID: "bu1", Number: number, Status: StatusTriage, Title: "Slow search", Problem: "the list takes seconds"}
	if mutate != nil {
		mutate(&it)
	}
	return it
}

func TestMatch_DefaultExcludesArchived(t *testing.T) {
	f := Normalize(Filter{OrgID: "u:a", BUID: "bu1"})
	if !Match(item(1, nil), f) {
		t.Fatal("a triage item must be in the default list")
	}
	if Match(item(2, func(it *Item) { it.Status = StatusArchived }), f) {
		t.Fatal("archived must be out of the default list")
	}
	if !Match(item(3, func(it *Item) { it.Status = StatusArchived }), Normalize(Filter{OrgID: "u:a", BUID: "bu1", Archived: ArchivedOnly})) {
		t.Fatal("archived=only must return it")
	}
	if !Match(item(4, func(it *Item) { it.Status = StatusArchived }), Normalize(Filter{OrgID: "u:a", BUID: "bu1", Archived: ArchivedInclude})) {
		t.Fatal("archived=include must return it")
	}
}

func TestMatch_OtherUnitAndDeletedAreOut(t *testing.T) {
	f := Normalize(Filter{OrgID: "u:a", BUID: "bu1"})
	if Match(item(1, func(it *Item) { it.OrgID = "u:b" }), f) {
		t.Fatal("another unit's todo must not appear")
	}
	if Match(item(1, func(it *Item) { it.Deleted = true }), f) {
		t.Fatal("a deleted todo must not appear")
	}
}

func TestMatch_Views(t *testing.T) {
	pending := Normalize(Filter{OrgID: "u:b", BUID: "bu2", View: ViewPending})
	it := item(7, func(it *Item) {
		it.TransferState = "pending"
		it.TransferToOrg, it.TransferToBU = "u:b", "bu2"
	})
	if !Match(it, pending) {
		t.Fatal("the target's pending view must show it")
	}
	pending.OrgID = "u:a"
	if Match(it, pending) {
		t.Fatal("the source must not see it in the target's pending view")
	}

	transferred := Normalize(Filter{OrgID: "u:a", BUID: "bu1", View: ViewTransferred})
	accepted := item(7, func(it *Item) {
		it.TransferState = "accepted"
		it.TransferFromOrg, it.TransferFromBU = "u:a", "bu1"
	})
	if !Match(accepted, transferred) {
		t.Fatal("the source's transferred view must keep the read-only record")
	}
	if Match(accepted, Normalize(Filter{OrgID: "u:b", BUID: "bu2", View: ViewTransferred})) {
		t.Fatal("a transferred record must not appear in another unit's mirror")
	}

	triage := Normalize(Filter{OrgID: "u:a", BUID: "bu1", View: ViewTriage})
	if !Match(item(9, func(it *Item) { it.TriageOpen = true }), triage) {
		t.Fatal("an open triage request must be in the triage view")
	}
	if Match(item(9, nil), triage) {
		t.Fatal("a plain todo must not be in the triage view")
	}
}

// TestMatch_TransferredView is the design's name for the read-only mirror.
func TestMatch_TransferredView(t *testing.T) {
	f := Normalize(Filter{OrgID: "u:a", BUID: "bu1", View: ViewTransferred})
	accepted := item(7, func(it *Item) {
		it.TransferState = "accepted"
		it.TransferFromOrg, it.TransferFromBU = "u:a", "bu1"
	})
	if !Match(accepted, f) {
		t.Fatal("an accepted hand-over must stay in the source's transferred view")
	}
	pending := item(8, func(it *Item) { it.TransferState = "pending" })
	if Match(pending, f) {
		t.Fatal("a pending hand-over is not a transferred record yet")
	}
}

func TestMatch_KeywordFields(t *testing.T) {
	f := Normalize(Filter{OrgID: "u:a", BUID: "bu1", Keyword: "  BUDGET "})
	if !Match(item(1, func(it *Item) { it.Problem = "waiting for the Budget approval" }), f) {
		t.Fatal("title/problem must match case-insensitively")
	}
	if !Match(item(2, func(it *Item) { it.ReviewCondition = "when budget is signed" }), f) {
		t.Fatal("the review condition is searchable (AC-20)")
	}
	if Match(item(3, nil), f) {
		t.Fatal("a non-matching item must be out")
	}
}

func TestMatch_FiltersCombineWithAND(t *testing.T) {
	f := Normalize(Filter{
		OrgID: "u:a", BUID: "bu1",
		Status: []string{string(StatusDeferred)}, Type: []string{"bug"}, Assignee: []string{"u:kim"},
	})
	match := item(1, func(it *Item) {
		it.Status = StatusDeferred
		it.Type, it.Assignee = "bug", "u:kim"
	})
	if !Match(match, f) {
		t.Fatal("all conditions hold but the item was dropped")
	}
	bad := match
	bad.Assignee = "u:lee"
	if Match(bad, f) {
		t.Fatal("one broken condition must drop the item")
	}
}

func TestNormalize_ClampsPageSize(t *testing.T) {
	if f := Normalize(Filter{}); f.Limit != DefaultLimit || f.Page != 1 || f.Archived != ArchivedExclude {
		t.Fatalf("defaults drifted: %+v", f)
	}
	if f := Normalize(Filter{Limit: 9999}); f.Limit != MaxLimit {
		t.Fatalf("limit = %d, want %d", f.Limit, MaxLimit)
	}
}

func TestParseRef(t *testing.T) {
	cases := []struct {
		raw     string
		number  int
		unit    string
		hasUnit bool
		ok      bool
	}{
		{"7", 7, "", false, true},
		{" #7 ", 7, "", false, true},
		{"u:a/bu1 #7", 7, "u:a/bu1", true, true},
		{"A #7", 7, "A", true, true},
		{"", 0, "", false, false},
		{"#", 0, "", false, false},
		{"0", 0, "", false, false},
		{"seven", 0, "", false, false},
		{"u:a/bu1 #", 0, "", false, false},
	}
	for _, c := range cases {
		ref, ok := ParseRef(c.raw)
		if ok != c.ok || (ok && (ref.Number != c.number || ref.Unit != c.unit || ref.HasUnit != c.hasUnit)) {
			t.Fatalf("ParseRef(%q)=(%+v,%v)", c.raw, ref, ok)
		}
	}
}

func TestCaseInsensitiveContains(t *testing.T) {
	if !CaseInsensitiveContains("Slow Search Result", "search") {
		t.Fatal("case-insensitive match failed")
	}
	if CaseInsensitiveContains("slow", "R3.*") {
		t.Fatal("a regex-looking needle must be matched literally")
	}
	if !CaseInsensitiveContains("anything", "  ") {
		t.Fatal("an empty needle matches everything")
	}
}

// FR-10: a priority filter is its own condition, and "unset" catches the empty
// string a new row stores and the missing field a legacy row has.
func TestMatch_PriorityFilter(t *testing.T) {
	f := Normalize(Filter{OrgID: "u:a", BUID: "bu1", Priority: []string{"P1"}})
	if !Match(item(1, func(it *Item) { it.Priority = "P1" }), f) {
		t.Fatal("P1 must be in the P1 filter")
	}
	if Match(item(2, func(it *Item) { it.Priority = "P2" }), f) {
		t.Fatal("P2 must not be in the P1 filter")
	}
	if Match(item(3, nil), f) {
		t.Fatal("unset must not be in the P1 filter")
	}
}

func TestMatch_PriorityUnsetMatchesEmpty(t *testing.T) {
	f := Normalize(Filter{OrgID: "u:a", BUID: "bu1", Priority: []string{""}})
	if !Match(item(1, nil), f) {
		t.Fatal("an item with no priority must match the unset filter")
	}
	if !Match(item(2, func(it *Item) { it.Priority = "" }), f) {
		t.Fatal("an item stored as an empty string must match the unset filter")
	}
	if Match(item(3, func(it *Item) { it.Priority = "P0" }), f) {
		t.Fatal("P0 must not match the unset filter")
	}
}

func TestMatch_PriorityAndKeywordCombine(t *testing.T) {
	// The keyword is an $or in Mongo; priority is a sibling key. A row that
	// matches the keyword but not the priority must still be filtered out.
	f := Normalize(Filter{OrgID: "u:a", BUID: "bu1", Priority: []string{"P1"}, Keyword: "slow"})
	if !Match(item(1, func(it *Item) { it.Priority = "P1" }), f) {
		t.Fatal("keyword + priority must both hold")
	}
	if Match(item(2, func(it *Item) { it.Priority = "P2" }), f) {
		t.Fatal("the keyword must not override the priority condition")
	}
}

func TestNormalize_PriorityValues(t *testing.T) {
	f := Normalize(Filter{Priority: []string{" p1 ", "P1", "", "unset", "bogus"}})
	if len(f.Priority) != 2 || f.Priority[0] != "P1" || f.Priority[1] != "" {
		t.Fatalf("normalized priority = %v", f.Priority)
	}
}

// AC-1/6: the default list leaves finished work out; naming a state brings
// that state back, and an archived=include list sees everything.
func TestMatch_DefaultHidesFinished(t *testing.T) {
	f := Filter{OrgID: "u:a", BUID: "bu1"}
	for _, status := range []Status{StatusDone, StatusReviewed, StatusArchived} {
		if Match(item(1, func(it *Item) { it.Status = status }), f) {
			t.Fatalf("the default list must hide %s", status)
		}
	}
	for _, status := range []Status{
		StatusTriage, StatusTriaged, StatusSchedulable, StatusDeferred,
		StatusDeclined, StatusMerged, StatusDelivering,
	} {
		if !Match(item(1, func(it *Item) { it.Status = status }), f) {
			t.Fatalf("the default list must keep %s", status)
		}
	}
	if !DefaultHidesFinished(f) {
		t.Fatal("an empty default filter must trigger the default hiding")
	}
	for _, status := range []Status{StatusDone, StatusReviewed} {
		wide := Filter{OrgID: "u:a", BUID: "bu1", Archived: ArchivedInclude}
		if !Match(item(2, func(it *Item) { it.Status = status }), wide) {
			t.Fatalf("archived=include must return %s", status)
		}
	}
}

// AC-3/4/5/7: an explicit state is read as its union and replaces the default
// hiding, while the archive mode still intersects with it.
func TestMatch_ExplicitStatusOverridesHide(t *testing.T) {
	cases := []struct {
		name   string
		status []string
		want   map[Status]bool
	}{
		{
			name:   "done only",
			status: []string{"done"},
			want:   map[Status]bool{StatusDone: true, StatusSchedulable: false, StatusArchived: false, StatusReviewed: false},
		},
		{
			name:   "reviewed only",
			status: []string{"reviewed"},
			want:   map[Status]bool{StatusReviewed: true, StatusDone: false, StatusTriage: false},
		},
		{
			name:   "done and reviewed",
			status: []string{"done", "reviewed"},
			want:   map[Status]bool{StatusDone: true, StatusReviewed: true, StatusSchedulable: false},
		},
		{
			name:   "reviewed narrowed back",
			status: []string{"reviewed"},
			want:   map[Status]bool{StatusReviewed: true, StatusDone: false},
		},
		{
			name:   "schedulable only",
			status: []string{"schedulable"},
			want:   map[Status]bool{StatusSchedulable: true, StatusDeferred: false},
		},
		{
			name:   "schedulable with done",
			status: []string{"schedulable", "done"},
			want: map[Status]bool{
				StatusSchedulable: true, StatusDone: true, StatusDeferred: false,
				StatusDeclined: false, StatusReviewed: false,
			},
		},
	}
	for _, tc := range cases {
		f := Filter{OrgID: "u:a", BUID: "bu1", Status: tc.status}
		for status, want := range tc.want {
			if got := Match(item(1, func(it *Item) { it.Status = status }), f); got != want {
				t.Fatalf("%s: Match(%s)=%v, want %v", tc.name, status, got, want)
			}
		}
	}
}

// AC-8: a keyword or a priority does not bring finished rows back.
func TestMatch_DefaultHideWithKeywordAndPriority(t *testing.T) {
	f := Filter{OrgID: "u:a", BUID: "bu1", Keyword: "示例甲", Priority: []string{"P1"}}
	open := item(1, func(it *Item) {
		it.Title = "示例甲 可排期"
		it.Status = StatusSchedulable
		it.Priority = "P1"
	})
	done := item(2, func(it *Item) {
		it.Title = "示例甲 已完成"
		it.Status = StatusDone
		it.Priority = "P1"
	})
	if !Match(open, f) {
		t.Fatal("the matching open row must stay in the default list")
	}
	if Match(done, f) {
		t.Fatal("a keyword and a priority must not resurface a done row")
	}
	withDone := f
	withDone.Status = []string{"done"}
	if !Match(done, withDone) || Match(open, withDone) {
		t.Fatal("adding state=done must return only the done row")
	}
}

// AC-9: archive mode and an explicit state intersect, exactly as the Mongo
// builder does after this round.
func TestMatch_ArchivedAndStatusIntersect(t *testing.T) {
	archived := item(1, func(it *Item) { it.Status = StatusArchived })
	done := item(2, func(it *Item) { it.Status = StatusDone })
	open := item(3, func(it *Item) { it.Status = StatusSchedulable })

	cases := []struct {
		name     string
		archived ArchivedMode
		status   []string
		want     map[int]bool
	}{
		{"exclude plus done", ArchivedExclude, []string{"done"}, map[int]bool{1: false, 2: true, 3: false}},
		{"only with empty state", ArchivedOnly, nil, map[int]bool{1: true, 2: false, 3: false}},
		{"only plus done is empty", ArchivedOnly, []string{"done"}, map[int]bool{1: false, 2: false, 3: false}},
		{"include with empty state", ArchivedInclude, nil, map[int]bool{1: true, 2: true, 3: true}},
		{"only plus archived", ArchivedOnly, []string{"archived"}, map[int]bool{1: true, 2: false, 3: false}},
		{"include plus done", ArchivedInclude, []string{"done"}, map[int]bool{1: false, 2: true, 3: false}},
	}
	for _, tc := range cases {
		f := Filter{OrgID: "u:a", BUID: "bu1", Archived: tc.archived, Status: tc.status}
		for number, want := range tc.want {
			it := map[int]Item{1: archived, 2: done, 3: open}[number]
			if got := Match(it, f); got != want {
				t.Fatalf("%s: item %d = %v, want %v", tc.name, number, got, want)
			}
		}
	}
}

// AC-16: only the default view hides finished work.
func TestMatch_OtherViewsKeepFinished(t *testing.T) {
	for _, status := range []Status{StatusDone, StatusReviewed} {
		triage := item(1, func(it *Item) {
			it.Status = status
			it.TriageOpen = true
		})
		if !Match(triage, Filter{OrgID: "u:a", BUID: "bu1", View: ViewTriage}) {
			t.Fatalf("the triage view must keep a %s request", status)
		}
		transferred := item(2, func(it *Item) {
			it.Status = status
			it.TransferState = "accepted"
			it.TransferFromOrg, it.TransferFromBU = "u:a", "bu1"
		})
		if !Match(transferred, Filter{OrgID: "u:a", BUID: "bu1", View: ViewTransferred}) {
			t.Fatalf("the transferred view must keep a %s record", status)
		}
		pending := item(3, func(it *Item) {
			it.Status = status
			it.TransferState = "pending"
			it.TransferToOrg, it.TransferToBU = "u:b", "bu2"
		})
		if !Match(pending, Filter{OrgID: "u:b", BUID: "bu2", View: ViewPending}) {
			t.Fatalf("the pending view must keep a %s row", status)
		}
		if Match(item(4, func(it *Item) { it.Status = status }), Filter{OrgID: "u:a", BUID: "bu1"}) {
			t.Fatalf("the default view must still hide %s", status)
		}
	}
}
