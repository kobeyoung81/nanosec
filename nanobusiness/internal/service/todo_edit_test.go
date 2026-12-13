package service

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/todo"
)

// --- FR-1…FR-7: the edit contract -----------------------------------------

func TestTodoEdit_AgentEditsItsOwnTodo(t *testing.T) {
	f := newTodoFixture(t)
	v := f.create(t, "agent:a-1", "u:a", "bu1", "示例标题")
	edited, err := f.edit(t, "agent:a-1", v.ID, map[string]any{"title": "示例标题（改）", "rev": v.Rev})
	if err != nil {
		t.Fatal(err)
	}
	if edited.Title != "示例标题（改）" || edited.Rev != v.Rev+1 {
		t.Fatalf("agent edit = %q rev %d", edited.Title, edited.Rev)
	}
}

func TestTodoEdit_FourFieldsOneRevision(t *testing.T) {
	f := newTodoFixture(t)
	v := f.create(t, "u:a", "u:a", "bu1", "before")
	edited, err := f.edit(t, "u:a", v.ID, map[string]any{
		"rev": v.Rev, "title": "after", "problem": "new problem", "details": "more", "priority": "P1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if edited.Rev != v.Rev+1 {
		t.Fatalf("four fields moved rev to %d", edited.Rev)
	}
	if edited.Title != "after" || edited.Problem != "new problem" || edited.Details != "more" || edited.Priority != "P1" {
		t.Fatalf("four fields = %+v", edited.Todo)
	}
}

// AC-3: each of the six non-editable fields is refused whole, and the row keeps
// its title and rev.
func TestTodoEdit_RejectsEachNonEditableField(t *testing.T) {
	cases := []struct {
		key  string
		want string
	}{
		{"status", "status"}, {"bu_id", "bu_id"}, {"batch_id", "batch_id"},
		{"created_by", "created_by"}, {"number", "number"}, {"restricted", "restricted"},
	}
	for _, tc := range cases {
		f := newTodoFixture(t)
		v := f.create(t, "u:a", "u:a", "bu1", "before")
		body := map[string]any{"rev": v.Rev, "title": "after", tc.key: true}
		if tc.key == "number" {
			body[tc.key] = 99
		}
		if tc.key == "status" {
			body[tc.key] = "done"
		}
		_, err := f.edit(t, "u:a", v.ID, body)
		p, ok := asProblem(err)
		if !ok || p.Code != CodeTodoFieldNotEdit {
			t.Fatalf("%s: %v", tc.key, err)
		}
		if p.Params["field"] != tc.want {
			t.Fatalf("%s: field = %v", tc.key, p.Params["field"])
		}
		if tc.key == "restricted" && p.Params["reason"] != "restricted" {
			t.Fatalf("restricted refusal = %v", p.Params["reason"])
		}
		row, _ := f.repo.Load(context.Background(), v.ID)
		if row.Title != "before" || row.Rev != v.Rev {
			t.Fatalf("%s changed the row: %q rev %d", tc.key, row.Title, row.Rev)
		}
	}
}

// AC-3: two illegal keys are named together, not one at a time.
func TestTodoEdit_ReportsEveryRefusedField(t *testing.T) {
	f := newTodoFixture(t)
	v := f.create(t, "u:a", "u:a", "bu1", "before")
	_, err := f.edit(t, "u:a", v.ID, map[string]any{"rev": v.Rev, "status": "done", "number": 3})
	p, ok := asProblem(err)
	if !ok || p.Code != CodeTodoFieldNotEdit {
		t.Fatalf("two illegal keys = %v", err)
	}
	fields, _ := p.Params["fields"].([]string)
	if len(fields) != 2 {
		t.Fatalf("fields = %v", p.Params["fields"])
	}
}

func TestTodoEdit_RestrictedIsIndistinguishableFromMissing(t *testing.T) {
	f := newTodoFixture(t)
	restricted, err := f.svc.TodoCreate(context.Background(), "u:a", "u:a", "bu1",
		TodoInput{Title: "secret", Problem: "hidden", Restricted: true})
	if err != nil {
		t.Fatal(err)
	}
	body := map[string]any{"rev": 1, "title": "peek"}
	_, gotRestricted := f.edit(t, "agent:a-1", restricted.ID, body)
	_, gotMissing := f.edit(t, "agent:a-1", "td_missing", body)
	pr, ok1 := asProblem(gotRestricted)
	pm, ok2 := asProblem(gotMissing)
	if !ok1 || !ok2 || pr.Code != pm.Code || pr.Text != pm.Text {
		t.Fatalf("restricted %v vs missing %v", gotRestricted, gotMissing)
	}
	row, _ := f.repo.Load(context.Background(), restricted.ID)
	if row.Title != "secret" || row.Rev != 1 {
		t.Fatalf("the refused edit changed the row: %q rev %d", row.Title, row.Rev)
	}
}

func TestTodoEdit_RejectsPendingAndAcceptedTransfer(t *testing.T) {
	f := newTodoFixture(t)
	pending := f.schedulable(t, "u:a", "u:a", "bu1", "pending one")
	f.act(t, "u:a", pending.ID, todo.ActionTransfer, TodoActionInput{Reason: "goes to V", TargetUnit: "u:b/bu2"})
	if _, err := f.edit(t, "agent:a-1", pending.ID, map[string]any{"title": "x"}); err == nil {
		t.Fatal("an agent edited a pending row")
	} else if p, ok := asProblem(err); !ok || p.Code != CodeTodoTransfer || p.Params["reason"] != "pending" {
		t.Fatalf("pending = %v", err)
	}
	accepted := f.schedulable(t, "u:a", "u:a", "bu1", "accepted one")
	f.act(t, "u:a", accepted.ID, todo.ActionTransfer, TodoActionInput{Reason: "goes to V", TargetUnit: "u:b/bu2"})
	f.act(t, "u:b", accepted.ID, todo.ActionAccept, TodoActionInput{})
	before, _ := f.repo.Load(context.Background(), accepted.ID)
	if _, err := f.edit(t, "agent:a-1", accepted.ID, map[string]any{"title": "x"}); err == nil {
		t.Fatal("an agent edited an accepted hand-over")
	} else if p, ok := asProblem(err); !ok || p.Code != CodeTodoTransfer || p.Params["reason"] != "accepted" {
		t.Fatalf("accepted = %v", err)
	}
	// The source human is read-only; the target human is not (X-2).
	if _, err := f.edit(t, "u:a", accepted.ID, map[string]any{"title": "x"}); err == nil {
		t.Fatal("the source edited an accepted hand-over")
	}
	if _, err := f.edit(t, "u:b", accepted.ID, map[string]any{"title": "x"}); err != nil {
		t.Fatalf("the target could not edit: %v", err)
	}
	after, _ := f.repo.Load(context.Background(), accepted.ID)
	if after.Rev != before.Rev+1 {
		t.Fatalf("accepted rev moved from %d to %d", before.Rev, after.Rev)
	}
}

// AC-6: the verdict depends on identity and visibility, never on which unit the
// caller lives in.
func TestTodoEdit_HumanAndAgentJudgeAlike(t *testing.T) {
	f := newTodoFixture(t)
	v := f.create(t, "u:a", "u:a", "bu1", "shared")
	human, err := f.edit(t, "u:a", v.ID, map[string]any{"title": "by human"})
	if err != nil {
		t.Fatal(err)
	}
	agent, err := f.edit(t, "agent:a-1", v.ID, map[string]any{"title": "by human", "rev": human.Rev})
	if err != nil {
		t.Fatalf("agent on the same input: %v", err)
	}
	if agent.Rev != human.Rev+1 {
		t.Fatalf("agent rev = %d, human rev = %d", agent.Rev, human.Rev)
	}
	if _, err := f.edit(t, "u:a", v.ID, map[string]any{"title": "  ", "rev": agent.Rev}); err == nil {
		t.Fatal("a blank title passed for the human")
	} else if p, _ := asProblem(err); p.Code != CodeTodoField {
		t.Fatalf("human blank title = %v", err)
	}
	if _, err := f.edit(t, "agent:a-1", v.ID, map[string]any{"title": "  ", "rev": agent.Rev}); err == nil {
		t.Fatal("a blank title passed for the agent")
	} else if p, _ := asProblem(err); p.Code != CodeTodoField {
		t.Fatalf("agent blank title = %v", err)
	}
	// Another unit the human cannot see stays invisible to the human and is
	// editable by the agent (U-2).
	other := f.create(t, "u:b", "u:b", "bu2", "V's own")
	if _, err := f.edit(t, "u:a", other.ID, map[string]any{"title": "x"}); err == nil {
		t.Fatal("a non-member edited V's todo")
	}
	if _, err := f.edit(t, "agent:a-1", other.ID, map[string]any{"title": "x"}); err != nil {
		t.Fatalf("the agent could not edit a visible cross-unit todo: %v", err)
	}
}

func TestTodoEdit_RevRequired(t *testing.T) {
	f := newTodoFixture(t)
	v := f.create(t, "u:a", "u:a", "bu1", "before")
	_, err := f.svc.TodoEdit(context.Background(), "u:a", v.ID, map[string]any{"title": "after"})
	p, ok := asProblem(err)
	if !ok || p.Code != CodeTodoRevRequired || p.Params["required"] != "rev" {
		t.Fatalf("missing rev = %v", err)
	}
	row, _ := f.repo.Load(context.Background(), v.ID)
	if row.Rev != v.Rev || row.Title != "before" {
		t.Fatalf("a rev-less edit moved the row: %+v", row)
	}
}

func TestTodoEdit_RevMismatchReportsCurrentRevAndActor(t *testing.T) {
	f := newTodoFixture(t)
	v := f.create(t, "u:a", "u:a", "bu1", "before")
	_, err := f.edit(t, "agent:a-1", v.ID, map[string]any{"title": "after", "rev": v.Rev + 4})
	p, ok := asProblem(err)
	if !ok || p.Code != CodeTodoStateChanged {
		t.Fatalf("stale rev = %v", err)
	}
	if p.Params["rev"] != v.Rev {
		t.Fatalf("current rev = %v, want %d", p.Params["rev"], v.Rev)
	}
	if p.Params["actor"] != "agent:a-1" {
		t.Fatalf("actor = %v", p.Params["actor"])
	}
	row, _ := f.repo.Load(context.Background(), v.ID)
	if row.Rev != v.Rev || row.Title != "before" {
		t.Fatalf("a stale edit moved the row: %+v", row)
	}
}

func TestTodoEdit_StaleRevLoses(t *testing.T) {
	f := newTodoFixture(t)
	v := f.create(t, "u:a", "u:a", "bu1", "before")
	first, err := f.edit(t, "agent:a-1", v.ID, map[string]any{"title": "agent's", "rev": v.Rev})
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.edit(t, "u:a", v.ID, map[string]any{"title": "human's", "rev": v.Rev})
	wantCode(t, err, CodeTodoStateChanged)
	row, _ := f.repo.Load(context.Background(), v.ID)
	if row.Title != "agent's" || row.Rev != first.Rev {
		t.Fatalf("the losing edit overwrote the winner: %q rev %d", row.Title, row.Rev)
	}
}

func TestTodoEdit_FiveEditsFiveRevisions(t *testing.T) {
	f := newTodoFixture(t)
	v := f.create(t, "u:a", "u:a", "bu1", "row 1")
	cur := v
	for i := 0; i < 5; i++ {
		next, err := f.edit(t, "u:a", v.ID, map[string]any{"title": "row " + string(rune('2'+i)), "rev": cur.Rev})
		if err != nil {
			t.Fatalf("edit %d: %v", i+1, err)
		}
		cur = next
	}
	if cur.Rev != v.Rev+5 {
		t.Fatalf("five edits ended at rev %d, want %d", cur.Rev, v.Rev+5)
	}
}

func TestTodoEdit_OneChangeRowPerSubmit(t *testing.T) {
	f := newTodoFixture(t)
	v := f.create(t, "u:a", "u:a", "bu1", "before")
	k := len(v.ChangeLog)
	edited, err := f.edit(t, "agent:a-1", v.ID, map[string]any{"title": "after", "priority": "P2", "rev": v.Rev})
	if err != nil {
		t.Fatal(err)
	}
	if len(edited.ChangeLog) != k+1 {
		t.Fatalf("change rows = %d, want %d", len(edited.ChangeLog), k+1)
	}
	last := edited.ChangeLog[len(edited.ChangeLog)-1]
	if last.Actor != "agent:a-1" || last.Kind != "edit" {
		t.Fatalf("last change = %+v", last)
	}
	from, _ := last.Detail["from"].(map[string]any)
	to, _ := last.Detail["to"].(map[string]any)
	if from["title"] != "before" || to["title"] != "after" || to["priority"] != "P2" {
		t.Fatalf("change detail = %+v", last.Detail)
	}
}

func TestTodoEdit_FailedEditAddsNoRow(t *testing.T) {
	f := newTodoFixture(t)
	v := f.create(t, "u:a", "u:a", "bu1", "before")
	k := len(v.ChangeLog)
	_, _ = f.edit(t, "u:a", v.ID, map[string]any{"title": "after", "rev": v.Rev + 1})
	_, _ = f.edit(t, "u:a", v.ID, map[string]any{"title": "  ", "rev": v.Rev})
	row, _ := f.repo.Load(context.Background(), v.ID)
	if len(row.ChangeLog) != k {
		t.Fatalf("failed edits added rows: %d, want %d", len(row.ChangeLog), k)
	}
	if row.Rev != v.Rev {
		t.Fatalf("failed edits moved rev to %d", row.Rev)
	}
}

func TestTodoEdit_RestrictedRejectedForHumanAndAgent(t *testing.T) {
	f := newTodoFixture(t)
	v := f.create(t, "u:a", "u:a", "bu1", "open")
	yes := true
	_, err := f.edit(t, "u:a", v.ID, map[string]any{"restricted": yes, "rev": v.Rev})
	p, ok := asProblem(err)
	if !ok || p.Code != CodeTodoFieldNotEdit || p.Params["field"] != "restricted" {
		t.Fatalf("owner restrict via edit = %v", err)
	}
	_, err = f.edit(t, "agent:a-1", v.ID, map[string]any{"restricted": yes, "rev": v.Rev})
	if p, ok := asProblem(err); !ok || p.Code != CodeTodoFieldNotEdit {
		t.Fatalf("agent restrict via edit = %v", err)
	}
	row, _ := f.repo.Load(context.Background(), v.ID)
	if row.Restricted || row.Rev != v.Rev {
		t.Fatalf("restricted flag or rev moved: %v %d", row.Restricted, row.Rev)
	}
}

func TestTodoEdit_RefusedKeysUseTheCodeTheBrowserBranchesOn(t *testing.T) {
	f := newTodoFixture(t)
	v := f.create(t, "u:a", "u:a", "bu1", "row")
	_, err := f.edit(t, "u:a", v.ID, map[string]any{"rev": v.Rev, "restricted": false})
	p, ok := asProblem(err)
	if !ok || p.Code != CodeTodoFieldNotEdit || p.Params["reason"] != "restricted" {
		t.Fatalf("restricted=false via edit = %v", err)
	}
	if !strings.Contains(p.Error(), CodeTodoFieldNotEdit) {
		t.Fatalf("the error text lost its code: %v", p.Error())
	}
}

// --- FR-8…FR-15: priority ------------------------------------------------

func TestTodoCreate_StoresPriorityAndUnset(t *testing.T) {
	f := newTodoFixture(t)
	plain := f.create(t, "u:a", "u:a", "bu1", "no priority")
	if plain.Priority != "" {
		t.Fatalf("a new todo without a priority = %q", plain.Priority)
	}
	p1, err := f.svc.TodoCreate(context.Background(), "u:a", "u:a", "bu1", TodoInput{Title: "x", Problem: "y", Priority: "P1"})
	if err != nil {
		t.Fatal(err)
	}
	if p1.Priority != "P1" {
		t.Fatalf("stored priority = %q", p1.Priority)
	}
	if _, err := f.svc.TodoCreate(context.Background(), "u:a", "u:a", "bu1", TodoInput{Title: "x", Problem: "y", Priority: "urgent"}); err == nil {
		t.Fatal("an invalid create priority passed")
	} else if p, ok := asProblem(err); !ok || p.Code != CodeTodoPriority {
		t.Fatalf("invalid create priority = %v", err)
	}
}

func TestTodoEdit_PriorityNormalisationAndEmpty(t *testing.T) {
	f := newTodoFixture(t)
	v := f.create(t, "u:a", "u:a", "bu1", "row")
	lower, err := f.edit(t, "u:a", v.ID, map[string]any{"priority": "p1", "rev": v.Rev})
	if err != nil || lower.Priority != "P1" {
		t.Fatalf("lower case = %v %q", err, lower.Priority)
	}
	empty, err := f.edit(t, "u:a", v.ID, map[string]any{"priority": "", "rev": lower.Rev})
	if err != nil || empty.Priority != "" {
		t.Fatalf("empty = %v %q", err, empty.Priority)
	}
	// An omitted priority is "do not change", not "clear".
	p2, err := f.edit(t, "u:a", v.ID, map[string]any{"priority": "P2", "rev": empty.Rev})
	if err != nil || p2.Priority != "P2" {
		t.Fatalf("set P2 = %v %q", err, p2.Priority)
	}
	omitted, err := f.edit(t, "u:a", v.ID, map[string]any{"title": "changed", "rev": p2.Rev})
	if err != nil || omitted.Priority != "P2" {
		t.Fatalf("omitted priority = %v %q", err, omitted.Priority)
	}
	if _, err := f.edit(t, "u:a", v.ID, map[string]any{"priority": "紧急", "rev": omitted.Rev}); err == nil {
		t.Fatal("an invalid edit priority passed")
	} else if p, ok := asProblem(err); !ok || p.Code != CodeTodoPriority {
		t.Fatalf("invalid edit priority = %v", err)
	} else if allowed, _ := p.Params["allowed"].([]string); len(allowed) != 5 {
		t.Fatalf("allowed values = %v", p.Params["allowed"])
	}
}

func TestTodoEdit_PriorityLeavesStateUnitBatchAlone(t *testing.T) {
	f := newTodoFixture(t)
	v := f.schedulable(t, "u:a", "u:a", "bu1", "batched")
	b := f.batchWith(t, "u:a", "u:a", "bu1", v)
	edited, err := f.edit(t, "u:a", v.ID, map[string]any{"priority": "P0"})
	if err != nil {
		t.Fatal(err)
	}
	if edited.Status != string(todo.StatusSchedulable) || edited.OrgID != "u:a" || edited.BUID != "bu1" || edited.BatchID != b.ID {
		t.Fatalf("priority moved something else: %+v", edited.Todo)
	}
}

func TestTodoList_PriorityFilterAndTotal(t *testing.T) {
	f := newTodoFixture(t)
	add := func(title, priority string) {
		if _, err := f.svc.TodoCreate(context.Background(), "u:a", "u:a", "bu1", TodoInput{Title: title, Problem: "p", Priority: priority}); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 4; i++ {
		add("p1-"+string(rune('a'+i)), "P1")
	}
	for i := 0; i < 3; i++ {
		add("p2-"+string(rune('a'+i)), "P2")
	}
	for i := 0; i < 5; i++ {
		add("none-"+string(rune('a'+i)), "")
	}
	page, err := f.svc.TodoList(context.Background(), "u:a", "u:a", "bu1", todo.Filter{Priority: []string{"P1"}}, todo.SortDefault)
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 4 || len(page.Todos) != 4 {
		t.Fatalf("P1 page = %d rows, total %d", len(page.Todos), page.Total)
	}
	for _, row := range page.Todos {
		if row.Priority != "P1" {
			t.Fatalf("P1 filter returned %q", row.Priority)
		}
	}
}

func TestTodoList_UnsetIncludesLegacyRows(t *testing.T) {
	f := newTodoFixture(t)
	for i := 0; i < 5; i++ {
		f.create(t, "u:a", "u:a", "bu1", "new "+string(rune('a'+i)))
	}
	for i := 0; i < 2; i++ {
		v := f.create(t, "u:a", "u:a", "bu1", "legacy "+string(rune('a'+i)))
		row, _ := f.repo.Load(context.Background(), v.ID)
		row.Priority = "" // what an old row stored as an empty string looks like
		f.repo.todos[v.ID] = *row
	}
	page, err := f.svc.TodoList(context.Background(), "u:a", "u:a", "bu1", todo.Filter{Priority: []string{""}}, todo.SortDefault)
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 7 || len(page.Todos) != 7 {
		t.Fatalf("unset page = %d rows, total %d", len(page.Todos), page.Total)
	}
}

func TestTodoList_SortByPriorityOrder(t *testing.T) {
	f := newTodoFixture(t)
	order := []string{"P2", "P0", "P3", "P1", "", "P1", "P1"}
	for i, p := range order {
		if _, err := f.svc.TodoCreate(context.Background(), "u:a", "u:a", "bu1",
			TodoInput{Title: "row " + string(rune('a'+i)), Problem: "p", Priority: p}); err != nil {
			t.Fatal(err)
		}
	}
	page, err := f.svc.TodoList(context.Background(), "u:a", "u:a", "bu1", todo.Filter{Limit: 50}, todo.SortPriority)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"P0", "P1", "P1", "P1", "P2", "P3", ""}
	if len(page.Todos) != len(want) {
		t.Fatalf("rows = %d", len(page.Todos))
	}
	for i, p := range want {
		if page.Todos[i].Priority != p {
			t.Fatalf("row %d = %q, want %q (%v)", i, page.Todos[i].Priority, p, page.Todos)
		}
	}
	// Equal ranks fall back to the larger number first.
	if page.Todos[1].Number <= page.Todos[3].Number {
		t.Fatalf("P1 ties are not number-desc: %d,%d", page.Todos[1].Number, page.Todos[3].Number)
	}
}

func TestTodoList_DefaultOrderUnchanged(t *testing.T) {
	f := newTodoFixture(t)
	for i, p := range []string{"P2", "P0", "P3", "P1", "", "P1", "P1"} {
		if _, err := f.svc.TodoCreate(context.Background(), "u:a", "u:a", "bu1",
			TodoInput{Title: "row " + string(rune('a'+i)), Problem: "p", Priority: p}); err != nil {
			t.Fatal(err)
		}
	}
	page, err := f.svc.TodoList(context.Background(), "u:a", "u:a", "bu1", todo.Filter{Limit: 50}, todo.SortDefault)
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i < len(page.Todos); i++ {
		if page.Todos[i-1].Number < page.Todos[i].Number {
			t.Fatalf("default order is not number desc: %v", page.Todos)
		}
	}
}

func TestTodoEdit_HistoricalTitleNotRewritten(t *testing.T) {
	f := newTodoFixture(t)
	v := f.create(t, "u:a", "u:a", "bu1", "示例标题（P1）")
	page, err := f.svc.TodoList(context.Background(), "u:a", "u:a", "bu1", todo.Filter{Keyword: "示例标题"}, todo.SortDefault)
	if err != nil || page.Total != 1 || page.Todos[0].Title != "示例标题（P1）" {
		t.Fatalf("search on a legacy title = %v %+v", err, page)
	}
	edited, err := f.edit(t, "u:a", v.ID, map[string]any{"title": "示例标题（P1）补一句"})
	if err != nil || edited.Title != "示例标题（P1）补一句" {
		t.Fatalf("edit kept the title verbatim = %v %q", err, edited.Title)
	}
}

func TestTodoStats_IgnoresPriority(t *testing.T) {
	f := newTodoFixture(t)
	for i, p := range []string{"P1", "P1", "P2", ""} {
		if _, err := f.svc.TodoCreate(context.Background(), "u:a", "u:a", "bu1",
			TodoInput{Title: "row " + string(rune('a'+i)), Problem: "p", Priority: p}); err != nil {
			t.Fatal(err)
		}
	}
	before, err := f.svc.TodoStats(context.Background(), "u:a", "u:a", "bu1")
	if err != nil {
		t.Fatal(err)
	}
	// Filtering the list by P1 and then asking for the statistics must not change
	// a single number: the statistics build their own filter (FR-12).
	if _, err := f.svc.TodoList(context.Background(), "u:a", "u:a", "bu1", todo.Filter{Priority: []string{"P1"}}, todo.SortDefault); err != nil {
		t.Fatal(err)
	}
	after, err := f.svc.TodoStats(context.Background(), "u:a", "u:a", "bu1")
	if err != nil {
		t.Fatal(err)
	}
	if before.Total != after.Total || before.ByStatus[string(todo.StatusTriage)] != after.ByStatus[string(todo.StatusTriage)] {
		t.Fatalf("statistics moved: %+v vs %+v", before, after)
	}
	if _, ok := before.ByStatus["priority"]; ok {
		t.Fatal("the statistics grew a priority dimension")
	}
}

func TestTodoUnits_HomeFlag(t *testing.T) {
	f := newTodoFixture(t)
	if err := f.svc.TodoAddMember(context.Background(), "u:b", "u:b", "bu2", "u:a"); err != nil {
		t.Fatal(err)
	}
	units, err := f.svc.TodoUnits(context.Background(), "u:a")
	if err != nil {
		t.Fatal(err)
	}
	// A unit reached through a member row belongs to another account, so the
	// panel must not offer it the org-scoped task partition (FR-18).
	if len(units) != 1 || units[0].BUID != "bu2" || units[0].Home {
		t.Fatalf("a joined unit is marked home: %+v", units)
	}
}

func TestTodoBatchCreate_WithMembers(t *testing.T) {
	f := newTodoFixture(t)
	v := f.schedulable(t, "u:a", "u:a", "bu1", "ready")
	b, err := f.svc.TodoBatchCreate(context.Background(), "u:a", "u:a", "bu1", "示例批次", []string{v.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Members) != 1 || b.Members[0].ID != v.ID {
		t.Fatalf("batch members = %+v", b.Members)
	}
	row, _ := f.repo.Load(context.Background(), v.ID)
	if row.BatchID != b.ID {
		t.Fatalf("the todo was not written into the batch: %q", row.BatchID)
	}
}

func TestTodoBatchCreate_RollsBackOnInvalidMember(t *testing.T) {
	f := newTodoFixture(t)
	fresh := f.create(t, "u:a", "u:a", "bu1", "not schedulable")
	_, err := f.svc.TodoBatchCreate(context.Background(), "u:a", "u:a", "bu1", "doomed", []string{fresh.ID})
	wantCode(t, err, CodeTodoBatch)
	rows, err := f.svc.TodoBatches(context.Background(), "u:a", "u:a", "bu1")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 0 {
		t.Fatalf("a rolled-back batch is still listed: %+v", rows)
	}
	row, _ := f.repo.Load(context.Background(), fresh.ID)
	if row.BatchID != "" {
		t.Fatalf("a rolled-back batch left batch_id %q", row.BatchID)
	}
}

// F2 of the review: when the second member cannot join, the first one must not
// keep a batch_id pointing at a batch that is no longer listed.
func TestTodoBatchCreate_RollsBackTheMembersItAlreadyWrote(t *testing.T) {
	f := newTodoFixture(t)
	good := f.schedulable(t, "u:a", "u:a", "bu1", "can join")
	bad := f.create(t, "u:a", "u:a", "bu1", "still triage")
	_, err := f.svc.TodoBatchCreate(context.Background(), "u:a", "u:a", "bu1", "half", []string{good.ID, bad.ID})
	wantCode(t, err, CodeTodoBatch)
	row, _ := f.repo.Load(context.Background(), good.ID)
	if row.BatchID != "" {
		t.Fatalf("the first member kept batch_id %q after the rollback", row.BatchID)
	}
	batches, err := f.svc.TodoBatches(context.Background(), "u:a", "u:a", "bu1")
	if err != nil {
		t.Fatal(err)
	}
	if len(batches) != 0 {
		t.Fatalf("a rolled-back batch is still listed: %+v", batches)
	}
	// The rollback is in the register, so the change history explains the flip.
	last := row.ChangeLog[len(row.ChangeLog)-1]
	if last.Reason != "rollback" {
		t.Fatalf("the rollback row = %+v", last)
	}
}

// F4: saving without touching a content field is a no-op, not a revision.
func TestTodoEdit_RevOnlyDoesNotBump(t *testing.T) {
	f := newTodoFixture(t)
	v := f.create(t, "u:a", "u:a", "bu1", "before")
	k := len(v.ChangeLog)
	same, err := f.edit(t, "u:a", v.ID, map[string]any{"rev": v.Rev})
	if err != nil {
		t.Fatal(err)
	}
	if same.Rev != v.Rev || len(same.ChangeLog) != k {
		t.Fatalf("rev-only edit = rev %d, %d change rows", same.Rev, len(same.ChangeLog))
	}
}

// F3: the losing side of a CAS race still learns the current version, who holds
// it and that the submission was its own.
func TestEditCASError_CarriesTheActor(t *testing.T) {
	p, ok := asProblem(editCASError(todoStateChanged(7, "u:winner", ""), 3, "u:stale", "agent:a-1"))
	if !ok || p.Code != CodeTodoStateChanged {
		t.Fatalf("cas error = %v", editCASError(todoStateChanged(7, "u:winner", ""), 3, "u:stale", "agent:a-1"))
	}
	if p.Params["rev"] != int64(7) || p.Params["by"] != "u:winner" || p.Params["actor"] != "agent:a-1" {
		t.Fatalf("params = %+v", p.Params)
	}
	// A non-conflict error keeps its carrier.
	if !errors.Is(editCASError(ErrNotFound, 3, "", "a"), ErrNotFound) {
		t.Fatal("editCASError rewrote an unrelated error")
	}
}

// F6 (second half of AC-3): with both unit keys in the body, both are named.
func TestTodoEdit_ReportsBothUnitKeys(t *testing.T) {
	f := newTodoFixture(t)
	v := f.create(t, "u:a", "u:a", "bu1", "before")
	_, err := f.edit(t, "u:a", v.ID, map[string]any{"rev": v.Rev, "org_id": "u:b", "bu_id": "bu2"})
	p, ok := asProblem(err)
	if !ok || p.Code != CodeTodoFieldNotEdit {
		t.Fatalf("unit keys = %v", err)
	}
	fields, _ := p.Params["fields"].([]string)
	if len(fields) != 2 {
		t.Fatalf("fields = %v", fields)
	}
}

// B2 of round 4: the agent gets no buttons on an accepted hand-over either. The
// row is read-only to it, and a button that would be refused must not exist.
func TestTodoView_AgentSeesNoButtonsOnAnAcceptedHandOver(t *testing.T) {
	f := newTodoFixture(t)
	v := f.schedulable(t, "u:a", "u:a", "bu1", "handed over")
	f.act(t, "u:a", v.ID, todo.ActionTransfer, TodoActionInput{Reason: "goes to V", TargetUnit: "u:b/bu2"})
	f.act(t, "u:b", v.ID, todo.ActionAccept, TodoActionInput{})
	view, err := f.svc.TodoGet(context.Background(), "agent:a-1", v.ID)
	if err != nil {
		t.Fatalf("the agent cannot read the accepted row: %v", err)
	}
	if len(view.AllowedActions) != 0 {
		t.Fatalf("agent buttons on an accepted hand-over = %v", view.AllowedActions)
	}
	// The owner still gets the edit permission, because the detail opens its own
	// form from it (and the action bar filters it out).
	open := f.create(t, "u:a", "u:a", "bu1", "still open")
	hasEdit := false
	for _, action := range open.AllowedActions {
		if action == string(todo.ActionEdit) {
			hasEdit = true
		}
	}
	if !hasEdit {
		t.Fatalf("owner edit permission missing: %v", open.AllowedActions)
	}
}
