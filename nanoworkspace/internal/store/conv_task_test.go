package store

import (
	"context"
	"testing"
	"time"

	"github.com/kobeyoung81/nanosec/nanoworkspace/internal/goal"
)

// One topic, one task: the first claim wins, and only its holder can release it.
func TestTopicTaskRefIsFirstComeFirstServed(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	ch := newChannel(t, st, "agent-a")
	topic := newTopic(t, st, ch.ID)

	set, err := st.SetTaskRef(ctx, topic.ID, "g_first")
	if err != nil || !set {
		t.Fatalf("first claim: set=%v err=%v", set, err)
	}
	set, err = st.SetTaskRef(ctx, topic.ID, "g_second")
	if err != nil {
		t.Fatalf("second claim: %v", err)
	}
	if set {
		t.Fatal("the second goal claimed a topic that was already taken")
	}
	found, err := st.FindTopicByTaskRef(ctx, "g_first")
	if err != nil || found.ID != topic.ID {
		t.Fatalf("find by task ref: %+v %v", found, err)
	}

	// A rollback for somebody else's goal must not free the topic.
	if err := st.ClearTaskRef(ctx, topic.ID, "g_second"); err != nil {
		t.Fatalf("clear wrong holder: %v", err)
	}
	if found, _ := st.FindTopicByTaskRef(ctx, "g_first"); found == nil {
		t.Fatal("a foreign rollback released the topic")
	}
	if err := st.ClearTaskRef(ctx, topic.ID, "g_first"); err != nil {
		t.Fatalf("clear: %v", err)
	}
	if _, err := st.FindTopicByTaskRef(ctx, "g_first"); err != ErrThreadNotFound {
		t.Fatalf("after clear: err = %v, want ErrThreadNotFound", err)
	}
}

// A goal that ends writes one system row into its topic; intermediate states do
// not.
func TestApplyOutcomeWritesTheEndingIntoTheTopic(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	now := time.Now().UTC()

	ch := newChannel(t, st, "agent-a")
	topic := newTopic(t, st, ch.ID)
	if set, err := st.SetTaskRef(ctx, topic.ID, "g_task"); err != nil || !set {
		t.Fatalf("claim: %v %v", set, err)
	}
	g := newGoal("u1", "g_task")
	g.Status = goal.Running
	g.SessionKey = "conv:" + topic.ID + ":agent-a"
	g.Title = "发布 v1"
	if err := st.Create(ctx, g); err != nil {
		t.Fatalf("create: %v", err)
	}

	// An intermediate state (verifying) says nothing in the topic.
	if err := st.ApplyOutcome(ctx, "u1", "g_task", Outcome{
		From: []goal.Status{goal.Running}, ExpectRound: -1, Status: goal.Verifying,
	}, now); err != nil {
		t.Fatalf("verifying: %v", err)
	}
	if rows, _ := st.ListMessages(ctx, topic.ID, 50); len(rows) != 0 {
		t.Fatalf("an intermediate state wrote a row: %+v", rows)
	}

	if err := st.ApplyOutcome(ctx, "u1", "g_task", Outcome{
		From: []goal.Status{goal.Verifying}, ExpectRound: -1, Status: goal.Achieved,
		Result: &Result{Verdict: "met", Reason: "验收通过", At: now},
	}, now); err != nil {
		t.Fatalf("achieved: %v", err)
	}
	rows, _ := st.ListMessages(ctx, topic.ID, 50)
	if len(rows) != 1 {
		t.Fatalf("topic rows = %d, want the ending: %+v", len(rows), rows)
	}
	if rows[0].Kind != "system" || rows[0].AuthorKind != "system" {
		t.Errorf("row = %+v, want a system row", rows[0])
	}
	want := "任务「发布 v1」已完成：验收通过"
	if rows[0].Content != want {
		t.Errorf("content = %q, want %q", rows[0].Content, want)
	}
}
