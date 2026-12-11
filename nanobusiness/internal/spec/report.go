package spec

import (
	"encoding/json"
	"fmt"
	"time"
)

// Level is how much a failed check matters: a block stops the definition from
// being enabled, a warning is recorded and shown but does not.
type Level string

const (
	Block Level = "block"
	Warn  Level = "warn"
)

// Check is one row of the report. IDs names what failed (task ids, transition
// ids, asset ids); Hint is one line of advice, not prose.
type Check struct {
	ID    string   `json:"id"`
	Level Level    `json:"level"`
	OK    bool     `json:"ok"`
	IDs   []string `json:"ids,omitempty"`
	Hint  string   `json:"hint,omitempty"`
}

// Summary counts the rows by outcome.
type Summary struct {
	Pass  int `json:"pass"`
	Block int `json:"block"`
	Warn  int `json:"warn"`
}

// Report is the whole result of validating one document.
type Report struct {
	TargetType        string  `json:"target_type"`
	TargetID          string  `json:"target_id"`
	Checks            []Check `json:"checks"`
	Summary           Summary `json:"summary"`
	EvaluatorsVersion string  `json:"evaluators_version"`
	// RequiredBindings lists, per workflow, the assets read but never written:
	// the ones a unit must bind before an instance can start. Publishing does
	// not fail on them — a definition is reusable and the address is per unit.
	RequiredBindings map[string][]string `json:"required_bindings,omitempty"`
	Actor            string              `json:"actor,omitempty"`
	At               time.Time           `json:"at"`
}

// Blocked reports whether any check failed at block level. Import may still
// create a draft in that case; enable must not.
func (r *Report) Blocked() bool { return r.Summary.Block > 0 }

// Failed lists the ids of the blocking checks, for logs and CLI output.
func (r *Report) Failed() []string {
	var out []string
	for _, c := range r.Checks {
		if !c.OK && c.Level == Block {
			out = append(out, c.ID)
		}
	}
	return out
}

// EvaluatorsVersion is the registry generation recorded in every report. It is a
// constant until the evaluator registry moves into its own package (step 6).
const EvaluatorsVersion = "2026-11-28"

// Validate parses the document and runs the seventeen checks in card order.
func Validate(raw []byte) (*Report, error) {
	doc, topKeys, buKeys, err := parse(raw)
	if err != nil {
		return nil, err
	}
	rep := &Report{
		TargetType:        "bu_version",
		TargetID:          doc.BusinessUnit.ID,
		EvaluatorsVersion: EvaluatorsVersion,
		At:                time.Now().UTC(),
	}
	add := func(id string, level Level, problems []problem, hint string) {
		c := Check{ID: id, Level: level, OK: len(problems) == 0, Hint: hint}
		for _, p := range problems {
			c.IDs = append(c.IDs, p.id)
		}
		rep.Checks = append(rep.Checks, c)
	}

	add("S-1", Block, checkShape(topKeys, buKeys), "只允许 business_unit 一个顶层键；八个必填字段齐全，可选 delivery")
	add("S-2", Block, checkIntentPresence(doc.BusinessUnit), "每个任务都要有 intent；每条流程要有 desired 或 acceptance")
	add("B-1", Block, checkContainer(doc.BusinessUnit), "流程 id、角色 id 唯一；scope 只能是 unit/workflow/task")
	add("B-2", Block, checkResolve(doc.BusinessUnit), "grant 必须解析到角色；reads/writes 必须指向已声明资产")
	add("B-3", Block, checkInstanceFields(doc.BusinessUnit), "定义只写语义：locator 与 format 属于资产绑定；交付规则只声明键名与分支模式")
	add("B-4", Block, checkRoleManuals(doc.BusinessUnit), "智能体角色要有手册（role.manual），人类角色可空")
	add("W-1", Block, checkRefs(doc.BusinessUnit), "转换只能指向存在的任务或 $end")
	add("W-2", Block, checkReach(doc.BusinessUnit), "每个任务都要从初始任务可达，且流程能走到 $end")
	add("W-3", Block, checkJoin(doc.BusinessUnit), "有 revise 入向的任务必须 join:any")
	add("W-4", Block, checkOutcomes(doc.BusinessUnit), "转换声明的 outcome 必须是该任务能产生的")
	add("W-5", Warn, checkFlow(doc.BusinessUnit), "产出的资产本流程没人读（单元级台账与运行输入不算）")
	add("W-6", Block, checkGates(doc.BusinessUnit), "评审任务要有批准判据；评估者不能是执行者本人")
	add("C-1", Block, checkCallTargets(doc.BusinessUnit), "调用目标必须存在且不跨 BU")
	add("C-2", Block, checkCallReturns(doc.BusinessUnit), "returns 的键必须与子流程 $end 的 outcome 完全相同")
	add("C-3", Block, checkCallOutputs(doc.BusinessUnit), "outputs 必须是子流程声明过的资产")
	add("C-4", Block, checkCallDepth(doc.BusinessUnit), "字面量调用不得成环，深度不超过 8")
	add("C-5", Warn, checkDynamic(doc.BusinessUnit), "param: 目标只能运行时校验")

	for _, w := range doc.BusinessUnit.Workflows {
		needs := BindingNeeds(doc.BusinessUnit, w)
		if len(needs) == 0 {
			continue
		}
		ids := make([]string, 0, len(needs))
		for _, n := range needs {
			ids = append(ids, n.Asset)
		}
		if rep.RequiredBindings == nil {
			rep.RequiredBindings = map[string][]string{}
		}
		rep.RequiredBindings[w.ID] = ids
	}

	for _, c := range rep.Checks {
		switch {
		case c.OK:
			rep.Summary.Pass++
		case c.Level == Block:
			rep.Summary.Block++
		default:
			rep.Summary.Warn++
		}
	}
	return rep, nil
}

// problem is one failure inside a check: the id it names and the detail a human
// needs. The report keeps only ids; the detail goes into the hint for the CLI.
type problem struct {
	id     string
	detail string
}

// parse reads the document and also returns the key sets S-1 needs.
func parse(raw []byte) (Document, []string, []string, error) {
	var doc Document
	if err := json.Unmarshal(raw, &doc); err != nil {
		return doc, nil, nil, fmt.Errorf("decode: %w", err)
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(raw, &top); err != nil {
		return doc, nil, nil, fmt.Errorf("decode top: %w", err)
	}
	topKeys := keysOf(top)
	buKeys := []string(nil)
	if b, ok := top["business_unit"]; ok {
		var m map[string]json.RawMessage
		if err := json.Unmarshal(b, &m); err != nil {
			return doc, nil, nil, fmt.Errorf("decode business_unit: %w", err)
		}
		buKeys = keysOf(m)
	}
	return doc, topKeys, buKeys, nil
}

func keysOf(m map[string]json.RawMessage) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// Decode parses a document without running the checks. Callers that gate on the
// definition call Validate first; the CLI start path does exactly that.
func Decode(raw []byte) (Document, error) {
	doc, _, _, err := parse(raw)
	return doc, err
}
