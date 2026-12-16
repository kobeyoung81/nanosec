package service

import (
	"context"
	"testing"
	"time"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/todo"
)

type surfaceCallSpec struct {
	action, objectType, objectID string
}

// AC-19: all seventeen actions call the surface once for success and once for
// failure; every call leaves exactly one record and the audit answers them by
// object.
func TestActionRecord_OnePerCall_Seventeen(t *testing.T) {
	recs := newMemActionRepo()
	ctx := context.Background()
	calls := []surfaceCallSpec{}
	note := func(action, objectType, objectID string) {
		calls = append(calls, surfaceCallSpec{action, objectType, objectID})
	}

	// --- todo actions (9) -------------------------------------------------
	tf := newTodoFixture(t)
	tf.svc.actionRecords = recs

	// close: success on triaged; failure on the same object once it is done.
	closeV := tf.create(t, "u:a", "u:a", "bu1", "close")
	tf.act(t, "u:a", closeV.ID, todo.ActionTriage, TodoActionInput{})
	mustSurface := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("surface call: %v", err)
		}
	}
	_, err := tf.svc.SurfaceTodoAct(ctx, "a1", "u:a", closeV.ID, todo.ActionClose, TodoActionInput{Reason: "r"})
	mustSurface(err)
	if _, err := tf.svc.SurfaceTodoAct(ctx, "a1", "u:a", closeV.ID, todo.ActionClose, TodoActionInput{Reason: "r"}); err == nil {
		t.Fatal("second close succeeded")
	}
	note("close", "todo", closeV.ID)

	// triage: success on triage; failure on the same object once it is triaged.
	triV := tf.create(t, "u:a", "u:a", "bu1", "triage")
	_, err = tf.svc.SurfaceTodoAct(ctx, "a1", "u:a", triV.ID, todo.ActionTriage, TodoActionInput{})
	mustSurface(err)
	if _, err := tf.svc.SurfaceTodoAct(ctx, "a1", "u:a", triV.ID, todo.ActionTriage, TodoActionInput{}); err == nil {
		t.Fatal("second triage succeeded")
	}
	note("triage", "todo", triV.ID)

	// schedule
	schedV := tf.create(t, "u:a", "u:a", "bu1", "schedule")
	tf.act(t, "u:a", schedV.ID, todo.ActionTriage, TodoActionInput{})
	_, err = tf.svc.SurfaceTodoAct(ctx, "a1", "u:a", schedV.ID, todo.ActionSchedule, TodoActionInput{})
	mustSurface(err)
	if _, err := tf.svc.SurfaceTodoAct(ctx, "a1", "u:a", schedV.ID, todo.ActionSchedule, TodoActionInput{}); err == nil {
		t.Fatal("second schedule succeeded")
	}
	note("schedule", "todo", schedV.ID)

	// defer
	deferV := tf.create(t, "u:a", "u:a", "bu1", "defer")
	tf.act(t, "u:a", deferV.ID, todo.ActionTriage, TodoActionInput{})
	_, err = tf.svc.SurfaceTodoAct(ctx, "a1", "u:a", deferV.ID, todo.ActionDefer, TodoActionInput{Reason: "wait", ReviewCondition: "Q3"})
	mustSurface(err)
	if _, err := tf.svc.SurfaceTodoAct(ctx, "a1", "u:a", deferV.ID, todo.ActionDefer, TodoActionInput{Reason: "wait", ReviewCondition: "Q3"}); err == nil {
		t.Fatal("second defer succeeded")
	}
	note("defer", "todo", deferV.ID)

	// decline
	declV := tf.create(t, "u:a", "u:a", "bu1", "decline")
	tf.act(t, "u:a", declV.ID, todo.ActionTriage, TodoActionInput{})
	_, err = tf.svc.SurfaceTodoAct(ctx, "a1", "u:a", declV.ID, todo.ActionDecline, TodoActionInput{Reason: "no"})
	mustSurface(err)
	if _, err := tf.svc.SurfaceTodoAct(ctx, "a1", "u:a", declV.ID, todo.ActionDecline, TodoActionInput{Reason: "no"}); err == nil {
		t.Fatal("second decline succeeded")
	}
	note("decline", "todo", declV.ID)

	// merge
	target := tf.create(t, "u:a", "u:a", "bu1", "merge target")
	mergeV := tf.create(t, "u:a", "u:a", "bu1", "merge")
	tf.act(t, "u:a", mergeV.ID, todo.ActionTriage, TodoActionInput{})
	_, err = tf.svc.SurfaceTodoAct(ctx, "a1", "u:a", mergeV.ID, todo.ActionMerge, TodoActionInput{TargetNumber: target.Number})
	mustSurface(err)
	if _, err := tf.svc.SurfaceTodoAct(ctx, "a1", "u:a", mergeV.ID, todo.ActionMerge, TodoActionInput{TargetNumber: target.Number}); err == nil {
		t.Fatal("second merge succeeded")
	}
	note("merge", "todo", mergeV.ID)

	// reopen: success from deferred; failure on the resulting triage state.
	reopenV := tf.create(t, "u:a", "u:a", "bu1", "reopen")
	tf.act(t, "u:a", reopenV.ID, todo.ActionTriage, TodoActionInput{})
	tf.act(t, "u:a", reopenV.ID, todo.ActionDefer, TodoActionInput{Reason: "later", ReviewCondition: "Q3"})
	_, err = tf.svc.SurfaceTodoAct(ctx, "a1", "u:a", reopenV.ID, todo.ActionReopen, TodoActionInput{Reason: "again"})
	mustSurface(err)
	if _, err := tf.svc.SurfaceTodoAct(ctx, "a1", "u:a", reopenV.ID, todo.ActionReopen, TodoActionInput{Reason: "again"}); err == nil {
		t.Fatal("second reopen succeeded")
	}
	note("reopen", "todo", reopenV.ID)

	// transfer: failure first (missing target_unit) leaves the object untouched,
	// then success.
	transV := tf.schedulable(t, "u:a", "u:a", "bu1", "transfer")
	if _, err := tf.svc.SurfaceTodoAct(ctx, "a1", "u:a", transV.ID, todo.ActionTransfer, TodoActionInput{Reason: "r"}); err == nil {
		t.Fatal("transfer without target_unit succeeded")
	}
	_, err = tf.svc.SurfaceTodoAct(ctx, "a1", "u:a", transV.ID, todo.ActionTransfer, TodoActionInput{Reason: "r", TargetUnit: "u:b/bu2"})
	mustSurface(err)
	note("transfer", "todo", transV.ID)

	// batch_add: failure first (missing batch_id), then success into an open batch.
	addV := tf.schedulable(t, "u:a", "u:a", "bu1", "batch add")
	if _, err := tf.svc.SurfaceTodoAct(ctx, "a1", "u:a", addV.ID, todo.ActionBatchAdd, TodoActionInput{}); err == nil {
		t.Fatal("batch_add without batch_id succeeded")
	}
	addBatch, err := tf.svc.TodoBatchCreate(ctx, "u:a", "u:a", "bu1", "add batch", nil)
	if err != nil {
		t.Fatal(err)
	}
	_, err = tf.svc.SurfaceTodoAct(ctx, "a1", "u:a", addV.ID, todo.ActionBatchAdd, TodoActionInput{BatchID: addBatch.ID})
	mustSurface(err)
	note("batch_add", "todo", addV.ID)

	// --- batch actions (2) ------------------------------------------------
	// batch_create: failure on a blank name, then success. Object is the unit.
	if _, err := tf.svc.SurfaceBatchCreate(ctx, "a1", "u:a", "bu1", "  "); err == nil {
		t.Fatal("blank batch name succeeded")
	}
	_, err = tf.svc.SurfaceBatchCreate(ctx, "a1", "u:a", "bu1", "release")
	mustSurface(err)
	note("batch_create", "unit", "bu1")

	// batch_start: failure on missing parameters leaves the batch open, then success.
	startBatch, err := tf.svc.TodoBatchCreate(ctx, "u:a", "u:a", "bu1", "start batch", nil)
	if err != nil {
		t.Fatal(err)
	}
	startItem := tf.schedulable(t, "u:a", "u:a", "bu1", "start member")
	if _, err := tf.svc.TodoBatchAct(ctx, "u:a", startBatch.ID, BatchAdd, TodoBatchInput{MemberIDs: []string{startItem.ID}}); err != nil {
		t.Fatal(err)
	}
	tf.missingParams = []string{"goal"}
	if _, err := tf.svc.SurfaceBatchStart(ctx, "a1", "u:a", startBatch.ID, "wf", nil, nil); err == nil {
		t.Fatal("start without goal succeeded")
	}
	tf.missingParams = nil
	_, err = tf.svc.SurfaceBatchStart(ctx, "a1", "u:a", startBatch.ID, "wf", map[string]any{"goal": "x"}, nil)
	mustSurface(err)
	note("batch_start", "batch", startBatch.ID)

	// --- task actions (5) -------------------------------------------------
	af := newAckFixture(t)
	af.svc.actionRecords = recs
	af.svc.Bus = &fakeBus{}
	zero := 0
	taskIDs := []string{"TR", "TS", "TL", "TU", "TV", "TB"}
	taskDefs := []spec.Task{{ID: "T1", Grant: "role:worker", Preset: "execute"}}
	for _, id := range taskIDs {
		taskDefs = append(taskDefs, spec.Task{ID: id, Grant: "role:worker", Preset: "execute", ReworkLimit: &zero})
	}
	af.svc.seams.Spec = func(context.Context, *store.Workflow) (spec.Workflow, error) {
		return spec.Workflow{ID: "flow", Tasks: taskDefs}, nil
	}
	af.svc.seams.Roles = func(context.Context, string, string) (map[string]string, error) {
		return map[string]string{"worker": "agent", "reviewer": "agent"}, nil
	}
	af.svc.seams.Agents = func(_ context.Context, _, _, role string) ([]string, error) {
		if role == "reviewer" {
			return []string{"b"}, nil
		}
		return []string{"a"}, nil
	}
	past := af.now.Add(-time.Hour)
	addTask := func(key, state, assignee string, stalled bool, attempts int) string {
		id := af.wf.ID + ":" + key
		task := &store.Task{ID: id, WorkflowID: af.wf.ID, OrgID: af.wf.OrgID, BUID: af.wf.BUID, Key: key,
			State: state, Assignee: assignee, Stalled: stalled, DispatchAttempts: attempts, UpdatedAt: af.now}
		if stalled {
			task.LeaseUntil = &past
		}
		if err := af.port.InsertTask(task); err != nil {
			t.Fatal(err)
		}
		return id
	}
	redID := addTask("TR", store.TaskAwaitingHuman, "agent:a", false, 1)
	reaID := addTask("TS", store.TaskAssigned, "agent:a", false, 0)
	raiseID := addTask("TL", store.TaskReady, "", false, 0)
	unstallID := addTask("TU", store.TaskInProgress, "agent:a", true, 0)
	resumeID := addTask("TV", store.TaskInProgress, "agent:a", true, 1)
	stopID := addTask("TB", store.TaskInProgress, "agent:a", false, 0)

	// redispatch: success from awaiting_human, then failure on assigned.
	_, err = af.svc.SurfaceTaskRedispatch(ctx, "a1", "u:1", redID)
	mustSurface(err)
	if _, err := af.svc.SurfaceTaskRedispatch(ctx, "a1", "u:1", redID); err == nil {
		t.Fatal("second redispatch succeeded")
	}
	note("redispatch", "task", redID)

	// reassign: success to reviewer, then failure on the same seat.
	_, err = af.svc.SurfaceTaskReassign(ctx, "a1", "u:1", reaID, "role:reviewer", "hand over")
	mustSurface(err)
	if _, err := af.svc.SurfaceTaskReassign(ctx, "a1", "u:1", reaID, "reviewer", "again"); err == nil {
		t.Fatal("reassign to the same seat succeeded")
	}
	note("reassign", "task", reaID)

	// raise_limit: success, then failure with a blank reason.
	_, err = af.svc.SurfaceTaskRaiseLimit(ctx, "a1", "u:1", raiseID, "one more round")
	mustSurface(err)
	if _, err := af.svc.SurfaceTaskRaiseLimit(ctx, "a1", "u:1", raiseID, "  "); err == nil {
		t.Fatal("raise_limit with a blank reason succeeded")
	}
	note("raise_limit", "task", raiseID)

	// unstall: success, then failure on the now-live task.
	_, err = af.svc.SurfaceTaskUnstall(ctx, "a1", "u:1", unstallID, "still alive")
	mustSurface(err)
	if _, err := af.svc.SurfaceTaskUnstall(ctx, "a1", "u:1", unstallID, "again"); err == nil {
		t.Fatal("second unstall succeeded")
	}
	note("unstall", "task", unstallID)

	// resume: success on a stalled in-progress task, then failure on the now-live one.
	_, err = af.svc.SurfaceTaskResume(ctx, "a1", "u:1", resumeID)
	mustSurface(err)
	if _, err := af.svc.SurfaceTaskResume(ctx, "a1", "u:1", resumeID); err == nil {
		t.Fatal("second resume succeeded")
	}
	note("resume", "task", resumeID)

	// stop: success, then failure on the resulting awaiting_human task.
	_, err = af.svc.SurfaceTaskStop(ctx, "a1", "u:1", stopID, "wrong turn")
	mustSurface(err)
	if _, err := af.svc.SurfaceTaskStop(ctx, "a1", "u:1", stopID, "again"); err == nil {
		t.Fatal("second stop succeeded")
	}
	note("stop", "task", stopID)

	// --- instance action (1) ---------------------------------------------
	inf := newInstanceFixture(t)
	inf.svc.actionRecords = recs
	_, err = inf.svc.SurfaceInstanceUpgrade(ctx, "a1", "u:1", "wf_1", "new definition")
	mustSurface(err)
	if _, err := inf.svc.SurfaceInstanceUpgrade(ctx, "a1", "u:1", "wf_1", "again"); err == nil {
		t.Fatal("second upgrade succeeded")
	}
	note("upgrade_instance", "instance", "wf_1")

	// --- assertions -------------------------------------------------------
	if len(calls) != 18 {
		t.Fatalf("listed %d actions, want 18", len(calls))
	}
	all := recs.all()
	if len(all) != 36 {
		t.Fatalf("records = %d, want 36", len(all))
	}
	allowedCodes := map[string]bool{
		"todo_reason_required": true, "todo_field_required": true, "todo_illegal_transition": true,
		"todo_state_changed": true, "todo_batch_conflict": true, "todo_not_found": true,
		"todo_transfer_conflict": true, "todo_not_owner": true, "bad_parameter": true,
		"bindings_missing": true, "not_found": true, "conflict": true, "forbidden": true,
		"reason_required": true, "redispatch_exhausted": true, "no_assignee": true,
		"dispatch_failed": true, "task_not_stalled": true, "no_rework_limit": true,
		"resume_exhausted": true,
		"no_newer_version": true, "task_key_missing": true,
	}
	for _, r := range all {
		if r.Actor == "" || r.At.IsZero() || r.ObjectType == "" || r.ObjectID == "" || r.Action == "" || r.Result == "" {
			t.Fatalf("incomplete record: %+v", r)
		}
		if r.Result != "success" && r.Result != "failure" {
			t.Fatalf("bad result: %+v", r)
		}
		if r.Result == "failure" {
			if r.Reason == "" || r.Code == "" {
				t.Fatalf("failure record lacks reason/code: %+v", r)
			}
			if !allowedCodes[r.Code] {
				t.Fatalf("failure code %q is not in §3.5", r.Code)
			}
		}
	}
	for _, c := range calls {
		matched := []store.ActionRecord{}
		for _, r := range all {
			if r.ObjectType == c.objectType && r.ObjectID == c.objectID && r.Action == c.action {
				matched = append(matched, r)
			}
		}
		if len(matched) != 2 {
			t.Fatalf("%s on %s/%s has %d records, want 2: %s", c.action, c.objectType, c.objectID, len(matched), recordStrings(matched))
		}
		if matched[0].Result == matched[1].Result {
			t.Fatalf("%s on %s/%s results = %s", c.action, c.objectType, c.objectID, recordStrings(matched))
		}
	}

	// detail keys (§3.3)
	find := func(action, objectType, objectID, result string) store.ActionRecord {
		t.Helper()
		for _, r := range all {
			if r.Action == action && r.ObjectType == objectType && r.ObjectID == objectID && r.Result == result {
				return r
			}
		}
		t.Fatalf("no %s/%s record for %s", action, result, objectID)
		return store.ActionRecord{}
	}
	if d := find("defer", "todo", deferV.ID, "success").Detail; d["review_condition"] != "Q3" {
		t.Fatalf("defer detail = %+v", d)
	}
	if d := find("merge", "todo", mergeV.ID, "success").Detail; d["target_number"] != target.Number {
		t.Fatalf("merge detail = %+v", d)
	}
	if d := find("transfer", "todo", transV.ID, "success").Detail; d["target_unit"] != "u:b/bu2" {
		t.Fatalf("transfer detail = %+v", d)
	}
	if d := find("batch_add", "todo", addV.ID, "success").Detail; d["batch_id"] != addBatch.ID {
		t.Fatalf("batch_add detail = %+v", d)
	}
	if d := find("batch_create", "unit", "bu1", "success").Detail; d["batch_id"] == nil || d["batch_id"] == "" {
		t.Fatalf("batch_create detail = %+v", d)
	}
	if d := find("batch_start", "batch", startBatch.ID, "success").Detail; d["batch_id"] != startBatch.ID {
		t.Fatalf("batch_start detail = %+v", d)
	}
	if d := find("reassign", "task", reaID, "success").Detail; d["from_seat"] != "worker" || d["to_seat"] != "reviewer" {
		t.Fatalf("reassign detail = %+v", d)
	}
	if d := find("raise_limit", "task", raiseID, "success").Detail; d["from_limit"] != 0 || d["to_limit"] != 1 {
		t.Fatalf("raise_limit detail = %+v", d)
	}
	if d := find("upgrade_instance", "instance", "wf_1", "success").Detail; d["from_version"] != 1 || d["to_version"] != 2 {
		t.Fatalf("upgrade_instance detail = %+v", d)
	}
}
