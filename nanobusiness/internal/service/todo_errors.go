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

func todoStateChanged() error {
	return problem(CodeTodoStateChanged, "the todo changed since it was read", nil)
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
