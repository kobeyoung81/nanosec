package service

import (
	"context"
	"testing"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/todo"
)

func TestTodoRole_CreatorIsOwner(t *testing.T) {
	f := newTodoFixture(t)
	v := f.create(t, "u:a", "u:a", "bu1", "owner decides")
	got := f.act(t, "u:a", v.ID, todo.ActionTriage, TodoActionInput{})
	if got.Role != string(todo.RoleOwner) {
		t.Fatalf("role = %s", got.Role)
	}
}

func TestTodoRole_FirstMemberCannotDecide(t *testing.T) {
	f := newTodoFixture(t)
	if err := f.svc.TodoAddMember(context.Background(), "u:a", "u:a", "bu1", "u:kim"); err != nil {
		t.Fatal(err)
	}
	v := f.create(t, "u:kim", "u:a", "bu1", "member adds")
	if v.Role != string(todo.RoleMember) {
		t.Fatalf("a new member is %s", v.Role)
	}
	f.act(t, "u:a", v.ID, todo.ActionTriage, TodoActionInput{})
	_, err := f.svc.TodoAct(context.Background(), "u:kim", v.ID, todo.ActionSchedule, TodoActionInput{})
	wantCode(t, err, CodeTodoNotOwner)
}

func TestTodoAssigneeGrantsNothing(t *testing.T) {
	f := newTodoFixture(t)
	if err := f.svc.TodoAddMember(context.Background(), "u:a", "u:a", "bu1", "u:kim"); err != nil {
		t.Fatal(err)
	}
	view, err := f.svc.TodoCreate(context.Background(), "u:a", "u:a", "bu1", TodoInput{Title: "x", Problem: "y", Assignee: "u:kim"})
	if err != nil {
		t.Fatal(err)
	}
	f.act(t, "u:a", view.ID, todo.ActionTriage, TodoActionInput{})
	_, err = f.svc.TodoAct(context.Background(), "u:kim", view.ID, todo.ActionSchedule, TodoActionInput{})
	wantCode(t, err, CodeTodoNotOwner)
}

func TestTodoUnits_MemberScopeAndRemoval(t *testing.T) {
	f := newTodoFixture(t)
	if err := f.svc.TodoAddMember(context.Background(), "u:a", "u:a", "bu1", "u:kim"); err != nil {
		t.Fatal(err)
	}
	units, err := f.svc.TodoUnits(context.Background(), "u:kim")
	if err != nil {
		t.Fatal(err)
	}
	if len(units) != 1 || units[0].BUID != "bu1" || units[0].Role != string(todo.RoleMember) || units[0].Name != "Unit One" {
		t.Fatalf("member units = %+v", units)
	}
	if err := f.svc.TodoRemoveMember(context.Background(), "u:a", "u:a", "bu1", "u:kim"); err != nil {
		t.Fatal(err)
	}
	units, err = f.svc.TodoUnits(context.Background(), "u:kim")
	if err != nil {
		t.Fatal(err)
	}
	if len(units) != 0 {
		t.Fatalf("a removed member still sees %+v", units)
	}
	if _, err := f.svc.TodoList(context.Background(), "u:kim", "u:a", "bu1", todo.Filter{}, todo.SortDefault); err == nil {
		t.Fatal("a removed member can still list the backlog")
	}
}

func TestTodoMembers_CreatorCannotBeRemoved(t *testing.T) {
	f := newTodoFixture(t)
	err := f.svc.TodoRemoveMember(context.Background(), "u:a", "u:a", "bu1", "u:a")
	wantCode(t, err, CodeTodoMember)
	err = f.svc.TodoAddMember(context.Background(), "u:a", "u:a", "bu1", "u:a")
	wantCode(t, err, CodeTodoMember)
}

func TestTodoMembers_TriageSeat(t *testing.T) {
	f := newTodoFixture(t)
	if err := f.svc.TodoAddMember(context.Background(), "u:a", "u:a", "bu1", "u:kim"); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.TodoSetTriage(context.Background(), "u:a", "u:a", "bu1", "u:kim", true); err != nil {
		t.Fatal(err)
	}
	secret, err := f.svc.TodoCreate(context.Background(), "u:a", "u:a", "bu1", TodoInput{Title: "secret", Problem: "p", Restricted: true})
	if err != nil {
		t.Fatal(err)
	}
	got, err := f.svc.TodoGet(context.Background(), "u:kim", secret.ID)
	if err != nil {
		t.Fatalf("the triage seat must see a restricted todo: %v", err)
	}
	if got.Role != string(todo.RoleTriage) {
		t.Fatalf("role = %s", got.Role)
	}
	// FR-10: confirming triage is the owner's move; the triage seat files a
	// suggestion instead, and that suggestion is what advances the row.
	_, err = f.svc.TodoAct(context.Background(), "u:kim", secret.ID, todo.ActionTriage, TodoActionInput{})
	wantCode(t, err, CodeTodoNotOwner)
	suggested := f.act(t, "u:kim", secret.ID, todo.ActionSuggest, TodoActionInput{
		SuggestedAction: "schedule", Rationale: "one-off", Evidence: []todo.Evidence{{Kind: "url", Ref: "https://example.test/issue/1"}},
	})
	if suggested.Status != string(todo.StatusTriaged) {
		t.Fatalf("the triage suggestion left the row %s", suggested.Status)
	}
	_, err = f.svc.TodoAct(context.Background(), "u:kim", secret.ID, todo.ActionSchedule, TodoActionInput{})
	wantCode(t, err, CodeTodoNotOwner)

	// Revoking the seat takes the restricted view away immediately.
	if err := f.svc.TodoSetTriage(context.Background(), "u:a", "u:a", "bu1", "u:kim", false); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.TodoGet(context.Background(), "u:kim", secret.ID); err == nil {
		t.Fatal("a plain member still reads the restricted todo")
	}
}

func TestTodoMembers_OnlyAUserIDIsAMember(t *testing.T) {
	f := newTodoFixture(t)
	for _, bad := range []string{"", "kim@example.test", "agent:x", "u:"} {
		if err := f.svc.TodoAddMember(context.Background(), "u:a", "u:a", "bu1", bad); err == nil {
			t.Fatalf("member %q was accepted", bad)
		}
	}
	if err := f.svc.TodoAddMember(context.Background(), "u:a", "u:a", "bu1", "u:kim"); err != nil {
		t.Fatalf("a user id was refused: %v", err)
	}
}

func TestTodoMembers_ListCarriesTheImplicitOwner(t *testing.T) {
	f := newTodoFixture(t)
	rows, err := f.svc.TodoMembers(context.Background(), "u:a", "u:a", "bu1")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Principal != "u:a" || !rows[0].IsOwner {
		t.Fatalf("member list = %+v", rows)
	}
}
