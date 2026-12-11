// Package spec is the definition side of the module: the BusinessUnit document,
// its Go shape, and the seventeen checks the card lists.
//
// The JSON Schema is embedded (schema.json) so a build cannot drift from the
// published appendix without a test noticing. The Go types are deliberately
// permissive where the fixture and the schema disagree — a task's `intent` is
// still a sentence in the shipped example — and every such concession is a
// warning in the report, never a silent pass.
package spec

import (
	"bytes"
	"encoding/json"
	"strings"
)

// BusinessUnit is one container document. The eight fields are the definition's
// own; Delivery is the optional ninth, a project's delivery convention.
type BusinessUnit struct {
	ID          string      `json:"id"`
	Name        string      `json:"name"`
	Version     string      `json:"version"`
	Description string      `json:"description"`
	Parameters  []Parameter `json:"parameters"`
	Roles       []Role      `json:"roles"`
	Assets      []Asset     `json:"assets"`
	Workflows   []Workflow  `json:"workflows"`
	// Delivery is optional: a unit that declares nothing keeps the platform
	// default, which is byte-identical to what the engine wrote before this
	// field existed.
	Delivery *Delivery `json:"delivery,omitempty"`
}

// Parameter is a value the importer fills per organization.
type Parameter struct {
	ID          string `json:"id"`
	Type        string `json:"type"`
	Required    bool   `json:"required"`
	Default     any    `json:"default,omitempty"`
	Description string `json:"description,omitempty"`
	Enum        []any  `json:"enum,omitempty"`
}

// Role says who suits a task; grant says who may do it.
type Role struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Kind        string `json:"kind"` // human | agent
	Description string `json:"description"`
	// Manual is "how this role does the job". It used to be DefaultPrompt: the
	// name promised something the engine never did (it was never read) and did
	// not say what it was for.
	Manual string `json:"manual,omitempty"`
	// DefaultPrompt is the old key, kept readable so definitions written before
	// the rename keep working byte for byte. Prompt is its only reader.
	DefaultPrompt string   `json:"default_prompt,omitempty"`
	Models        []string `json:"models,omitempty"`
	Skills        []string `json:"skills,omitempty"`
	Tools         []string `json:"tools,omitempty"`
	MCP           []string `json:"mcp,omitempty"`
}

// Prompt is the one reader of the manual: the new key first, the old one as a
// fallback. Nothing marshals through it, so a definition's bytes never move.
func (r Role) Prompt() string {
	if strings.TrimSpace(r.Manual) != "" {
		return r.Manual
	}
	return r.DefaultPrompt
}

// Asset is something read or produced. The definition only carries semantics:
// what it is, which scope it belongs to, and an optional kind hint. Addresses
// and representations live in the binding (see binding.go), which is why a
// definition can serve two unrelated projects without changing a byte.
type Asset struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	SchemaHint  string `json:"schema_hint,omitempty"`
	Scope       string `json:"scope"` // unit | workflow | task
	Kind        string `json:"kind,omitempty"`

	// LegacyFormat and LegacyLocator are the two keys a definition used to
	// carry. They are kept only so B-3 can name them in the error; nothing in
	// the platform reads their value, and a new definition must not have them.
	LegacyFormat  json.RawMessage `json:"format,omitempty"`
	LegacyLocator json.RawMessage `json:"locator,omitempty"`
}

// Workflow is one definition inside the container.
type Workflow struct {
	ID          string       `json:"id"`
	Name        string       `json:"name"`
	Description string       `json:"description"`
	Intent      Intent       `json:"intent"`
	Parameters  []Parameter  `json:"parameters,omitempty"`
	Assets      []Asset      `json:"assets,omitempty"`
	Tasks       []Task       `json:"tasks"`
	Transitions []Transition `json:"transitions"`
}

// Intent accepts both shapes found in the wild: the evaluator object the spec
// asks for, and the sentence the shipped example still carries.
type Intent struct {
	Text       string
	Desired    string
	Acceptance string
	Evaluator  string
	Horizon    string
	Params     map[string]any
}

// UnmarshalJSON reads a string as Text, or an object as the evaluator form.
func (in *Intent) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) == 0 || bytes.Equal(b, []byte("null")) {
		return nil
	}
	if b[0] == '"' {
		return json.Unmarshal(b, &in.Text)
	}
	var obj struct {
		Desired    string         `json:"desired"`
		Acceptance string         `json:"acceptance"`
		Evaluator  string         `json:"evaluator"`
		Horizon    string         `json:"horizon"`
		Params     map[string]any `json:"params"`
	}
	if err := json.Unmarshal(b, &obj); err != nil {
		return err
	}
	in.Desired, in.Acceptance, in.Evaluator, in.Horizon = obj.Desired, obj.Acceptance, obj.Evaluator, obj.Horizon
	in.Params = obj.Params
	return nil
}

// MarshalJSON round-trips whichever shape was read.
func (in Intent) MarshalJSON() ([]byte, error) {
	if in.Text != "" && in.Desired == "" && in.Acceptance == "" && in.Evaluator == "" {
		return json.Marshal(in.Text)
	}
	return json.Marshal(map[string]any{
		"desired": in.Desired, "acceptance": in.Acceptance,
		"evaluator": in.Evaluator, "horizon": in.Horizon,
		"params": in.Params,
	})
}

// Task is the only node kind. `preset` pre-fills a form; it never decides
// whether a transition fires.
type Task struct {
	ID          string     `json:"id"`
	Title       string     `json:"title,omitempty"`
	Description string     `json:"description,omitempty"`
	Prompt      string     `json:"prompt,omitempty"`
	Preset      string     `json:"preset,omitempty"`
	Grant       string     `json:"grant"`
	Intent      Intent     `json:"intent"`
	Commitment  *Commit    `json:"commitment,omitempty"`
	Reads       []AssetRef `json:"reads,omitempty"`
	Writes      []AssetRef `json:"writes,omitempty"`
	Assets      []Asset    `json:"assets,omitempty"`
	Join        *Join      `json:"join,omitempty"`
	Call        *Call      `json:"call,omitempty"`
	// ReworkLimit is how many times this task may be sent back by a
	// transition. nil means "not declared": nothing is capped. 0 means the first
	// bounce goes straight to a person.
	ReworkLimit *int `json:"rework_limit,omitempty"`
}

// ReworkCap is exported because the brake lives in the service package.
func (t Task) ReworkCap() (limit int, capped bool) {
	if t.ReworkLimit == nil {
		return 0, false
	}
	return *t.ReworkLimit, true
}

// Commit is a due date plus who to tell when it passes.
type Commit struct {
	Due        string   `json:"due,omitempty"`
	Escalation []string `json:"escalation,omitempty"`
	Measure    string   `json:"measure,omitempty"`
}

// AssetRef is how a task points at an asset: the revision is optional, and only
// reads may pin one.
type AssetRef struct {
	Asset    string `json:"asset"`
	Revision *int   `json:"revision,omitempty"`
	Required *bool  `json:"required,omitempty"`
}

// Join is attached to the target task, not to the transition.
type Join struct {
	Strategy string `json:"strategy"` // all | any | n_of
	K        int    `json:"k,omitempty"`
}

// Transition is the only way a task becomes ready: an event pattern, optional
// facts, and the task it activates (or $end).
type Transition struct {
	ID       string       `json:"id"`
	On       EventPattern `json:"on"`
	When     []string     `json:"when,omitempty"`
	Activate string       `json:"activate"`
	Priority int          `json:"priority,omitempty"`
}

// EventPattern matches an event. The runtime never evaluates expressions here.
type EventPattern struct {
	Type    string `json:"type"`
	Node    string `json:"node,omitempty"`
	Outcome string `json:"outcome,omitempty"`
}

// Call is the dynamic sub-workflow block. It never becomes a node.
type Call struct {
	Workflow  string            `json:"workflow"`
	With      map[string]string `json:"with,omitempty"`
	Returns   map[string]string `json:"returns,omitempty"`
	Outputs   []string          `json:"outputs,omitempty"`
	Pin       string            `json:"pin,omitempty"`
	OnTimeout string            `json:"on_timeout,omitempty"`
	Cascade   *bool             `json:"cascade,omitempty"`
}

// Document is the file as it arrives: one top-level key, closed.
type Document struct {
	BusinessUnit BusinessUnit `json:"business_unit"`
}

// End is the sentinel a transition activates to finish a workflow.
const End = "$end"
