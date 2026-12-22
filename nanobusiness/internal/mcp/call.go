package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/service"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/todo"
)

// Identity is what a tool call acts on behalf of: the agent id is the actor, the
// org id is the tenant. The client sends the org id when the agent works for a
// user; without it the agent's own org is used.
func identity(r *http.Request) (agent, org string) {
	agent = r.Header.Get("X-Nanowork-Agent-ID")
	org = r.Header.Get("X-Nanowork-Org-ID")
	return agent, org
}

type toolCall struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

// serviceError renders a service error as "code: detail". JSON-RPC has no status
// code, so the code travels in the message where a model can branch on it.
func serviceError(err error) string {
	var tp *service.Problem
	if errors.As(err, &tp) {
		return tp.Code + ": " + tp.Text
	}
	code := ""
	switch {
	case errors.Is(err, service.ErrStaleDraft):
		code = "stale_draft"
	case errors.Is(err, service.ErrInstanceRunning):
		code = "instance_running"
	case errors.Is(err, service.ErrBindingMissing), errors.Is(err, service.ErrBindingsMissing):
		code = "bindings_missing"
	case errors.Is(err, service.ErrBlocked):
		code = "check_failed"
	case errors.Is(err, service.ErrSchemaInvalid):
		code = "schema_invalid"
	case errors.Is(err, service.ErrNotActive):
		code = "bu_not_active"
	case errors.Is(err, service.ErrUnitExists):
		code = "unit_exists"
	case errors.Is(err, service.ErrNotFound):
		code = "not_found"
	case errors.Is(err, service.ErrNotAcknowledged):
		code = "not_acknowledged"
	case errors.Is(err, service.ErrRedispatchExhausted):
		code = "redispatch_exhausted"
	case errors.Is(err, service.ErrResumeExhausted):
		code = "resume_exhausted"
	case errors.Is(err, service.ErrNoAssignee):
		code = "no_assignee"
	case errors.Is(err, service.ErrDispatchFailed):
		code = "dispatch_failed"
	case errors.Is(err, service.ErrBadBody):
		code = "bad_request"
	case errors.Is(err, service.ErrConflict):
		code = "conflict"
	}
	if code == "" {
		return err.Error()
	}
	return code + ": " + err.Error()
}

func (s *rpcServer) callExecution(ctx context.Context, agent, org string, raw json.RawMessage) map[string]any {
	var call toolCall
	if err := json.Unmarshal(raw, &call); err != nil {
		return toolError("bad arguments")
	}
	if s.svc == nil {
		return toolError(call.Name + ": storage_unavailable")
	}
	switch call.Name {
	case "business_unit_list":
		rows, err := s.svc.ListScope(ctx, org, "live")
		if err != nil {
			return toolError(serviceError(err))
		}
		return toolResult(map[string]any{"business_units": rows})

	case "business_unit_get":
		var args struct {
			BUID string `json:"bu_id"`
		}
		_ = json.Unmarshal(call.Arguments, &args)
		bu, err := s.svc.Get(ctx, org, args.BUID)
		if err != nil {
			return toolError(serviceError(err))
		}
		return toolResult(bu)

	case "workflow_list":
		var args struct {
			BUID  string `json:"bu_id"`
			State string `json:"state"`
		}
		_ = json.Unmarshal(call.Arguments, &args)
		page, err := s.svc.Runs(ctx, service.RunsQuery{OrgID: org, BUID: args.BUID, State: args.State, Limit: 50})
		if err != nil {
			return toolError(serviceError(err))
		}
		return toolResult(map[string]any{"runs": page.Rows})

	case "workflow_start":
		var args struct {
			BUID           string                       `json:"bu_id"`
			WorkflowID     string                       `json:"workflow_id"`
			Parameters     map[string]any               `json:"parameters"`
			Bindings       map[string]spec.AssetBinding `json:"bindings"`
			IdempotencyKey string                       `json:"idempotency_key"`
		}
		_ = json.Unmarshal(call.Arguments, &args)
		res, err := s.svc.Start(ctx, org, args.BUID, args.WorkflowID, "agent:"+agent, args.Parameters, fillBindingAssets(args.Bindings), args.IdempotencyKey)
		if err != nil {
			return toolError(serviceError(err))
		}
		return toolResult(res)

	case "workflow_cancel":
		var args struct {
			InstanceID string `json:"workflow_instance_id"`
		}
		_ = json.Unmarshal(call.Arguments, &args)
		res, err := s.svc.CancelWorkflow(ctx, org, args.InstanceID, "agent:"+agent)
		if err != nil {
			return toolError(serviceError(err))
		}
		return toolResult(res)

	case "task_list":
		var args struct {
			State string `json:"state"`
		}
		_ = json.Unmarshal(call.Arguments, &args)
		rows, err := s.svc.Inbox(ctx, org, "")
		if err != nil {
			return toolError(serviceError(err))
		}
		if args.State != "" {
			filtered := rows[:0]
			for _, row := range rows {
				if row.State == args.State {
					filtered = append(filtered, row)
				}
			}
			rows = filtered
		}
		return toolResult(map[string]any{"tasks": rows})

	case "task_get":
		var args struct {
			TaskID string `json:"task_id"`
		}
		_ = json.Unmarshal(call.Arguments, &args)
		res, err := s.svc.TaskDetail(ctx, org, args.TaskID)
		if err != nil {
			return toolError(serviceError(err))
		}
		return toolResult(res)

	case "task_ack":
		var args struct {
			TaskID string `json:"task_id"`
		}
		_ = json.Unmarshal(call.Arguments, &args)
		res, err := s.svc.Ack(ctx, org, args.TaskID, "agent:"+agent)
		if err != nil {
			return toolError(serviceError(err))
		}
		return toolResult(res)

	case "asset_put":
		var args struct {
			TaskID    string        `json:"task_id"`
			Asset     string        `json:"asset"`
			Text      string        `json:"text"`
			TextFile  string        `json:"text_file"`
			MediaType string        `json:"media_type"`
			Locator   *spec.Locator `json:"locator"`
		}
		_ = json.Unmarshal(call.Arguments, &args)
		forms := 0
		if args.Text != "" {
			forms++
		}
		if args.TextFile != "" {
			forms++
		}
		if args.Locator != nil {
			forms++
		}
		if forms > 1 {
			return toolError("bad arguments: pass only one of text, text_file, locator")
		}
		var (
			res map[string]any
			err error
		)
		if args.TextFile != "" {
			res, err = s.svc.PutAssetBlob(ctx, org, args.TaskID, args.Asset, blobID(args.TextFile), args.MediaType, "agent:"+agent)
		} else {
			res, err = s.svc.PutAsset(ctx, org, args.TaskID, args.Asset, args.Text, args.Locator, args.MediaType, "agent:"+agent)
		}
		if err != nil {
			return toolError(serviceError(err))
		}
		return toolResult(res)

	case "asset_get":
		var args struct {
			TaskID string `json:"task_id"`
			Asset  string `json:"asset"`
		}
		_ = json.Unmarshal(call.Arguments, &args)
		res, err := s.svc.AssetGet(ctx, org, args.TaskID, args.Asset)
		if err != nil {
			return toolError(serviceError(err))
		}
		return toolResult(res)

	case "task_submit":
		var args struct {
			TaskID         string   `json:"task_id"`
			Outcome        string   `json:"outcome"`
			Assets         []string `json:"assets"`
			Comment        string   `json:"comment"`
			IdempotencyKey string   `json:"idempotency_key"`
		}
		_ = json.Unmarshal(call.Arguments, &args)
		res, err := s.svc.SubmitTask(ctx, org, args.TaskID, "agent:"+agent, args.Outcome, args.Assets, args.Comment, args.IdempotencyKey)
		if err != nil {
			return toolError(serviceError(err))
		}
		return toolResult(res)

	case "business_unit_role_bindings":
		var args struct {
			BUID string `json:"bu_id"`
		}
		_ = json.Unmarshal(call.Arguments, &args)
		rows, err := s.svc.Bindings(ctx, org, args.BUID)
		if err != nil {
			return toolError(serviceError(err))
		}
		return toolResult(map[string]any{"bindings": rows})

	case "business_unit_asset_bindings":
		var args struct {
			BUID string `json:"bu_id"`
		}
		_ = json.Unmarshal(call.Arguments, &args)
		rows, err := s.svc.AssetBindings(ctx, org, args.BUID)
		if err != nil {
			return toolError(serviceError(err))
		}
		return toolResult(map[string]any{"bindings": bindingRows(rows)})

	case "business_unit_unbind_assets":
		var args struct {
			BUID   string   `json:"bu_id"`
			Assets []string `json:"assets"`
		}
		_ = json.Unmarshal(call.Arguments, &args)
		removed := int64(0)
		for _, asset := range args.Assets {
			n, err := s.svc.DeleteAssetBinding(ctx, org, args.BUID, asset)
			if err != nil {
				return toolError(serviceError(err))
			}
			removed += n
		}
		rows, err := s.svc.AssetBindings(ctx, org, args.BUID)
		if err != nil {
			return toolError(serviceError(err))
		}
		return toolResult(map[string]any{"removed": removed, "bindings": bindingRows(rows)})

	case "todo_list":
		return s.callTodo(ctx, agent, org, call)
	case "todo_get":
		return s.callTodo(ctx, agent, org, call)
	case "todo_add":
		return s.callTodo(ctx, agent, org, call)
	case "todo_edit":
		return s.callTodo(ctx, agent, org, call)
	case "todo_suggest":
		return s.callTodo(ctx, agent, org, call)
	case "todo_candidate":
		return s.callTodo(ctx, agent, org, call)
	case "todo_decide":
		return s.callTodo(ctx, agent, org, call)

	default:
		return toolError(call.Name + ": unknown tool on this endpoint")
	}
}

// callTodo is the backlog's agent surface. Reading and adding are allowed; every
// decision is refused with agent_not_allowed — the tool exists so the refusal is
// a permission answer, not a missing entry (AC-13).
func (s *rpcServer) callTodo(ctx context.Context, agent, org string, call toolCall) map[string]any {
	if org == "" {
		return toolError("org_required: send X-Nanowork-Org-ID to say which account the backlog belongs to")
	}
	principal := "agent:" + agent
	switch call.Name {
	case "todo_list":
		var args struct {
			BUID     string `json:"bu_id"`
			View     string `json:"view"`
			State    string `json:"state"`
			Q        string `json:"q"`
			Archived string `json:"archived"`
			Priority string `json:"priority"`
			Sort     string `json:"sort"`
			Page     int    `json:"page"`
			Limit    int    `json:"limit"`
		}
		_ = json.Unmarshal(call.Arguments, &args)
		if args.BUID == "" {
			return toolError("bad arguments: bu_id is required")
		}
		var states []string
		if args.State != "" {
			states = []string{args.State}
		}
		var priorities []string
		if args.Priority != "" {
			parsed, err := todo.ParsePriorityFilter(strings.Split(args.Priority, ","))
			if err != nil {
				return toolError("bad_parameter: priority must be P0..P3 or unset")
			}
			priorities = parsed
		}
		sortMode, ok := todo.ParseSort(args.Sort)
		if !ok {
			return toolError("bad_parameter: sort must be empty or priority")
		}
		page, err := s.svc.TodoList(ctx, principal, org, args.BUID, todo.Filter{
			View: todo.View(args.View), Status: states, Keyword: args.Q, Priority: priorities,
			Archived: todo.ArchivedMode(args.Archived), Page: args.Page, Limit: args.Limit,
		}, sortMode)
		if err != nil {
			return toolError(serviceError(err))
		}
		return toolResult(page)

	case "todo_get":
		var args struct {
			TodoID string `json:"todo_id"`
		}
		_ = json.Unmarshal(call.Arguments, &args)
		view, err := s.svc.TodoGet(ctx, principal, args.TodoID)
		if err != nil {
			return toolError(serviceError(err))
		}
		return toolResult(view)

	case "todo_edit":
		// The raw map is passed through on purpose: the service, not this bridge,
		// owns the whitelist, so an agent cannot slip a refusal past a decoder
		// that silently drops unknown keys (FR-6).
		var args map[string]any
		_ = json.Unmarshal(call.Arguments, &args)
		todoID, _ := args["todo_id"].(string)
		if todoID == "" {
			return toolError("bad arguments: todo_id is required")
		}
		delete(args, "todo_id")
		view, err := s.svc.TodoEdit(ctx, principal, todoID, args)
		if err != nil {
			return toolError(serviceError(err))
		}
		return toolResult(view)

	case "todo_add":
		var args struct {
			BUID     string `json:"bu_id"`
			Title    string `json:"title"`
			Problem  string `json:"problem"`
			Type     string `json:"type"`
			Source   string `json:"source"`
			Assignee string `json:"assignee"`
			Details  string `json:"details"`
			Priority string `json:"priority"`
		}
		_ = json.Unmarshal(call.Arguments, &args)
		if args.BUID == "" {
			return toolError("bad arguments: bu_id is required")
		}
		view, err := s.svc.TodoCreate(ctx, principal, org, args.BUID, service.TodoInput{
			Title: args.Title, Problem: args.Problem, Type: args.Type,
			Source: args.Source, Assignee: args.Assignee, Details: args.Details,
			Priority: args.Priority,
		})
		if err != nil {
			return toolError(serviceError(err))
		}
		return toolResult(view)

	case "todo_suggest":
		var args struct {
			TodoID          string          `json:"todo_id"`
			Rationale       string          `json:"rationale"`
			SuggestedAction string          `json:"suggested_action"`
			Evidence        []todo.Evidence `json:"evidence"`
		}
		_ = json.Unmarshal(call.Arguments, &args)
		view, err := s.svc.TodoAct(ctx, principal, args.TodoID, todo.ActionSuggest, service.TodoActionInput{
			Rationale: args.Rationale, SuggestedAction: args.SuggestedAction, Evidence: args.Evidence,
		})
		if err != nil {
			return toolError(serviceError(err))
		}
		return toolResult(view)

	case "todo_candidate":
		var args struct {
			TodoID       string `json:"todo_id"`
			TargetNumber int    `json:"target_number"`
			Rationale    string `json:"rationale"`
		}
		_ = json.Unmarshal(call.Arguments, &args)
		view, err := s.svc.TodoAct(ctx, principal, args.TodoID, todo.ActionCandidate, service.TodoActionInput{
			TargetNumber: args.TargetNumber, Rationale: args.Rationale,
		})
		if err != nil {
			return toolError(serviceError(err))
		}
		return toolResult(view)

	case "todo_decide":
		var args struct {
			TodoID string `json:"todo_id"`
			Action string `json:"action"`
		}
		_ = json.Unmarshal(call.Arguments, &args)
		switch args.Action {
		case "schedule", "defer", "decline", "merge", "transfer", "batch":
		default:
			return toolError("bad_parameter: action must be one of schedule|defer|decline|merge|transfer|batch")
		}
		// The decision is refused before the todo is even loaded: an agent never
		// owns it, whatever state it is in.
		return toolError("agent_not_allowed: this identity may not perform that action")
	}
	return toolError(call.Name + ": unknown tool on this endpoint")
}

// callActions is the human-action surface's RPC dispatch. Every tool requires
// its object id at the bridge; a missing id or an unresolved org writes no
// record because there is no object to hang it on.
func (s *rpcServer) callActions(ctx context.Context, agent, org string, raw json.RawMessage) map[string]any {
	var call toolCall
	if err := json.Unmarshal(raw, &call); err != nil {
		return toolError("bad arguments")
	}
	if s.svc == nil {
		return toolError(call.Name + ": storage_unavailable")
	}
	if org == "" {
		return toolError("org_required: send X-Nanowork-Org-ID to say which account the backlog belongs to")
	}
	switch call.Name {
	case "todo_close":
		var a struct {
			TodoID string `json:"todo_id"`
			Reason string `json:"reason"`
		}
		_ = json.Unmarshal(call.Arguments, &a)
		if a.TodoID == "" {
			return toolError("bad arguments: todo_id is required")
		}
		view, err := s.svc.SurfaceTodoAct(ctx, agent, org, a.TodoID, todo.ActionClose, service.TodoActionInput{Reason: a.Reason})
		if err != nil {
			return toolError(serviceError(err))
		}
		return toolResult(view)

	case "todo_reopen":
		var a struct {
			TodoID string `json:"todo_id"`
			Reason string `json:"reason"`
		}
		_ = json.Unmarshal(call.Arguments, &a)
		if a.TodoID == "" {
			return toolError("bad arguments: todo_id is required")
		}
		view, err := s.svc.SurfaceTodoAct(ctx, agent, org, a.TodoID, todo.ActionReopen, service.TodoActionInput{Reason: a.Reason})
		if err != nil {
			return toolError(serviceError(err))
		}
		return toolResult(view)

	case "todo_confirm_triage":
		var a struct {
			TodoID string `json:"todo_id"`
		}
		_ = json.Unmarshal(call.Arguments, &a)
		if a.TodoID == "" {
			return toolError("bad arguments: todo_id is required")
		}
		view, err := s.svc.SurfaceTodoAct(ctx, agent, org, a.TodoID, todo.ActionTriage, service.TodoActionInput{})
		if err != nil {
			return toolError(serviceError(err))
		}
		return toolResult(view)

	case "todo_schedule":
		var a struct {
			TodoID string `json:"todo_id"`
		}
		_ = json.Unmarshal(call.Arguments, &a)
		if a.TodoID == "" {
			return toolError("bad arguments: todo_id is required")
		}
		view, err := s.svc.SurfaceTodoAct(ctx, agent, org, a.TodoID, todo.ActionSchedule, service.TodoActionInput{})
		if err != nil {
			return toolError(serviceError(err))
		}
		return toolResult(view)

	case "todo_defer":
		var a struct {
			TodoID          string `json:"todo_id"`
			Reason          string `json:"reason"`
			ReviewCondition string `json:"review_condition"`
		}
		_ = json.Unmarshal(call.Arguments, &a)
		if a.TodoID == "" {
			return toolError("bad arguments: todo_id is required")
		}
		view, err := s.svc.SurfaceTodoAct(ctx, agent, org, a.TodoID, todo.ActionDefer, service.TodoActionInput{
			Reason: a.Reason, ReviewCondition: a.ReviewCondition,
		})
		if err != nil {
			return toolError(serviceError(err))
		}
		return toolResult(view)

	case "todo_decline":
		var a struct {
			TodoID string `json:"todo_id"`
			Reason string `json:"reason"`
		}
		_ = json.Unmarshal(call.Arguments, &a)
		if a.TodoID == "" {
			return toolError("bad arguments: todo_id is required")
		}
		view, err := s.svc.SurfaceTodoAct(ctx, agent, org, a.TodoID, todo.ActionDecline, service.TodoActionInput{Reason: a.Reason})
		if err != nil {
			return toolError(serviceError(err))
		}
		return toolResult(view)

	case "todo_merge":
		var a struct {
			TodoID       string `json:"todo_id"`
			TargetNumber int    `json:"target_number"`
		}
		_ = json.Unmarshal(call.Arguments, &a)
		if a.TodoID == "" {
			return toolError("bad arguments: todo_id is required")
		}
		view, err := s.svc.SurfaceTodoAct(ctx, agent, org, a.TodoID, todo.ActionMerge, service.TodoActionInput{TargetNumber: a.TargetNumber})
		if err != nil {
			return toolError(serviceError(err))
		}
		return toolResult(view)

	case "todo_transfer":
		var a struct {
			TodoID     string `json:"todo_id"`
			TargetUnit string `json:"target_unit"`
			Reason     string `json:"reason"`
		}
		_ = json.Unmarshal(call.Arguments, &a)
		if a.TodoID == "" {
			return toolError("bad arguments: todo_id is required")
		}
		view, err := s.svc.SurfaceTodoAct(ctx, agent, org, a.TodoID, todo.ActionTransfer, service.TodoActionInput{
			TargetUnit: a.TargetUnit, Reason: a.Reason,
		})
		if err != nil {
			return toolError(serviceError(err))
		}
		return toolResult(view)

	case "todo_batch_add":
		var a struct {
			TodoID  string `json:"todo_id"`
			BatchID string `json:"batch_id"`
		}
		_ = json.Unmarshal(call.Arguments, &a)
		if a.TodoID == "" {
			return toolError("bad arguments: todo_id is required")
		}
		view, err := s.svc.SurfaceTodoAct(ctx, agent, org, a.TodoID, todo.ActionBatchAdd, service.TodoActionInput{BatchID: a.BatchID})
		if err != nil {
			return toolError(serviceError(err))
		}
		return toolResult(view)

	case "batch_create":
		var a struct {
			BUID string `json:"bu_id"`
			Name string `json:"name"`
		}
		_ = json.Unmarshal(call.Arguments, &a)
		if a.BUID == "" {
			return toolError("bad arguments: bu_id is required")
		}
		batch, err := s.svc.SurfaceBatchCreate(ctx, agent, org, a.BUID, a.Name)
		if err != nil {
			return toolError(serviceError(err))
		}
		return toolResult(batch)

	case "batch_start":
		var a struct {
			BatchID    string                       `json:"batch_id"`
			WorkflowID string                       `json:"workflow_id"`
			Parameters map[string]any               `json:"parameters"`
			Bindings   map[string]spec.AssetBinding `json:"bindings"`
		}
		_ = json.Unmarshal(call.Arguments, &a)
		if a.BatchID == "" {
			return toolError("bad arguments: batch_id is required")
		}
		batch, err := s.svc.SurfaceBatchStart(ctx, agent, org, a.BatchID, a.WorkflowID, a.Parameters, fillBindingAssets(a.Bindings))
		if err != nil {
			return toolError(serviceError(err))
		}
		return toolResult(batch)

	case "task_redispatch":
		var a struct {
			TaskID string `json:"task_id"`
		}
		_ = json.Unmarshal(call.Arguments, &a)
		if a.TaskID == "" {
			return toolError("bad arguments: task_id is required")
		}
		res, err := s.svc.SurfaceTaskRedispatch(ctx, agent, org, a.TaskID)
		if err != nil {
			return toolError(serviceError(err))
		}
		return toolResult(res)

	case "task_reassign":
		var a struct {
			TaskID string `json:"task_id"`
			ToSeat string `json:"to_seat"`
			Reason string `json:"reason"`
		}
		_ = json.Unmarshal(call.Arguments, &a)
		if a.TaskID == "" {
			return toolError("bad arguments: task_id is required")
		}
		res, err := s.svc.SurfaceTaskReassign(ctx, agent, org, a.TaskID, a.ToSeat, a.Reason)
		if err != nil {
			return toolError(serviceError(err))
		}
		return toolResult(res)

	case "task_raise_limit":
		var a struct {
			TaskID string `json:"task_id"`
			Reason string `json:"reason"`
		}
		_ = json.Unmarshal(call.Arguments, &a)
		if a.TaskID == "" {
			return toolError("bad arguments: task_id is required")
		}
		res, err := s.svc.SurfaceTaskRaiseLimit(ctx, agent, org, a.TaskID, a.Reason)
		if err != nil {
			return toolError(serviceError(err))
		}
		return toolResult(res)

	case "task_resume":
		var a struct {
			TaskID string `json:"task_id"`
		}
		_ = json.Unmarshal(call.Arguments, &a)
		if a.TaskID == "" {
			return toolError("bad arguments: task_id is required")
		}
		res, err := s.svc.SurfaceTaskResume(ctx, agent, org, a.TaskID)
		if err != nil {
			return toolError(serviceError(err))
		}
		return toolResult(res)

	case "task_unstall":
		var a struct {
			TaskID string `json:"task_id"`
			Reason string `json:"reason"`
		}
		_ = json.Unmarshal(call.Arguments, &a)
		if a.TaskID == "" {
			return toolError("bad arguments: task_id is required")
		}
		res, err := s.svc.SurfaceTaskUnstall(ctx, agent, org, a.TaskID, a.Reason)
		if err != nil {
			return toolError(serviceError(err))
		}
		return toolResult(res)

	case "task_stop":
		var a struct {
			TaskID string `json:"task_id"`
			Reason string `json:"reason"`
		}
		_ = json.Unmarshal(call.Arguments, &a)
		if a.TaskID == "" {
			return toolError("bad arguments: task_id is required")
		}
		res, err := s.svc.SurfaceTaskStop(ctx, agent, org, a.TaskID, a.Reason)
		if err != nil {
			return toolError(serviceError(err))
		}
		return toolResult(res)

	case "instance_upgrade":
		var a struct {
			InstanceID string `json:"instance_id"`
			Reason     string `json:"reason"`
		}
		_ = json.Unmarshal(call.Arguments, &a)
		if a.InstanceID == "" {
			return toolError("bad arguments: instance_id is required")
		}
		res, err := s.svc.SurfaceInstanceUpgrade(ctx, agent, org, a.InstanceID, a.Reason)
		if err != nil {
			return toolError(serviceError(err))
		}
		return toolResult(res)

	case "action_record_list":
		var a struct {
			ObjectType string `json:"object_type"`
			ObjectID   string `json:"object_id"`
			Action     string `json:"action"`
			Result     string `json:"result"`
			Limit      int    `json:"limit"`
		}
		_ = json.Unmarshal(call.Arguments, &a)
		if a.Result != "" && a.Result != "success" && a.Result != "failure" {
			return toolError("bad_parameter: result must be success or failure")
		}
		records, total, err := s.svc.SurfaceActionRecords(ctx, agent, org, service.ActionRecordQuery{
			ObjectType: a.ObjectType, ObjectID: a.ObjectID, Action: a.Action, Result: a.Result, Limit: a.Limit,
		})
		if err != nil {
			return toolError(serviceError(err))
		}
		return toolResult(map[string]any{"records": records, "total": total})
	}
	return toolError(call.Name + ": unknown tool on this endpoint")
}

// callAuthoring is the editing surface. It never bypasses the checks: activate
// runs the same fifteen-check gate the console does, and a draft write is an
// ordinary SaveBusinessDraft.
func (s *rpcServer) callAuthoring(ctx context.Context, agent, org string, raw json.RawMessage) map[string]any {
	var call toolCall
	if err := json.Unmarshal(raw, &call); err != nil {
		return toolError("bad arguments")
	}
	if s.svc == nil {
		return toolError(call.Name + ": storage_unavailable")
	}
	actor := "agent:" + agent
	switch call.Name {
	case "business_unit_import":
		var args struct {
			Definition json.RawMessage `json:"definition"`
			UnitID     string          `json:"unit_id"`
			Name       string          `json:"name"`
			CreateUnit *bool           `json:"create_unit"`
		}
		_ = json.Unmarshal(call.Arguments, &args)
		if len(args.Definition) == 0 {
			return toolError("bad arguments: definition is required")
		}
		create := true
		if args.CreateUnit != nil {
			create = *args.CreateUnit
		}
		res, err := s.svc.ImportSpec(ctx, org, actor, args.Definition, service.ImportOptions{
			CreateUnit: create, UnitID: args.UnitID, UnitName: args.Name,
		})
		if err != nil {
			return toolError(serviceError(err))
		}
		return toolResult(res)

	case "business_unit_spec_get":
		var args struct {
			BUID string `json:"bu_id"`
		}
		_ = json.Unmarshal(call.Arguments, &args)
		res, err := s.svc.SpecGet(ctx, org, args.BUID)
		if err != nil {
			return toolError(serviceError(err))
		}
		return toolResult(res)

	case "business_unit_draft_put":
		var args struct {
			BUID             string          `json:"bu_id"`
			Spec             json.RawMessage `json:"spec"`
			ExpectedChecksum string          `json:"expected_checksum"`
		}
		_ = json.Unmarshal(call.Arguments, &args)
		d, err := s.svc.SaveBusinessDraft(ctx, org, args.BUID, args.Spec, args.ExpectedChecksum)
		if err != nil {
			return toolError(serviceError(err))
		}
		return toolResult(map[string]any{"checksum": d.Checksum, "report": d.Check})

	case "business_unit_spec_patch":
		var args struct {
			BUID             string         `json:"bu_id"`
			Ops              []spec.PatchOp `json:"ops"`
			ExpectedChecksum string         `json:"expected_checksum"`
		}
		_ = json.Unmarshal(call.Arguments, &args)
		d, err := s.svc.PatchDraft(ctx, org, args.BUID, args.Ops, args.ExpectedChecksum)
		if err != nil {
			return toolError(serviceError(err))
		}
		return toolResult(map[string]any{"checksum": d.Checksum, "report": d.Check})

	case "business_unit_check":
		var args struct {
			BUID string `json:"bu_id"`
		}
		_ = json.Unmarshal(call.Arguments, &args)
		rep, err := s.svc.CheckDraft(ctx, org, args.BUID)
		if err != nil {
			return toolError(serviceError(err))
		}
		return toolResult(map[string]any{"report": rep, "blocked": rep.Blocked()})

	case "business_unit_activate":
		var args struct {
			BUID string `json:"bu_id"`
		}
		_ = json.Unmarshal(call.Arguments, &args)
		bu, err := s.svc.Activate(ctx, org, args.BUID, actor)
		if err != nil {
			return toolError(serviceError(err))
		}
		return toolResult(map[string]any{"business_unit": bu, "version": bu.CurrentVersion})

	case "business_unit_create":
		var args struct {
			SpecID      string `json:"spec_id"`
			SpecVersion int    `json:"spec_version"`
			UnitID      string `json:"unit_id"`
			Name        string `json:"name"`
		}
		_ = json.Unmarshal(call.Arguments, &args)
		bu, err := s.svc.CreateUnitFromSpec(ctx, org, args.SpecID, args.SpecVersion, args.UnitID, args.Name, actor)
		if err != nil {
			return toolError(serviceError(err))
		}
		return toolResult(map[string]any{"business_unit": bu})

	case "business_unit_upgrade":
		var args struct {
			BUID        string `json:"bu_id"`
			SpecVersion int    `json:"spec_version"`
		}
		_ = json.Unmarshal(call.Arguments, &args)
		bu, changed, err := s.svc.UpgradeUnit(ctx, org, args.BUID, args.SpecVersion, actor)
		if err != nil {
			return toolError(serviceError(err))
		}
		return toolResult(map[string]any{"business_unit": bu, "changed": changed})

	case "business_unit_rename":
		var args struct {
			BUID string `json:"bu_id"`
			Name string `json:"name"`
		}
		_ = json.Unmarshal(call.Arguments, &args)
		bu, err := s.svc.Rename(ctx, org, args.BUID, args.Name)
		if err != nil {
			return toolError(serviceError(err))
		}
		return toolResult(map[string]any{"business_unit": bu})

	case "business_unit_export":
		var args struct {
			BUID string `json:"bu_id"`
		}
		_ = json.Unmarshal(call.Arguments, &args)
		res, err := s.svc.Export(ctx, org, args.BUID)
		if err != nil {
			return toolError(serviceError(err))
		}
		return toolResult(res)

	case "business_unit_publish_spec":
		var args struct {
			BUID string `json:"bu_id"`
		}
		_ = json.Unmarshal(call.Arguments, &args)
		res, err := s.svc.PublishUnitAsSpec(ctx, org, args.BUID, actor)
		if err != nil {
			return toolError(serviceError(err))
		}
		return toolResult(map[string]any{
			"spec_id": res.SpecID, "spec_number": res.SpecNumber,
			"checksum": res.Checksum, "duplicated": res.Duplicated,
		})

	case "business_unit_bind_roles":
		var args struct {
			BUID     string            `json:"bu_id"`
			Bindings []service.Binding `json:"bindings"`
		}
		_ = json.Unmarshal(call.Arguments, &args)
		stored, err := s.svc.SetBindings(ctx, org, args.BUID, args.Bindings)
		if err != nil {
			return toolError(serviceError(err))
		}
		rows, err := s.svc.Bindings(ctx, org, args.BUID)
		if err != nil {
			return toolError(serviceError(err))
		}
		return toolResult(map[string]any{"stored": stored, "bindings": rows})

	case "business_unit_unbind_roles":
		var args struct {
			BUID     string            `json:"bu_id"`
			Bindings []service.Binding `json:"bindings"`
		}
		_ = json.Unmarshal(call.Arguments, &args)
		removed, err := s.svc.UnbindRoles(ctx, org, args.BUID, args.Bindings)
		if err != nil {
			return toolError(serviceError(err))
		}
		rows, err := s.svc.Bindings(ctx, org, args.BUID)
		if err != nil {
			return toolError(serviceError(err))
		}
		return toolResult(map[string]any{"removed": removed, "bindings": rows})

	case "business_unit_bind_assets":
		var args struct {
			BUID     string              `json:"bu_id"`
			Bindings []spec.AssetBinding `json:"bindings"`
		}
		_ = json.Unmarshal(call.Arguments, &args)
		stored, err := s.svc.SetAssetBindings(ctx, org, args.BUID, args.Bindings)
		if err != nil {
			return toolError(serviceError(err))
		}
		rows, err := s.svc.AssetBindings(ctx, org, args.BUID)
		if err != nil {
			return toolError(serviceError(err))
		}
		return toolResult(map[string]any{"stored": stored, "bindings": bindingRows(rows)})

	default:
		return toolError(call.Name + ": unknown tool on this endpoint")
	}
}

// bindingRow is the tool-facing shape of one asset binding. Both sides are always
// present, a missing one as null: AC-12 asks for "the missing side is explicitly
// empty", and the stored struct's omitempty would drop the key instead. The
// projection lives here so the stored document and the tool answer can differ
// without changing the definition or the rows already written.
type bindingRow struct {
	Asset      string        `json:"asset"`
	Read       *spec.Locator `json:"read"`
	Write      *spec.Locator `json:"write"`
	Connection string        `json:"connection,omitempty"`
}

func bindingRows(in []spec.AssetBinding) []bindingRow {
	out := make([]bindingRow, 0, len(in))
	for _, b := range in {
		out = append(out, bindingRow{Asset: b.Asset, Read: b.Read, Write: b.Write, Connection: b.Connection})
	}
	return out
}

func toolResult(v any) map[string]any {
	body, _ := json.Marshal(v)
	return map[string]any{
		"isError": false,
		"content": []map[string]any{{"type": "text", "text": string(body)}},
	}
}

func toolError(msg string) map[string]any {
	if strings.TrimSpace(msg) == "" {
		msg = "unknown error"
	}
	return map[string]any{
		"isError": true,
		"content": []map[string]any{{"type": "text", "text": msg}},
	}
}

// fillBindingAssets copies the map key into the binding. The wire shape is
// {"<asset>": {read: …}}, while the service validates a binding by its own Asset
// field; a caller that names the asset twice would be forced to repeat itself, and
// a caller that omits the inner field would get "missing asset id".
func fillBindingAssets(in map[string]spec.AssetBinding) map[string]spec.AssetBinding {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]spec.AssetBinding, len(in))
	for id, b := range in {
		if b.Asset == "" {
			b.Asset = id
		}
		out[id] = b
	}
	return out
}
