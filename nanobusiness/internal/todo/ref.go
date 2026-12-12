package todo

import (
	"strings"
	"unicode"
)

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
