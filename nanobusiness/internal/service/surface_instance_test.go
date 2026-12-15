package service

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
)

type instanceFixture struct {
	port     *store.MemPort
	st       *store.Store
	wf       *store.Workflow
	svc      *Service
	recs     *memActionRepo
	now      time.Time
	versions []WorkflowVersion
}

func instanceSpec(t *testing.T, tasks ...string) json.RawMessage {
	t.Helper()
	wf := spec.Workflow{ID: "flow"}
	for _, id := range tasks {
		wf.Tasks = append(wf.Tasks, spec.Task{ID: id, Grant: "role:worker"})
	}
	raw, err := json.Marshal(wf)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func newInstanceFixture(t *testing.T) *instanceFixture {
	t.Helper()
	now := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	port := store.NewMemPort()
	st := store.New(port).WithClock(func() time.Time { return now })
	wf := &store.Workflow{
		ID: "wf_1", OrgID: "u:1", BUID: "bu", WorkflowID: "flow",
		VersionID: "v1", State: "running", StartedAt: now,
	}
	if err := st.CreateWorkflow(wf); err != nil {
		t.Fatal(err)
	}
	task := &store.Task{
		ID: "wf_1:T1", WorkflowID: "wf_1", OrgID: "u:1", BUID: "bu", Key: "T1",
		State: store.TaskCompleted, Outcome: store.OutcomeDone, UpdatedAt: now,
	}
	if err := st.CreateTask(task); err != nil {
		t.Fatal(err)
	}
	f := &instanceFixture{
		port: port, st: st, wf: wf, now: now,
		versions: []WorkflowVersion{
			{ID: "v1", OrgID: "u:1", BUID: "bu", WorkflowID: "flow", Number: 1, Spec: instanceSpec(t, "T1")},
			{ID: "v2", OrgID: "u:1", BUID: "bu", WorkflowID: "flow", Number: 2, Spec: instanceSpec(t, "T1", "T2")},
		},
	}
	f.svc = (&Service{Now: func() time.Time { return now }}).WithPort(port)
	f.svc.versions = func(context.Context, string, string, string) ([]WorkflowVersion, error) {
		return append([]WorkflowVersion(nil), f.versions...), nil
	}
	f.recs = newMemActionRepo()
	f.svc.actionRecords = f.recs
	return f
}

func TestSurfaceInstance_Upgrade(t *testing.T) {
	f := newInstanceFixture(t)
	res, err := f.svc.SurfaceInstanceUpgrade(context.Background(), "a1", "u:1", "wf_1", "new definition")
	if err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	if res.Workflow.VersionID != "v2" || res.Version == nil || res.Version.Number != 2 {
		t.Fatalf("after upgrade: version_id=%q version=%+v", res.Workflow.VersionID, res.Version)
	}
	if got, _ := f.st.LoadTask("wf_1:T1"); got.State != store.TaskCompleted || got.Outcome != store.OutcomeDone {
		t.Fatalf("completed task changed: %+v", got)
	}
	rows := f.recs.forObject("instance", "wf_1")
	if len(rows) != 1 {
		t.Fatalf("records = %d", len(rows))
	}
	r := rows[0]
	if r.Action != "upgrade_instance" || r.Result != "success" || r.Reason != "new definition" ||
		r.Detail["from_version"] != 1 || r.Detail["to_version"] != 2 || r.Actor != "agent:a1" || r.BUID != "bu" {
		t.Fatalf("record = %+v", r)
	}
	n := 0
	for _, ev := range f.st.Events("wf_1") {
		if ev.Type == "workflow.upgraded" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("workflow.upgraded events = %d, want 1", n)
	}
	// Upgrading again has no newer version and leaves the pointer alone.
	if _, err := f.svc.SurfaceInstanceUpgrade(context.Background(), "a1", "u:1", "wf_1", "again"); err == nil {
		t.Fatal("second upgrade succeeded")
	} else if p, ok := asProblem(err); !ok || p.Code != "no_newer_version" {
		t.Fatalf("second upgrade = %v", err)
	}
	if got, _ := f.st.LoadWorkflow("wf_1"); got.VersionID != "v2" {
		t.Fatalf("version moved to %q", got.VersionID)
	}
	rows = f.recs.forObject("instance", "wf_1")
	if len(rows) != 2 {
		t.Fatalf("records after second call = %d", len(rows))
	}
}

func TestSurfaceInstance_KeyMissingRejected(t *testing.T) {
	f := newInstanceFixture(t)
	orphan := &store.Task{
		ID: "wf_1:T9", WorkflowID: "wf_1", OrgID: "u:1", BUID: "bu", Key: "T9",
		State: store.TaskPending, UpdatedAt: f.now,
	}
	if err := f.st.CreateTask(orphan); err != nil {
		t.Fatal(err)
	}
	_, err := f.svc.SurfaceInstanceUpgrade(context.Background(), "a1", "u:1", "wf_1", "new definition")
	if err == nil {
		t.Fatal("upgrade succeeded with a missing task key")
	} else if p, ok := asProblem(err); !ok || p.Code != "task_key_missing" {
		t.Fatalf("upgrade = %v", err)
	}
	if got, _ := f.st.LoadWorkflow("wf_1"); got.VersionID != "v1" {
		t.Fatalf("version moved after a rejected upgrade: %q", got.VersionID)
	}
	rows := f.recs.forObject("instance", "wf_1")
	if len(rows) != 1 || rows[0].Result != "failure" || rows[0].Code != "task_key_missing" || rows[0].Reason == "" {
		t.Fatalf("records = %+v", rows)
	}
}

func TestSurfaceInstance_Refusals(t *testing.T) {
	f := newInstanceFixture(t)
	// A finished instance is not upgradable.
	if err := f.port.SetWorkflowState("wf_1", f.wf.Seq, "completed", f.now); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.SurfaceInstanceUpgrade(context.Background(), "a1", "u:1", "wf_1", "why"); !errors.Is(err, ErrConflict) {
		t.Fatalf("upgrade completed instance = %v, want conflict", err)
	}
	// Another organisation never finds the instance.
	if _, err := f.svc.SurfaceInstanceUpgrade(context.Background(), "a1", "u:2", "wf_1", "why"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-org upgrade = %v, want not_found", err)
	}
	// Missing reason is refused before any write.
	f2 := newInstanceFixture(t)
	if _, err := f2.svc.SurfaceInstanceUpgrade(context.Background(), "a1", "u:1", "wf_1", "   "); err == nil {
		t.Fatal("blank reason accepted")
	} else if p, ok := asProblem(err); !ok || p.Code != "reason_required" {
		t.Fatalf("blank reason = %v", err)
	}
	if got, _ := f2.st.LoadWorkflow("wf_1"); got.VersionID != "v1" {
		t.Fatalf("blank reason changed the version to %q", got.VersionID)
	}
}
