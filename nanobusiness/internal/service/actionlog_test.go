package service

import (
	"context"
	"errors"
	"testing"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/todo"
)

// Querying by object+action returns exactly the calls made on it, newest first,
// and the org filter is forced.
func TestActionRecord_QueryByObject(t *testing.T) {
	f := newTodoFixture(t)
	f.withActions()
	v := f.create(t, "u:a", "u:a", "bu1", "record me")
	f.act(t, "u:a", v.ID, todo.ActionTriage, TodoActionInput{})
	if _, err := f.svc.SurfaceTodoAct(context.Background(), "a1", "u:a", v.ID, todo.ActionClose, TodoActionInput{Reason: "done"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.SurfaceTodoAct(context.Background(), "a1", "u:a", v.ID, todo.ActionClose, TodoActionInput{Reason: "done"}); err == nil {
		t.Fatal("second close succeeded")
	}
	recs, total, err := f.svc.SurfaceActionRecords(context.Background(), "a1", "u:a", ActionRecordQuery{
		ObjectType: "todo", ObjectID: v.ID, Action: "close",
	})
	if err != nil {
		t.Fatal(err)
	}
	if total != 2 || len(recs) != 2 {
		t.Fatalf("records = %d, total = %d, want 2", len(recs), total)
	}
	successes, failures := 0, 0
	for _, r := range recs {
		switch r.Result {
		case "success":
			successes++
		case "failure":
			failures++
			if r.Code != CodeTodoStateChanged || r.Reason == "" {
				t.Fatalf("failure record = %+v", r)
			}
		}
	}
	if successes != 1 || failures != 1 {
		t.Fatalf("success=%d failure=%d", successes, failures)
	}
	// Result filter narrows the same set.
	fails, total, err := f.svc.SurfaceActionRecords(context.Background(), "a1", "u:a", ActionRecordQuery{
		ObjectID: v.ID, Result: "failure",
	})
	if err != nil || total != 1 || len(fails) != 1 {
		t.Fatalf("failure filter = %d/%d, err %v", len(fails), total, err)
	}
	// Another org sees nothing.
	other, total, err := f.svc.SurfaceActionRecords(context.Background(), "a1", "u:b", ActionRecordQuery{ObjectID: v.ID})
	if err != nil || total != 0 || len(other) != 0 {
		t.Fatalf("cross-org query = %d/%d, err %v", len(other), total, err)
	}
	// Limit is applied but total still counts the matching rows.
	limited, total, err := f.svc.SurfaceActionRecords(context.Background(), "a1", "u:a", ActionRecordQuery{
		ObjectID: v.ID, Limit: 1,
	})
	if err != nil || len(limited) != 1 || total != 2 {
		t.Fatalf("limit = %d/%d, err %v", len(limited), total, err)
	}
	// The query tool is not an action and writes no record of its own.
	if _, _, err := f.svc.SurfaceActionRecords(context.Background(), "a1", "u:a", ActionRecordQuery{}); err != nil {
		t.Fatal(err)
	}
	all, total, err := f.svc.SurfaceActionRecords(context.Background(), "a1", "u:a", ActionRecordQuery{})
	if err != nil || len(all) != 2 || total != 2 {
		t.Fatalf("query wrote a record: %d/%d", len(all), total)
	}
}

// A failed action writes its record but never touches the object's change_log.
func TestActionRecord_FailureNotInChangeLog(t *testing.T) {
	f := newTodoFixture(t)
	recs := f.withActions()
	v := f.create(t, "u:a", "u:a", "bu1", "declined")
	f.act(t, "u:a", v.ID, todo.ActionTriage, TodoActionInput{})
	f.act(t, "u:a", v.ID, todo.ActionDecline, TodoActionInput{Reason: "no"})
	before, _ := f.repo.Load(context.Background(), v.ID)
	_, err := f.svc.SurfaceTodoAct(context.Background(), "a1", "u:a", v.ID, todo.ActionClose, TodoActionInput{Reason: "done"})
	wantCode(t, err, CodeTodoIllegal)
	after, _ := f.repo.Load(context.Background(), v.ID)
	if len(after.ChangeLog) != len(before.ChangeLog) {
		t.Fatalf("failure appended a change row: %d -> %d", len(before.ChangeLog), len(after.ChangeLog))
	}
	rows := recs.forObject("todo", v.ID)
	if len(rows) != 1 || rows[0].Result != "failure" || rows[0].Code != CodeTodoIllegal || rows[0].Reason == "" {
		t.Fatalf("records = %+v", rows)
	}
}

// If the action record cannot be written, a successful action is reported as a
// storage failure instead of silently losing its audit row.
func TestActionRecord_WriteFailureFailsTheAction(t *testing.T) {
	f := newTodoFixture(t)
	recs := f.withActions()
	recs.failInsert = true
	v := f.create(t, "u:a", "u:a", "bu1", "cannot log")
	f.act(t, "u:a", v.ID, todo.ActionTriage, TodoActionInput{})
	_, err := f.svc.SurfaceTodoAct(context.Background(), "a1", "u:a", v.ID, todo.ActionClose, TodoActionInput{Reason: "done"})
	p, ok := asProblem(err)
	if !ok || p.Code != "storage_unavailable" || p.Text != "the action record could not be written" {
		t.Fatalf("err = %v", err)
	}
	if len(recs.all()) != 0 {
		t.Fatalf("records were stored despite failInsert")
	}
}

// A failing record write on an already-failing action must not replace the
// action's own error.
func TestActionRecord_WriteFailureKeepsTheActionError(t *testing.T) {
	f := newTodoFixture(t)
	recs := f.withActions()
	recs.failInsert = true
	v := f.create(t, "u:a", "u:a", "bu1", "cannot log failure")
	f.act(t, "u:a", v.ID, todo.ActionTriage, TodoActionInput{})
	_, err := f.svc.SurfaceTodoAct(context.Background(), "a1", "u:a", v.ID, todo.ActionClose, TodoActionInput{Reason: " "})
	p, ok := asProblem(err)
	if !ok || p.Code != CodeTodoReason {
		t.Fatalf("err = %v, want %s", err, CodeTodoReason)
	}
}

func TestActionRecord_SentinelCodes(t *testing.T) {
	cases := []struct {
		err  error
		code string
	}{
		{ErrNotFound, "not_found"},
		{ErrForbidden, "forbidden"},
		{ErrConflict, "conflict"},
		{ErrRedispatchExhausted, "redispatch_exhausted"},
		{ErrNoAssignee, "no_assignee"},
		{ErrDispatchFailed, "dispatch_failed"},
		{errors.New("boom"), "error"},
	}
	for _, c := range cases {
		if got := failureCode(c.err); got != c.code {
			t.Fatalf("failureCode(%v) = %q, want %q", c.err, got, c.code)
		}
		if got := failureReason(c.err, c.code); got == "" {
			t.Fatalf("failureReason(%v) is empty", c.err)
		}
	}
}
