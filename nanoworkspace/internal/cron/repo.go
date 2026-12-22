package cron

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// CollectionName is the collection this service owns for scheduled tasks.
const CollectionName = "workspace_cron_tasks"

// Repo is the storage half the server and the scheduler share. The Mongo
// implementation is the production one; MemoryRepo is the in-process twin the
// HTTP and scheduler tests run against (no database required).
type Repo interface {
	List(ctx context.Context, userID string) ([]*Task, error)
	Get(ctx context.Context, userID, id string) (*Task, error)
	Create(ctx context.Context, t *Task) error
	Save(ctx context.Context, t *Task) error
	Delete(ctx context.Context, userID, id string) (bool, error)
	Due(ctx context.Context, nowMS int64, limit int) ([]*Task, error)
	// Claim advances one due trigger point atomically. oldNext is the
	// state.next_run_at_ms the caller read; the write only lands while the row
	// still carries it and is still enabled, so two replicas cannot both win.
	Claim(ctx context.Context, id string, oldNext int64, next *int64, enabled bool, now time.Time) (bool, error)
	// MarkDelivery records the outcome of posting the inbound message.
	MarkDelivery(ctx context.Context, id, status, lastError string) error
}

// MongoRepo stores tasks in workspace_cron_tasks.
type MongoRepo struct {
	coll *mongo.Collection
}

// NewMongoRepo builds the repository on the service's database.
func NewMongoRepo(db *mongo.Database) *MongoRepo {
	return &MongoRepo{coll: db.Collection(CollectionName)}
}

// List returns one account's tasks ordered by created_at then _id ascending.
func (r *MongoRepo) List(ctx context.Context, userID string) ([]*Task, error) {
	cur, err := r.coll.Find(ctx, bson.D{{Key: "user_id", Value: userID}},
		options.Find().SetSort(bson.D{{Key: "created_at", Value: 1}, {Key: "_id", Value: 1}}))
	if err != nil {
		return nil, fmt.Errorf("list cron tasks: %w", err)
	}
	defer func() { _ = cur.Close(ctx) }()
	out := []*Task{}
	for cur.Next(ctx) {
		var t Task
		if err := cur.Decode(&t); err != nil {
			return nil, fmt.Errorf("decode cron task: %w", err)
		}
		out = append(out, &t)
	}
	return out, cur.Err()
}

// Get returns one task of the account, or ErrNotFound.
func (r *MongoRepo) Get(ctx context.Context, userID, id string) (*Task, error) {
	var t Task
	err := r.coll.FindOne(ctx, bson.D{{Key: "_id", Value: id}, {Key: "user_id", Value: userID}}).Decode(&t)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get cron task: %w", err)
	}
	return &t, nil
}

// Create inserts a new task.
func (r *MongoRepo) Create(ctx context.Context, t *Task) error {
	if _, err := r.coll.InsertOne(ctx, t); err != nil {
		return fmt.Errorf("create cron task: %w", err)
	}
	return nil
}

// Save replaces the mutable fields of an existing task of the account.
func (r *MongoRepo) Save(ctx context.Context, t *Task) error {
	res, err := r.coll.ReplaceOne(ctx, bson.D{{Key: "_id", Value: t.ID}, {Key: "user_id", Value: t.UserID}}, t)
	if err != nil {
		return fmt.Errorf("save cron task: %w", err)
	}
	if res.MatchedCount == 0 {
		return ErrNotFound
	}
	return nil
}

// Delete removes a task of the account and reports whether a row went away.
func (r *MongoRepo) Delete(ctx context.Context, userID, id string) (bool, error) {
	res, err := r.coll.DeleteOne(ctx, bson.D{{Key: "_id", Value: id}, {Key: "user_id", Value: userID}})
	if err != nil {
		return false, fmt.Errorf("delete cron task: %w", err)
	}
	return res.DeletedCount > 0, nil
}

// Due returns enabled tasks whose next run is at or before nowMS, due first.
func (r *MongoRepo) Due(ctx context.Context, nowMS int64, limit int) ([]*Task, error) {
	if limit <= 0 {
		limit = 50
	}
	filter := bson.D{
		{Key: "enabled", Value: true},
		{Key: "state.next_run_at_ms", Value: bson.D{{Key: "$lte", Value: nowMS}}},
	}
	cur, err := r.coll.Find(ctx, filter,
		options.Find().
			SetSort(bson.D{{Key: "state.next_run_at_ms", Value: 1}, {Key: "_id", Value: 1}}).
			SetLimit(int64(limit)))
	if err != nil {
		return nil, fmt.Errorf("due cron tasks: %w", err)
	}
	defer func() { _ = cur.Close(ctx) }()
	out := []*Task{}
	for cur.Next(ctx) {
		var t Task
		if err := cur.Decode(&t); err != nil {
			return nil, fmt.Errorf("decode cron task: %w", err)
		}
		out = append(out, &t)
	}
	return out, cur.Err()
}

// Claim advances the trigger point: filter on _id + enabled + the exact
// next_run_at_ms read by the caller, so a second caller's filter no longer
// matches once the first one advanced it.
func (r *MongoRepo) Claim(ctx context.Context, id string, oldNext int64, next *int64, enabled bool, now time.Time) (bool, error) {
	set := bson.D{
		{Key: "enabled", Value: enabled},
		{Key: "state.last_run_at_ms", Value: now.UnixMilli()},
		{Key: "state.last_status", Value: "ok"},
		{Key: "state.last_error", Value: ""},
		{Key: "updated_at", Value: now.UTC()},
	}
	if next != nil {
		set = append(set, bson.E{Key: "state.next_run_at_ms", Value: *next})
	}
	update := bson.D{{Key: "$set", Value: set}}
	if next == nil {
		update = append(update, bson.E{Key: "$unset", Value: bson.D{{Key: "state.next_run_at_ms", Value: ""}}})
	}
	res, err := r.coll.UpdateOne(ctx, bson.D{
		{Key: "_id", Value: id},
		{Key: "enabled", Value: true},
		{Key: "state.next_run_at_ms", Value: oldNext},
	}, update)
	if err != nil {
		return false, fmt.Errorf("claim cron task: %w", err)
	}
	return res.ModifiedCount > 0, nil
}

// MarkDelivery records a failed delivery on a task that was already claimed.
func (r *MongoRepo) MarkDelivery(ctx context.Context, id, status, lastError string) error {
	_, err := r.coll.UpdateOne(ctx, bson.D{{Key: "_id", Value: id}},
		bson.D{{Key: "$set", Value: bson.D{
			{Key: "state.last_status", Value: status},
			{Key: "state.last_error", Value: lastError},
		}}})
	if err != nil {
		return fmt.Errorf("mark cron delivery: %w", err)
	}
	return nil
}

// MemoryRepo is the in-process storage twin used by tests. Its Claim holds the
// same compare-and-set rule as the Mongo filter.
type MemoryRepo struct {
	mu    sync.Mutex
	tasks map[string]*Task
}

// NewMemoryRepo returns an empty in-memory repository.
func NewMemoryRepo() *MemoryRepo { return &MemoryRepo{tasks: map[string]*Task{}} }

func cloneTask(t *Task) *Task {
	c := *t
	if t.State.NextRunAtMS != nil {
		v := *t.State.NextRunAtMS
		c.State.NextRunAtMS = &v
	}
	if t.State.LastRunAtMS != nil {
		v := *t.State.LastRunAtMS
		c.State.LastRunAtMS = &v
	}
	if t.Schedule.EveryMS != nil {
		v := *t.Schedule.EveryMS
		c.Schedule.EveryMS = &v
	}
	if t.Schedule.AtMS != nil {
		v := *t.Schedule.AtMS
		c.Schedule.AtMS = &v
	}
	return &c
}

func (m *MemoryRepo) List(_ context.Context, userID string) ([]*Task, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []*Task{}
	for _, t := range m.tasks {
		if t.UserID == userID {
			out = append(out, cloneTask(t))
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].ID < out[j].ID
		}
		return out[i].CreatedAt.Before(out[j].CreatedAt)
	})
	return out, nil
}

func (m *MemoryRepo) Get(_ context.Context, userID, id string) (*Task, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.tasks[id]
	if !ok || t.UserID != userID {
		return nil, ErrNotFound
	}
	return cloneTask(t), nil
}

func (m *MemoryRepo) Create(_ context.Context, t *Task) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.tasks[t.ID]; exists {
		return fmt.Errorf("duplicate cron task id %q", t.ID)
	}
	m.tasks[t.ID] = cloneTask(t)
	return nil
}

func (m *MemoryRepo) Save(_ context.Context, t *Task) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cur, ok := m.tasks[t.ID]
	if !ok || cur.UserID != t.UserID {
		return ErrNotFound
	}
	m.tasks[t.ID] = cloneTask(t)
	return nil
}

func (m *MemoryRepo) Delete(_ context.Context, userID, id string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.tasks[id]
	if !ok || t.UserID != userID {
		return false, nil
	}
	delete(m.tasks, id)
	return true, nil
}

func (m *MemoryRepo) Due(_ context.Context, nowMS int64, limit int) ([]*Task, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []*Task{}
	for _, t := range m.tasks {
		if t.Enabled && t.State.NextRunAtMS != nil && *t.State.NextRunAtMS <= nowMS {
			out = append(out, cloneTask(t))
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := *out[i].State.NextRunAtMS, *out[j].State.NextRunAtMS
		if a == b {
			return out[i].ID < out[j].ID
		}
		return a < b
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (m *MemoryRepo) Claim(_ context.Context, id string, oldNext int64, next *int64, enabled bool, now time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.tasks[id]
	if !ok || !t.Enabled || t.State.NextRunAtMS == nil || *t.State.NextRunAtMS != oldNext {
		return false, nil
	}
	t.Enabled = enabled
	ran := now.UnixMilli()
	t.State.LastRunAtMS = &ran
	t.State.LastStatus = "ok"
	t.State.LastError = ""
	if next != nil {
		v := *next
		t.State.NextRunAtMS = &v
	} else {
		t.State.NextRunAtMS = nil
	}
	t.UpdatedAt = now.UTC()
	return true, nil
}

func (m *MemoryRepo) MarkDelivery(_ context.Context, id, status, lastError string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.tasks[id]
	if !ok {
		return nil
	}
	t.State.LastStatus = status
	t.State.LastError = lastError
	return nil
}
