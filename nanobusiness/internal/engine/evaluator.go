package engine

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
)

// Verdict is the three-valued answer an evaluator gives. unknown is never met.
type Verdict string

const (
	Met     Verdict = "met"
	NotMet  Verdict = "not_met"
	Unknown Verdict = "unknown"
)

// Facts is what an evaluator may read. The first fixture backs it with the
// engine's in-memory revisions and sign-offs; the durable version reads
// bu_asset_revisions and bu_approvals.
type Facts interface {
	AssetRevision(asset string) int
	ApprovalCount(task string, distinct bool) int
	HumanSignoffs(role string) int
	// EventCount counts ledger rows of one type inside a window. outcome and
	// node narrow it further; empty means "any". A zero window means "all time".
	EventCount(eventType string, within time.Duration, outcome, node string) int
	// TaskDoneBeforeDue answers the commitment question for one task key. ok is
	// false when the task declares no commitment (or the clock is unknown), which
	// makes the verdict unknown rather than a silent pass.
	TaskDoneBeforeDue(taskKey string) (done bool, ok bool)
	// AssetContent answers "what did the newest revision of this asset say".
	// A definition that judges content (a gate report, a checklist) needs the
	// bytes, not only the counter. ok is false when the newest revision has no
	// inline body, which makes the verdict unknown rather than a pass.
	AssetContent(asset string) (string, bool)
	// GateKey answers the report key a semantic name maps to, so an evaluator
	// never carries a project's key name.
	GateKey(semantic string) string
}

// Evaluator is one registered evaluator: an id and a function over facts.
type Evaluator struct {
	ID string
	// Params names the parameters the evaluator needs; publish validates them.
	Params []string
	Eval   func(f Facts, p map[string]any) (Verdict, string)
}

// Registry is the nine-evaluator table from the card. Only the four M0 entries
// are implemented here; the rest arrive with the fields they read.
func Registry() map[string]Evaluator {
	return map[string]Evaluator{
		"asset_exists": {
			ID: "asset_exists", Params: []string{"asset"},
			Eval: func(f Facts, p map[string]any) (Verdict, string) {
				a := str(p["asset"])
				if a == "" {
					return Unknown, "asset parameter missing"
				}
				if f.AssetRevision(a) > 0 {
					return Met, ""
				}
				return NotMet, "asset " + a + " has no revision"
			},
		},
		"asset_version_gt": {
			ID: "asset_version_gt", Params: []string{"asset", "n"},
			Eval: func(f Facts, p map[string]any) (Verdict, string) {
				a := str(p["asset"])
				n := num(p["n"])
				if a == "" || n <= 0 {
					return Unknown, "asset and n are required"
				}
				if f.AssetRevision(a) > n {
					return Met, ""
				}
				return NotMet, fmt.Sprintf("asset %s revision is not above %d", a, n)
			},
		},
		"approval_count": {
			ID: "approval_count", Params: []string{"task", "n"},
			Eval: func(f Facts, p map[string]any) (Verdict, string) {
				task := str(p["task"])
				n := num(p["n"])
				if task == "" || n <= 0 {
					return Unknown, "task and n are required"
				}
				if f.ApprovalCount(task, true) >= n {
					return Met, ""
				}
				return NotMet, fmt.Sprintf("%s has fewer than %d approvals", task, n)
			},
		},
		"count_where": {
			ID: "count_where", Params: []string{"type", "n", "within", "outcome", "node"},
			Eval: func(f Facts, p map[string]any) (Verdict, string) {
				typ := str(p["type"])
				n := num(p["n"])
				if typ == "" || n <= 0 {
					return Unknown, "type and n are required"
				}
				d, ok := durOf(p["within"])
				if !ok {
					return Unknown, "within must be a duration"
				}
				got := f.EventCount(typ, d, str(p["outcome"]), str(p["node"]))
				if got >= n {
					return Met, ""
				}
				return NotMet, fmt.Sprintf("%d events of %s, want %d", got, typ, n)
			},
		},
		"event_seen": {
			ID: "event_seen", Params: []string{"type", "within"},
			Eval: func(f Facts, p map[string]any) (Verdict, string) {
				typ := str(p["type"])
				if typ == "" {
					return Unknown, "type is required"
				}
				d, ok := durOf(p["within"])
				if !ok {
					return Unknown, "within must be a duration"
				}
				if f.EventCount(typ, d, "", "") > 0 {
					return Met, ""
				}
				return NotMet, "no " + typ + " event in the window"
			},
		},
		"commitment_met": {
			ID: "commitment_met", Params: []string{"task"},
			Eval: func(f Facts, p map[string]any) (Verdict, string) {
				task := str(p["task"])
				if task == "" {
					return Unknown, "task is required"
				}
				done, ok := f.TaskDoneBeforeDue(task)
				if !ok {
					return Unknown, "task " + task + " has no commitment"
				}
				if done {
					return Met, ""
				}
				return NotMet, task + " was not finished inside its commitment"
			},
		},
		"human_signoff": {
			ID: "human_signoff", Params: []string{"role", "n"},
			Eval: func(f Facts, p map[string]any) (Verdict, string) {
				role := str(p["role"])
				n := num(p["n"])
				if role == "" || n <= 0 {
					return Unknown, "role and n are required"
				}
				if f.HumanSignoffs(role) >= n {
					return Met, ""
				}
				return NotMet, fmt.Sprintf("role %s has fewer than %d sign-offs", role, n)
			},
		},
		// run_exit_code reads a gate report's exit code. It runs nothing: the
		// executor that owns the task produces the report (gofmt, build, vet,
		// test, mutation check), and this only decides whether what it said
		// counts as a pass. A report that is absent, external, or not JSON is
		// unknown, never met.
		"run_exit_code": {
			ID: "run_exit_code", Params: []string{"asset", "want"},
			Eval: func(f Facts, p map[string]any) (Verdict, string) {
				asset := str(p["asset"])
				want := str(p["want"])
				if asset == "" || want == "" {
					return Unknown, "asset and want are required"
				}
				content, ok := f.AssetContent(asset)
				if !ok {
					return Unknown, "asset " + asset + " has no inline body"
				}
				var body map[string]json.RawMessage
				if err := json.Unmarshal([]byte(content), &body); err != nil {
					return Unknown, "asset " + asset + " is not a gate report"
				}
				key := f.GateKey("exit_code")
				raw, present := body[key]
				var code int
				if !present || json.Unmarshal(raw, &code) != nil {
					return Unknown, "asset " + asset + " is not a gate report with " + key
				}
				if strconv.Itoa(code) == want {
					return Met, ""
				}
				return NotMet, fmt.Sprintf("%s is %d, want %s", key, code, want)
			},
		},
	}
}

// IntentParams is Evaluate's reference parsing, extracted so the service can
// read the same asset/want a run_exit_code intent names. params beat positional
// arguments, exactly as Evaluate has always resolved them.
func IntentParams(in spec.Intent) (id string, params map[string]any) {
	params = map[string]any{}
	if in.Evaluator == "" {
		return "", params
	}
	id = in.Evaluator
	var args []string
	if i := strings.Index(id, ":"); i >= 0 {
		args = strings.Split(id[i+1:], ":")
		id = id[:i]
	}
	for k, v := range in.Params {
		params[k] = v
	}
	ev, ok := Registry()[id]
	if !ok {
		return id, params
	}
	for i, name := range ev.Params {
		if i < len(args) {
			if _, set := params[name]; !set {
				params[name] = args[i]
			}
		}
	}
	return id, params
}

// Evaluate runs the evaluator an intent names. A reference to an unregistered
// evaluator is unknown, which blocks rather than passes.
func Evaluate(in spec.Intent, f Facts) (Verdict, string) {
	if in.Evaluator == "" {
		return Unknown, "intent has no evaluator"
	}
	id, params := IntentParams(in)
	ev, ok := Registry()[id]
	if !ok {
		return Unknown, "evaluator " + id + " is not registered"
	}
	return ev.Eval(f, params)
}

// durOf accepts both spellings the spec allows: Go's "2h30m" and ISO-8601
// "PT2H30M". Anything else is unknown, never a silent zero.
func durOf(v any) (time.Duration, bool) {
	switch x := v.(type) {
	case time.Duration:
		return x, x >= 0
	case string:
		s := strings.TrimSpace(x)
		if d, err := time.ParseDuration(s); err == nil {
			return d, d >= 0
		}
		return parseISO(s)
	}
	return 0, false
}

// parseISO reads P1D / PT2H / PT1H30M. It is deliberately small: the spec only
// uses days, hours, minutes and seconds.
func parseISO(in string) (time.Duration, bool) {
	s := strings.ToUpper(strings.TrimSpace(in))
	if !strings.HasPrefix(s, "P") {
		return 0, false
	}
	s = s[1:]
	days := 0
	if i := strings.Index(s, "T"); i >= 0 {
		days = atoi(s[:i])
		s = s[i+1:]
	} else {
		days = atoi(strings.TrimSuffix(s, "D"))
		s = ""
	}
	var total time.Duration
	for s != "" {
		i := 0
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		if i == 0 || i == len(s) {
			return 0, false
		}
		n, err := strconv.Atoi(s[:i])
		if err != nil {
			return 0, false
		}
		switch s[i] {
		case 'H':
			total += time.Duration(n) * time.Hour
		case 'M':
			total += time.Duration(n) * time.Minute
		case 'S':
			total += time.Duration(n) * time.Second
		default:
			return 0, false
		}
		s = s[i+1:]
	}
	return time.Duration(days)*24*time.Hour + total, true
}

func atoi(s string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(s))
	return n
}

func str(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func num(v any) int {
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	case string:
		i, _ := strconv.Atoi(n)
		return i
	}
	return 0
}
