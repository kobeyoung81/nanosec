package spec

import (
	"fmt"
	"sort"
	"strings"
)

// The seventeen checks. Each returns the problems it found; an empty slice means
// the check passed. They never mutate the document.

// checkShape is S-1: the required eight fields must all be there, and the only
// key allowed on top of them is the optional delivery block. Anything else is
// still refused — a definition has one shape, not a bag of extras.
func checkShape(top, bu []string) []problem {
	wantTop := []string{"business_unit"}
	if !sameSet(top, wantTop) {
		return []problem{{id: "top", detail: "顶层只能有 business_unit，实际: " + strings.Join(sorted(top), ",")}}
	}
	required := []string{"id", "name", "version", "description", "parameters", "roles", "assets", "workflows"}
	optional := []string{"delivery"}
	for _, k := range required {
		if !contains(bu, k) {
			return []problem{{id: "business_unit", detail: "缺少字段 " + k + "，实际: " + strings.Join(sorted(bu), ",")}}
		}
	}
	for _, k := range bu {
		if !contains(required, k) && !contains(optional, k) {
			return []problem{{id: "business_unit", detail: "不认识字段 " + k + "（可选字段只有 delivery）"}}
		}
	}
	return nil
}

func checkContainer(bu BusinessUnit) []problem {
	var out []problem
	seen := map[string]bool{}
	for _, w := range bu.Workflows {
		if w.ID == "" || seen[w.ID] {
			out = append(out, problem{w.ID, "流程 id 为空或重复"})
		}
		seen[w.ID] = true
		if len(w.Tasks) == 0 {
			out = append(out, problem{w.ID, "流程没有任务"})
		}
	}
	roles := map[string]bool{}
	for _, r := range bu.Roles {
		if r.ID == "" || roles[r.ID] {
			out = append(out, problem{r.ID, "角色 id 为空或重复"})
		}
		roles[r.ID] = true
		if r.Kind != "human" && r.Kind != "agent" {
			out = append(out, problem{r.ID, "kind 只能是 human 或 agent"})
		}
	}
	for _, w := range bu.Workflows {
		for _, t := range w.Tasks {
			if t.ReworkLimit != nil && *t.ReworkLimit < 0 {
				out = append(out, problem{t.ID, "rework_limit 不能为负（0 表示首次打回即转人工）"})
			}
		}
	}
	assetIDs := map[string]bool{}
	for _, a := range allAssets(bu) {
		switch a.Scope {
		case "unit", "workflow", "task":
		default:
			out = append(out, problem{a.ID, "scope 只能是 unit/workflow/task"})
		}
		// The binding table and the revision ledger are keyed by asset id, so an
		// id declared under two scopes would be ambiguous everywhere.
		if a.ID == "" {
			out = append(out, problem{a.ID, "资产 id 为空"})
		} else if assetIDs[a.ID] {
			out = append(out, problem{a.ID, "资产 id 必须全单元唯一（跨作用域也不行）"})
		}
		assetIDs[a.ID] = true
	}
	return out
}

// checkInstanceFields rejects the two keys that belong to the binding layer.
// A definition with an address cannot serve two projects, and a definition with
// a representation decides for the project what it should not.
func checkInstanceFields(bu BusinessUnit) []problem {
	var out []problem
	for _, a := range allAssets(bu) {
		if len(a.LegacyLocator) > 0 {
			out = append(out, problem{a.ID, "locator 已迁移到资产绑定，定义里不能再有地址"})
		}
		if len(a.LegacyFormat) > 0 {
			out = append(out, problem{a.ID, "format 已移除，表示由绑定的 media_type 决定"})
		}
	}
	out = append(out, checkDelivery(bu)...)
	return out
}

// checkRoleManuals is B-4: keeps an agent seat from being dispatched with no
// instructions. A human role may be silent: the person knows the job.
func checkRoleManuals(bu BusinessUnit) []problem {
	var out []problem
	for _, r := range bu.Roles {
		if r.Kind == "agent" && strings.TrimSpace(r.Prompt()) == "" {
			out = append(out, problem{r.ID, "智能体角色的手册不得为空"})
		}
	}
	return out
}

func checkResolve(bu BusinessUnit) []problem {
	var out []problem
	roles := map[string]bool{}
	for _, r := range bu.Roles {
		roles[r.ID] = true
	}
	for _, w := range bu.Workflows {
		declared := map[string]bool{}
		for _, a := range append(append([]Asset{}, bu.Assets...), w.Assets...) {
			declared[a.ID] = true
		}
		for _, t := range w.Tasks {
			for _, a := range t.Assets {
				declared[a.ID] = true
			}
		}
		for _, t := range w.Tasks {
			if !strings.HasPrefix(t.Grant, "role:") {
				out = append(out, problem{t.ID, "grant 必须写成 role:<id>"})
			} else if !roles[strings.TrimPrefix(t.Grant, "role:")] {
				out = append(out, problem{t.ID, "grant 指向不存在的角色 " + t.Grant})
			}
			for _, ref := range t.Reads {
				if !declared[ref.Asset] {
					out = append(out, problem{t.ID, "reads 指向未声明资产 " + ref.Asset})
				}
			}
			for _, ref := range t.Writes {
				if !declared[ref.Asset] {
					out = append(out, problem{t.ID, "writes 指向未声明资产 " + ref.Asset})
				}
				if ref.Revision != nil || ref.Required != nil {
					out = append(out, problem{t.ID, "writes 不允许钉版本或标可选: " + ref.Asset})
				}
			}
		}
	}
	return out
}

func checkRefs(bu BusinessUnit) []problem {
	var out []problem
	for _, w := range bu.Workflows {
		tasks := map[string]bool{}
		for _, t := range w.Tasks {
			tasks[t.ID] = true
		}
		ids := map[string]bool{}
		for _, tr := range w.Transitions {
			if tr.ID == "" || ids[tr.ID] {
				out = append(out, problem{tr.ID, "转换 id 为空或重复"})
			}
			ids[tr.ID] = true
			if tr.Activate != End && !tasks[tr.Activate] {
				out = append(out, problem{tr.ID, "activate 指向不存在的任务 " + tr.Activate})
			}
			if tr.On.Type == "" {
				out = append(out, problem{tr.ID, "on.type 为空"})
			}
			if tr.On.Node != "" && !tasks[tr.On.Node] {
				out = append(out, problem{tr.ID, "on.node 指向不存在的任务 " + tr.On.Node})
			}
		}
	}
	return out
}

func checkReach(bu BusinessUnit) []problem {
	var out []problem
	for _, w := range bu.Workflows {
		hasEnd := false
		inbound := map[string]int{}
		next := map[string][]string{}
		var seeds []string
		for _, tr := range w.Transitions {
			if tr.Activate == End {
				hasEnd = true
				continue
			}
			inbound[tr.Activate]++
			if tr.On.Type == "workflow.started" {
				seeds = append(seeds, tr.Activate)
			}
			if tr.On.Node != "" {
				next[tr.On.Node] = append(next[tr.On.Node], tr.Activate)
			}
		}
		if !hasEnd {
			out = append(out, problem{w.ID, "没有通往 $end 的转换"})
		}
		// A flow starts where a workflow.started transition points. Without one
		// the engine falls back to "tasks with no inbound edge", which is how a
		// stray task used to become a second start — so demand the declaration.
		if len(seeds) == 0 {
			out = append(out, problem{w.ID, "没有 workflow.started 起点"})
			for _, t := range w.Tasks {
				if inbound[t.ID] == 0 {
					seeds = append(seeds, t.ID)
				}
			}
		}
		if len(seeds) == 0 {
			out = append(out, problem{w.ID, "没有初始任务（每个任务都有入向）"})
			continue
		}
		seen := map[string]bool{}
		stack := make([]string, 0, len(seeds))
		for _, r := range seeds {
			if !seen[r] {
				seen[r] = true
				stack = append(stack, r)
			}
		}
		for len(stack) > 0 {
			n := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			for _, m := range next[n] {
				if !seen[m] {
					seen[m] = true
					stack = append(stack, m)
				}
			}
		}
		for _, t := range w.Tasks {
			if !seen[t.ID] {
				out = append(out, problem{t.ID, "从初始任务不可达"})
			}
		}
	}
	return out
}

func checkJoin(bu BusinessUnit) []problem {
	var out []problem
	for _, w := range bu.Workflows {
		inbound := map[string]int{}
		revise := map[string]bool{}
		for _, tr := range w.Transitions {
			if tr.Activate == End {
				continue
			}
			inbound[tr.Activate]++
			// A rework edge is any outcome that sends the flow back: revise, or
			// rejected returning to the previous step.
			if tr.On.Outcome == "revise" || tr.On.Outcome == "rejected" {
				revise[tr.Activate] = true
			}
		}
		for _, t := range w.Tasks {
			if t.Join == nil {
				continue
			}
			switch t.Join.Strategy {
			case "all", "any", "n_of":
			default:
				out = append(out, problem{t.ID, "join 策略只能是 all/any/n_of"})
				continue
			}
			if t.Join.Strategy == "n_of" && (t.Join.K < 1 || t.Join.K > inbound[t.ID]) {
				out = append(out, problem{t.ID, fmt.Sprintf("n_of(%d) 超出入向数 %d", t.Join.K, inbound[t.ID])})
			}
			if t.Join.Strategy == "all" && revise[t.ID] {
				out = append(out, problem{t.ID, "有 revise 入向却用 join:all，会首次进入即死锁"})
			}
		}
	}
	return out
}

func checkOutcomes(bu BusinessUnit) []problem {
	var out []problem
	for _, w := range bu.Workflows {
		producible := map[string]map[string]bool{}
		for _, t := range w.Tasks {
			producible[t.ID] = possibleOutcomes(t.Preset)
		}
		for _, tr := range w.Transitions {
			if tr.On.Node == "" || tr.On.Outcome == "" {
				continue
			}
			set, ok := producible[tr.On.Node]
			if !ok {
				continue // W-1 already reports the dangling node
			}
			if !set[tr.On.Outcome] {
				out = append(out, problem{tr.ID, fmt.Sprintf("%s 不会产生 outcome %q", tr.On.Node, tr.On.Outcome)})
			}
		}
	}
	return out
}

// checkFlow looks for a produced asset nobody consumes. A read without a writer
// is not a defect any more: it is a run input (supplied when the run starts) or
// a unit-scope record, and the platform now expresses both on purpose.
func checkFlow(bu BusinessUnit) []problem {
	var out []problem
	scopes := AssetScopes(bu)
	for _, w := range bu.Workflows {
		writers := map[string][]string{}
		readers := map[string]bool{}
		outgoing := map[string]bool{}
		for _, tr := range w.Transitions {
			if tr.Activate != End {
				outgoing[tr.On.Node] = true
			}
		}
		for _, t := range w.Tasks {
			for _, ref := range t.Writes {
				writers[ref.Asset] = append(writers[ref.Asset], t.ID)
			}
			for _, ref := range t.Reads {
				readers[ref.Asset] = true
			}
		}
		for asset, tasks := range writers {
			if scopes[asset] == "unit" {
				// A unit-scope record (the change log, for example) is kept for
				// the project, not consumed by the flow.
				continue
			}
			if readers[asset] {
				continue
			}
			// A final deliverable (written only by terminal tasks) has its
			// consumer outside this flow: the release, the project, a person.
			final := true
			for _, id := range tasks {
				if outgoing[id] {
					final = false
				}
			}
			if final {
				continue
			}
			out = append(out, problem{asset, "被写但本流程没人读"})
		}
	}
	return out
}

func checkGates(bu BusinessUnit) []problem {
	var out []problem
	for _, w := range bu.Workflows {
		for _, t := range w.Tasks {
			if t.Intent.Evaluator != "" && t.Intent.Evaluator == t.Grant {
				out = append(out, problem{t.ID, "评估者就是执行者本人"})
			}
			if t.Preset == "review" && t.Intent.Acceptance == "" && t.Intent.Text == "" {
				out = append(out, problem{t.ID, "评审任务没有可判定的 acceptance"})
			}
		}
	}
	return out
}

func checkCallTargets(bu BusinessUnit) []problem {
	var out []problem
	ids := map[string]bool{}
	for _, w := range bu.Workflows {
		ids[w.ID] = true
	}
	for _, w := range bu.Workflows {
		for _, t := range w.Tasks {
			if t.Call == nil || isDynamic(t.Call.Workflow) {
				continue
			}
			if t.Call.Workflow == w.ID {
				out = append(out, problem{t.ID, "调用自己"})
			} else if !ids[t.Call.Workflow] {
				out = append(out, problem{t.ID, "调用目标不存在 " + t.Call.Workflow})
			}
		}
	}
	return out
}

func checkCallReturns(bu BusinessUnit) []problem {
	var out []problem
	byID := map[string]Workflow{}
	for _, w := range bu.Workflows {
		byID[w.ID] = w
	}
	for _, w := range bu.Workflows {
		for _, t := range w.Tasks {
			if t.Call == nil || isDynamic(t.Call.Workflow) {
				continue
			}
			child, ok := byID[t.Call.Workflow]
			if !ok {
				continue
			}
			if !sameSet(mapKeys(t.Call.Returns), endOutcomes(child)) {
				out = append(out, problem{t.ID, "returns 与子流程 $end 的 outcome 不一致"})
			}
		}
	}
	return out
}

func checkCallOutputs(bu BusinessUnit) []problem {
	var out []problem
	byID := map[string]Workflow{}
	for _, w := range bu.Workflows {
		byID[w.ID] = w
	}
	for _, w := range bu.Workflows {
		for _, t := range w.Tasks {
			if t.Call == nil || isDynamic(t.Call.Workflow) {
				continue
			}
			child, ok := byID[t.Call.Workflow]
			if !ok {
				continue
			}
			declared := map[string]bool{}
			for _, a := range bu.Assets {
				declared[a.ID] = true
			}
			for _, a := range child.Assets {
				declared[a.ID] = true
			}
			for _, ct := range child.Tasks {
				for _, a := range ct.Assets {
					declared[a.ID] = true
				}
			}
			for _, o := range t.Call.Outputs {
				if !declared[o] {
					out = append(out, problem{t.ID, "outputs 里有子流程未声明的资产 " + o})
				}
			}
		}
	}
	return out
}

func checkCallDepth(bu BusinessUnit) []problem {
	var out []problem
	graph := map[string][]string{}
	for _, w := range bu.Workflows {
		for _, t := range w.Tasks {
			if t.Call != nil && !isDynamic(t.Call.Workflow) {
				graph[w.ID] = append(graph[w.ID], t.Call.Workflow)
			}
		}
	}
	var walk func(string, []string) bool
	walk = func(id string, path []string) bool {
		if len(path) > 8 {
			return false
		}
		for _, p := range path {
			if p == id {
				out = append(out, problem{id, "字面量调用成环"})
				return false
			}
		}
		ok := true
		for _, next := range graph[id] {
			if !walk(next, append(path, id)) {
				ok = false
			}
		}
		return ok
	}
	for _, w := range bu.Workflows {
		walk(w.ID, nil)
	}
	return out
}

func checkDynamic(bu BusinessUnit) []problem {
	var out []problem
	for _, w := range bu.Workflows {
		for _, t := range w.Tasks {
			if t.Call != nil && isDynamic(t.Call.Workflow) {
				out = append(out, problem{t.ID, "动态目标 " + t.Call.Workflow + " 只能运行时校验"})
			}
		}
	}
	return out
}

// Helpers.

func allAssets(bu BusinessUnit) []Asset {
	out := append([]Asset{}, bu.Assets...)
	for _, w := range bu.Workflows {
		out = append(out, w.Assets...)
		for _, t := range w.Tasks {
			out = append(out, t.Assets...)
		}
	}
	return out
}

func possibleOutcomes(preset string) map[string]bool {
	switch preset {
	case "review":
		return map[string]bool{"approved": true, "revise": true, "rejected": true}
	case "", "intake", "execute", "collect":
		return map[string]bool{"done": true}
	default:
		return map[string]bool{"done": true, "approved": true, "revise": true, "rejected": true, "expired": true, "cancelled": true}
	}
}

func endOutcomes(w Workflow) []string {
	var out []string
	for _, tr := range w.Transitions {
		if tr.Activate == End && tr.On.Outcome != "" {
			out = append(out, tr.On.Outcome)
		}
	}
	return out
}

func isDynamic(target string) bool {
	return strings.HasPrefix(target, "param:") || strings.HasPrefix(target, "artifact:")
}

func mapKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func sameSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	x := append([]string{}, a...)
	y := append([]string{}, b...)
	sort.Strings(x)
	sort.Strings(y)
	for i := range x {
		if x[i] != y[i] {
			return false
		}
	}
	return true
}

// checkIntentPresence is S-2: a task with no intent has no acceptance, so
// "submitted" silently means "done". The schema always said intent was
// required, but the runtime never read the schema, which made the gap
// invisible to every other check.
func checkIntentPresence(bu BusinessUnit) []problem {
	var out []problem
	for _, w := range bu.Workflows {
		if w.Intent.Text == "" && w.Intent.Desired == "" && w.Intent.Acceptance == "" {
			out = append(out, problem{w.ID, "流程没有 intent：desired 或 acceptance 至少写一个"})
		}
		for _, t := range w.Tasks {
			if t.Intent.Text == "" && t.Intent.Desired == "" && t.Intent.Acceptance == "" {
				out = append(out, problem{t.ID, "任务没有 intent：提交即完成，等于没有验收"})
			}
		}
	}
	return out
}

func sorted(in []string) []string {
	out := append([]string{}, in...)
	sort.Strings(out)
	return out
}

func contains(in []string, want string) bool {
	for _, v := range in {
		if v == want {
			return true
		}
	}
	return false
}
