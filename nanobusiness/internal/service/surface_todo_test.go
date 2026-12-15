package service

import (
	"context"
	"strings"
	"testing"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/todo"
)

func recordStrings(recs []store.ActionRecord) string {
	parts := make([]string, 0, len(recs))
	for _, r := range recs {
		parts = append(parts, r.Result+"/"+r.Action+"/"+r.Code)
	}
	return strings.Join(parts, ",")
}

// AC-1: without a surface mark, an agent asking for close is still refused as
// agent_not_allowed and leaves no record behind.
func TestSurface_TodoRefusedWithoutOperator(t *testing.T) {
	f := newTodoFixture(t)
	recs := f.withActions()
	v := f.create(t, "u:a", "u:a", "bu1", "agent wants to close")
	f.act(t, "u:a", v.ID, todo.ActionTriage, TodoActionInput{})
	before, _ := f.repo.Load(context.Background(), v.ID)

	_, err := f.svc.TodoAct(context.Background(), "agent:a1", v.ID, todo.ActionClose, TodoActionInput{Reason: "done"})
	wantCode(t, err, CodeAgentNotAllowed)
	after, _ := f.repo.Load(context.Background(), v.ID)
	if after.Status != before.Status || after.Rev != before.Rev || len(after.ChangeLog) != len(before.ChangeLog) {
		t.Fatalf("refused close changed the row: %+v", after)
	}
	if len(recs.all()) != 0 {
		t.Fatalf("a refused call wrote records: %s", recordStrings(recs.all()))
	}
}

func TestSurface_OperatorScope(t *testing.T) {
	svc := &Service{}
	ctx := WithOperator(context.Background(), "u:a")
	if !svc.isOperator(ctx, "agent:a1", "u:a") {
		t.Fatal("agent with matching org must be an operator")
	}
	if svc.isOperator(ctx, "u:person", "u:a") {
		t.Fatal("a person is never an operator")
	}
	if svc.isOperator(ctx, "agent:a1", "u:b") {
		t.Fatal("a different org must not be an operator")
	}
	if svc.isOperator(context.Background(), "agent:a1", "u:a") {
		t.Fatal("no mark means no operator")
	}
}

func TestSurface_TodoRestrictedHidden(t *testing.T) {
	f := newTodoFixture(t)
	f.withActions()
	v, err := f.svc.TodoCreate(context.Background(), "u:a", "u:a", "bu1", TodoInput{Title: "secret", Problem: "p", Restricted: true})
	if err != nil {
		t.Fatal(err)
	}
	f.act(t, "u:a", v.ID, todo.ActionTriage, TodoActionInput{})
	_, err = f.svc.SurfaceTodoAct(context.Background(), "a1", "u:a", v.ID, todo.ActionClose, TodoActionInput{Reason: "done"})
	wantCode(t, err, CodeTodoNotFound)
	ctx := WithOperator(context.Background(), "u:a")
	if _, err := f.svc.TodoGet(ctx, "agent:a1", v.ID); err == nil {
		t.Fatal("operator read a restricted todo")
	}
}

func TestSurface_TodoCrossOrgNotFound(t *testing.T) {
	f := newTodoFixture(t)
	f.withActions()
	v := f.create(t, "u:a", "u:a", "bu1", "belongs to a")
	f.act(t, "u:a", v.ID, todo.ActionTriage, TodoActionInput{})
	_, err := f.svc.SurfaceTodoAct(context.Background(), "a1", "u:b", v.ID, todo.ActionClose, TodoActionInput{Reason: "done"})
	wantCode(t, err, CodeTodoNotFound)
	got, _ := f.repo.Load(context.Background(), v.ID)
	if got.Status != string(todo.StatusTriaged) {
		t.Fatalf("cross-org call changed status to %s", got.Status)
	}
}

// AC-2: a surface agent closes a triaged todo; one status row and one success
// record carry the operator, the time and the reason.
func TestSurfaceTodo_Close_Triaged(t *testing.T) {
	f := newTodoFixture(t)
	recs := f.withActions()
	v := f.create(t, "u:a", "u:a", "bu1", "close me")
	f.act(t, "u:a", v.ID, todo.ActionTriage, TodoActionInput{})
	view, err := f.svc.SurfaceTodoAct(context.Background(), "a1", "u:a", v.ID, todo.ActionClose, TodoActionInput{Reason: "  E  "})
	if err != nil {
		t.Fatalf("close: %v", err)
	}
	if view.Status != string(todo.StatusDone) {
		t.Fatalf("status = %s, want done", view.Status)
	}
	rows := recs.forObject("todo", v.ID)
	if len(rows) != 1 {
		t.Fatalf("records = %d, want 1: %s", len(rows), recordStrings(rows))
	}
	r := rows[0]
	if r.Action != "close" || r.Result != "success" || r.Reason != "E" || r.Actor != "agent:a1" || r.OrgID != "u:a" || r.BUID != "bu1" || r.At.IsZero() {
		t.Fatalf("record = %+v", r)
	}
	got, _ := f.repo.Load(context.Background(), v.ID)
	last := got.ChangeLog[len(got.ChangeLog)-1]
	if last.Kind != "status" || last.Action != "close" || last.Actor != "agent:a1" || last.From != "triaged" || last.To != "done" || last.Reason != "E" {
		t.Fatalf("change row = %+v", last)
	}
}

// AC-3: a blank reason is refused twice with the same answer and leaves the
// object alone; both attempts still write a failure record.
func TestSurfaceTodo_Close_BlankReason(t *testing.T) {
	f := newTodoFixture(t)
	recs := f.withActions()
	v := f.create(t, "u:a", "u:a", "bu1", "no evidence")
	f.act(t, "u:a", v.ID, todo.ActionTriage, TodoActionInput{})
	before, _ := f.repo.Load(context.Background(), v.ID)

	var texts []string
	for _, reason := range []string{"", "   "} {
		_, err := f.svc.SurfaceTodoAct(context.Background(), "a1", "u:a", v.ID, todo.ActionClose, TodoActionInput{Reason: reason})
		p, ok := asProblem(err)
		if !ok || p.Code != CodeTodoReason {
			t.Fatalf("close with %q = %v", reason, err)
		}
		texts = append(texts, p.Text)
	}
	if texts[0] != texts[1] {
		t.Fatalf("refusal text drifted: %q vs %q", texts[0], texts[1])
	}
	after, _ := f.repo.Load(context.Background(), v.ID)
	if after.Status != before.Status || after.Rev != before.Rev || len(after.ChangeLog) != len(before.ChangeLog) {
		t.Fatalf("refused close changed the row: %+v", after)
	}
	rows := recs.forObject("todo", v.ID)
	if len(rows) != 2 {
		t.Fatalf("records = %d, want 2: %s", len(rows), recordStrings(rows))
	}
	for _, r := range rows {
		if r.Result != "failure" || r.Code != CodeTodoReason || r.Reason == "" || r.Reason != rows[0].Reason {
			t.Fatalf("failure record = %+v", r)
		}
	}
}

// AC-4: close has no edge out of the other eight statuses.
func TestSurfaceTodo_Close_OnlyTriagedAndSchedulable(t *testing.T) {
	f := newTodoFixture(t)
	recs := f.withActions()
	statuses := []string{
		string(todo.StatusTriage), string(todo.StatusDeferred), string(todo.StatusDeclined),
		string(todo.StatusMerged), string(todo.StatusDelivering), string(todo.StatusDone),
		string(todo.StatusReviewed), string(todo.StatusArchived),
	}
	for _, status := range statuses {
		v := f.create(t, "u:a", "u:a", "bu1", "close "+status)
		if err := f.repo.CAS(context.Background(), v.ID, v.Rev, func(cur *store.Todo) {
			cur.Status = status
		}); err != nil {
			t.Fatal(err)
		}
		before, _ := f.repo.Load(context.Background(), v.ID)
		_, err := f.svc.SurfaceTodoAct(context.Background(), "a1", "u:a", v.ID, todo.ActionClose, TodoActionInput{Reason: "done"})
		p, ok := asProblem(err)
		if !ok || (p.Code != CodeTodoIllegal && p.Code != CodeTodoStateChanged) {
			t.Fatalf("close from %s = %v", status, err)
		}
		after, _ := f.repo.Load(context.Background(), v.ID)
		if after.Status != before.Status || after.Rev != before.Rev || len(after.ChangeLog) != len(before.ChangeLog) {
			t.Fatalf("refused close from %s changed the row", status)
		}
		rows := recs.forObject("todo", v.ID)
		if len(rows) != 1 || rows[0].Result != "failure" {
			t.Fatalf("close from %s records = %s", status, recordStrings(rows))
		}
	}
}

func TestSurfaceTodo_Close_Schedulable(t *testing.T) {
	f := newTodoFixture(t)
	recs := f.withActions()
	v := f.schedulable(t, "u:a", "u:a", "bu1", "scheduled but done")
	view, err := f.svc.SurfaceTodoAct(context.Background(), "a1", "u:a", v.ID, todo.ActionClose, TodoActionInput{Reason: "already shipped"})
	if err != nil {
		t.Fatalf("close schedulable: %v", err)
	}
	if view.Status != string(todo.StatusDone) {
		t.Fatalf("status = %s", view.Status)
	}
	rows := recs.forObject("todo", v.ID)
	if len(rows) != 1 || rows[0].Result != "success" || rows[0].Reason != "already shipped" {
		t.Fatalf("records = %+v", rows)
	}
	got, _ := f.repo.Load(context.Background(), v.ID)
	last := got.ChangeLog[len(got.ChangeLog)-1]
	if last.Action != "close" || last.From != "schedulable" || last.To != "done" || last.Actor != "agent:a1" {
		t.Fatalf("change row = %+v", last)
	}
}

func TestSurfaceTodo_Reopen(t *testing.T) {
	f := newTodoFixture(t)
	recs := f.withActions()
	deferred := f.create(t, "u:a", "u:a", "bu1", "deferred")
	f.act(t, "u:a", deferred.ID, todo.ActionTriage, TodoActionInput{})
	f.act(t, "u:a", deferred.ID, todo.ActionDefer, TodoActionInput{Reason: "later", ReviewCondition: "Q3"})
	declined := f.create(t, "u:a", "u:a", "bu1", "declined")
	f.act(t, "u:a", declined.ID, todo.ActionTriage, TodoActionInput{})
	f.act(t, "u:a", declined.ID, todo.ActionDecline, TodoActionInput{Reason: "no"})

	for _, id := range []string{deferred.ID, declined.ID} {
		view, err := f.svc.SurfaceTodoAct(context.Background(), "a1", "u:a", id, todo.ActionReopen, TodoActionInput{Reason: "  again  "})
		if err != nil {
			t.Fatalf("reopen %s: %v", id, err)
		}
		if view.Status != string(todo.StatusTriage) {
			t.Fatalf("reopen status = %s", view.Status)
		}
		got, _ := f.repo.Load(context.Background(), id)
		last := got.ChangeLog[len(got.ChangeLog)-1]
		if last.Action != "reopen" || last.Actor != "agent:a1" || last.Reason != "again" {
			t.Fatalf("change row = %+v", last)
		}
		_, err = f.svc.SurfaceTodoAct(context.Background(), "a1", "u:a", id, todo.ActionReopen, TodoActionInput{})
		wantCode(t, err, CodeTodoReason)
		rows := recs.forObject("todo", id)
		if len(rows) != 2 {
			t.Fatalf("%s records = %s", id, recordStrings(rows))
		}
		var okCount, failCount int
		for _, r := range rows {
			if r.Result == "success" && r.Reason == "again" {
				okCount++
			}
			if r.Result == "failure" && r.Code == CodeTodoReason {
				failCount++
			}
		}
		if okCount != 1 || failCount != 1 {
			t.Fatalf("%s records = %s", id, recordStrings(rows))
		}
	}
}

func TestSurfaceTodo_ConfirmTriage(t *testing.T) {
	f := newTodoFixture(t)
	recs := f.withActions()
	v := f.create(t, "u:a", "u:a", "bu1", "please triage")
	if _, err := f.svc.TodoAct(context.Background(), "u:a", v.ID, todo.ActionRequestTriage, TodoActionInput{}); err != nil {
		t.Fatal(err)
	}
	before, _ := f.repo.Load(context.Background(), v.ID)
	view, err := f.svc.SurfaceTodoAct(context.Background(), "a1", "u:a", v.ID, todo.ActionTriage, TodoActionInput{})
	if err != nil {
		t.Fatalf("confirm triage: %v", err)
	}
	if view.Status != string(todo.StatusTriaged) {
		t.Fatalf("status = %s", view.Status)
	}
	after, _ := f.repo.Load(context.Background(), v.ID)
	if len(after.ChangeLog) != len(before.ChangeLog)+1 {
		t.Fatalf("change_log grew by %d, want 1", len(after.ChangeLog)-len(before.ChangeLog))
	}
	if after.Triage == nil || after.Triage.Open {
		t.Fatalf("triage open = %+v", after.Triage)
	}
	rows := recs.forObject("todo", v.ID)
	if len(rows) != 1 || rows[0].Action != "triage" || rows[0].Result != "success" {
		t.Fatalf("records = %s", recordStrings(rows))
	}
}

func TestSurfaceTodo_Decisions(t *testing.T) {
	f := newTodoFixture(t)
	recs := f.withActions()
	target := f.create(t, "u:a", "u:a", "bu1", "merge target")

	cases := []struct {
		action todo.Action
		in     TodoActionInput
		want   string
	}{
		{todo.ActionSchedule, TodoActionInput{}, string(todo.StatusSchedulable)},
		{todo.ActionDefer, TodoActionInput{Reason: "wait", ReviewCondition: "Q3"}, string(todo.StatusDeferred)},
		{todo.ActionDecline, TodoActionInput{Reason: "no"}, string(todo.StatusDeclined)},
		{todo.ActionMerge, TodoActionInput{TargetNumber: target.Number}, string(todo.StatusMerged)},
	}
	for _, c := range cases {
		v := f.create(t, "u:a", "u:a", "bu1", "decide "+string(c.action))
		f.act(t, "u:a", v.ID, todo.ActionTriage, TodoActionInput{})
		before, _ := f.repo.Load(context.Background(), v.ID)
		view, err := f.svc.SurfaceTodoAct(context.Background(), "a1", "u:a", v.ID, c.action, c.in)
		if err != nil {
			t.Fatalf("%s: %v", c.action, err)
		}
		if view.Status != c.want {
			t.Fatalf("%s status = %s, want %s", c.action, view.Status, c.want)
		}
		got, _ := f.repo.Load(context.Background(), v.ID)
		if len(got.ChangeLog) <= len(before.ChangeLog) {
			t.Fatalf("%s added no change row", c.action)
		}
		for _, row := range got.ChangeLog[len(before.ChangeLog):] {
			if row.Actor != "agent:a1" {
				t.Fatalf("%s change actor = %s", c.action, row.Actor)
			}
		}
		rows := recs.forObject("todo", v.ID)
		if len(rows) != 1 || rows[0].Action != string(c.action) || rows[0].Result != "success" {
			t.Fatalf("%s records = %+v", c.action, rows)
		}
		detail := rows[0].Detail
		switch c.action {
		case todo.ActionDefer:
			if detail["review_condition"] != "Q3" || rows[0].Reason != "wait" {
				t.Fatalf("defer detail/reason = %+v / %q", detail, rows[0].Reason)
			}
		case todo.ActionDecline:
			if rows[0].Reason != "no" {
				t.Fatalf("decline reason = %q", rows[0].Reason)
			}
		case todo.ActionMerge:
			if detail["target_number"] != target.Number {
				t.Fatalf("merge detail = %+v", detail)
			}
		case todo.ActionSchedule:
			if len(detail) != 0 {
				t.Fatalf("schedule detail = %+v", detail)
			}
		}
	}
}

func TestSurfaceTodo_TransferAndBatchAdd(t *testing.T) {
	f := newTodoFixture(t)
	recs := f.withActions()
	moved := f.schedulable(t, "u:a", "u:a", "bu1", "hand over")
	view, err := f.svc.SurfaceTodoAct(context.Background(), "a1", "u:a", moved.ID, todo.ActionTransfer,
		TodoActionInput{Reason: "belongs there", TargetUnit: "u:b/bu2"})
	if err != nil {
		t.Fatalf("transfer: %v", err)
	}
	if view.Transfer == nil || view.Transfer.State != "pending" {
		t.Fatalf("transfer = %+v", view.Transfer)
	}
	target, err := f.svc.TodoList(context.Background(), "u:b", "u:b", "bu2", todo.Filter{View: todo.ViewPending}, todo.SortDefault)
	if err != nil || target.Total != 1 {
		t.Fatalf("target pending = %+v, err %v", target, err)
	}
	_, err = f.svc.TodoAct(context.Background(), "u:a", moved.ID, todo.ActionTriage, TodoActionInput{})
	if p, ok := asProblem(err); !ok || p.Code != CodeTodoTransfer {
		t.Fatalf("source decision during hand-over = %v", err)
	}
	got, _ := f.repo.Load(context.Background(), moved.ID)
	sawAgent := false
	for _, row := range got.ChangeLog {
		if row.Actor == "agent:a1" {
			sawAgent = true
		}
	}
	if !sawAgent {
		t.Fatal("transfer wrote no change row by the operator")
	}
	rows := recs.forObject("todo", moved.ID)
	if len(rows) != 1 || rows[0].Action != "transfer" || rows[0].Detail["target_unit"] != "u:b/bu2" || rows[0].Reason != "belongs there" {
		t.Fatalf("transfer record = %+v", rows)
	}

	batch, err := f.svc.TodoBatchCreate(context.Background(), "u:a", "u:a", "bu1", "surface batch", nil)
	if err != nil {
		t.Fatal(err)
	}
	item := f.schedulable(t, "u:a", "u:a", "bu1", "go to batch")
	if _, err := f.svc.SurfaceTodoAct(context.Background(), "a1", "u:a", item.ID, todo.ActionBatchAdd,
		TodoActionInput{BatchID: batch.ID}); err != nil {
		t.Fatalf("batch add: %v", err)
	}
	after, _ := f.repo.Load(context.Background(), item.ID)
	if after.BatchID != batch.ID {
		t.Fatalf("batch_id = %q", after.BatchID)
	}
	loaded, err := f.repo.LoadBatch(context.Background(), batch.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Members) != 1 || loaded.Members[0].ID != item.ID {
		t.Fatalf("batch members = %+v", loaded.Members)
	}
	rows = recs.forObject("todo", item.ID)
	if len(rows) != 1 || rows[0].Action != "batch_add" || rows[0].Detail["batch_id"] != batch.ID {
		t.Fatalf("batch_add record = %+v", rows)
	}
	got, _ = f.repo.Load(context.Background(), item.ID)
	if got.ChangeLog[len(got.ChangeLog)-1].Actor != "agent:a1" {
		t.Fatalf("batch_add change row = %+v", got.ChangeLog[len(got.ChangeLog)-1])
	}
}

// AC-10: batch_create -> todo_batch_add x3 -> batch_start (without a separate
// freeze); the open batch is validated before it is frozen, so a missing
// parameter leaves it open with a failure record.
func TestSurfaceTodo_BatchCreateAddStart(t *testing.T) {
	f := newTodoFixture(t)
	recs := f.withActions()
	batch, err := f.svc.SurfaceBatchCreate(context.Background(), "a1", "u:a", "bu1", "delivery")
	if err != nil {
		t.Fatalf("batch create: %v", err)
	}
	if batch.State != "open" {
		t.Fatalf("new batch = %s", batch.State)
	}
	createRows := recs.forObject("unit", "bu1")
	if len(createRows) != 1 || createRows[0].Action != "batch_create" || createRows[0].Detail["batch_id"] != batch.ID {
		t.Fatalf("batch_create record = %+v", createRows)
	}
	for i := 0; i < 3; i++ {
		item := f.schedulable(t, "u:a", "u:a", "bu1", "item "+string(rune('A'+i)))
		if _, err := f.svc.SurfaceTodoAct(context.Background(), "a1", "u:a", item.ID, todo.ActionBatchAdd,
			TodoActionInput{BatchID: batch.ID}); err != nil {
			t.Fatalf("add %d: %v", i, err)
		}
	}
	f.missingParams = []string{"goal"}
	if _, err := f.svc.SurfaceBatchStart(context.Background(), "a1", "u:a", batch.ID, "wf", nil, nil); err == nil {
		t.Fatal("start without goal succeeded")
	} else if p, ok := asProblem(err); !ok || p.Code != "bad_parameter" {
		t.Fatalf("start without goal = %v", err)
	}
	still, err := f.repo.LoadBatch(context.Background(), batch.ID)
	if err != nil {
		t.Fatal(err)
	}
	if still.State != "open" {
		t.Fatalf("failed start changed batch to %s", still.State)
	}
	startRows := recs.forObject("batch", batch.ID)
	if len(startRows) != 1 || startRows[0].Result != "failure" || startRows[0].Action != "batch_start" {
		t.Fatalf("failed start record = %+v", startRows)
	}
	f.missingParams = nil
	started, err := f.svc.SurfaceBatchStart(context.Background(), "a1", "u:a", batch.ID, "wf",
		map[string]any{"goal": "x"}, nil)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if started.State != "running" {
		t.Fatalf("started state = %s", started.State)
	}
	if f.startCalls != 1 {
		t.Fatalf("starter called %d times", f.startCalls)
	}
	for _, m := range started.Members {
		item, _ := f.repo.Load(context.Background(), m.ID)
		if item.Status != string(todo.StatusDelivering) {
			t.Fatalf("member %s status = %s", m.ID, item.Status)
		}
	}
	succ := 0
	for _, r := range recs.forObject("batch", batch.ID) {
		if r.Action == "batch_start" && r.Result == "success" {
			succ++
		}
	}
	if succ != 1 {
		t.Fatalf("batch_start success records = %d", succ)
	}
}

func TestSurfaceTodo_BatchStart_MissingParamsLeavesOpen(t *testing.T) {
	f := newTodoFixture(t)
	f.withActions()
	batch, err := f.svc.SurfaceBatchCreate(context.Background(), "a1", "u:a", "bu1", "needs goal")
	if err != nil {
		t.Fatal(err)
	}
	item := f.schedulable(t, "u:a", "u:a", "bu1", "member")
	if _, err := f.svc.SurfaceTodoAct(context.Background(), "a1", "u:a", item.ID, todo.ActionBatchAdd, TodoActionInput{BatchID: batch.ID}); err != nil {
		t.Fatal(err)
	}
	before, _ := f.repo.LoadBatch(context.Background(), batch.ID)
	f.missingParams = []string{"goal"}
	_, err = f.svc.SurfaceBatchStart(context.Background(), "a1", "u:a", batch.ID, "wf", nil, nil)
	p, ok := asProblem(err)
	if !ok || p.Code != "bad_parameter" {
		t.Fatalf("start = %v", err)
	}
	if p.Params["missing_parameters"] == nil {
		t.Fatalf("missing_parameters missing: %+v", p.Params)
	}
	got, _ := f.repo.LoadBatch(context.Background(), batch.ID)
	if got.State != "open" {
		t.Fatalf("batch state = %s, want open", got.State)
	}
	if len(got.ChangeLog) != len(before.ChangeLog) {
		t.Fatalf("a failed start wrote a batch change row: %+v", got.ChangeLog[len(before.ChangeLog):])
	}
}

// The operator may start a batch but may not rename, remove, freeze or cancel.
func TestSurfaceTodo_BatchOwnerOnlyMoves(t *testing.T) {
	f := newTodoFixture(t)
	f.withActions()
	batch, err := f.svc.TodoBatchCreate(context.Background(), "u:a", "u:a", "bu1", "owner batch", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range []BatchAction{BatchRename, BatchAdd, BatchRemove, BatchFreeze, BatchCancel} {
		_, err := f.svc.TodoBatchAct(WithOperator(context.Background(), "u:a"), "agent:a1", batch.ID, a, TodoBatchInput{Name: "x", Reason: "why", MemberIDs: []string{"x"}})
		wantCode(t, err, CodeTodoNotOwner)
	}
}

func TestSurfaceTodo_BatchCreateBlankName(t *testing.T) {
	f := newTodoFixture(t)
	recs := f.withActions()
	_, err := f.svc.SurfaceBatchCreate(context.Background(), "a1", "u:a", "bu1", "   ")
	wantCode(t, err, CodeTodoField)
	rows := recs.forObject("unit", "bu1")
	if len(rows) != 1 || rows[0].Action != "batch_create" || rows[0].Result != "failure" || rows[0].Code != CodeTodoField {
		t.Fatalf("records = %+v", rows)
	}
}

func TestSurfaceTodo_BatchAddRefusesFrozenAndMissing(t *testing.T) {
	f := newTodoFixture(t)
	recs := f.withActions()
	batch, err := f.svc.TodoBatchCreate(context.Background(), "u:a", "u:a", "bu1", "closing batch", nil)
	if err != nil {
		t.Fatal(err)
	}
	other := f.schedulable(t, "u:a", "u:a", "bu1", "already in")
	if _, err := f.svc.TodoBatchAct(context.Background(), "u:a", batch.ID, BatchAdd, TodoBatchInput{MemberIDs: []string{other.ID}}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.TodoBatchAct(context.Background(), "u:a", batch.ID, BatchFreeze, TodoBatchInput{}); err != nil {
		t.Fatal(err)
	}
	item := f.schedulable(t, "u:a", "u:a", "bu1", "too late")
	_, err = f.svc.SurfaceTodoAct(context.Background(), "a1", "u:a", item.ID, todo.ActionBatchAdd, TodoActionInput{BatchID: batch.ID})
	p, ok := asProblem(err)
	if !ok || p.Code != CodeTodoBatch || p.Params["reason"] != "frozen" {
		t.Fatalf("batch_add into frozen = %v", err)
	}
	_, err = f.svc.SurfaceTodoAct(context.Background(), "a1", "u:a", item.ID, todo.ActionBatchAdd, TodoActionInput{BatchID: "tb_missing"})
	p, ok = asProblem(err)
	if !ok || p.Code != CodeTodoBatch || p.Params["reason"] != "not_found" {
		t.Fatalf("batch_add into missing = %v", err)
	}
	rows := recs.forObject("todo", item.ID)
	if len(rows) != 2 {
		t.Fatalf("records = %s", recordStrings(rows))
	}
	for _, r := range rows {
		if r.Result != "failure" || r.Code != CodeTodoBatch {
			t.Fatalf("record = %+v", r)
		}
	}
}
