package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/kobeyoung81/nanosec/nanoworkspace/internal/store"
	"github.com/kobeyoung81/nanosec/nanoworkspace/migrations"
)

func purgeTestDB(t *testing.T) (*store.Store, string) {
	t.Helper()
	uri := os.Getenv("NANOSEC_WORKSPACE_MONGO_URI")
	if uri == "" {
		t.Skip("NANOSEC_WORKSPACE_MONGO_URI not set")
	}
	u, err := url.Parse(uri)
	if err != nil {
		t.Fatalf("parse uri: %v", err)
	}
	var b [6]byte
	_, _ = rand.Read(b[:])
	u.Path = "/workspace_purge_test_" + hex.EncodeToString(b[:])
	st, err := store.Open(context.Background(), u.String())
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() {
		_ = st.DB().Drop(context.Background())
		_ = st.Close(context.Background())
	})
	manifests, err := migrations.Manifests()
	if err != nil {
		t.Fatalf("manifests: %v", err)
	}
	if _, err := st.Migrate(manifests); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return st, u.String()
}

func seedGoals(t *testing.T, st *store.Store) {
	t.Helper()
	ctx := context.Background()
	if _, err := st.DB().Collection(goalsCollectionName).InsertMany(ctx, []any{
		bson.D{{Key: "_id", Value: "g1"}, {Key: "user_id", Value: "u1"}, {Key: "status", Value: "running"}},
		bson.D{{Key: "_id", Value: "g2"}, {Key: "user_id", Value: "u1"}, {Key: "status", Value: "achieved"}},
	}); err != nil {
		t.Fatalf("seed goals: %v", err)
	}
	if _, err := st.DB().Collection(convThreadsCollectionName).InsertMany(ctx, []any{
		bson.D{{Key: "_id", Value: "t1"}, {Key: "task_ref", Value: "g1"}, {Key: "state", Value: "open"}},
		bson.D{{Key: "_id", Value: "t2"}, {Key: "state", Value: "open"}},
	}); err != nil {
		t.Fatalf("seed threads: %v", err)
	}
}

func TestGoalsPurgeBackupThenPurge(t *testing.T) {
	st, _ := purgeTestDB(t)
	seedGoals(t, st)
	ctx := context.Background()
	db := st.DB()

	// Dry run reports the counts and changes nothing.
	dryDir := t.TempDir()
	res, err := runGoalsPurge(ctx, db, dryDir, true)
	if err != nil {
		t.Fatalf("dry run: %v", err)
	}
	if res.Goals != 2 || res.GoalTopics != 1 || res.Deleted != 0 || res.Unset != 0 {
		t.Fatalf("dry run result = %+v", res)
	}
	if n, _ := db.Collection(goalsCollectionName).CountDocuments(ctx, bson.D{}); n != 2 {
		t.Fatalf("dry run deleted goals: %d left", n)
	}
	if entries, _ := os.ReadDir(dryDir); len(entries) != 0 {
		t.Fatalf("dry run wrote files: %v", entries)
	}

	// A backup directory that cannot be created leaves the database alone.
	blocker := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := runGoalsPurge(ctx, db, blocker, false); err == nil {
		t.Fatal("purge succeeded with an unwritable backup path")
	}
	if n, _ := db.Collection(goalsCollectionName).CountDocuments(ctx, bson.D{}); n != 2 {
		t.Fatalf("failed backup deleted goals: %d left", n)
	}

	// Real run: backup files carry the rows, then the database is cleared.
	dir := t.TempDir()
	res, err = runGoalsPurge(ctx, db, dir, false)
	if err != nil {
		t.Fatalf("purge: %v", err)
	}
	if res.Deleted != 2 || res.Unset != 1 {
		t.Fatalf("purge result = %+v", res)
	}
	for _, tc := range []struct {
		file string
		want int
	}{
		{"goals.json", 2},
		{"goal-topics.json", 1},
	} {
		raw, err := os.ReadFile(filepath.Join(dir, tc.file))
		if err != nil {
			t.Fatalf("read %s: %v", tc.file, err)
		}
		var docs []map[string]any
		if err := json.Unmarshal(raw, &docs); err != nil {
			t.Fatalf("parse %s: %v", tc.file, err)
		}
		if len(docs) != tc.want {
			t.Fatalf("%s has %d rows, want %d", tc.file, len(docs), tc.want)
		}
	}
	if n, _ := db.Collection(goalsCollectionName).CountDocuments(ctx, bson.D{}); n != 0 {
		t.Fatalf("goals left after purge: %d", n)
	}
	var t1 bson.M
	if err := db.Collection(convThreadsCollectionName).FindOne(ctx, bson.D{{Key: "_id", Value: "t1"}}).Decode(&t1); err != nil {
		t.Fatalf("read t1: %v", err)
	}
	if _, has := t1["task_ref"]; has {
		t.Fatalf("t1 still carries task_ref: %v", t1)
	}
	var t2 bson.M
	if err := db.Collection(convThreadsCollectionName).FindOne(ctx, bson.D{{Key: "_id", Value: "t2"}}).Decode(&t2); err != nil {
		t.Fatalf("read t2: %v", err)
	}
	if t2["state"] != "open" {
		t.Fatalf("unrelated thread changed: %v", t2)
	}

	// Second run is idempotent: nothing left to purge.
	res, err = runGoalsPurge(ctx, db, t.TempDir(), true)
	if err != nil {
		t.Fatalf("second dry run: %v", err)
	}
	if res.Goals != 0 || res.GoalTopics != 0 {
		t.Fatalf("second run = %+v, want 0/0", res)
	}
}
