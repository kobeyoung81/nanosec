package todo

import "strings"

// View is one of the four ways a unit looks at its backlog.
type View string

const (
	ViewDefault     View = "default"     // owned here, not deleted
	ViewPending     View = "pending"     // handed to this unit, not accepted yet
	ViewTransferred View = "transferred" // handed away by this unit, read-only
	ViewTriage      View = "triage"      // triage requests, owner/triage only
)

// ArchivedMode says what a list does with archived rows.
type ArchivedMode string

const (
	ArchivedExclude ArchivedMode = "exclude"
	ArchivedOnly    ArchivedMode = "only"
	ArchivedInclude ArchivedMode = "include"
)

// Page size: a list shows fifty rows by default and never more than two
// hundred, whatever the caller sends.
const (
	DefaultLimit = 50
	MaxLimit     = 200
)

// Filter is the one query both the list and the statistics build. Keeping it a
// value (not a chain of option funcs) is what lets the equality
// "statistics == the same list" be tested as an equation.
type Filter struct {
	OrgID    string
	BUID     string
	View     View
	Status   []string
	Type     []string
	Source   []string
	Assignee []string
	Priority []string
	Keyword  string
	Archived ArchivedMode
	Page     int
	Limit    int
}

// Normalize fills the defaults a caller may omit.
func Normalize(f Filter) Filter {
	if f.View == "" {
		f.View = ViewDefault
	}
	if f.Archived == "" {
		f.Archived = ArchivedExclude
	}
	if f.Limit <= 0 {
		f.Limit = DefaultLimit
	}
	if f.Limit > MaxLimit {
		f.Limit = MaxLimit
	}
	if f.Page <= 0 {
		f.Page = 1
	}
	f.Keyword = strings.TrimSpace(f.Keyword)
	f.Priority = normalizePriority(f.Priority)
	return f
}

// Item is the slice of a todo the pure rules need. The store has more.
type Item struct {
	ID              string
	OrgID           string
	BUID            string
	Number          int
	Status          Status
	Type            string
	Source          string
	Assignee        string
	Priority        string
	Title           string
	Problem         string
	ReviewCondition string
	Restricted      bool
	Deleted         bool
	BatchID         string
	TriageOpen      bool
	TransferState   string // "", "pending", "accepted", "returned"
	TransferFromOrg string
	TransferFromBU  string
	TransferToOrg   string
	TransferToBU    string
	MergedIntoID    string
}

func inList(v string, list []string) bool {
	if len(list) == 0 {
		return true
	}
	for _, want := range list {
		if want == v {
			return true
		}
	}
	return false
}

// DefaultHidesFinished reports whether the filter is the default list, which
// leaves finished work out. Only the default view, archived=exclude and an
// empty state trigger it: a keyword or a priority does not bring finished rows
// back, and naming any state replaces the default with that state's union.
func DefaultHidesFinished(f Filter) bool {
	f = Normalize(f)
	return f.View == ViewDefault && f.Archived == ArchivedExclude && len(f.Status) == 0
}

// Match mirrors the Mongo query field for field; the store test pins the two
// against the same fixtures.
func Match(it Item, f Filter) bool {
	f = Normalize(f)
	switch f.View {
	case ViewPending:
		if it.TransferState != "pending" || it.TransferToOrg != f.OrgID || it.TransferToBU != f.BUID {
			return false
		}
	case ViewTransferred:
		if it.TransferState != "accepted" || it.TransferFromOrg != f.OrgID || it.TransferFromBU != f.BUID {
			return false
		}
	case ViewTriage:
		if it.OrgID != f.OrgID || it.BUID != f.BUID || !it.TriageOpen || it.Deleted {
			return false
		}
	default:
		if it.OrgID != f.OrgID || it.BUID != f.BUID || it.Deleted {
			return false
		}
	}
	switch f.Archived {
	case ArchivedOnly:
		if it.Status != StatusArchived {
			return false
		}
	case ArchivedExclude:
		if it.Status == StatusArchived {
			return false
		}
	}
	if len(f.Status) > 0 && !inList(string(it.Status), f.Status) {
		return false
	}
	if DefaultHidesFinished(f) && (it.Status == StatusDone || it.Status == StatusReviewed) {
		return false
	}
	if !inList(it.Type, f.Type) || !inList(it.Source, f.Source) || !inList(it.Assignee, f.Assignee) {
		return false
	}
	// Priority is its own condition, never folded into the keyword's $or: a row
	// that matches the keyword but not the priority must not slip through.
	if len(f.Priority) > 0 && !inList(it.Priority, f.Priority) {
		return false
	}
	if f.Keyword != "" {
		needle := strings.ToLower(f.Keyword)
		for _, field := range []string{it.Title, it.Problem, it.ReviewCondition} {
			if strings.Contains(strings.ToLower(field), needle) {
				return true
			}
		}
		return false
	}
	return true
}

// CaseInsensitiveContains is the pure twin of the Mongo regex: QuoteMeta plus
// the i flag, so a user typing "R3.*" searches for that text.
func CaseInsensitiveContains(haystack, needle string) bool {
	n := strings.TrimSpace(needle)
	if n == "" {
		return true
	}
	return strings.Contains(strings.ToLower(haystack), strings.ToLower(n))
}
