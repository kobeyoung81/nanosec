package store

import (
	"context"
	"regexp"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// TaskFilter is the read surface of the task overview. Every field is optional
// except OrgID, which the handler always supplies so one account can never read
// another's tasks.
type TaskFilter struct {
	OrgID    string
	BUID     string
	States   []string
	Assignee string
	Overdue  bool
	// Q matches the task key or the instance id, so the console's one search box
	// can find "R3" and "#1024" alike. It is a prefix/substring match, not a
	// full-text index.
	Q     string
	Limit int
	Skip  int
}

// DefaultTaskLimit is what the task page shows without asking; MaxTaskLimit is
// the ceiling a caller cannot raise by sending a bigger number.
const (
	DefaultTaskLimit = 50
	MaxTaskLimit     = 200
)

// NormalizeTaskLimit clamps a requested page size.
func NormalizeTaskLimit(n int) int {
	if n <= 0 {
		return DefaultTaskLimit
	}
	if n > MaxTaskLimit {
		return MaxTaskLimit
	}
	return n
}

// taskFilterDoc is pure so the query shape can be tested without a database.
func taskFilterDoc(f TaskFilter) bson.M {
	q := bson.M{}
	if f.OrgID != "" {
		q["org_id"] = f.OrgID
	}
	if f.BUID != "" {
		q["bu_id"] = f.BUID
	}
	if len(f.States) > 0 {
		q["state"] = bson.M{"$in": f.States}
	}
	if f.Assignee != "" {
		q["assignee"] = f.Assignee
	}
	if f.Overdue {
		// $ne: null excludes both a missing field and an explicit null.
		q["breached_at"] = bson.M{"$ne": nil}
	}
	if f.Q != "" {
		// Quote the needle: a user typing "R3.*" must search for that text, not
		// run a regex. The fields are small and the filter is always scoped to an
		// organisation, so a substring regex is acceptable here.
		needle := bson.M{"$regex": regexp.QuoteMeta(f.Q), "$options": "i"}
		q["$or"] = []bson.M{{"task_key": needle}, {"workflow_id": needle}}
	}
	return q
}

// QueryTasks reads tasks by ownership and state. It is the indexed path the
// task overview uses; ListTasks stays for the engine's full sweeps.
func QueryTasks(ctx context.Context, db *mongo.Database, f TaskFilter) ([]*Task, error) {
	opts := options.Find().
		SetSort(bson.M{"updated_at": -1}).
		SetLimit(int64(NormalizeTaskLimit(f.Limit))).
		SetSkip(int64(f.Skip))
	cur, err := db.Collection("bu_tasks").Find(ctx, taskFilterDoc(f), opts)
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	out := []*Task{}
	for cur.Next(ctx) {
		var t Task
		if err := cur.Decode(&t); err != nil {
			continue
		}
		out = append(out, &t)
	}
	return out, cur.Err()
}

// CountTasks is the total behind a page: the console shows "1–50 of N" and the
// inbox badge needs the same number, both under the same filter as the page.
func CountTasks(ctx context.Context, db *mongo.Database, f TaskFilter) (int64, error) {
	return db.Collection("bu_tasks").CountDocuments(ctx, taskFilterDoc(f))
}

// BackfillTaskOwnership fills org_id/bu_id on tasks written before the fields
// existed. It only touches documents that lack org_id, so running it on every
// boot is a no-op after the first pass.
func BackfillTaskOwnership(ctx context.Context, db *mongo.Database) (int64, error) {
	cur, err := db.Collection("bu_workflows").Find(ctx, bson.M{},
		options.Find().SetProjection(bson.M{"org_id": 1, "bu_id": 1}))
	if err != nil {
		return 0, err
	}
	defer cur.Close(ctx)
	var total int64
	for cur.Next(ctx) {
		var w struct {
			ID    string `bson:"_id"`
			OrgID string `bson:"org_id"`
			BUID  string `bson:"bu_id"`
		}
		if err := cur.Decode(&w); err != nil || w.ID == "" || w.OrgID == "" {
			continue
		}
		res, err := db.Collection("bu_tasks").UpdateMany(ctx,
			bson.M{"workflow_id": w.ID, "org_id": bson.M{"$exists": false}},
			bson.M{"$set": bson.M{"org_id": w.OrgID, "bu_id": w.BUID}})
		if err != nil {
			return total, err
		}
		total += res.ModifiedCount
	}
	return total, cur.Err()
}
