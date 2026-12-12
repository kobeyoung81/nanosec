package todo

import (
	"strings"
	"unicode"
)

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
	if !inList(it.Type, f.Type) || !inList(it.Source, f.Source) || !inList(it.Assignee, f.Assignee) {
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

// Ref is one of the two ways an accepted todo can be named: its current number,
// or "<origin unit> #<original number>".
type Ref struct {
	Number  int
	Unit    string // "<org>/<bu>", empty when only a number was given
	HasUnit bool
}

// ParseRef reads "7", "#7" or "org/bu #7". Anything else is not a reference.
func ParseRef(raw string) (Ref, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return Ref{}, false
	}
	if strings.HasPrefix(s, "#") {
		s = s[1:]
	}
	if i := strings.LastIndex(s, "#"); i >= 0 {
		unit := strings.TrimSpace(s[:i])
		n, ok := parsePositive(s[i+1:])
		if !ok || unit == "" || strings.ContainsFunc(unit, unicode.IsSpace) {
			return Ref{}, false
		}
		return Ref{Number: n, Unit: unit, HasUnit: true}, true
	}
	n, ok := parsePositive(s)
	if !ok {
		return Ref{}, false
	}
	return Ref{Number: n}, true
}

func parsePositive(s string) (int, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	n := 0
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
		n = n*10 + int(s[i]-'0')
	}
	return n, n > 0
}
