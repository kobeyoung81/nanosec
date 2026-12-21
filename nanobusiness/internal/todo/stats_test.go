package todo

import "testing"

func TestSummarize_FourDimensions(t *testing.T) {
	items := []Item{
		item(1, func(it *Item) {
			it.Status = StatusTriage
			it.Type = "bug"
			it.Source = "support"
			it.Assignee = "u:kim"
		}),
		item(2, func(it *Item) { it.Status = StatusSchedulable; it.Type = "bug"; it.Source = "sales"; it.Assignee = "" }),
		item(3, func(it *Item) {
			it.Status = StatusArchived
			it.Type = "idea"
			it.Source = "support"
			it.Assignee = "u:kim"
		}),
		item(4, func(it *Item) {
			it.Status = StatusTriage
			it.Type = "idea"
			it.Source = "support"
			it.Assignee = "u:lee"
		}),
	}
	f := Filter{OrgID: "u:a", BUID: "bu1", Archived: ArchivedInclude}
	stats := Summarize(items, RoleOwner, f)
	if stats.Total != 4 || stats.Archived != 1 {
		t.Fatalf("total=%d archived=%d", stats.Total, stats.Archived)
	}
	if stats.ByStatus[string(StatusTriage)] != 2 || stats.ByStatus[string(StatusArchived)] != 1 {
		t.Fatalf("by status = %v", stats.ByStatus)
	}
	if stats.ByType["bug"] != 2 || stats.BySource["support"] != 3 {
		t.Fatalf("by type/source = %v / %v", stats.ByType, stats.BySource)
	}
	if stats.ByAssignee["u:kim"] != 2 || stats.ByAssignee[""] != 1 {
		t.Fatalf("by assignee = %v", stats.ByAssignee)
	}
}

func TestSummarize_RestrictedHiddenFromNonOwner(t *testing.T) {
	items := []Item{
		item(1, func(it *Item) { it.Restricted = true }),
		item(2, nil),
	}
	f := Filter{OrgID: "u:a", BUID: "bu1", Archived: ArchivedInclude}
	if got := Summarize(items, RoleMember, f).Total; got != 1 {
		t.Fatalf("a member must count 1 item, got %d", got)
	}
	if got := Summarize(items, RoleTriage, f).Total; got != 2 {
		t.Fatalf("a triage seat must count both, got %d", got)
	}
	if got := Summarize(items, RoleAgent, f).Total; got != 1 {
		t.Fatalf("an agent must count 1 item, got %d", got)
	}
}

// Statistics and the list are the same filter: an archived item is out of the
// default list and out of the default tally, and in both when asked for.
func TestSummarize_MatchesTheDefaultList(t *testing.T) {
	items := []Item{
		item(1, nil),
		item(2, func(it *Item) { it.Status = StatusArchived }),
	}
	def := Filter{OrgID: "u:a", BUID: "bu1"}
	listCount := 0
	for _, it := range items {
		if Match(it, def) {
			listCount++
		}
	}
	if got := Summarize(items, RoleOwner, def).Total; got != listCount {
		t.Fatalf("statistics=%d, list=%d", got, listCount)
	}
}

// AC-10: the archived=include tally counts finished rows; the default filter
// hides them.
func TestSummarize_ArchivedIncludeCountsFinished(t *testing.T) {
	items := []Item{
		item(1, func(it *Item) { it.Status = StatusDone }),
		item(2, func(it *Item) { it.Status = StatusReviewed }),
		item(3, func(it *Item) { it.Status = StatusArchived }),
		item(4, func(it *Item) { it.Status = StatusSchedulable }),
	}
	stats := Summarize(items, RoleOwner, Filter{OrgID: "u:a", BUID: "bu1", Archived: ArchivedInclude})
	if stats.Total != 4 || stats.Archived != 1 {
		t.Fatalf("total=%d archived=%d, want 4/1", stats.Total, stats.Archived)
	}
	for status, want := range map[string]int{"done": 1, "reviewed": 1, "archived": 1, "schedulable": 1} {
		if got := stats.ByStatus[status]; got != want {
			t.Fatalf("by_status[%s]=%d, want %d", status, got, want)
		}
	}
	defaultStats := Summarize(items, RoleOwner, Filter{OrgID: "u:a", BUID: "bu1"})
	if defaultStats.Total != 1 || defaultStats.ByStatus["done"] != 0 || defaultStats.ByStatus["reviewed"] != 0 {
		t.Fatalf("default tally = %+v, want only the schedulable row", defaultStats)
	}
}
