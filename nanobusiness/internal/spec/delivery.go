package spec

import (
	"regexp"
	"strings"
)

// Delivery is a project's delivery convention: how a task branch is named and
// which keys a gate report must carry. It is declared by the definition, so the
// engine stops deciding for every repository.
type Delivery struct {
	BranchPattern string            `json:"branch_pattern,omitempty"`
	GateKeys      map[string]string `json:"gate_keys,omitempty"`
	GateRequired  []string          `json:"gate_required,omitempty"`
}

// DefaultBranchPattern is the platform's own convention, used when a unit
// declares nothing. It must stay byte-identical to the literal the engine wrote
// before this field existed (task/<workflow>-<task>).
const DefaultBranchPattern = "task/{workflow}-{task}"

// DefaultGateKeys is the default semantic -> report key mapping. The identity
// mapping is what makes "no delivery declared" a no-op.
func DefaultGateKeys() map[string]string {
	return map[string]string{
		"exit_code": "exit_code", "commit": "commit", "branch": "branch", "pr": "pr",
	}
}

// DefaultGateRequired is the three keys a report must carry by default. They
// keep their dedicated refusal codes; only declared extras use the new code.
func DefaultGateRequired() []string { return []string{"exit_code", "commit", "branch"} }

// Key answers the report key a semantic name maps to; an undeclared semantic
// keeps its own name, which is what makes the default a no-op.
func (d *Delivery) Key(semantic string) string {
	if d != nil {
		if k := strings.TrimSpace(d.GateKeys[semantic]); k != "" {
			return k
		}
	}
	return semantic
}

// Required is the required-key list, defaulted when nothing is declared.
func (d *Delivery) Required() []string {
	if d != nil && len(d.GateRequired) > 0 {
		return d.GateRequired
	}
	return DefaultGateRequired()
}

// Pattern is the branch pattern, defaulted when nothing is declared.
func (d *Delivery) Pattern() string {
	if d != nil && strings.TrimSpace(d.BranchPattern) != "" {
		return d.BranchPattern
	}
	return DefaultBranchPattern
}

// RenderBranch fills the two placeholders. Unknown placeholders are left alone:
// B-3 refuses them at check time, so a rendering surprise cannot reach a gate.
func RenderBranch(d *Delivery, workflowID, taskKey string) string {
	out := strings.ReplaceAll(d.Pattern(), "{workflow}", workflowID)
	return strings.ReplaceAll(out, "{task}", taskKey)
}

// placeholders lists the names inside braces, in order of first appearance.
func placeholders(pattern string) []string {
	var out []string
	seen := map[string]bool{}
	for {
		i := strings.Index(pattern, "{")
		if i < 0 {
			return out
		}
		j := strings.Index(pattern[i:], "}")
		if j < 0 {
			return out
		}
		name := pattern[i+1 : i+j]
		if !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
		pattern = pattern[i+j+1:]
	}
}

var refRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,199}$`)

// ValidRef keeps a definition- or report-supplied ref from becoming an
// argument: no "..", no leading "-".
func ValidRef(ref string) bool {
	return refRE.MatchString(ref) && !strings.Contains(ref, "..") && !strings.HasPrefix(ref, "-")
}

// checkDelivery is part of B-3 ("a definition writes semantics, not addresses"):
// a branch pattern that cannot name the task would let a report prove some
// branch instead of this task's.
func checkDelivery(bu BusinessUnit) []problem {
	d := bu.Delivery
	if d == nil {
		return nil
	}
	var out []problem
	if p := strings.TrimSpace(d.BranchPattern); p != "" {
		if !strings.Contains(p, "{task}") {
			out = append(out, problem{"delivery", "分支模式必须包含任务标识 {task}"})
		}
		for _, ph := range placeholders(p) {
			if ph != "workflow" && ph != "task" {
				out = append(out, problem{"delivery", "分支模式只支持 {workflow} 与 {task}，出现 {" + ph + "}"})
			}
		}
		if sample := RenderBranch(d, "wf", "t1"); !ValidRef(sample) {
			out = append(out, problem{"delivery", "分支模式渲染后不是合法 ref: " + sample})
		}
	}
	seen := map[string]bool{}
	for _, k := range d.Required() {
		seen[k] = true
	}
	for _, k := range []string{"exit_code", "commit", "branch"} {
		if !seen[k] {
			out = append(out, problem{"delivery", "gate_required 必须包含 " + k + "（自证靠它）"})
		}
	}
	for semantic, key := range d.GateKeys {
		switch semantic {
		case "exit_code", "commit", "branch", "pr":
		default:
			out = append(out, problem{"delivery", "gate_keys 只认 exit_code/commit/branch/pr，出现 " + semantic})
		}
		if strings.TrimSpace(key) == "" {
			out = append(out, problem{"delivery", "gate_keys." + semantic + " 不能为空"})
		}
	}
	return out
}
