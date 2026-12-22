package cron

import (
	"errors"
	"testing"
	"time"
)

func TestScheduleValidationAndNext(t *testing.T) {
	now := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	ms := func(v int64) *int64 { return &v }

	if err := ValidateSchedule(Schedule{Kind: KindEvery, EveryMS: ms(999)}, now); err == nil {
		t.Fatal("every_ms below 1000 accepted")
	}
	if err := ValidateSchedule(Schedule{Kind: KindEvery, EveryMS: ms(1000)}, now); err != nil {
		t.Fatalf("every_ms=1000 rejected: %v", err)
	}
	if err := ValidateSchedule(Schedule{Kind: KindCron, Expr: "0 9 * * *"}, now); err != nil {
		t.Fatalf("5-field expression rejected: %v", err)
	}
	err := ValidateSchedule(Schedule{Kind: KindCron, Expr: "0 0 9 * * *"}, now)
	var fe *FieldError
	if !errors.As(err, &fe) || fe.Code != CodeScheduleInvalid {
		t.Fatalf("6-field error = %v, want %s", err, CodeScheduleInvalid)
	}
	if err := ValidateSchedule(Schedule{Kind: KindAt, AtMS: ms(now.Add(-time.Second).UnixMilli())}, now); err == nil {
		t.Fatal("past one-shot accepted")
	} else if !errors.As(err, &fe) || fe.Code != CodeAtPast {
		t.Fatalf("past one-shot error = %v, want %s", err, CodeAtPast)
	}
	if err := ValidateSchedule(Schedule{Kind: "bogus"}, now); err == nil {
		t.Fatal("unknown schedule kind accepted")
	}
}

func TestNextRunComputesTheThreeKinds(t *testing.T) {
	now := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	ms := int64(5000)
	next, err := NextRun(Schedule{Kind: KindEvery, EveryMS: &ms}, now)
	if err != nil || next != now.UnixMilli()+5000 {
		t.Fatalf("every next = %d, %v", next, err)
	}
	next, err = NextRun(Schedule{Kind: KindCron, Expr: "0 9 * * *"}, now)
	if err != nil {
		t.Fatalf("cron next: %v", err)
	}
	want := time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC).UnixMilli()
	if next != want {
		t.Fatalf("cron next = %v, want %v", time.UnixMilli(next).UTC(), time.UnixMilli(want).UTC())
	}
	at := now.Add(time.Hour).UnixMilli()
	next, err = NextRun(Schedule{Kind: KindAt, AtMS: &at}, now)
	if err != nil || next != at {
		t.Fatalf("at next = %d, %v", next, err)
	}
}

func TestValidateTaskFields(t *testing.T) {
	now := time.Now()
	every := int64(1000)
	base := func() *Task {
		return &Task{Name: "n", Message: "m", AgentID: "a", Mode: "", Schedule: Schedule{Kind: KindEvery, EveryMS: &every}}
	}
	cases := []struct {
		name string
		edt  func(*Task)
		code string
	}{
		{"name missing", func(t *Task) { t.Name = "  " }, CodeNameRequired},
		{"message missing", func(t *Task) { t.Message = "" }, CodeMessageRequired},
		{"agent missing", func(t *Task) { t.AgentID = "" }, CodeAgentRequired},
		{"mode invalid", func(t *Task) { t.Mode = "auto" }, CodeModeInvalid},
	}
	for _, c := range cases {
		task := base()
		c.edt(task)
		err := Validate(task, now)
		var fe *FieldError
		if !errors.As(err, &fe) || fe.Code != c.code {
			t.Errorf("%s: error = %v, want code %s", c.name, err, c.code)
		}
	}
	if err := Validate(base(), now); err != nil {
		t.Fatalf("valid task rejected: %v", err)
	}
}
