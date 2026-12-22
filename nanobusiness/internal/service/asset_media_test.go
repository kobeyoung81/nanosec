package service

import (
	"context"
	"errors"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
)

// PutAsset refuses a media type that is not a MIME type and a locator that
// cannot be a write target. Both fail before any revision is written, so this
// half runs without a database.
func TestPutAsset_RefusesInvalidMediaAndReadOnlyLocator(t *testing.T) {
	f := newAckFixture(t)
	if _, err := f.st.Assign("wf_1:T1", "agent:a", f.svc.ackLease()); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Ack(context.Background(), "u:1", "wf_1:T1", "agent:a"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.PutAsset(context.Background(), "u:1", "wf_1:T1", "out", "hello", nil, "not-a-mime", "agent:a"); !errors.Is(err, ErrBadBody) {
		t.Fatalf("non-MIME media_type = %v, want ErrBadBody", err)
	}
	uri := &spec.Locator{Type: "uri", URI: "https://example.test/out.md"}
	if _, err := f.svc.PutAsset(context.Background(), "u:1", "wf_1:T1", "out", "", uri, "", "agent:a"); !errors.Is(err, ErrBadBody) {
		t.Fatalf("uri write target = %v, want ErrBadBody", err)
	}
}

// The database half pins the type contract: alias normalization, dedupe that
// keeps a correction, and the mismatch refusal between media_type and the
// uploaded file's type. It self-skips unless NANOSEC_BUSINESS_MONGO_URI is set,
// like the other store-backed tests.
func TestPutAsset_MediaContract(t *testing.T) {
	uri := strings.TrimSpace(os.Getenv("NANOSEC_BUSINESS_MONGO_URI"))
	if uri == "" {
		t.Skip("set NANOSEC_BUSINESS_MONGO_URI to run the DB-backed media contract test")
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
	wfID := "wf_media_" + strconv.FormatInt(id, 10)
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
		State: store.TaskInProgress, Assignee: "agent:a",
	}
	if err := st.CreateTask(task); err != nil {
		t.Fatal(err)
	}
	svc := (&Service{DB: mp.DB(), Now: func() time.Time { return time.Now().UTC() }}).WithPort(mp)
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
		Agents: func(context.Context, string, string, string) ([]string, error) { return []string{"a"}, nil },
		Bound:  func(context.Context, string, string, string, string) (bool, error) { return true, nil },
	}

	revOf := func(res map[string]any) int {
		t.Helper()
		switch v := res["revision"].(type) {
		case int:
			return v
		case int32:
			return int(v)
		case int64:
			return int(v)
		case float64:
			return int(v)
		}
		t.Fatalf("unexpected revision %v", res["revision"])
		return 0
	}

	res, err := svc.PutAsset(ctx, "u:1", taskID, "out", "hello", nil, "markdown", "agent:a")
	if err != nil {
		t.Fatalf("put markdown: %v", err)
	}
	if res["media_type"] != "text/markdown" || revOf(res) != 1 {
		t.Fatalf("first put = %v, want rev1 text/markdown", res)
	}
	// Same bytes + same type is still the same revision.
	res, err = svc.PutAsset(ctx, "u:1", taskID, "out", "hello", nil, "text/markdown", "agent:a")
	if err != nil || revOf(res) != 1 {
		t.Fatalf("same content/type = %v, %v; want rev1", res, err)
	}
	// Same bytes + a corrected type is a new revision, not the old one.
	res, err = svc.PutAsset(ctx, "u:1", taskID, "out", "hello", nil, "text/plain", "agent:a")
	if err != nil || revOf(res) != 2 || res["media_type"] != "text/plain" {
		t.Fatalf("same content/new type = %v, %v; want rev2 text/plain", res, err)
	}

	blobID, err := svc.PutBlob(ctx, []byte("uploaded body"), "text/markdown")
	if err != nil {
		t.Fatalf("put blob: %v", err)
	}
	t.Cleanup(func() { _, _ = mp.DB().Collection("bu_blobs").DeleteOne(ctx, bson.M{"_id": blobID}) })
	if _, err := svc.PutAssetBlob(ctx, "u:1", taskID, "out", blobID, "text/html", "agent:a"); !errors.Is(err, ErrBadBody) {
		t.Fatalf("mismatched media_type = %v, want ErrBadBody", err)
	}
	res, err = svc.PutAssetBlob(ctx, "u:1", taskID, "out", blobID, "", "agent:a")
	if err != nil || res["media_type"] != "text/markdown" {
		t.Fatalf("blob with inferred type = %v, %v; want text/markdown", res, err)
	}
}
