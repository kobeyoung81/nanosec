package todo

// Stats is the four-dimension count of FR-12. Archived rows are counted apart
// from the state buckets, because the list defaults to excluding them.
type Stats struct {
	Total      int            `json:"total"`
	Archived   int            `json:"archived"`
	ByStatus   map[string]int `json:"by_status"`
	ByType     map[string]int `json:"by_type"`
	BySource   map[string]int `json:"by_source"`
	ByAssignee map[string]int `json:"by_assignee"`
}

// Summarize counts the items a role can see under the same filter the list
// uses. A restricted item that the role cannot see is not counted: the tally
// must not leak what the list hides (AC-50).
func Summarize(items []Item, r Role, f Filter) Stats {
	f = Normalize(f)
	out := Stats{
		ByStatus:   map[string]int{},
		ByType:     map[string]int{},
		BySource:   map[string]int{},
		ByAssignee: map[string]int{},
	}
	for _, it := range items {
		if !Visible(it.Restricted, r) {
			continue
		}
		if !Match(it, f) {
			continue
		}
		out.Total++
		if it.Status == StatusArchived {
			out.Archived++
		}
		out.ByStatus[string(it.Status)]++
		out.ByType[it.Type]++
		out.BySource[it.Source]++
		out.ByAssignee[it.Assignee]++
	}
	return out
}
