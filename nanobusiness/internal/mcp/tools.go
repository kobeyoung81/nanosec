// Package mcp is the agent-facing JSON-RPC surface. Two servers share one
// implementation: /mcp carries the execution tools (look, start, work, deliver)
// and /mcp/authoring the definition-editing tools. initialize / tools/list /
// tools/call is the whole protocol, as in nanoartifacts, and only tools/call
// insists on the agent header.
package mcp

import "strings"

// ServerID is the catalogue id of the execution server. The client composes the
// llm-facing name as mcp__<server>__<tool>, so the tool names themselves must not
// repeat the prefix.
const ServerID = "mcp:bu"

// AuthoringServerID is the catalogue id of the editing server. It stays switched
// off in the catalogue until an agent type is granted it.
const AuthoringServerID = "mcp:bu-authoring"

// ActionsServerID is the catalogue id of the human-action surface. It stays
// switched off in the catalogue until an agent type is granted it.
const ActionsServerID = "mcp:bu-actions"

// ProtocolVersion is what initialize answers. It matches nanoartifacts so one
// client version talks to both servers.
const ProtocolVersion = "2025-06-18"

// Tool is one entry of tools/list.
type Tool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

// FullName is the name the model sees: mcp__<server>__<tool>, with the catalogue
// id sanitized the way the client does it (anything outside [A-Za-z0-9_-] becomes
// an underscore, so "mcp:bu" yields mcp__mcp_bu__<tool>).
func FullName(serverID, tool string) string { return sanitize("mcp__" + serverID + "__" + tool) }

func obj(props map[string]any, required ...string) map[string]any {
	if required == nil {
		required = []string{}
	}
	return map[string]any{"type": "object", "properties": props, "required": required}
}

// PatchOpSchema is the one object shape the authoring surface repeats; keeping it
// in one place is what stops the fourteen kinds from drifting apart.
func patchOpSchema() map[string]any {
	return map[string]any{
		"type":     "object",
		"required": []string{"kind"},
		"properties": map[string]any{
			"kind": map[string]any{"type": "string", "enum": []string{
				"task.upsert", "task.delete", "transition.upsert", "transition.delete",
				"asset.upsert", "asset.delete", "role.upsert", "role.delete",
				"parameter.upsert", "parameter.delete", "workflow.upsert", "workflow.delete",
				"role.rename",
			}},
			"workflow":      map[string]any{"type": "string"},
			"scope":         map[string]any{"type": "string", "enum": []string{"unit", "workflow", "task"}},
			"workflow_spec": map[string]any{"type": "object"},
			"task":          map[string]any{"type": "object"},
			"task_id":       map[string]any{"type": "string"},
			"transition":    map[string]any{"type": "object"},
			"transition_id": map[string]any{"type": "string"},
			"asset":         map[string]any{"type": "object"},
			"asset_id":      map[string]any{"type": "string"},
			"role":          map[string]any{"type": "object"},
			"role_id":       map[string]any{"type": "string"},
			"to":            map[string]any{"type": "string"},
			"delivery":      map[string]any{"type": "object"},
			"parameter":     map[string]any{"type": "object"},
			"parameter_id":  map[string]any{"type": "string"},
		},
	}
}

func bindingSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"read":       map[string]any{"type": "object"},
			"write":      map[string]any{"type": "object"},
			"connection": map[string]any{"type": "string"},
		},
	}
}

// Tools is the execution server's twenty-one tools, ordered look → start →
// work → deliver, then the backlog's seven.
func Tools() []Tool {
	str := map[string]any{"type": "string"}
	return []Tool{
		{Name: "business_unit_list", Description: "List the business units I can see",
			InputSchema: obj(map[string]any{"state": str})},
		{Name: "business_unit_get", Description: "Read one business unit row: state, lineage (spec_id/spec_number), org_id, current version",
			InputSchema: obj(map[string]any{"bu_id": str}, "bu_id")},
		{Name: "business_unit_role_bindings", Description: "List every role -> principal binding of one unit, with the role's kind",
			InputSchema: obj(map[string]any{"bu_id": str}, "bu_id")},
		{Name: "business_unit_asset_bindings", Description: "List every asset binding of one unit: the addresses a new instance inherits",
			InputSchema: obj(map[string]any{"bu_id": str}, "bu_id")},
		{Name: "business_unit_unbind_assets", Description: "Remove asset bindings; a binding that is already gone is still success",
			InputSchema: obj(map[string]any{
				"bu_id": str, "assets": map[string]any{"type": "array", "items": str},
			}, "bu_id", "assets")},
		{Name: "workflow_list", Description: "List instances with their current task and blocked reason",
			InputSchema: obj(map[string]any{"bu_id": str, "state": str})},
		{Name: "workflow_start", Description: "Start an instance; pass bindings for the workflow-scope inputs it reads but never writes",
			InputSchema: obj(map[string]any{
				"bu_id": str, "workflow_id": str, "parameters": map[string]any{"type": "object"},
				"bindings":        map[string]any{"type": "object", "additionalProperties": bindingSchema()},
				"idempotency_key": str,
			}, "bu_id", "workflow_id")},
		{Name: "workflow_cancel", Description: "Cancel a running or blocked instance",
			InputSchema: obj(map[string]any{"workflow_instance_id": str}, "workflow_instance_id")},
		{Name: "task_list", Description: "本单元待处理任务，含已派发待接手（assigned）与待人工（awaiting_human）；state 可取 ready/in_progress/pending/assigned/awaiting_human",
			InputSchema: obj(map[string]any{"state": str})},
		{Name: "task_get", Description: "One task in full: reads, writes, acceptance, commitment",
			InputSchema: obj(map[string]any{"task_id": str}, "task_id")},
		{Name: "task_ack", Description: "Acknowledge a task this seat was assigned: it enters progress and the long lease starts. Only the assignee may call it",
			InputSchema: obj(map[string]any{"task_id": str}, "task_id")},
		{Name: "asset_put", Description: "Record an asset revision. Three submission forms, pass exactly one: text (short inline body), text_file (a workspace file the runtime uploads and types from its extension), or locator (an external address: repo and artifact are writable, uri is read-only). Prefer text_file for anything longer than a few paragraphs so the document never travels through the tool arguments.",
			InputSchema: obj(map[string]any{
				"task_id": str, "asset": str,
				"text": map[string]any{
					"type":        "string",
					"description": "Inline body for short text. Mutually exclusive with text_file and locator.",
				},
				"media_type": map[string]any{
					"type":        "string",
					"description": "MIME type of the delivery, e.g. text/markdown, text/plain, application/json. Optional: for text_file it defaults to the type inferred from the file extension; if given and it differs from the uploaded file's type the call is refused.",
				},
				"text_file": map[string]any{
					"type":        "string",
					"description": "Path to a file inside your workspace, e.g. work/architecture.md. Pass a workspace-relative path, not a URI (no scheme prefix such as work: or file:). The runtime uploads the file and infers its media type from the extension. Accepts text/markdown, text/plain, application/json.",
					"x-mcp-file": map[string]any{
						"transferModes":  []string{"upload"},
						"uploadEndpoint": "/mcp/blobs",
						"accept":         []string{"text/markdown", "text/plain", "application/json"},
						"maxSize":        256 << 10,
					},
				},
				"locator": map[string]any{
					"type":        "object",
					"description": "External address object: {type: repo|artifact|uri, ...}. repo and artifact are writable; uri is read-only. Mutually exclusive with text and text_file.",
				},
			}, "task_id", "asset")},
		{Name: "asset_get", Description: "Read one asset of this task: content, URL or repository, plus the revision",
			InputSchema: obj(map[string]any{"task_id": str, "asset": str}, "task_id", "asset")},
		{Name: "task_submit", Description: "Submit the task outcome; the only way a task completes",
			InputSchema: obj(map[string]any{
				"task_id": str, "outcome": str, "assets": map[string]any{"type": "array", "items": str},
				"comment": str, "idempotency_key": str,
			}, "task_id", "outcome")},
		{Name: "todo_list", Description: "List one unit's backlog: view=default|pending|transferred|triage, optional state/q/priority/sort/archived/page/limit; with view=default and no state, archived, done and reviewed items are omitted (state=done or state=reviewed reads them back)",
			InputSchema: obj(map[string]any{
				"bu_id": str, "view": str, "state": str, "q": str, "archived": str,
				"priority": str, "sort": str,
				"page": map[string]any{"type": "integer"}, "limit": map[string]any{"type": "integer"},
			}, "bu_id")},
		{Name: "todo_get", Description: "Read one backlog item: status, fields, history pointer and allowed_actions",
			InputSchema: obj(map[string]any{"todo_id": str}, "todo_id")},
		{Name: "todo_add", Description: "Add an item to a unit's backlog (title and problem are required); it starts in triage",
			InputSchema: obj(map[string]any{
				"bu_id": str, "title": str, "problem": str, "type": str, "source": str, "assignee": str, "details": str,
				"priority": str,
			}, "bu_id", "title", "problem")},
		{Name: "todo_edit", Description: "Edit one backlog item: title, problem, details, type, source, assignee, priority. rev is required; status, unit, batch, creator, number and restricted are refused",
			InputSchema: obj(map[string]any{
				"todo_id": str, "rev": map[string]any{"type": "integer"},
				"title": str, "problem": str, "details": str, "type": str, "source": str, "assignee": str, "priority": str,
			}, "todo_id", "rev")},
		{Name: "todo_suggest", Description: "File a triage suggestion with evidence; it moves the item to triaged but never to a decision",
			InputSchema: obj(map[string]any{
				"todo_id": str, "rationale": str, "suggested_action": str,
				"evidence": map[string]any{"type": "array", "items": map[string]any{
					"type": "object", "properties": map[string]any{"kind": str, "ref": str, "note": str},
				}},
			}, "todo_id", "evidence")},
		{Name: "todo_candidate", Description: "Propose a duplicate: names the target number, leaves the status alone",
			InputSchema: obj(map[string]any{
				"todo_id": str, "target_number": map[string]any{"type": "integer"}, "rationale": str,
			}, "todo_id", "target_number")},
		{Name: "todo_decide", Description: "Refused for agents: scheduling, deferring, declining, merging, transferring and batching are a person's decision",
			InputSchema: obj(map[string]any{
				"todo_id": str, "action": map[string]any{"type": "string", "enum": []string{
					"schedule", "defer", "decline", "merge", "transfer", "batch",
				}},
			}, "todo_id", "action")},
	}
}

// AuthoringTools is the editing server's fourteen tools. It stays off the default
// surface: a definition is a shared, versioned artefact, so editing it is a
// grant, not a default.
func AuthoringTools() []Tool {
	str := map[string]any{"type": "string"}
	return []Tool{
		{Name: "business_unit_import", Description: "Create a unit from a definition document: validate it, store it as a definition version, and make the first draft (the only entry that does not need a library entry first)",
			InputSchema: obj(map[string]any{
				"definition":  map[string]any{"type": "object"},
				"unit_id":     str,
				"name":        str,
				"create_unit": map[string]any{"type": "boolean"},
			}, "definition")},
		{Name: "business_unit_spec_get", Description: "Read the unit's current definition: draft first, with its checksum and check report",
			InputSchema: obj(map[string]any{"bu_id": str}, "bu_id")},
		{Name: "business_unit_draft_put", Description: "Replace the whole draft with this document (validate + store, no version)",
			InputSchema: obj(map[string]any{"bu_id": str, "spec": map[string]any{"type": "object"}, "expected_checksum": str}, "bu_id", "spec")},
		{Name: "business_unit_spec_patch", Description: "Apply field-level ops to the draft, in order; replaces whole elements by id",
			InputSchema: obj(map[string]any{
				"bu_id":             str,
				"ops":               map[string]any{"type": "array", "items": patchOpSchema()},
				"expected_checksum": str,
			}, "bu_id", "ops")},
		{Name: "business_unit_check", Description: "Run the seventeen checks on the draft (or the newest version when there is no draft)",
			InputSchema: obj(map[string]any{"bu_id": str}, "bu_id")},
		{Name: "business_unit_activate", Description: "Freeze the draft into a version and make the unit active; refused while a check blocks",
			InputSchema: obj(map[string]any{"bu_id": str}, "bu_id")},
		{Name: "business_unit_create", Description: "Deploy a definition version as a new unit",
			InputSchema: obj(map[string]any{"spec_id": str, "spec_version": map[string]any{"type": "integer"}, "unit_id": str, "name": str}, "spec_id")},
		{Name: "business_unit_upgrade", Description: "Move a unit to a newer definition version",
			InputSchema: obj(map[string]any{"bu_id": str, "spec_version": map[string]any{"type": "integer"}}, "bu_id", "spec_version")},
		{Name: "business_unit_rename", Description: "Rename the unit's display name (the id is untouched)",
			InputSchema: obj(map[string]any{"bu_id": str, "name": str}, "bu_id", "name")},
		{Name: "business_unit_export", Description: "Read the unit with the version it is pinned to, plus its report",
			InputSchema: obj(map[string]any{"bu_id": str}, "bu_id")},
		{Name: "business_unit_publish_spec", Description: "Write the unit's newest version back into the definition library",
			InputSchema: obj(map[string]any{"bu_id": str}, "bu_id")},
		{Name: "business_unit_bind_roles", Description: "Bind role -> principal (u:<user> or agent:<id>); humans take the unit's org_id",
			InputSchema: obj(map[string]any{
				"bu_id": str,
				"bindings": map[string]any{"type": "array", "items": map[string]any{
					"type": "object", "required": []string{"role", "principal"},
					"properties": map[string]any{"role": str, "principal": str},
				}},
			}, "bu_id", "bindings")},
		{Name: "business_unit_unbind_roles", Description: "Remove role -> principal bindings; use it to replace a seat, since bindings otherwise only upsert",
			InputSchema: obj(map[string]any{
				"bu_id": str,
				"bindings": map[string]any{"type": "array", "items": map[string]any{
					"type": "object", "required": []string{"role", "principal"},
					"properties": map[string]any{"role": str, "principal": str},
				}},
			}, "bu_id", "bindings")},
		{Name: "business_unit_bind_assets", Description: "Bind a unit-scope asset to the address this project reads or writes",
			InputSchema: obj(map[string]any{
				"bu_id": str,
				"bindings": map[string]any{"type": "array", "items": map[string]any{
					"type":       "object",
					"required":   []string{"asset"},
					"properties": map[string]any{"asset": str, "read": map[string]any{"type": "object"}, "write": map[string]any{"type": "object"}, "connection": str},
				}},
			}, "bu_id", "bindings")},
	}
}

// ActionTools is the action surface's nineteen tools: eighteen actions that
// need a person's hand plus the query over their records. It stays off the
// default surface: this is a dedicated grant.
func ActionTools() []Tool {
	str := map[string]any{"type": "string"}
	intSchema := map[string]any{"type": "integer"}
	return []Tool{
		{Name: "todo_close", Description: "Close a triaged or schedulable todo as done; reason (evidence) is required",
			InputSchema: obj(map[string]any{"todo_id": str, "reason": str}, "todo_id", "reason")},
		{Name: "todo_reopen", Description: "Reopen a deferred or declined todo back to triage; reason is required",
			InputSchema: obj(map[string]any{"todo_id": str, "reason": str}, "todo_id", "reason")},
		{Name: "todo_confirm_triage", Description: "Confirm a triage request: triage -> triaged",
			InputSchema: obj(map[string]any{"todo_id": str}, "todo_id")},
		{Name: "todo_schedule", Description: "Schedule a triaged todo: triaged -> schedulable",
			InputSchema: obj(map[string]any{"todo_id": str}, "todo_id")},
		{Name: "todo_defer", Description: "Defer a triaged todo with a reason and a review condition",
			InputSchema: obj(map[string]any{"todo_id": str, "reason": str, "review_condition": str}, "todo_id", "reason", "review_condition")},
		{Name: "todo_decline", Description: "Decline a triaged todo; reason is required",
			InputSchema: obj(map[string]any{"todo_id": str, "reason": str}, "todo_id", "reason")},
		{Name: "todo_merge", Description: "Merge a triaged todo into another todo by its number",
			InputSchema: obj(map[string]any{"todo_id": str, "target_number": intSchema}, "todo_id", "target_number")},
		{Name: "todo_transfer", Description: "Hand a todo over to another unit; target_unit is <org>/<bu> or the unit id",
			InputSchema: obj(map[string]any{"todo_id": str, "target_unit": str, "reason": str}, "todo_id", "target_unit", "reason")},
		{Name: "todo_batch_add", Description: "Put one schedulable todo into an open batch",
			InputSchema: obj(map[string]any{"todo_id": str, "batch_id": str}, "todo_id", "batch_id")},
		{Name: "batch_create", Description: "Open a todo batch in a unit; members join one at a time through todo_batch_add",
			InputSchema: obj(map[string]any{"bu_id": str, "name": str}, "bu_id", "name")},
		{Name: "batch_start", Description: "Start a batch: an open batch is validated and frozen internally first",
			InputSchema: obj(map[string]any{
				"batch_id": str, "workflow_id": str,
				"parameters": map[string]any{"type": "object"},
				"bindings":   map[string]any{"type": "object", "additionalProperties": bindingSchema()},
			}, "batch_id", "workflow_id")},
		{Name: "task_redispatch", Description: "Send an awaiting_human task again (up to the redispatch limit)",
			InputSchema: obj(map[string]any{"task_id": str}, "task_id")},
		{Name: "task_reassign", Description: "Hand a task to another role's seat of the same unit; reason is required",
			InputSchema: obj(map[string]any{"task_id": str, "to_seat": str, "reason": str}, "task_id", "to_seat", "reason")},
		{Name: "task_raise_limit", Description: "Raise a task's rework limit by one; reason is required",
			InputSchema: obj(map[string]any{"task_id": str, "reason": str}, "task_id", "reason")},
		{Name: "task_resume", Description: "Send a continue message to a stalled in-progress task's own session: clears stalled and renews the lease (same 5-send budget as redispatch)",
			InputSchema: obj(map[string]any{"task_id": str}, "task_id")},
		{Name: "task_unstall", Description: "Clear the stalled mark on an in-progress task and renew its lease; it does not wake the session, use task_resume for that",
			InputSchema: obj(map[string]any{"task_id": str, "reason": str}, "task_id", "reason")},
		{Name: "task_stop", Description: "Stop the running session of an in-progress task; the task goes to awaiting_human",
			InputSchema: obj(map[string]any{"task_id": str, "reason": str}, "task_id", "reason")},
		{Name: "instance_upgrade", Description: "Move a running or blocked instance to the newest published version of its workflow",
			InputSchema: obj(map[string]any{"instance_id": str, "reason": str}, "instance_id", "reason")},
		{Name: "action_record_list", Description: "List action records of this organisation, filtered by object, action and result",
			InputSchema: obj(map[string]any{
				"object_type": str, "object_id": str, "action": str, "result": str, "limit": intSchema,
			})},
	}
}

// toolNames is used by the tests and by tools/list.
func toolNames(list []Tool) []string {
	out := make([]string, 0, len(list))
	for _, t := range list {
		out = append(out, t.Name)
	}
	return out
}

func names() []string { return toolNames(Tools()) }

// sanitize mirrors the client's rule so a test can prove the full name stays
// stable: anything outside [A-Za-z0-9_-] becomes an underscore.
func sanitize(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '-':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	return b.String()
}
