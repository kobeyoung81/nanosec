package spec

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

// PatchOp is one structural edit of a definition. It is the whole vocabulary
// the authoring surface offers: a caller names the element it means, never an
// array index, so an edit cannot drift onto a neighbour when the document is
// reordered.
//
// Every kind is either an upsert (replace the element with this id, or append
// it) or a delete (by id). An upsert replaces the whole element: sending a
// half-filled task would drop the fields it left out, so a caller that only
// wants to change one field reads the element first.
type PatchOp struct {
	Kind string `json:"kind"`

	// Workflow locates the flow a task, transition or flow-scoped element lives
	// in. For workflow.delete it names the flow to remove; for workflow.upsert
	// the id comes from WorkflowSpec.
	Workflow string `json:"workflow,omitempty"`

	// Scope places an asset (unit | workflow | task) or a parameter
	// (unit | workflow). Empty falls back to the element's own scope.
	Scope string `json:"scope,omitempty"`

	WorkflowSpec json.RawMessage `json:"workflow_spec,omitempty"`
	Task         json.RawMessage `json:"task,omitempty"`
	TaskID       string          `json:"task_id,omitempty"`
	Transition   json.RawMessage `json:"transition,omitempty"`
	TransitionID string          `json:"transition_id,omitempty"`
	Asset        json.RawMessage `json:"asset,omitempty"`
	AssetID      string          `json:"asset_id,omitempty"`
	Role         json.RawMessage `json:"role,omitempty"`
	RoleID       string          `json:"role_id,omitempty"`
	// To is role.rename's new id. A rename is its own op because it also moves
	// what no other op may touch: the bindings.
	To          string          `json:"to,omitempty"`
	Delivery    json.RawMessage `json:"delivery,omitempty"`
	Parameter   json.RawMessage `json:"parameter,omitempty"`
	ParameterID string          `json:"parameter_id,omitempty"`
}

// Apply runs the ops in order against one definition and returns the encoded
// result. The document is edited as generic JSON, not through the typed structs:
// a definition may carry keys this package does not model (schema.json allows
// task.guard), and a round trip through Document would silently drop them.
//
// Any failing op aborts the whole call: the caller gets the original bytes and
// an error naming the op index, never a half-applied document.
func Apply(raw []byte, ops []PatchOp) ([]byte, error) {
	var root map[string]any
	if err := json.Unmarshal(raw, &root); err != nil {
		return nil, fmt.Errorf("definition is not a JSON object: %w", err)
	}
	bu, ok := root["business_unit"].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("missing business_unit object")
	}
	for i, op := range ops {
		if err := applyOne(bu, op); err != nil {
			return nil, fmt.Errorf("op %d (%s): %w", i, op.Kind, err)
		}
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(root); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func applyOne(bu map[string]any, op PatchOp) error {
	switch op.Kind {
	case "workflow.upsert":
		wf, err := element(op.WorkflowSpec, "workflow_spec")
		if err != nil {
			return err
		}
		id := stringField(wf, "id")
		if id == "" {
			return fmt.Errorf("workflow_spec.id is required")
		}
		replaceOrAppend(bu, "workflows", wf)
		return nil

	case "workflow.delete":
		id := strings.TrimSpace(op.Workflow)
		if id == "" {
			return fmt.Errorf("workflow is required")
		}
		if ref := workflowReferrer(bu, id); ref != "" {
			return fmt.Errorf("workflow %q is called by %s", id, ref)
		}
		return removeByID(bu, "workflows", id)

	case "task.upsert":
		wf, err := requireWorkflow(bu, op.Workflow)
		if err != nil {
			return err
		}
		task, err := element(op.Task, "task")
		if err != nil {
			return err
		}
		if stringField(task, "id") == "" {
			return fmt.Errorf("task.id is required")
		}
		replaceOrAppend(wf, "tasks", task)
		return nil

	case "task.delete":
		wf, err := requireWorkflow(bu, op.Workflow)
		if err != nil {
			return err
		}
		id := strings.TrimSpace(op.TaskID)
		if id == "" {
			return fmt.Errorf("task_id is required")
		}
		if ref := taskReferrer(wf, id); ref != "" {
			return fmt.Errorf("task %q is used by transition %s", id, ref)
		}
		return removeByID(wf, "tasks", id)

	case "transition.upsert":
		wf, err := requireWorkflow(bu, op.Workflow)
		if err != nil {
			return err
		}
		tr, err := element(op.Transition, "transition")
		if err != nil {
			return err
		}
		if stringField(tr, "id") == "" {
			return fmt.Errorf("transition.id is required")
		}
		replaceOrAppend(wf, "transitions", tr)
		return nil

	case "transition.delete":
		wf, err := requireWorkflow(bu, op.Workflow)
		if err != nil {
			return err
		}
		id := strings.TrimSpace(op.TransitionID)
		if id == "" {
			return fmt.Errorf("transition_id is required")
		}
		return removeByID(wf, "transitions", id)

	case "asset.upsert":
		asset, err := element(op.Asset, "asset")
		if err != nil {
			return err
		}
		id := stringField(asset, "id")
		if id == "" {
			return fmt.Errorf("asset.id is required")
		}
		owner, err := elementOwner(bu, op, pickScope(op.Scope, stringField(asset, "scope")))
		if err != nil {
			return err
		}
		replaceOrAppend(owner, "assets", asset)
		return nil

	case "asset.delete":
		id := strings.TrimSpace(op.AssetID)
		if id == "" {
			return fmt.Errorf("asset_id is required")
		}
		owner, err := elementOwner(bu, op, pickScope(op.Scope, ""))
		if err != nil {
			return err
		}
		if ref := assetReferrer(bu, id); ref != "" {
			return fmt.Errorf("asset %q is used by %s", id, ref)
		}
		return removeByID(owner, "assets", id)

	case "role.upsert":
		role, err := element(op.Role, "role")
		if err != nil {
			return err
		}
		if stringField(role, "id") == "" {
			return fmt.Errorf("role.id is required")
		}
		replaceOrAppend(bu, "roles", role)
		return nil

	case "role.delete":
		id := strings.TrimSpace(op.RoleID)
		if id == "" {
			return fmt.Errorf("role_id is required")
		}
		if ref := roleReferrer(bu, id); ref != "" {
			return fmt.Errorf("role %q is used by %s", id, ref)
		}
		return removeByID(bu, "roles", id)

	case "role.rename":
		from := strings.TrimSpace(op.RoleID)
		to := strings.TrimSpace(op.To)
		if from == "" || to == "" {
			return fmt.Errorf("role_id and to are required")
		}
		if from == to {
			return nil // idempotent: nothing to do
		}
		if r, _ := findIn(bu, "roles", from); r == nil {
			return fmt.Errorf("role %q not found", from)
		}
		if r, _ := findIn(bu, "roles", to); r != nil {
			return fmt.Errorf("role %q already exists", to)
		}
		role, _ := findIn(bu, "roles", from)
		role["id"] = to
		renameRoleRefs(bu, from, to)
		if ref := roleReferrer(bu, from); ref != "" {
			// Any reference this op cannot rewrite aborts the whole Apply
			// (original bytes are returned): a half-renamed definition fails B-2
			// far from here.
			return fmt.Errorf("role %q is still referenced by %s", from, ref)
		}
		return nil

	case "delivery.set":
		if len(op.Delivery) == 0 || strings.TrimSpace(string(op.Delivery)) == "null" {
			delete(bu, "delivery")
			return nil
		}
		var block map[string]any
		if err := json.Unmarshal(op.Delivery, &block); err != nil {
			return fmt.Errorf("delivery is not an object: %w", err)
		}
		if len(block) == 0 {
			delete(bu, "delivery")
			return nil
		}
		bu["delivery"] = block
		return nil

	case "parameter.upsert":
		param, err := element(op.Parameter, "parameter")
		if err != nil {
			return err
		}
		if stringField(param, "id") == "" {
			return fmt.Errorf("parameter.id is required")
		}
		owner, err := elementOwner(bu, op, pickScope(op.Scope, "unit"))
		if err != nil {
			return err
		}
		replaceOrAppend(owner, "parameters", param)
		return nil

	case "parameter.delete":
		id := strings.TrimSpace(op.ParameterID)
		if id == "" {
			return fmt.Errorf("parameter_id is required")
		}
		owner, err := elementOwner(bu, op, pickScope(op.Scope, "unit"))
		if err != nil {
			return err
		}
		if ref := parameterReferrer(bu, id); ref != "" {
			return fmt.Errorf("parameter %q is used by %s", id, ref)
		}
		return removeByID(owner, "parameters", id)

	default:
		return fmt.Errorf("unknown kind")
	}
}

// pickScope keeps an explicit op scope ahead of the element's own field.
func pickScope(explicit, fallback string) string {
	if s := strings.TrimSpace(explicit); s != "" {
		return s
	}
	return strings.TrimSpace(fallback)
}

// elementOwner resolves the object that holds an asset or parameter list.
func elementOwner(bu map[string]any, op PatchOp, scope string) (map[string]any, error) {
	switch scope {
	case "unit":
		return bu, nil
	case "workflow":
		return requireWorkflow(bu, op.Workflow)
	case "task":
		wf, err := requireWorkflow(bu, op.Workflow)
		if err != nil {
			return nil, err
		}
		id := strings.TrimSpace(op.TaskID)
		if id == "" {
			return nil, fmt.Errorf("task_id is required for a task-scoped element")
		}
		task, _ := findIn(wf, "tasks", id)
		if task == nil {
			return nil, fmt.Errorf("task %q not found in workflow %q", id, op.Workflow)
		}
		return task, nil
	case "":
		return nil, fmt.Errorf("scope is required (unit | workflow | task)")
	default:
		return nil, fmt.Errorf("unknown scope %q", scope)
	}
}

func requireWorkflow(bu map[string]any, id string) (map[string]any, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, fmt.Errorf("workflow is required")
	}
	wf, _ := findIn(bu, "workflows", id)
	if wf == nil {
		return nil, fmt.Errorf("workflow %q not found", id)
	}
	return wf, nil
}

func element(raw json.RawMessage, field string) (map[string]any, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, fmt.Errorf("%s is required", field)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("%s must be an object: %w", field, err)
	}
	return m, nil
}

func stringField(m map[string]any, key string) string {
	s, _ := m[key].(string)
	return strings.TrimSpace(s)
}

// rows returns one array of objects, tolerating an absent key.
func rows(owner map[string]any, key string) []any {
	list, _ := owner[key].([]any)
	return list
}

func findIn(owner map[string]any, key, id string) (map[string]any, int) {
	for i, row := range rows(owner, key) {
		m, ok := row.(map[string]any)
		if ok && stringField(m, "id") == id {
			return m, i
		}
	}
	return nil, -1
}

// replaceOrAppend upserts by id: an existing element is replaced in place so the
// document keeps its order, a new one is appended.
func replaceOrAppend(owner map[string]any, key string, elem map[string]any) {
	id := stringField(elem, "id")
	if _, i := findIn(owner, key, id); i >= 0 {
		owner[key].([]any)[i] = elem
		return
	}
	list, _ := owner[key].([]any)
	owner[key] = append(list, elem)
}

func removeByID(owner map[string]any, key, id string) error {
	_, i := findIn(owner, key, id)
	if i < 0 {
		return fmt.Errorf("%s %q not found", strings.TrimSuffix(key, "s"), id)
	}
	list := owner[key].([]any)
	owner[key] = append(list[:i], list[i+1:]...)
	return nil
}

// renameRoleRefs rewrites every place a role id is written: the grant of each
// task, and the role inside an evaluator expression ("human_signoff:dev:1") or
// its structured params ({"role": "dev"}).
func renameRoleRefs(bu map[string]any, from, to string) {
	for _, wf := range rows(bu, "workflows") {
		w, ok := wf.(map[string]any)
		if !ok {
			continue
		}
		for _, t := range rows(w, "tasks") {
			task, ok := t.(map[string]any)
			if !ok {
				continue
			}
			if stringField(task, "grant") == "role:"+from {
				task["grant"] = "role:" + to
			}
			intent, ok := task["intent"].(map[string]any)
			if !ok {
				continue
			}
			if ev := stringField(intent, "evaluator"); ev != "" {
				intent["evaluator"] = replaceEvaluatorRole(ev, from, to)
			}
			if params, ok := intent["params"].(map[string]any); ok {
				if v, ok := params["role"].(string); ok && v == from {
					params["role"] = to
				}
			}
		}
	}
}

// replaceEvaluatorRole swaps the positional argument that names the role. Only
// positional args are considered: the evaluator id itself is never a role.
func replaceEvaluatorRole(ev, from, to string) string {
	parts := strings.Split(ev, ":")
	for i := 1; i < len(parts); i++ {
		if parts[i] == from {
			parts[i] = to
		}
	}
	return strings.Join(parts, ":")
}

// ---- reference guards ----
//
// A delete must not leave a dangling pointer behind: the checks in report.go
// would turn that into a blocking row at activation time, far from the edit that
// caused it. Each guard answers "who still points at this", or "".

func roleReferrer(bu map[string]any, id string) string {
	for _, wf := range rows(bu, "workflows") {
		w, ok := wf.(map[string]any)
		if !ok {
			continue
		}
		for _, t := range rows(w, "tasks") {
			task, ok := t.(map[string]any)
			if !ok {
				continue
			}
			if grant := stringField(task, "grant"); grant == "role:"+id {
				return stringField(w, "id") + "/" + stringField(task, "id")
			}
			if evaluatorMentions(task, id) {
				return stringField(w, "id") + "/" + stringField(task, "id") + " (intent.evaluator)"
			}
		}
	}
	return ""
}

// evaluatorMentions covers "human_signoff:product_owner:1": the role sits in the
// middle of an evaluator name, not behind a "role:" prefix.
func evaluatorMentions(task map[string]any, role string) bool {
	intent, ok := task["intent"].(map[string]any)
	if !ok {
		return false
	}
	evaluator := stringField(intent, "evaluator")
	if evaluator == "" {
		return false
	}
	if evaluator == "role:"+role {
		return true
	}
	for _, part := range strings.Split(evaluator, ":") {
		if part == role {
			return true
		}
	}
	return false
}

func assetReferrer(bu map[string]any, id string) string {
	for _, wf := range rows(bu, "workflows") {
		w, ok := wf.(map[string]any)
		if !ok {
			continue
		}
		wid := stringField(w, "id")
		for _, t := range rows(w, "tasks") {
			task, ok := t.(map[string]any)
			if !ok {
				continue
			}
			tid := wid + "/" + stringField(task, "id")
			for _, key := range []string{"reads", "writes"} {
				for _, ref := range rows(task, key) {
					if m, ok := ref.(map[string]any); ok && stringField(m, "asset") == id {
						return tid + " " + key
					}
				}
			}
			if call, ok := task["call"].(map[string]any); ok {
				if outs, ok := call["outputs"].([]any); ok {
					for _, out := range outs {
						if s, ok := out.(string); ok && s == id {
							return tid + " call.outputs"
						}
					}
				}
			}
		}
	}
	return ""
}

func taskReferrer(wf map[string]any, id string) string {
	for _, tr := range rows(wf, "transitions") {
		m, ok := tr.(map[string]any)
		if !ok {
			continue
		}
		if stringField(m, "activate") == id {
			return stringField(m, "id")
		}
		if on, ok := m["on"].(map[string]any); ok && stringField(on, "node") == id {
			return stringField(m, "id") + " (on.node)"
		}
	}
	return ""
}

func workflowReferrer(bu map[string]any, id string) string {
	for _, wf := range rows(bu, "workflows") {
		w, ok := wf.(map[string]any)
		if !ok {
			continue
		}
		for _, t := range rows(w, "tasks") {
			task, ok := t.(map[string]any)
			if !ok {
				continue
			}
			if call, ok := task["call"].(map[string]any); ok && stringField(call, "workflow") == id {
				return stringField(w, "id") + "/" + stringField(task, "id") + " call.workflow"
			}
		}
	}
	return ""
}

func parameterReferrer(bu map[string]any, id string) string {
	needle := "param:" + id
	for _, wf := range rows(bu, "workflows") {
		w, ok := wf.(map[string]any)
		if !ok {
			continue
		}
		for _, t := range rows(w, "tasks") {
			task, ok := t.(map[string]any)
			if !ok {
				continue
			}
			call, ok := task["call"].(map[string]any)
			if !ok {
				continue
			}
			if stringField(call, "workflow") == needle {
				return stringField(w, "id") + "/" + stringField(task, "id") + " call.workflow"
			}
			if with, ok := call["with"].(map[string]any); ok {
				for k, v := range with {
					if s, ok := v.(string); ok && s == needle {
						return stringField(w, "id") + "/" + stringField(task, "id") + " call.with." + k
					}
				}
			}
		}
	}
	return ""
}
