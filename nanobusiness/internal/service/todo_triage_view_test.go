package service

import (
	"context"
	"testing"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/todo"
)

// AC-34: the triage view means "somebody asked for triage", not "the request is
// still unanswered". Confirming triage closes the request (Triage.Open=false)
// but must leave the row in the view; the view's count is then 2 new + 3
// already triaged = 5.
func TestTodoList_TriageViewCountsRequestsNotAnswers(t *testing.T) {
	f := newTodoFixture(t)
	ids := make([]string, 0, 5)
	for i := 0; i < 5; i++ {
		v := f.create(t, "u:a", "u:a", "bu1", "row "+string(rune('a'+i)))
		f.act(t, "u:a", v.ID, todo.ActionRequestTriage, TodoActionInput{})
		ids = append(ids, v.ID)
	}
	for _, id := range ids[:3] {
		f.act(t, "u:a", id, todo.ActionTriage, TodoActionInput{})
	}
	page, err := f.svc.TodoList(context.Background(), "u:a", "u:a", "bu1", todo.Filter{View: todo.ViewTriage}, todo.SortDefault)
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 5 || len(page.Todos) != 5 {
		t.Fatalf("triage view = %d rows, total %d, want 5", len(page.Todos), page.Total)
	}
	statuses := map[string]int{}
	for _, row := range page.Todos {
		statuses[row.Status]++
		row2, _ := f.repo.Load(context.Background(), row.ID)
		if row2.Triage == nil || row2.Triage.RequestedBy == "" {
			t.Fatalf("a triage-view row lost its request: %+v", row2.Triage)
		}
	}
	if statuses[string(todo.StatusTriage)] != 2 || statuses[string(todo.StatusTriaged)] != 3 {
		t.Fatalf("the view filtered by status: %+v", statuses)
	}
	// The default view still excludes nothing on triage grounds; sanity: all 5
	// are there too.
	all, err := f.svc.TodoList(context.Background(), "u:a", "u:a", "bu1", todo.Filter{}, todo.SortDefault)
	if err != nil || all.Total != 5 {
		t.Fatalf("default view = %v %d", err, all.Total)
	}
}
