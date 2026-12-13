package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// MongoPort is the durable Port. It maps each method to one or two operations so
// the compare-and-set protocol in Store stays the only place that decides.
type MongoPort struct {
	client *mongo.Client
	db     *mongo.Database
}

// OpenMongo connects and pings. The caller owns Close.
func OpenMongo(ctx context.Context, uri, database string) (*MongoPort, error) {
	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		return nil, fmt.Errorf("mongo connect: %w", err)
	}
	if err := client.Ping(ctx, nil); err != nil {
		return nil, fmt.Errorf("mongo ping: %w", err)
	}
	return &MongoPort{client: client, db: client.Database(database)}, nil
}

// DatabaseName pulls the database out of a MongoDB URI (path segment), which is
// where every other module keeps it too.
func DatabaseName(uri string) string {
	rest := uri
	if i := strings.Index(rest, "://"); i >= 0 {
		rest = rest[i+3:]
	}
	if i := strings.Index(rest, "/"); i >= 0 {
		rest = rest[i+1:]
	} else {
		return ""
	}
	if i := strings.Index(rest, "?"); i >= 0 {
		rest = rest[:i]
	}
	return rest
}

// Close releases the connection pool.
func (m *MongoPort) Close(ctx context.Context) error { return m.client.Disconnect(ctx) }

// DB exposes the database for the migration runner and the tests.
func (m *MongoPort) DB() *mongo.Database { return m.db }

func (m *MongoPort) InsertWorkflow(w *Workflow) error {
	_, err := m.db.Collection("bu_workflows").InsertOne(context.Background(), w)
	if mongo.IsDuplicateKeyError(err) {
		return ErrConflict
	}
	return err
}

func (m *MongoPort) LoadWorkflow(id string) (*Workflow, bool) {
	var w Workflow
	err := m.db.Collection("bu_workflows").FindOne(context.Background(), bson.M{"_id": id}).Decode(&w)
	if err != nil {
		return nil, false
	}
	return &w, true
}

func (m *MongoPort) NextSeq(workflowID string) (int64, error) {
	opts := options.FindOneAndUpdate().SetReturnDocument(options.After)
	var w Workflow
	err := m.db.Collection("bu_workflows").FindOneAndUpdate(context.Background(),
		bson.M{"_id": workflowID}, bson.M{"$inc": bson.M{"seq": 1}}, opts).Decode(&w)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, err
	}
	return w.Seq, nil
}

func (m *MongoPort) InsertTask(t *Task) error {
	_, err := m.db.Collection("bu_tasks").InsertOne(context.Background(), t)
	if mongo.IsDuplicateKeyError(err) {
		return ErrConflict
	}
	return err
}

func (m *MongoPort) LoadTask(id string) (*Task, bool) {
	var t Task
	if err := m.db.Collection("bu_tasks").FindOne(context.Background(), bson.M{"_id": id}).Decode(&t); err != nil {
		return nil, false
	}
	return &t, true
}

func (m *MongoPort) ListTasks(match func(*Task) bool) []*Task {
	cur, err := m.db.Collection("bu_tasks").Find(context.Background(), bson.M{})
	if err != nil {
		return nil
	}
	defer cur.Close(context.Background())
	var out []*Task
	for cur.Next(context.Background()) {
		var t Task
		if err := cur.Decode(&t); err != nil {
			continue
		}
		if match == nil || match(&t) {
			out = append(out, &t)
		}
	}
	return out
}

// SweepTasks is one indexed read. A decode failure skips the row, the same way
// ListTasks does, so one malformed document cannot stop the sweep.
func (m *MongoPort) SweepTasks(q TaskSweep) ([]*Task, error) {
	ctx := context.Background()
	cur, err := m.db.Collection("bu_tasks").Find(ctx, q.Doc())
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	var out []*Task
	for cur.Next(ctx) {
		var t Task
		if err := cur.Decode(&t); err != nil {
			continue
		}
		out = append(out, &t)
	}
	return out, cur.Err()
}

// SweepTasksAfter is SweepTasks bounded to one page: the same selector, the ids
// after afterID, at most limit rows, in _id order so a sweep can resume where
// the previous tick stopped.
func (m *MongoPort) SweepTasksAfter(q TaskSweep, afterID string, limit int) ([]*Task, error) {
	ctx := context.Background()
	sel := q.Doc()
	if afterID != "" {
		sel["_id"] = bson.M{"$gt": afterID}
	}
	opts := options.Find().SetSort(bson.D{{Key: "_id", Value: 1}})
	if limit > 0 {
		opts = opts.SetLimit(int64(limit))
	}
	cur, err := m.db.Collection("bu_tasks").Find(ctx, sel, opts)
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	var out []*Task
	for cur.Next(ctx) {
		var t Task
		if err := cur.Decode(&t); err != nil {
			continue
		}
		out = append(out, &t)
	}
	return out, cur.Err()
}

func (m *MongoPort) CASUpdateTask(id, expectState string, expectSeq int64, mutate func(*Task)) error {
	ctx := context.Background()
	var cur Task
	err := m.db.Collection("bu_tasks").FindOne(ctx, bson.M{
		"_id": id, "state": expectState, "seq": expectSeq,
	}).Decode(&cur)
	if errors.Is(err, mongo.ErrNoDocuments) {
		if _, ok := m.LoadTask(id); ok {
			return ErrConflict
		}
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	mutate(&cur)
	cur.Seq++
	res, err := m.db.Collection("bu_tasks").ReplaceOne(ctx,
		bson.M{"_id": id, "state": expectState, "seq": expectSeq}, &cur)
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return ErrConflict
	}
	return nil
}

func (m *MongoPort) AppendEvent(ev *Event) (bool, error) {
	_, err := m.db.Collection("bu_events").InsertOne(context.Background(), ev)
	if mongo.IsDuplicateKeyError(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func (m *MongoPort) MarkEventApplied(id string, at time.Time) error {
	_, err := m.db.Collection("bu_events").UpdateOne(context.Background(),
		bson.M{"_id": id}, bson.M{"$set": bson.M{"applied": true, "applied_at": at}})
	return err
}

func (m *MongoPort) Unapplied(workflowID string, olderThan time.Time) []*Event {
	cur, err := m.db.Collection("bu_events").Find(context.Background(), bson.M{
		"workflow_id": workflowID, "applied": false, "at": bson.M{"$lte": olderThan},
	}, options.Find().SetSort(bson.M{"seq": 1}))
	if err != nil {
		return nil
	}
	defer cur.Close(context.Background())
	var out []*Event
	for cur.Next(context.Background()) {
		var ev Event
		if err := cur.Decode(&ev); err == nil {
			out = append(out, &ev)
		}
	}
	return out
}

func (m *MongoPort) Events(workflowID string) []*Event {
	cur, err := m.db.Collection("bu_events").Find(context.Background(),
		bson.M{"workflow_id": workflowID}, options.Find().SetSort(bson.M{"seq": 1}))
	if err != nil {
		return nil
	}
	defer cur.Close(context.Background())
	var out []*Event
	for cur.Next(context.Background()) {
		var ev Event
		if err := cur.Decode(&ev); err == nil {
			out = append(out, &ev)
		}
	}
	return out
}

// SetWorkflowState is the cancel path; it uses the same seq guard as the
// completion write so a racing tick cannot overwrite the final state.
func (m *MongoPort) SetWorkflowState(id string, expectSeq int64, state string, at time.Time) error {
	res, err := m.db.Collection("bu_workflows").UpdateOne(context.Background(),
		bson.M{"_id": id, "seq": expectSeq},
		bson.M{"$set": bson.M{"state": state, "ended_at": at}})
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return ErrConflict
	}
	return nil
}

func (m *MongoPort) CompleteWorkflow(id string, expectSeq int64, at time.Time) error {
	res, err := m.db.Collection("bu_workflows").UpdateOne(context.Background(),
		bson.M{"_id": id, "seq": expectSeq},
		bson.M{"$set": bson.M{"state": "completed", "ended_at": at}})
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return ErrConflict
	}
	return nil
}
