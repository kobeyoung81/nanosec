package service

import (
	"context"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
)

// AC-14: after a re-ack of an ack_timeout task, asset_put records a revision and
// submit completes the task with that revision readable. The state-machine half
// runs without a database (TestReAck_ThenCanWriteAndSubmit); this half needs the
// asset-revision collection, so like the other store tests it self-skips unless
// NANOSEC_BUSINESS_MONGO_URI is set.
func TestReAck_ThenPutAssetAndSubmit(t *testing.T) {
	uri := strings.TrimSpace(os.Getenv("NANOSEC_BUSINESS_MONGO_URI"))
	if uri == "" {
		t.Skip("set NANOSEC_BUSINESS_MONGO_URI to run the DB-backed re-ack delivery")
	}
	dbName := store.DatabaseName(uri)
	if dbName == "" {
		dbName = "nanosec_test"
	}
	ctx := context.Background()
	mp, err := store.OpenMongo(ctx, uri, dbName)
	if err != nil {
		t.Fatalf("open mongo: %v", err)
	}
	t.Cleanup(func() { _ = mp.Close(ctx) })

	id := time.Now().UnixNano()
	wfID := "wf_reack_" + strconv.FormatInt(id, 10)
	taskID := wfID + ":T1"
	t.Cleanup(func() {
		db := mp.DB()
		_, _ = db.Collection("bu_workflows").DeleteMany(ctx, bson.M{"_id": wfID})
		_, _ = db.Collection("bu_tasks").DeleteMany(ctx, bson.M{"workflow_id": wfID})
		_, _ = db.Collection("bu_events").DeleteMany(ctx, bson.M{"workflow_id": wfID})
		_, _ = db.Collection("bu_asset_revisions").DeleteMany(ctx, bson.M{"workflow_id": wfID})
	})

	st := store.New(mp)
	wf := &store.Workflow{ID: wfID, OrgID: "u:1", BUID: "bu", WorkflowID: "flow", VersionID: "v1", State: "running", StartedAt: time.Now().UTC()}
	if err := st.CreateWorkflow(wf); err != nil {
		t.Fatal(err)
	}
	task := &store.Task{
		ID: taskID, WorkflowID: wfID, OrgID: "u:1", BUID: "bu", Key: "T1",
		State: store.TaskAwaitingHuman, AwaitingCause: store.AwaitAckTimeout,
		Assignee: "agent:a", DispatchAttempts: 1,
	}
	if err := st.CreateTask(task); err != nil {
		t.Fatal(err)
	}
	svc := (&Service{DB: mp.DB(), Now: func() time.Time { return time.Now().UTC() }}).WithPort(mp)
	svc.WorkLease = 15 * time.Minute
	svc.seams = &seams{
		Spec: func(context.Context, *store.Workflow) (spec.Workflow, error) {
			return spec.Workflow{ID: "flow", Tasks: []spec.Task{{
				ID: "T1", Grant: "role:worker", Preset: "execute",
				Writes: []spec.AssetRef{{Asset: "out"}},
			}}}, nil
		},
		Roles: func(context.Context, string, string) (map[string]string, error) {
			return map[string]string{"worker": "agent"}, nil
		},
		Agents: func(context.Context, string, string, string) ([]string, error) {
			return []string{"a"}, nil
		},
		Bound: func(context.Context, string, string, string, string) (bool, error) { return true, nil },
	}
	if _, err := svc.Ack(ctx, "u:1", taskID, "agent:a"); err != nil {
		t.Fatalf("re-ack: %v", err)
	}
	res, err := svc.PutAsset(ctx, "u:1", taskID, "out", "hello", nil, "", "agent:a")
	if err != nil {
		t.Fatalf("put asset: %v", err)
	}
	if got := res["revision"]; got != 1 && got != int64(1) && got != float64(1) {
		t.Fatalf("revision = %v, want 1", got)
	}
	done, err := svc.SubmitTask(ctx, "u:1", taskID, "agent:a", store.OutcomeDone, []string{"out"}, "done", "")
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	if done.Task.State != store.TaskCompleted || done.Task.Outcome != store.OutcomeDone {
		t.Fatalf("after submit: %+v", done.Task)
	}
	view, err := svc.AssetGet(ctx, "u:1", taskID, "out")
	if err != nil {
		t.Fatalf("asset get: %v", err)
	}
	if view.Revision != 1 {
		t.Fatalf("asset revision = %d, want 1", view.Revision)
	}
}
