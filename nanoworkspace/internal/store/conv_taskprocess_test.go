package store

import (
	"context"
	"errors"
	"testing"
)

// A bu task has no channel, so its process thread is created from the session
// id alone; a retry must reuse the row rather than open a second one.
func TestTaskThreadIsDeterministicAndOwnerScoped(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	const owner = "u-1"
	const session = "bu:wf_1:wf_1:R1"

	first, err := st.EnsureTaskThread(ctx, owner, session, "architect-1", "任务 R1")
	if err != nil {
		t.Fatalf("ensure: %v", err)
	}
	second, err := st.EnsureTaskThread(ctx, owner, session, "architect-1", "任务 R1")
	if err != nil {
		t.Fatalf("ensure again: %v", err)
	}
	if first.ID != second.ID {
		t.Fatalf("ids differ: %q vs %q", first.ID, second.ID)
	}
	if first.OwnerID != owner {
		t.Fatalf("owner = %q, want %q", first.OwnerID, owner)
	}

	if _, err := st.TaskThread(ctx, "someone-else", session); !errors.Is(err, ErrThreadNotFound) {
		t.Fatalf("another owner read the thread: %v", err)
	}
	if _, err := st.TaskThread(ctx, owner, session); err != nil {
		t.Fatalf("owner read: %v", err)
	}
}

// The rows are the same shape a private thread writes, so one reader renders
// both; the final answer is a post and a silent turn writes nothing.
func TestAppendTaskProcessAndResult(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	const owner = "u-1"
	const session = "bu:wf_1:wf_1:R1"

	if err := st.AppendTaskProcess(ctx, owner, session, "architect-1", "thought", "look first", "Architect", 0); err != nil {
		t.Fatalf("process: %v", err)
	}
	if err := st.AppendTaskProcess(ctx, owner, session, "architect-1", "tool_use", `{"name":"read"}`, "Architect", 0); err != nil {
		t.Fatalf("tool use: %v", err)
	}
	if err := st.AppendTaskResult(ctx, owner, session, "architect-1", "done", "Architect", false, "", ""); err != nil {
		t.Fatalf("result: %v", err)
	}
	if err := st.AppendTaskResult(ctx, owner, session, "architect-1", "nothing", "Architect", true, "", ""); err != nil {
		t.Fatalf("silent result: %v", err)
	}

	th, err := st.TaskThread(ctx, owner, session)
	if err != nil {
		t.Fatalf("read thread: %v", err)
	}
	rows, err := st.ListMessages(ctx, th.ID, 0)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(rows) != 3 {
		t.Fatalf("rows = %d, want 3 (two process rows and one answer)", len(rows))
	}
	if rows[2].Kind != "post" || rows[2].Content != "done" {
		t.Fatalf("last row = %+v", rows[2])
	}
}
