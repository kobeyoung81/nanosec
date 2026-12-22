package cron

import (
	"strings"
	"time"

	robcron "github.com/robfig/cron/v3"
)

// Error codes (C-03). They are the frozen names the browser and the tool
// surfaces carry back to the user.
const (
	CodeNameRequired    = "cron_name_required"
	CodeMessageRequired = "cron_message_required"
	CodeAgentRequired   = "cron_agent_required"
	CodeAgentInvalid    = "cron_agent_invalid"
	CodeScheduleInvalid = "cron_schedule_invalid"
	CodeAtPast          = "cron_at_past"
	CodeModeInvalid     = "cron_mode_invalid"
	CodeNotFound        = "cron_not_found"
	CodeForbidden       = "cron_forbidden"
	CodeBadParameter    = "bad_parameter"
)

// FieldError is a validation failure with its contract code. The server turns
// it into the {"code","error","params"} envelope.
type FieldError struct {
	Code    string
	Message string
	Params  map[string]any
}

func (e *FieldError) Error() string { return e.Message }

// ErrNotFound is what a get/update/delete returns for an id outside the
// caller's scope. It is the same answer as "does not exist" on purpose: another
// account's id must not be probeable.
var ErrNotFound = &FieldError{Code: CodeNotFound, Message: "scheduled task not found"}

func fieldError(code, message string) *FieldError {
	return &FieldError{Code: code, Message: message}
}

// cronParser is the 5-field parser every surface shares: minute, hour, day of
// month, month, day of week. A 6-field expression is invalid (C-02).
var cronParser = robcron.NewParser(
	robcron.Minute | robcron.Hour | robcron.Dom | robcron.Month | robcron.Dow,
)

// ParseExpr parses one 5-field cron expression.
func ParseExpr(expr string) (robcron.Schedule, error) {
	schedule, err := cronParser.Parse(strings.TrimSpace(expr))
	if err != nil {
		return nil, err
	}
	return schedule, nil
}

// ValidateSchedule checks the trigger rule and reports its contract code. The
// "at" rule is checked against now, so a past time is refused (cron_at_past).
func ValidateSchedule(s Schedule, now time.Time) error {
	switch s.Kind {
	case KindEvery:
		if s.EveryMS == nil || *s.EveryMS < 1000 {
			return fieldError(CodeScheduleInvalid, "every_ms must be at least 1000")
		}
	case KindCron:
		if strings.TrimSpace(s.Expr) == "" {
			return fieldError(CodeScheduleInvalid, "cron expression is required")
		}
		if _, err := ParseExpr(s.Expr); err != nil {
			return fieldError(CodeScheduleInvalid, "cron expression must have 5 valid fields")
		}
	case KindAt:
		if s.AtMS == nil {
			return fieldError(CodeScheduleInvalid, "at_ms is required for a one-shot task")
		}
		if *s.AtMS <= now.UnixMilli() {
			return fieldError(CodeAtPast, "a one-shot task must be scheduled in the future")
		}
	default:
		return fieldError(CodeScheduleInvalid, "schedule kind must be every, cron or at")
	}
	return nil
}

// NextRun computes the first run at or after from for a validated schedule.
func NextRun(s Schedule, from time.Time) (int64, error) {
	switch s.Kind {
	case KindEvery:
		if s.EveryMS == nil {
			return 0, fieldError(CodeScheduleInvalid, "every_ms is required")
		}
		return from.UnixMilli() + *s.EveryMS, nil
	case KindCron:
		schedule, err := ParseExpr(s.Expr)
		if err != nil {
			return 0, fieldError(CodeScheduleInvalid, "cron expression must have 5 valid fields")
		}
		return schedule.Next(from).UnixMilli(), nil
	case KindAt:
		if s.AtMS == nil {
			return 0, fieldError(CodeScheduleInvalid, "at_ms is required")
		}
		return *s.AtMS, nil
	}
	return 0, fieldError(CodeScheduleInvalid, "schedule kind must be every, cron or at")
}

// ValidateFields checks the fields a caller controls that do not depend on the
// clock. Agent ownership is not checked here: that is an account question the
// server resolves against the portal.
func ValidateFields(t *Task) error {
	if strings.TrimSpace(t.Name) == "" {
		return fieldError(CodeNameRequired, "name is required")
	}
	if strings.TrimSpace(t.Message) == "" {
		return fieldError(CodeMessageRequired, "message is required")
	}
	if strings.TrimSpace(t.AgentID) == "" {
		return fieldError(CodeAgentRequired, "agent_id is required")
	}
	if !ModeNames[t.Mode] {
		return fieldError(CodeModeInvalid, "mode must be follow, build or plan")
	}
	return nil
}

// Validate checks the fields and the trigger rule as a new task (an "at" time
// must be in the future).
func Validate(t *Task, now time.Time) error {
	if err := ValidateFields(t); err != nil {
		return err
	}
	return ValidateSchedule(t.Schedule, now)
}

// ValidateOnUpdate checks an edited task. The clock-dependent "at" rule is only
// re-checked when the update touched the schedule or re-enabled the task: a
// one-shot task that already fired is disabled and must stay editable (its name
// or message can still change).
func ValidateOnUpdate(t *Task, now time.Time, checkSchedule bool) error {
	if err := ValidateFields(t); err != nil {
		return err
	}
	if checkSchedule || t.Enabled {
		return ValidateSchedule(t.Schedule, now)
	}
	return nil
}

// ScheduleNext returns the next_run_at_ms a task should carry once enabled.
func ScheduleNext(t *Task, now time.Time) (*int64, error) {
	if err := ValidateSchedule(t.Schedule, now); err != nil {
		return nil, err
	}
	next, err := NextRun(t.Schedule, now)
	if err != nil {
		return nil, err
	}
	return &next, nil
}
