package service

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/todo"
)

func (f *todoFixture) create(t *testing.T, principal, org, bu, title string) *TodoView {
	t.Helper()
	view, err := f.svc.TodoCreate(context.Background(), principal, org, bu, TodoInput{Title: title, Problem: "the problem behind " + title})
	if err != nil {
		t.Fatalf("create %q: %v", title, err)
	}
	return view
}

// edit posts a raw edit with the row's current rev, which is what a client
// that just read the detail would send.
func (f *todoFixture) edit(t *testing.T, principal, id string, fields map[string]any) (*TodoView, error) {
	t.Helper()
	raw := map[string]any{}
	for k, v := range fields {
		raw[k] = v
	}
	if _, ok := raw["rev"]; !ok {
		row, err := f.repo.Load(context.Background(), id)
		if err != nil {
			return nil, err
		}
		raw["rev"] = row.Rev
	}
	return f.svc.TodoEdit(context.Background(), principal, id, raw)
}

func (f *todoFixture) act(t *testing.T, principal, id string, a todo.Action, in TodoActionInput) *TodoView {
	t.Helper()
	view, err := f.svc.TodoAct(context.Background(), principal, id, a, in)
	if err != nil {
		t.Fatalf("%s on %s: %v", a, id, err)
	}
	return view
}

// schedulable drives a fresh todo to "schedulable" the way a person must:
// triage, then schedule.
func (f *todoFixture) schedulable(t *testing.T, principal, org, bu, title string) *TodoView {
	t.Helper()
	v := f.create(t, principal, org, bu, title)
	v = f.act(t, principal, v.ID, todo.ActionTriage, TodoActionInput{})
	return f.act(t, principal, v.ID, todo.ActionSchedule, TodoActionInput{})
}

func wantCode(t *testing.T, err error, code string) {
	t.Helper()
	if err == nil {
		t.Fatalf("want %s, got nil", code)
	}
	p, ok := asProblem(err)
	if !ok || p.Code != code {
		t.Fatalf("want %s, got %v", code, err)
	}
}

func TestTodoCreate_QuickAdd(t *testing.T) {
	f := newTodoFixture(t)
	view := f.create(t, "u:a", "u:a", "bu1", "Slow search")
	if view.Number != 1 || view.Status != string(todo.StatusTriage) || view.Rev != 1 {
		t.Fatalf("quick add = number %d, status %s, rev %d", view.Number, view.Status, view.Rev)
	}
	if len(view.ChangeLog) != 1 || view.ChangeLog[0].Kind != "created" {
		t.Fatalf("first change = %+v", view.ChangeLog)
	}
	if view.Role != string(todo.RoleOwner) {
		t.Fatalf("creator role = %s", view.Role)
	}
}

func TestTodoCreate_BlankFieldsAreRejected(t *testing.T) {
	f := newTodoFixture(t)
	_, err := f.svc.TodoCreate(context.Background(), "u:a", "u:a", "bu1", TodoInput{Title: "  ", Problem: "x"})
	wantCode(t, err, CodeTodoField)
	_, err = f.svc.TodoCreate(context.Background(), "u:a", "u:a", "bu1", TodoInput{Title: "x", Problem: ""})
	wantCode(t, err, CodeTodoField)
	rows, _ := f.repo.All(context.Background(), map[string]any{"org_id": "u:a"})
	if len(rows) != 0 {
		t.Fatalf("a rejected create stored %d rows", len(rows))
	}
}

func TestTodoCreate_NumberNeverReused(t *testing.T) {
	f := newTodoFixture(t)
	first := f.create(t, "u:a", "u:a", "bu1", "one")
	second := f.create(t, "u:a", "u:a", "bu1", "two")
	if err := f.svc.TodoDelete(context.Background(), "u:a", second.ID); err != nil {
		t.Fatal(err)
	}
	third := f.create(t, "u:a", "u:a", "bu1", "three")
	if third.Number <= second.Number || second.Number <= first.Number {
		t.Fatalf("numbers ran backwards: %d %d %d", first.Number, second.Number, third.Number)
	}
}

func TestTodoCreate_NumberPerUnit(t *testing.T) {
	f := newTodoFixture(t)
	a := f.create(t, "u:a", "u:a", "bu1", "one")
	b := f.create(t, "u:b", "u:b", "bu2", "one")
	if a.Number != 1 || b.Number != 1 {
		t.Fatalf("each unit starts at 1: %d %d", a.Number, b.Number)
	}
}

func TestTodoCreate_FullForm(t *testing.T) {
	f := newTodoFixture(t)
	// FR-1: an assignee is a member of the unit, so the fixture joins first.
	if err := f.svc.TodoAddMember(context.Background(), "u:a", "u:a", "bu1", "u:kim"); err != nil {
		t.Fatal(err)
	}
	view, err := f.svc.TodoCreate(context.Background(), "u:a", "u:a", "bu1", TodoInput{
		Title: "Full", Problem: "form", Type: "bug", Source: "support", Assignee: "u:kim", Details: "steps",
	})
	if err != nil {
		t.Fatal(err)
	}
	if view.Type != "bug" || view.Source != "support" || view.Assignee != "u:kim" || view.Details != "steps" {
		t.Fatalf("full form lost a field: %+v", view.Todo)
	}
}

func TestTodoCreate_UnknownUnit(t *testing.T) {
	f := newTodoFixture(t)
	_, err := f.svc.TodoCreate(context.Background(), "u:a", "u:a", "nope", TodoInput{Title: "x", Problem: "y"})
	wantCode(t, err, CodeTodoNotFound)
}

func TestTodoCreate_OnlyOwnerMaySetRestricted(t *testing.T) {
	f := newTodoFixture(t)
	if err := f.svc.TodoAddMember(context.Background(), "u:a", "u:a", "bu1", "u:kim"); err != nil {
		t.Fatal(err)
	}
	_, err := f.svc.TodoCreate(context.Background(), "u:kim", "u:a", "bu1", TodoInput{Title: "x", Problem: "y", Restricted: true})
	wantCode(t, err, CodeTodoNotOwner)
}

func TestTodoEdit_AppendsChange(t *testing.T) {
	f := newTodoFixture(t)
	view := f.create(t, "u:a", "u:a", "bu1", "before")
	title := "after"
	edited, err := f.edit(t, "u:a", view.ID, map[string]any{"title": title})
	if err != nil {
		t.Fatal(err)
	}
	if edited.Title != "after" || edited.Rev != 2 {
		t.Fatalf("edit = %q rev %d", edited.Title, edited.Rev)
	}
	last := edited.ChangeLog[len(edited.ChangeLog)-1]
	if last.Kind != "edit" {
		t.Fatalf("last change kind = %s", last.Kind)
	}
	detail := last.Detail
	if detail["from"].(map[string]any)["title"] != "before" || detail["to"].(map[string]any)["title"] != "after" {
		t.Fatalf("edit change does not carry both sides: %+v", detail)
	}
}

func TestTodoEdit_BlankTitleIsRejected(t *testing.T) {
	f := newTodoFixture(t)
	view := f.create(t, "u:a", "u:a", "bu1", "before")
	blank := "  "
	_, err := f.edit(t, "u:a", view.ID, map[string]any{"title": blank})
	wantCode(t, err, CodeTodoField)
	got, _ := f.repo.Load(context.Background(), view.ID)
	if got.Title != "before" || got.Rev != 1 {
		t.Fatalf("a rejected edit moved the row: %+v", got)
	}
}

func TestTodoDelete_KeepsHistoryByNumber(t *testing.T) {
	f := newTodoFixture(t)
	view := f.create(t, "u:a", "u:a", "bu1", "gone")
	if err := f.svc.TodoDelete(context.Background(), "u:a", view.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.TodoGet(context.Background(), "u:a", view.ID); err == nil {
		t.Fatal("a deleted todo must not be readable as a live one")
	}
	rows, err := f.svc.TodoHistory(context.Background(), "u:a", view.ID, "")
	if err != nil {
		t.Fatalf("history after delete: %v", err)
	}
	if len(rows) < 2 {
		t.Fatalf("history rows = %d", len(rows))
	}
	page, err := f.svc.TodoList(context.Background(), "u:a", "u:a", "bu1", todo.Filter{}, todo.SortDefault)
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 0 {
		t.Fatalf("a deleted todo is still listed (%d)", page.Total)
	}
}

func TestTodoAct_ManualTriageThenDecide(t *testing.T) {
	f := newTodoFixture(t)
	cases := []struct {
		a    todo.Action
		in   TodoActionInput
		want todo.Status
	}{
		{todo.ActionSchedule, TodoActionInput{}, todo.StatusSchedulable},
		{todo.ActionDefer, TodoActionInput{Reason: "later", ReviewCondition: "when Q3 starts"}, todo.StatusDeferred},
		{todo.ActionDecline, TodoActionInput{Reason: "not ours"}, todo.StatusDeclined},
		{todo.ActionMerge, TodoActionInput{}, todo.StatusMerged},
	}
	for _, c := range cases {
		target := f.create(t, "u:a", "u:a", "bu1", "merge target")
		v := f.create(t, "u:a", "u:a", "bu1", "decide "+string(c.a))
		v = f.act(t, "u:a", v.ID, todo.ActionTriage, TodoActionInput{})
		in := c.in
		if c.a == todo.ActionMerge {
			in.TargetNumber = target.Number
		}
		v = f.act(t, "u:a", v.ID, c.a, in)
		if v.Status != string(c.want) {
			t.Fatalf("%s -> %s, want %s", c.a, v.Status, c.want)
		}
	}
}

func TestTodoAct_IllegalTransitionKeepsRev(t *testing.T) {
	f := newTodoFixture(t)
	v := f.create(t, "u:a", "u:a", "bu1", "still in triage")
	_, err := f.svc.TodoAct(context.Background(), "u:a", v.ID, todo.ActionDefer, TodoActionInput{Reason: "x", ReviewCondition: "y"})
	wantCode(t, err, CodeTodoIllegal)
	got, _ := f.repo.Load(context.Background(), v.ID)
	if got.Rev != v.Rev || got.Status != v.Status {
		t.Fatalf("a refused transition moved the row: rev %d status %s", got.Rev, got.Status)
	}
	if len(got.ChangeLog) != 1 {
		t.Fatalf("a refused transition wrote %d changes", len(got.ChangeLog))
	}
}

// AC-13: the refusal must be the permission answer, not a state answer, even
// when the state would also refuse.
func TestTodoAct_AuthorizationBeforeState(t *testing.T) {
	f := newTodoFixture(t)
	v := f.create(t, "u:a", "u:a", "bu1", "agent tries")
	_, err := f.svc.TodoAct(context.Background(), "agent:x", v.ID, todo.ActionSchedule, TodoActionInput{})
	wantCode(t, err, CodeAgentNotAllowed)
	if err := f.svc.TodoAddMember(context.Background(), "u:a", "u:a", "bu1", "u:kim"); err != nil {
		t.Fatal(err)
	}
	_, err = f.svc.TodoAct(context.Background(), "u:kim", v.ID, todo.ActionSchedule, TodoActionInput{})
	wantCode(t, err, CodeTodoNotOwner)
}

func TestTodoAct_RequiredReasonAndCondition(t *testing.T) {
	f := newTodoFixture(t)
	v := f.act(t, "u:a", f.create(t, "u:a", "u:a", "bu1", "defer me").ID, todo.ActionTriage, TodoActionInput{})
	_, err := f.svc.TodoAct(context.Background(), "u:a", v.ID, todo.ActionDefer, TodoActionInput{Reason: "later"})
	p, _ := asProblem(err)
	if err == nil || p == nil || p.Code != CodeTodoReason || p.Params["field"] != "review_condition" {
		t.Fatalf("missing review condition: %v", err)
	}
	d := f.act(t, "u:a", v.ID, todo.ActionDefer, TodoActionInput{Reason: "later", ReviewCondition: "when Q3 starts"})
	if d.Deferral == nil || d.Deferral.ReviewCondition != "when Q3 starts" {
		t.Fatalf("deferral = %+v", d.Deferral)
	}
	_, err = f.svc.TodoAct(context.Background(), "u:a", d.ID, todo.ActionReopen, TodoActionInput{})
	wantCode(t, err, CodeTodoReason)
	r := f.act(t, "u:a", d.ID, todo.ActionReopen, TodoActionInput{Reason: "budget landed"})
	if r.Status != string(todo.StatusTriage) {
		t.Fatalf("reopen -> %s", r.Status)
	}
}

func TestTodoAct_SuggestionNeedsEvidenceAndOnlyTriages(t *testing.T) {
	f := newTodoFixture(t)
	v := f.create(t, "u:a", "u:a", "bu1", "suggest me")
	_, err := f.svc.TodoAct(context.Background(), "agent:x", v.ID, todo.ActionSuggest, TodoActionInput{Rationale: "dup"})
	wantCode(t, err, CodeTodoField)
	got := f.act(t, "agent:x", v.ID, todo.ActionSuggest, TodoActionInput{
		Rationale: "looks like #4", Evidence: []todo.Evidence{{Kind: "url", Ref: "https://example.test/4"}},
	})
	if got.Status != string(todo.StatusTriaged) {
		t.Fatalf("an agent suggestion moved it to %s", got.Status)
	}
	if len(got.Suggestions) != 1 || got.Suggestions[0].By != "agent:x" {
		t.Fatalf("suggestion not stored: %+v", got.Suggestions)
	}
}

func TestTodoAct_DecisionAdoptsSuggestion(t *testing.T) {
	f := newTodoFixture(t)
	v := f.create(t, "u:a", "u:a", "bu1", "adopt me")
	f.act(t, "agent:x", v.ID, todo.ActionSuggest, TodoActionInput{Rationale: "do it", Evidence: []todo.Evidence{{Ref: "https://x"}}})
	d := f.act(t, "u:a", v.ID, todo.ActionSchedule, TodoActionInput{})
	if len(d.Suggestions) != 1 || !d.Suggestions[0].Adopted {
		t.Fatalf("the decision did not adopt the suggestion: %+v", d.Suggestions)
	}
	var decision *store.TodoChange
	for i := range d.ChangeLog {
		if d.ChangeLog[i].Kind == "decision" {
			decision = &d.ChangeLog[i]
		}
	}
	if decision == nil || decision.Detail["adopted"] == nil {
		t.Fatalf("decision record misses the adopted sequence: %+v", decision)
	}
}

func TestTodoRequestTriage_Dedup(t *testing.T) {
	f := newTodoFixture(t)
	v := f.create(t, "u:a", "u:a", "bu1", "ask twice")
	f.act(t, "u:a", v.ID, todo.ActionTriage, TodoActionInput{})
	d := f.act(t, "u:a", v.ID, todo.ActionDefer, TodoActionInput{Reason: "later", ReviewCondition: "later"})
	f.act(t, "u:a", d.ID, todo.ActionReopen, TodoActionInput{Reason: "again"})
	f.act(t, "u:a", d.ID, todo.ActionTriage, TodoActionInput{})
	f.act(t, "u:a", d.ID, todo.ActionDefer, TodoActionInput{Reason: "later", ReviewCondition: "later"})
	second := f.act(t, "u:a", d.ID, todo.ActionReopen, TodoActionInput{Reason: "again"})
	if second.Triage == nil || !second.Triage.Open {
		t.Fatalf("triage request = %+v", second.Triage)
	}
	page, err := f.svc.TodoList(context.Background(), "u:a", "u:a", "bu1", todo.Filter{View: todo.ViewTriage}, todo.SortDefault)
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 1 {
		t.Fatalf("the triage view carries %d rows, want 1", page.Total)
	}
}

func TestTodoMerge_CandidateThenConfirm(t *testing.T) {
	f := newTodoFixture(t)
	target := f.create(t, "u:a", "u:a", "bu1", "canonical")
	source := f.create(t, "u:a", "u:a", "bu1", "duplicate")
	f.act(t, "agent:x", source.ID, todo.ActionCandidate, TodoActionInput{TargetNumber: target.Number, Rationale: "same report"})
	candidate := f.act(t, "u:a", source.ID, todo.ActionTriage, TodoActionInput{})
	if candidate.MergeCandidate == nil || candidate.MergeCandidate.TargetNumber != target.Number {
		t.Fatalf("candidate = %+v", candidate.MergeCandidate)
	}
	merged := f.act(t, "u:a", source.ID, todo.ActionMerge, TodoActionInput{TargetNumber: target.Number})
	if merged.Status != string(todo.StatusMerged) || merged.MergedInto == nil || merged.MergedInto.ID != target.ID {
		t.Fatalf("merged = %s into %+v", merged.Status, merged.MergedInto)
	}
	got, _ := f.svc.TodoGet(context.Background(), "u:a", target.ID)
	if len(got.MergedFrom) != 1 || got.MergedFrom[0].Number != source.Number {
		t.Fatalf("target merged_from = %+v", got.MergedFrom)
	}
}

func TestTodoMerge_DirectWithoutCandidate(t *testing.T) {
	f := newTodoFixture(t)
	target := f.create(t, "u:a", "u:a", "bu1", "canonical")
	source := f.create(t, "u:a", "u:a", "bu1", "duplicate")
	f.act(t, "u:a", source.ID, todo.ActionTriage, TodoActionInput{})
	merged := f.act(t, "u:a", source.ID, todo.ActionMerge, TodoActionInput{TargetNumber: target.Number})
	if merged.Status != string(todo.StatusMerged) {
		t.Fatalf("direct merge = %s", merged.Status)
	}
}

func TestTodoHistory_DescendingAndRefs(t *testing.T) {
	f := newTodoFixture(t)
	v := f.create(t, "u:a", "u:a", "bu1", "history")
	f.act(t, "u:a", v.ID, todo.ActionTriage, TodoActionInput{})
	rows, err := f.svc.TodoHistory(context.Background(), "u:a", v.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) < 2 || rows[0].Seq <= rows[len(rows)-1].Seq {
		t.Fatalf("history is not newest first: %+v", rows)
	}
	if _, err := f.svc.TodoHistory(context.Background(), "u:a", v.ID, "999"); err == nil {
		t.Fatal("an unrelated reference must not resolve")
	}
}

func TestTodoList_PageSizeIsCapped(t *testing.T) {
	f := newTodoFixture(t)
	for i := 0; i < 3; i++ {
		f.create(t, "u:a", "u:a", "bu1", "row")
	}
	page, err := f.svc.TodoList(context.Background(), "u:a", "u:a", "bu1", todo.Filter{Limit: 9999}, todo.SortDefault)
	if err != nil {
		t.Fatal(err)
	}
	if page.Limit != todo.MaxLimit {
		t.Fatalf("limit = %d, want %d", page.Limit, todo.MaxLimit)
	}
	page, err = f.svc.TodoList(context.Background(), "u:a", "u:a", "bu1", todo.Filter{Keyword: "ROW"}, todo.SortDefault)
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 3 {
		t.Fatalf("search returned %d, want 3", page.Total)
	}
}

func TestTodoStats_RestrictedHiddenAndEqualToTheList(t *testing.T) {
	f := newTodoFixture(t)
	f.create(t, "u:a", "u:a", "bu1", "public")
	secret, err := f.svc.TodoCreate(context.Background(), "u:a", "u:a", "bu1", TodoInput{Title: "secret", Problem: "p", Restricted: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.svc.TodoAddMember(context.Background(), "u:a", "u:a", "bu1", "u:kim"); err != nil {
		t.Fatal(err)
	}
	stats, err := f.svc.TodoStats(context.Background(), "u:kim", "u:a", "bu1")
	if err != nil {
		t.Fatal(err)
	}
	if stats.Total != 1 {
		t.Fatalf("a member counted %d, want 1", stats.Total)
	}
	if _, err := f.svc.TodoGet(context.Background(), "u:kim", secret.ID); err == nil {
		t.Fatal("a member read a restricted todo")
	}
	ownerStats, err := f.svc.TodoStats(context.Background(), "u:a", "u:a", "bu1")
	if err != nil {
		t.Fatal(err)
	}
	if ownerStats.Total != 2 {
		t.Fatalf("the owner counted %d, want 2", ownerStats.Total)
	}
	// The four dimensions are grouped on the server, not derived from a full
	// scan: the counts must still add up.
	if ownerStats.ByStatus[string(todo.StatusTriage)] != 2 {
		t.Fatalf("by_status = %v", ownerStats.ByStatus)
	}
	sum := 0
	for _, n := range ownerStats.ByStatus {
		sum += n
	}
	if sum != ownerStats.Total {
		t.Fatalf("status buckets add up to %d, total is %d", sum, ownerStats.Total)
	}
}

func TestTodoConcurrentDecision_OneWins(t *testing.T) {
	f := newTodoFixture(t)
	v := f.create(t, "u:a", "u:a", "bu1", "race")
	f.act(t, "u:a", v.ID, todo.ActionTriage, TodoActionInput{})
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, errs[i] = f.svc.TodoAct(context.Background(), "u:a", v.ID, todo.ActionSchedule, TodoActionInput{})
		}(i)
	}
	wg.Wait()
	okCount := 0
	for _, err := range errs {
		if err == nil {
			okCount++
			continue
		}
		var p *Problem
		if !errors.As(err, &p) || p.Code != CodeTodoStateChanged {
			t.Fatalf("loser error = %v", err)
		}
	}
	if okCount != 1 {
		t.Fatalf("%d decisions succeeded, want 1", okCount)
	}
	got, _ := f.repo.Load(context.Background(), v.ID)
	statusRows := 0
	for _, c := range got.ChangeLog {
		if c.Kind == "status" {
			statusRows++
		}
	}
	if statusRows != 2 { // triage + the winning schedule, not the loser's
		t.Fatalf("status rows = %d, want 2", statusRows)
	}
}

func TestTodoConcurrentCreate_UniqueNumbers(t *testing.T) {
	f := newTodoFixture(t)
	const n = 20
	var wg sync.WaitGroup
	numbers := make(chan int, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			view, err := f.svc.TodoCreate(context.Background(), "u:a", "u:a", "bu1", TodoInput{Title: "row", Problem: "p"})
			if err == nil {
				numbers <- view.Number
			}
		}()
	}
	wg.Wait()
	close(numbers)
	seen := map[int]bool{}
	for num := range numbers {
		if seen[num] {
			t.Fatalf("number %d was handed out twice", num)
		}
		seen[num] = true
	}
	if len(seen) != n {
		t.Fatalf("%d rows created, want %d", len(seen), n)
	}
}

func TestTodoChangeRegister_OnePerStatusChange(t *testing.T) {
	f := newTodoFixture(t)
	v := f.create(t, "u:a", "u:a", "bu1", "cycles")
	transitions := 0
	for i := 0; i < 10; i++ {
		f.act(t, "u:a", v.ID, todo.ActionTriage, TodoActionInput{})
		transitions++
		f.act(t, "u:a", v.ID, todo.ActionDefer, TodoActionInput{Reason: "later", ReviewCondition: "later"})
		transitions++
		f.act(t, "u:a", v.ID, todo.ActionReopen, TodoActionInput{Reason: "again"})
		transitions++
	}
	got, _ := f.repo.Load(context.Background(), v.ID)
	rows := 0
	for _, c := range got.ChangeLog {
		if c.Kind == "status" {
			rows++
			if c.From == "" || c.To == "" || c.Actor == "" || c.At.IsZero() {
				t.Fatalf("incomplete status row: %+v", c)
			}
		}
	}
	if rows != transitions {
		t.Fatalf("status rows = %d, transitions = %d", rows, transitions)
	}
}

func TestTodoChangeKinds_AreAllRecordedWithActorAndTime(t *testing.T) {
	f := newTodoFixture(t)
	v := f.create(t, "u:a", "u:a", "bu1", "kinds")
	f.act(t, "agent:x", v.ID, todo.ActionSuggest, TodoActionInput{Rationale: "r", Evidence: []todo.Evidence{{Ref: "https://x"}}})
	f.act(t, "u:a", v.ID, todo.ActionRestrict, TodoActionInput{Restricted: boolPtr(true), Reason: "sensitive"})
	f.act(t, "u:a", v.ID, todo.ActionSchedule, TodoActionInput{})
	got, _ := f.repo.Load(context.Background(), v.ID)
	kinds := map[string]bool{}
	for _, c := range got.ChangeLog {
		kinds[c.Kind] = true
		if c.Actor == "" || c.At.IsZero() {
			t.Fatalf("change without actor/time: %+v", c)
		}
	}
	for _, want := range []string{"created", "suggestion", "restriction", "status", "decision"} {
		if !kinds[want] {
			t.Fatalf("kind %s missing from %v", want, kinds)
		}
	}
	if !got.Restricted {
		t.Fatal("restrict did not set the flag")
	}
}

func boolPtr(b bool) *bool { return &b }

// F3: a merge is the triaged -> merged edge, not a second write path. Any other
// status is refused by the machine and leaves rev and the log alone (FR-3,
// AC-10).
func TestTodoMerge_OnlyFromTriaged(t *testing.T) {
	f := newTodoFixture(t)
	target := f.create(t, "u:a", "u:a", "bu1", "canonical")
	for _, from := range []todo.Status{todo.StatusTriage, todo.StatusDeferred, todo.StatusDeclined, todo.StatusDone} {
		source := f.create(t, "u:a", "u:a", "bu1", "from "+string(from))
		row, _ := f.repo.Load(context.Background(), source.ID)
		row.Status = string(from)
		f.repo.todos[source.ID] = *row
		before := clone(*row)
		_, err := f.svc.TodoAct(context.Background(), "u:a", source.ID, todo.ActionMerge, TodoActionInput{TargetNumber: target.Number})
		wantCode(t, err, CodeTodoIllegal)
		after, _ := f.repo.Load(context.Background(), source.ID)
		if after.Rev != before.Rev || after.Status != before.Status || len(after.ChangeLog) != len(before.ChangeLog) {
			t.Fatalf("a refused merge from %s moved the row: rev %d->%d status %s->%s", from, before.Rev, after.Rev, before.Status, after.Status)
		}
	}
	got, _ := f.svc.TodoGet(context.Background(), "u:a", target.ID)
	if len(got.MergedFrom) != 0 || got.Status != string(todo.StatusTriage) {
		t.Fatalf("a refused merge still wrote the target: %+v", got.MergedFrom)
	}
}

// F6: a member (neither owner nor triage) asks for triage; the request lands in
// the triage queue as one row, and the status does not move (FR-4, AC-17).
func TestTodoRequestTriage_MemberFilesOneRow(t *testing.T) {
	f := newTodoFixture(t)
	if err := f.svc.TodoAddMember(context.Background(), "u:a", "u:a", "bu1", "u:kim"); err != nil {
		t.Fatal(err)
	}
	v := f.create(t, "u:a", "u:a", "bu1", "member asks")
	first := f.act(t, "u:kim", v.ID, todo.ActionRequestTriage, TodoActionInput{})
	if first.Status != string(todo.StatusTriage) {
		t.Fatalf("a request moved the todo to %s", first.Status)
	}
	if first.Triage == nil || !first.Triage.Open || first.Triage.RequestedBy != "u:kim" {
		t.Fatalf("triage request = %+v", first.Triage)
	}
	if !strings.Contains(strings.Join(first.AllowedActions, ","), string(todo.ActionRequestTriage)) {
		t.Fatalf("the member sees no request entry: %v", first.AllowedActions)
	}
	second := f.act(t, "u:kim", v.ID, todo.ActionRequestTriage, TodoActionInput{})
	if second.Status != string(todo.StatusTriage) || second.Rev != first.Rev+1 {
		t.Fatalf("a repeat request = %s rev %d", second.Status, second.Rev)
	}
	queue, err := f.svc.TodoList(context.Background(), "u:a", "u:a", "bu1", todo.Filter{View: todo.ViewTriage}, todo.SortDefault)
	if err != nil {
		t.Fatal(err)
	}
	if queue.Total != 1 {
		t.Fatalf("the triage queue has %d rows, want 1", queue.Total)
	}
	row, _ := f.repo.Load(context.Background(), v.ID)
	found := 0
	for _, c := range row.ChangeLog {
		if c.Action == string(todo.ActionRequestTriage) {
			found++
		}
	}
	if found != 2 {
		t.Fatalf("requests logged = %d, want 2", found)
	}
}

// F12 / FR-1: the assignee is a note, but it still has to name somebody in the
// unit. A stranger is a field error, not a silently stored id.
func TestTodoAssignee_MustBeAUnitMember(t *testing.T) {
	f := newTodoFixture(t)
	_, err := f.svc.TodoCreate(context.Background(), "u:a", "u:a", "bu1", TodoInput{Title: "x", Problem: "y", Assignee: "u:ghost"})
	p, ok := asProblem(err)
	if !ok || p.Code != CodeTodoField || p.Params["field"] != "assignee" {
		t.Fatalf("create with a stranger = %v", err)
	}
	if err := f.svc.TodoAddMember(context.Background(), "u:a", "u:a", "bu1", "u:kim"); err != nil {
		t.Fatal(err)
	}
	v, err := f.svc.TodoCreate(context.Background(), "u:a", "u:a", "bu1", TodoInput{Title: "x", Problem: "y", Assignee: "u:kim"})
	if err != nil || v.Assignee != "u:kim" {
		t.Fatalf("create with a member = %v %q", err, v.Assignee)
	}
	ghost := "u:ghost"
	_, err = f.edit(t, "u:a", v.ID, map[string]any{"assignee": ghost})
	p, ok = asProblem(err)
	if !ok || p.Code != CodeTodoField || p.Params["field"] != "assignee" {
		t.Fatalf("edit to a stranger = %v", err)
	}
	owner := "u:a"
	edited, err := f.edit(t, "u:a", v.ID, map[string]any{"assignee": owner})
	if err != nil || edited.Assignee != "u:a" {
		t.Fatalf("edit to the owner = %v %q", err, edited.Assignee)
	}
}

// F21: the service-level tally must count the archive itself, not rely on the
// pure domain being called somewhere else.
func TestTodoStats_CountsTheArchive(t *testing.T) {
	f := newTodoFixture(t)
	open := f.create(t, "u:a", "u:a", "bu1", "open")
	archivedA := f.create(t, "u:a", "u:a", "bu1", "old a")
	archivedB := f.create(t, "u:a", "u:a", "bu1", "old b")
	for _, v := range []*TodoView{archivedA, archivedB} {
		row, _ := f.repo.Load(context.Background(), v.ID)
		row.Status = string(todo.StatusArchived)
		f.repo.todos[v.ID] = *row
	}
	stats, err := f.svc.TodoStats(context.Background(), "u:a", "u:a", "bu1")
	if err != nil {
		t.Fatal(err)
	}
	if stats.Archived != 2 || stats.ByStatus[string(todo.StatusArchived)] != 2 {
		t.Fatalf("archived=%d by_status=%v", stats.Archived, stats.ByStatus)
	}
	if stats.Total != 3 || stats.ByStatus[string(todo.StatusTriage)] != 1 || open.Status != string(todo.StatusTriage) {
		t.Fatalf("total=%d by_status=%v", stats.Total, stats.ByStatus)
	}
	// The default list leaves them out; the tally is what includes them.
	page, err := f.svc.TodoList(context.Background(), "u:a", "u:a", "bu1", todo.Filter{}, todo.SortDefault)
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 1 {
		t.Fatalf("default list = %d, want 1", page.Total)
	}
}

// AC-25/48: an accepted row is renumbered in the target unit, and the source
// number still resolves — through origin.*, not through the target's numbering.
func TestTodoGetByNumber_ResolvesTheOriginAfterARenumber(t *testing.T) {
	f := newTodoFixture(t)
	var last *TodoView
	for i := 0; i < 7; i++ {
		last = f.create(t, "u:a", "u:a", "bu1", "a row")
	}
	// The target already has three rows, so the accepted one lands on number 4
	// while its origin number stays 7: the two must not be the same number, or
	// this test cannot tell the origin branch from the current-number one.
	for i := 0; i < 3; i++ {
		f.create(t, "u:b", "u:b", "bu2", "b row")
	}
	f.act(t, "u:a", last.ID, todo.ActionTransfer, TodoActionInput{Reason: "x", TargetUnit: "u:b/bu2"})
	accepted := f.act(t, "u:b", last.ID, todo.ActionAccept, TodoActionInput{})
	if accepted.Number != 4 || accepted.Origin == nil || accepted.Origin.Number != 7 {
		t.Fatalf("accept did not renumber: number=%d origin=%+v", accepted.Number, accepted.Origin)
	}

	// The target reads it by the number it now has.
	if _, err := f.svc.TodoGetByNumber(context.Background(), "u:b", "u:b", "bu2", 4); err != nil {
		t.Fatalf("target by-number 4: %v", err)
	}
	// The source still reads it by the number it had, read-only.
	origin, err := f.svc.TodoGetByNumber(context.Background(), "u:a", "u:a", "bu1", 7)
	if err != nil {
		t.Fatalf("source by-number 7: %v", err)
	}
	if origin.Number != 4 {
		t.Fatalf("source view = number %d, want the target's 4", origin.Number)
	}
	if len(origin.AllowedActions) != 0 {
		t.Fatalf("the source keeps buttons on an accepted row: %v", origin.AllowedActions)
	}
	// And nobody else resolves that number.
	if _, err := f.svc.TodoGetByNumber(context.Background(), "u:c", "u:c", "bu3", 7); err == nil {
		t.Fatal("an unrelated unit resolved the source number")
	}
}

// AC-7: a delete takes the row out of the list, but its number still answers so
// the change record (created + deleted, with who and when) stays reachable.
func TestTodoGetByNumber_DeletedStaysTraceable(t *testing.T) {
	f := newTodoFixture(t)
	v := f.create(t, "u:a", "u:a", "bu1", "trace the delete")
	if err := f.svc.TodoDelete(context.Background(), "u:a", v.ID); err != nil {
		t.Fatal(err)
	}
	page, err := f.svc.TodoList(context.Background(), "u:a", "u:a", "bu1", todo.Filter{}, todo.SortDefault)
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 0 {
		t.Fatalf("a deleted row is still listed (%d)", page.Total)
	}
	if _, err := f.svc.TodoGet(context.Background(), "u:a", v.ID); err == nil {
		t.Fatal("the detail route still serves a deleted row")
	}
	got, err := f.svc.TodoGetByNumber(context.Background(), "u:a", "u:a", "bu1", v.Number)
	if err != nil {
		t.Fatalf("by-number lost the deleted row: %v", err)
	}
	if got.DeletedAt == nil || got.Status != v.Status {
		t.Fatalf("by-number = deleted %v status %s", got.DeletedAt, got.Status)
	}
	kinds := map[string]bool{}
	for _, c := range got.ChangeLog {
		kinds[c.Kind] = true
		if c.Actor == "" || c.At.IsZero() {
			t.Fatalf("a change record lost its actor or time: %+v", c)
		}
	}
	if !kinds["created"] || !kinds["edit"] {
		t.Fatalf("the record after a delete = %v", kinds)
	}
	if len(got.AllowedActions) != 0 {
		t.Fatalf("a deleted row offers buttons: %v", got.AllowedActions)
	}
}
