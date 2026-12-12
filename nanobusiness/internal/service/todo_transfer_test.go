package service

import (
	"context"
	"strings"
	"testing"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/todo"
)

func TestTodoTransfer_PendingSourceAndTargetViews(t *testing.T) {
	f := newTodoFixture(t)
	v := f.schedulable(t, "u:a", "u:a", "bu1", "hand me over")
	moved := f.act(t, "u:a", v.ID, todo.ActionTransfer, TodoActionInput{Reason: "belongs to two", TargetUnit: "u:b/bu2"})
	if moved.Status != string(todo.StatusTriage) || moved.Transfer == nil || moved.Transfer.State != "pending" {
		t.Fatalf("transfer = %s %+v", moved.Status, moved.Transfer)
	}
	if moved.Transfer.BeforeStatus != string(todo.StatusSchedulable) {
		t.Fatalf("before_status = %s", moved.Transfer.BeforeStatus)
	}
	source, err := f.svc.TodoList(context.Background(), "u:a", "u:a", "bu1", todo.Filter{})
	if err != nil {
		t.Fatal(err)
	}
	if source.Total != 1 || source.Todos[0].Transfer == nil {
		t.Fatalf("the source's default list must keep the row with a marker: %+v", source.Todos)
	}
	if len(source.Todos[0].AllowedActions) != 0 {
		t.Fatalf("the source's pending row is not read-only: %v", source.Todos[0].AllowedActions)
	}
	// The source may not decide it while it is in flight.
	_, err = f.svc.TodoAct(context.Background(), "u:a", v.ID, todo.ActionTriage, TodoActionInput{})
	if p, ok := asProblem(err); !ok || p.Code != CodeTodoTransfer || p.Params["side"] != "source" {
		t.Fatalf("source action during a hand-over = %v", err)
	}
	target, err := f.svc.TodoList(context.Background(), "u:b", "u:b", "bu2", todo.Filter{View: todo.ViewPending})
	if err != nil {
		t.Fatal(err)
	}
	if target.Total != 1 {
		t.Fatalf("the target's pending view has %d rows", target.Total)
	}
	// The target may read the detail and is offered the two moves that end the
	// hand-over, nothing else.
	pending, err := f.svc.TodoGet(context.Background(), "u:b", v.ID)
	if err != nil {
		t.Fatalf("target cannot read the pending todo: %v", err)
	}
	if strings.Join(pending.AllowedActions, ",") != "accept,return" {
		t.Fatalf("target's allowed actions = %v", pending.AllowedActions)
	}
	title := "changed while in flight"
	if _, err := f.svc.TodoEdit(context.Background(), "u:a", v.ID, TodoPatch{Title: &title}); err == nil {
		t.Fatal("an edit went through during a hand-over")
	}
}

func TestTodoTransfer_RejectsBatchedAndDelivering(t *testing.T) {
	f := newTodoFixture(t)
	v := f.schedulable(t, "u:a", "u:a", "bu1", "in a batch")
	b, err := f.svc.TodoBatchCreate(context.Background(), "u:a", "u:a", "bu1", "batch 1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.TodoBatchAct(context.Background(), "u:a", b.ID, BatchAdd, TodoBatchInput{MemberIDs: []string{v.ID}}); err != nil {
		t.Fatal(err)
	}
	_, err = f.svc.TodoAct(context.Background(), "u:a", v.ID, todo.ActionTransfer, TodoActionInput{Reason: "x", TargetUnit: "u:b/bu2"})
	wantCode(t, err, CodeTodoTransfer)

	other := f.create(t, "u:a", "u:a", "bu1", "delivering")
	got, _ := f.repo.Load(context.Background(), other.ID)
	got.Status = string(todo.StatusDelivering)
	f.repo.todos[other.ID] = *got
	_, err = f.svc.TodoAct(context.Background(), "u:a", other.ID, todo.ActionTransfer, TodoActionInput{Reason: "x", TargetUnit: "u:b/bu2"})
	wantCode(t, err, CodeTodoIllegal)
}

func TestTodoAccept_RenumbersAndKeepsTheOrigin(t *testing.T) {
	f := newTodoFixture(t)
	v := f.schedulable(t, "u:a", "u:a", "bu1", "move me")
	f.act(t, "u:a", v.ID, todo.ActionTransfer, TodoActionInput{Reason: "wrong unit", TargetUnit: "u:b/bu2"})
	accepted := f.act(t, "u:b", v.ID, todo.ActionAccept, TodoActionInput{})
	if accepted.OrgID != "u:b" || accepted.BUID != "bu2" {
		t.Fatalf("accept kept the old unit: %s/%s", accepted.OrgID, accepted.BUID)
	}
	if accepted.Number != 1 {
		t.Fatalf("the target's first number = %d", accepted.Number)
	}
	if accepted.Origin == nil || accepted.Origin.OrgID != "u:a" || accepted.Origin.Number != v.Number {
		t.Fatalf("origin = %+v", accepted.Origin)
	}
	if accepted.Transfer.State != "accepted" || accepted.Status != string(todo.StatusTriage) {
		t.Fatalf("accept = %s %+v", accepted.Status, accepted.Transfer)
	}
	// The source keeps a read-only record.
	source, err := f.svc.TodoGet(context.Background(), "u:a", accepted.ID)
	if err != nil {
		t.Fatalf("the source lost the record: %v", err)
	}
	if len(source.AllowedActions) != 0 {
		t.Fatalf("the source's read-only record offers %v", source.AllowedActions)
	}
	mirror, err := f.svc.TodoList(context.Background(), "u:a", "u:a", "bu1", todo.Filter{View: todo.ViewTransferred})
	if err != nil {
		t.Fatal(err)
	}
	if mirror.Total != 1 {
		t.Fatalf("the source's transferred view has %d rows", mirror.Total)
	}
	if len(mirror.Todos[0].AllowedActions) != 0 {
		t.Fatalf("the source's mirrored record offers %v", mirror.Todos[0].AllowedActions)
	}
}

func TestTodoAccept_BatchNeedsSchedulable(t *testing.T) {
	f := newTodoFixture(t)
	v := f.schedulable(t, "u:a", "u:a", "bu1", "move then batch")
	f.act(t, "u:a", v.ID, todo.ActionTransfer, TodoActionInput{Reason: "wrong unit", TargetUnit: "u:b/bu2"})
	f.act(t, "u:b", v.ID, todo.ActionAccept, TodoActionInput{})
	b, err := f.svc.TodoBatchCreate(context.Background(), "u:b", "u:b", "bu2", "too early")
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.svc.TodoBatchAct(context.Background(), "u:b", b.ID, BatchAdd, TodoBatchInput{MemberIDs: []string{v.ID}})
	wantCode(t, err, CodeTodoBatch)
}

func TestTodoReturn_RestoresThePreviousStatus(t *testing.T) {
	f := newTodoFixture(t)
	v := f.schedulable(t, "u:a", "u:a", "bu1", "come back")
	f.act(t, "u:a", v.ID, todo.ActionTransfer, TodoActionInput{Reason: "wrong unit", TargetUnit: "u:b/bu2"})
	_, err := f.svc.TodoAct(context.Background(), "u:b", v.ID, todo.ActionReturn, TodoActionInput{})
	wantCode(t, err, CodeTodoReason)
	back := f.act(t, "u:b", v.ID, todo.ActionReturn, TodoActionInput{Reason: "not ours"})
	if back.Status != string(todo.StatusSchedulable) || back.Transfer.State != "returned" {
		t.Fatalf("return = %s %+v", back.Status, back.Transfer)
	}
	if back.Transfer.ReturnedReason != "not ours" {
		t.Fatalf("returned reason = %q", back.Transfer.ReturnedReason)
	}
	target, err := f.svc.TodoList(context.Background(), "u:b", "u:b", "bu2", todo.Filter{View: todo.ViewPending})
	if err != nil {
		t.Fatal(err)
	}
	if target.Total != 0 {
		t.Fatalf("the target still sees %d returned rows", target.Total)
	}
}

func TestTodoBatchAdd_PendingBothSides(t *testing.T) {
	f := newTodoFixture(t)
	v := f.schedulable(t, "u:a", "u:a", "bu1", "pending")
	f.act(t, "u:a", v.ID, todo.ActionTransfer, TodoActionInput{Reason: "x", TargetUnit: "u:b/bu2"})
	b, err := f.svc.TodoBatchCreate(context.Background(), "u:a", "u:a", "bu1", "source batch")
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.svc.TodoBatchAct(context.Background(), "u:a", b.ID, BatchAdd, TodoBatchInput{MemberIDs: []string{v.ID}})
	p, ok := asProblem(err)
	if !ok || p.Code != CodeTodoTransfer || p.Params["side"] != "source" {
		t.Fatalf("source side conflict = %v", err)
	}
}

func TestTodoHistory_OwnershipChain(t *testing.T) {
	f := newTodoFixture(t)
	v := f.schedulable(t, "u:a", "u:a", "bu1", "chain")
	// The target unit is not empty. Without three rows ahead of the accepted one
	// its current number would equal its origin number, and a reference test
	// could not tell the origin path from the current-number path (AC-48).
	for i := 0; i < 3; i++ {
		f.create(t, "u:b", "u:b", "bu2", "target row")
	}
	f.act(t, "u:a", v.ID, todo.ActionTransfer, TodoActionInput{Reason: "one", TargetUnit: "u:b/bu2"})
	f.act(t, "u:b", v.ID, todo.ActionReturn, TodoActionInput{Reason: "back"})
	f.act(t, "u:a", v.ID, todo.ActionTransfer, TodoActionInput{Reason: "two", TargetUnit: "u:b/bu2"})
	f.act(t, "u:b", v.ID, todo.ActionAccept, TodoActionInput{})
	rows, err := f.svc.TodoHistory(context.Background(), "u:b", v.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	ownership := 0
	for _, row := range rows {
		if row.Kind == "ownership" {
			ownership++
		}
	}
	if ownership != 4 {
		t.Fatalf("ownership rows = %d, want 4", ownership)
	}
	// Both references resolve to the same document, and they are different
	// numbers: the row was renumbered on accept.
	after, err := f.svc.TodoGet(context.Background(), "u:b", v.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.Origin == nil || after.Origin.Number == after.Number {
		t.Fatalf("accept kept the origin number: number=%d origin=%+v", after.Number, after.Origin)
	}
	ref := "u:a/bu1 #" + itoa(v.Number)
	byRef, err := f.svc.TodoHistory(context.Background(), "u:b", v.ID, ref)
	if err != nil {
		t.Fatalf("origin reference %q: %v", ref, err)
	}
	byCurrent, err := f.svc.TodoHistory(context.Background(), "u:b", v.ID, itoa(after.Number))
	if err != nil {
		t.Fatal(err)
	}
	if len(byRef) != len(byCurrent) {
		t.Fatalf("the two references resolved differently: origin %d, current %d", len(byRef), len(byCurrent))
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	out := ""
	for n > 0 {
		out = string(rune('0'+n%10)) + out
		n /= 10
	}
	return out
}

// F4: only triage, triaged and schedulable may be handed over. A settled or
// deferred row keeps its status and its unit (FR-7).
func TestTodoTransfer_RejectsSettledStates(t *testing.T) {
	f := newTodoFixture(t)
	for _, from := range []todo.Status{todo.StatusDone, todo.StatusReviewed, todo.StatusDeferred, todo.StatusDeclined} {
		v := f.create(t, "u:a", "u:a", "bu1", "cannot move "+string(from))
		row, _ := f.repo.Load(context.Background(), v.ID)
		row.Status = string(from)
		f.repo.todos[v.ID] = *row
		_, err := f.svc.TodoAct(context.Background(), "u:a", v.ID, todo.ActionTransfer, TodoActionInput{Reason: "why not", TargetUnit: "u:b/bu2"})
		wantCode(t, err, CodeTodoIllegal)
		after, _ := f.repo.Load(context.Background(), v.ID)
		if after.Status != string(from) || after.OrgID != "u:a" || after.BUID != "bu1" || after.Transfer != nil {
			t.Fatalf("a %s todo moved: status %s unit %s/%s transfer %+v", from, after.Status, after.OrgID, after.BUID, after.Transfer)
		}
	}
}

// F2: while a hand-over is pending the source unit keeps the row readable and
// nothing else. Every entrance names the source side, not a generic 404.
func TestTodoTransfer_PendingIsReadOnlyOnTheSource(t *testing.T) {
	f := newTodoFixture(t)
	v := f.schedulable(t, "u:a", "u:a", "bu1", "frozen while in flight")
	f.act(t, "u:a", v.ID, todo.ActionTransfer, TodoActionInput{Reason: "belongs there", TargetUnit: "u:b/bu2"})
	yes := true
	title := "renamed in flight"
	entrances := []struct {
		name string
		run  func() error
	}{
		{"triage", func() error {
			_, err := f.svc.TodoAct(context.Background(), "u:a", v.ID, todo.ActionTriage, TodoActionInput{})
			return err
		}},
		{"schedule", func() error {
			_, err := f.svc.TodoAct(context.Background(), "u:a", v.ID, todo.ActionSchedule, TodoActionInput{})
			return err
		}},
		{"merge", func() error {
			_, err := f.svc.TodoAct(context.Background(), "u:a", v.ID, todo.ActionMerge, TodoActionInput{TargetNumber: 99})
			return err
		}},
		{"restrict", func() error {
			_, err := f.svc.TodoAct(context.Background(), "u:a", v.ID, todo.ActionRestrict, TodoActionInput{Restricted: &yes})
			return err
		}},
		{"edit", func() error {
			_, err := f.svc.TodoEdit(context.Background(), "u:a", v.ID, TodoPatch{Title: &title})
			return err
		}},
		{"delete", func() error { return f.svc.TodoDelete(context.Background(), "u:a", v.ID) }},
	}
	for _, e := range entrances {
		p, ok := asProblem(e.run())
		if !ok || p.Code != CodeTodoTransfer || p.Params["side"] != "source" {
			t.Fatalf("%s on a pending row = %v, want %s/source", e.name, e.run(), CodeTodoTransfer)
		}
	}
	row, _ := f.repo.Load(context.Background(), v.ID)
	if row.DeletedAt != nil || row.Restricted || row.Status != string(todo.StatusTriage) {
		t.Fatalf("a refused move changed the row: %s deleted=%v restricted=%v", row.Status, row.DeletedAt != nil, row.Restricted)
	}
}

// F19: an unrelated account must get the same 404 from PATCH as from GET on a
// row that is in a hand-over. A state-shaped answer would leak its existence
// (AC-39).
func TestTodoEdit_PendingDoesNotLeakToAStranger(t *testing.T) {
	f := newTodoFixture(t)
	v := f.schedulable(t, "u:a", "u:a", "bu1", "in flight")
	f.act(t, "u:a", v.ID, todo.ActionTransfer, TodoActionInput{Reason: "belongs there", TargetUnit: "u:b/bu2"})
	title := "changed"
	if _, err := f.svc.TodoEdit(context.Background(), "u:mallory", v.ID, TodoPatch{Title: &title}); err == nil {
		t.Fatal("a stranger edited a row in a hand-over")
	} else if p, ok := asProblem(err); !ok || p.Code != CodeTodoNotFound {
		t.Fatalf("stranger PATCH = %v, want todo_not_found like GET", err)
	}
	if _, err := f.svc.TodoGet(context.Background(), "u:mallory", v.ID); err == nil {
		t.Fatal("a stranger read a row in a hand-over")
	} else if p, ok := asProblem(err); !ok || p.Code != CodeTodoNotFound {
		t.Fatalf("stranger GET = %v", err)
	}
	// The two units that may see it get their own side.
	if _, err := f.svc.TodoEdit(context.Background(), "u:a", v.ID, TodoPatch{Title: &title}); err == nil {
		t.Fatal("the source edited a pending row")
	} else if p, ok := asProblem(err); !ok || p.Params["side"] != "source" {
		t.Fatalf("source PATCH = %v", err)
	}
	if _, err := f.svc.TodoEdit(context.Background(), "u:b", v.ID, TodoPatch{Title: &title}); err == nil {
		t.Fatal("the target edited a pending row")
	} else if p, ok := asProblem(err); !ok || p.Params["side"] != "target" {
		t.Fatalf("target PATCH = %v", err)
	}
}

// F20: authorization comes before the hand-over state, so the target's plain
// member gets todo_not_owner for an owner-only move, not a transfer code
// (AC-13).
func TestTodoAct_PendingAuthorizationBeforeState(t *testing.T) {
	f := newTodoFixture(t)
	if err := f.svc.TodoAddMember(context.Background(), "u:b", "u:b", "bu2", "u:kim"); err != nil {
		t.Fatal(err)
	}
	v := f.schedulable(t, "u:a", "u:a", "bu1", "in flight for a member")
	f.act(t, "u:a", v.ID, todo.ActionTransfer, TodoActionInput{Reason: "belongs there", TargetUnit: "u:b/bu2"})
	_, err := f.svc.TodoAct(context.Background(), "u:kim", v.ID, todo.ActionAccept, TodoActionInput{})
	if p, ok := asProblem(err); !ok || p.Code != CodeTodoNotOwner {
		t.Fatalf("target member accept = %v, want todo_not_owner", err)
	}
	// The target's member can see the pending row, so the answer is the
	// authorization one, never a transfer state code (AC-13).
	_, err = f.svc.TodoAct(context.Background(), "u:kim", v.ID, todo.ActionTriage, TodoActionInput{})
	if p, ok := asProblem(err); !ok || p.Code != CodeTodoNotOwner {
		t.Fatalf("target member triage = %v, want todo_not_owner", err)
	}
}

// F22: after an accepted hand-over the source unit keeps a readable record, but
// its RoleMember is a mirror, not a write grant. Editing stays with the target.
func TestTodoEdit_SourceCannotEditAccepted(t *testing.T) {
	f := newTodoFixture(t)
	v := f.schedulable(t, "u:a", "u:a", "bu1", "moved away")
	f.act(t, "u:a", v.ID, todo.ActionTransfer, TodoActionInput{Reason: "belongs there", TargetUnit: "u:b/bu2"})
	accepted := f.act(t, "u:b", v.ID, todo.ActionAccept, TodoActionInput{})
	if err := f.svc.TodoAddMember(context.Background(), "u:b", "u:b", "bu2", "u:kim"); err != nil {
		t.Fatal(err)
	}

	title := "rewritten by the source"
	_, err := f.svc.TodoEdit(context.Background(), "u:a", accepted.ID, TodoPatch{Title: &title})
	if p, ok := asProblem(err); !ok || p.Code != CodeTodoNotOwner {
		t.Fatalf("source edit after accept = %v, want todo_not_owner", err)
	}
	// The source can still read it, and the target's member can still edit it.
	if _, err := f.svc.TodoGet(context.Background(), "u:a", accepted.ID); err != nil {
		t.Fatalf("the source lost the read-only record: %v", err)
	}
	if _, err := f.svc.TodoEdit(context.Background(), "u:kim", accepted.ID, TodoPatch{Title: &title}); err != nil {
		t.Fatalf("the target's member cannot edit it: %v", err)
	}
}
