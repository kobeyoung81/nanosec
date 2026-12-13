package service

import (
	"errors"
	"fmt"
)

// Problem is a backlog refusal with a machine code. The HTTP layer renders it
// with {"code","error","params"}; the MCP layer puts the code in the message,
// so a model and a browser read the same answer.
type Problem struct {
	Code   string
	Text   string
	Params map[string]any
}

func (p *Problem) Error() string { return p.Code + ": " + p.Text }

func problem(code, text string, params map[string]any) error {
	return &Problem{Code: code, Text: text, Params: params}
}

// The settled codes. AC numbers in the design's table map one to one.
const (
	CodeTodoNotFound     = "todo_not_found"
	CodeTodoNotOwner     = "todo_not_owner"
	CodeAgentNotAllowed  = "agent_not_allowed"
	CodeTodoStateChanged = "todo_state_changed"
	CodeTodoIllegal      = "todo_illegal_transition"
	CodeTodoField        = "todo_field_required"
	CodeTodoReason       = "todo_reason_required"
	CodeTodoBatch        = "todo_batch_conflict"
	CodeTodoTransfer     = "todo_transfer_conflict"
	CodeTodoMember       = "todo_member_invalid"
	CodeTodoRevRequired  = "todo_rev_required"
	CodeTodoFieldNotEdit = "todo_field_not_editable"
	CodeTodoPriority     = "todo_priority_invalid"
)

// existing problems keep their own codes; the backlog only adds the todo_*
// namespace and reuses bad_parameter / bindings_missing for a batch start.
func todoNotFound() error {
	return problem(CodeTodoNotFound, "no such todo", nil)
}

func todoNotOwner() error {
	return problem(CodeTodoNotOwner, "only the unit owner may do this", nil)
}

func todoAgentDenied() error {
	return problem(CodeAgentNotAllowed, "this identity may not perform that action", nil)
}

// todoStateChanged names the version the caller should have read and who holds
// the row now. The empty forms (CAS races, state edges) keep the old answer.
func todoStateChanged(rev int64, by, actor string) error {
	params := map[string]any{}
	if rev > 0 {
		params["rev"] = rev
	}
	if by != "" {
		params["by"] = by
	}
	if actor != "" {
		params["actor"] = actor
	}
	return problem(CodeTodoStateChanged, "the todo changed since it was read", params)
}

func todoRevRequired() error {
	return problem(CodeTodoRevRequired, "an edit must carry rev", map[string]any{"required": "rev"})
}

func todoFieldNotEditable(fields []string, reason string) error {
	params := map[string]any{"fields": fields}
	if len(fields) > 0 {
		params["field"] = fields[0]
	}
	if reason != "" {
		params["reason"] = reason
	}
	return problem(CodeTodoFieldNotEdit, "that field is not editable", params)
}

func todoPriorityInvalid(value string) error {
	return problem(CodeTodoPriority, "the priority is not one of P0..P3 or empty",
		map[string]any{"value": value, "allowed": []string{"P0", "P1", "P2", "P3", ""}})
}

func todoIllegal(from, to string) error {
	return problem(CodeTodoIllegal, fmt.Sprintf("cannot move from %s to %s", from, to), map[string]any{"from": from, "to": to})
}

func todoField(field string) error {
	return problem(CodeTodoField, "a required field is empty", map[string]any{"field": field})
}

func todoReason(field string) error {
	return problem(CodeTodoReason, "a reason is required", map[string]any{"field": field})
}

func todoBatchConflict(reason string) error {
	return problem(CodeTodoBatch, "the batch does not allow this", map[string]any{"reason": reason})
}

func todoTransferConflict(side, reason string) error {
	return problem(CodeTodoTransfer, "the todo is being handed over", map[string]any{"side": side, "reason": reason})
}

func todoMemberInvalid(reason string) error {
	return problem(CodeTodoMember, "the member change is invalid", map[string]any{"reason": reason})
}

// asProblem unwraps a *Problem; anything else keeps its own carrier.
func asProblem(err error) (*Problem, bool) {
	var p *Problem
	if errors.As(err, &p) {
		return p, true
	}
	return nil, false
}
