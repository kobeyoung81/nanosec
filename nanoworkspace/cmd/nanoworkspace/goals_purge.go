package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/kobeyoung81/nanosec/nanoworkspace/internal/config"
)

// The two collections goals purge touches. The goal collection no longer has a
// migration manifest (goals are retired); its rows and the topics' task_ref are
// cleared here, after a verified backup (C-15).
const (
	goalsCollectionName       = "workspace_goals"
	convThreadsCollectionName = "workspace_conv_threads"
)

type goalsPurgeResult struct {
	Goals      int
	GoalTopics int
	Deleted    int
	Unset      int
	DryRun     bool
	BackupDir  string
}

// goalsPurge implements `nanoworkspace goals purge --backup <dir> [--dry-run]`.
//
// Order is the correctness: read all rows, write both backup files, verify the
// files parse and carry the same counts the database reported, and only then
// delete. A backup failure or a count mismatch leaves the database untouched.
func goalsPurge(args []string) error {
	fs := flag.NewFlagSet("goals purge", flag.ContinueOnError)
	backup := fs.String("backup", "", "backup directory (required)")
	dry := fs.Bool("dry-run", false, "report what would change without writing")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *backup == "" {
		return fmt.Errorf("--backup <dir> is required")
	}
	cfg := config.Load()
	ctx := context.Background()
	st, err := openStore(ctx, cfg)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close(context.Background()) }()
	res, err := runGoalsPurge(ctx, st.DB(), *backup, *dry)
	if err != nil {
		return err
	}
	fmt.Printf("goals=%d goal_topics=%d dry_run=%v\n", res.Goals, res.GoalTopics, res.DryRun)
	if !res.DryRun {
		fmt.Printf("goals_deleted=%d topics_unset=%d\n", res.Deleted, res.Unset)
	}
	return nil
}

func runGoalsPurge(ctx context.Context, db *mongo.Database, backupDir string, dry bool) (goalsPurgeResult, error) {
	res := goalsPurgeResult{DryRun: dry, BackupDir: backupDir}
	goalsColl := db.Collection(goalsCollectionName)
	threadsColl := db.Collection(convThreadsCollectionName)

	goals, err := readDocs(ctx, goalsColl)
	if err != nil {
		return res, fmt.Errorf("read goals: %w", err)
	}
	topicFilter := bson.D{{Key: "task_ref", Value: bson.D{{Key: "$exists", Value: true}, {Key: "$ne", Value: ""}}}}
	topics, err := readDocsFiltered(ctx, threadsColl, topicFilter)
	if err != nil {
		return res, fmt.Errorf("read goal topics: %w", err)
	}
	res.Goals = len(goals)
	res.GoalTopics = len(topics)
	if dry {
		return res, nil
	}

	if err := os.MkdirAll(backupDir, 0o755); err != nil {
		return res, fmt.Errorf("create backup dir: %w", err)
	}
	if err := writeVerifiedJSON(filepath.Join(backupDir, "goals.json"), goals); err != nil {
		return res, err
	}
	if err := writeVerifiedJSON(filepath.Join(backupDir, "goal-topics.json"), topics); err != nil {
		return res, err
	}

	del, err := goalsColl.DeleteMany(ctx, bson.D{})
	if err != nil {
		return res, fmt.Errorf("delete goals: %w", err)
	}
	res.Deleted = int(del.DeletedCount)

	ids := make([]string, 0, len(topics))
	for _, doc := range topics {
		if id, ok := doc["_id"].(string); ok {
			ids = append(ids, id)
		}
	}
	if len(ids) > 0 {
		upd, err := threadsColl.UpdateMany(ctx,
			bson.D{{Key: "_id", Value: bson.D{{Key: "$in", Value: ids}}}},
			bson.D{{Key: "$unset", Value: bson.D{{Key: "task_ref", Value: ""}}}})
		if err != nil {
			return res, fmt.Errorf("unset task_ref: %w", err)
		}
		res.Unset = int(upd.ModifiedCount)
	}
	return res, nil
}

func readDocs(ctx context.Context, coll *mongo.Collection) ([]map[string]any, error) {
	return readDocsFiltered(ctx, coll, bson.D{})
}

func readDocsFiltered(ctx context.Context, coll *mongo.Collection, filter bson.D) ([]map[string]any, error) {
	cur, err := coll.Find(ctx, filter, options.Find().SetSort(bson.D{{Key: "_id", Value: 1}}))
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()
	out := []map[string]any{}
	for cur.Next(ctx) {
		var doc map[string]any
		if err := cur.Decode(&doc); err != nil {
			return nil, err
		}
		out = append(out, doc)
	}
	return out, cur.Err()
}

// writeVerifiedJSON writes docs as a JSON array, reads the file back, parses
// it, and refuses a count mismatch: the delete only runs after this succeeds.
func writeVerifiedJSON(path string, docs []map[string]any) error {
	raw, err := json.MarshalIndent(docs, "", "  ")
	if err != nil {
		return fmt.Errorf("encode %s: %w", path, err)
	}
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	back, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read back %s: %w", path, err)
	}
	var parsed []map[string]any
	if err := json.Unmarshal(back, &parsed); err != nil {
		return fmt.Errorf("verify %s: %w", path, err)
	}
	if len(parsed) != len(docs) {
		return fmt.Errorf("backup verification failed for %s: wrote %d parsed %d", path, len(docs), len(parsed))
	}
	return nil
}
