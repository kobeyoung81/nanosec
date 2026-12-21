package service

import (
	"context"
	"errors"
	"fmt"
	"regexp"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/todo"
)

// todoRepo is the backlog's storage. It is one document per write with a
// compare-and-set on rev, because the deployment has no replica set and thus no
// multi-document transaction. A unit test injects the in-memory implementation,
// which enforces the same rev window under one mutex.
type todoRepo interface {
	Create(ctx context.Context, t *store.Todo) error
	Load(ctx context.Context, id string) (*store.Todo, error)
	CAS(ctx context.Context, id string, rev int64, mutate func(*store.Todo)) error
	List(ctx context.Context, f bson.M, sort bson.D, skip, limit int64) ([]store.Todo, error)
	// ListByPriority orders by the priority rank before the usual recency keys:
	// P0…P3 then unset, which the plain sort cannot express without a stored rank
	// (FR-11). Paging stays in the database, so page two is the same order.
	ListByPriority(ctx context.Context, f bson.M, skip, limit int64) ([]store.Todo, error)
	Count(ctx context.Context, f bson.M) (int64, error)
	All(ctx context.Context, f bson.M) ([]store.Todo, error)
	Group(ctx context.Context, field string, f bson.M) (map[string]int64, error)
	NextNumber(ctx context.Context, orgID, buID string) (int64, error)

	SaveBatch(ctx context.Context, b *store.TodoBatch) error
	LoadBatch(ctx context.Context, id string) (*store.TodoBatch, error)
	CASBatch(ctx context.Context, id string, rev int64, mutate func(*store.TodoBatch)) error
	ListBatches(ctx context.Context, f bson.M, sort bson.D) ([]store.TodoBatch, error)
	BatchByInstance(ctx context.Context, instanceID string) (*store.TodoBatch, error)

	Members(ctx context.Context, orgID, buID string) ([]store.TodoMember, error)
	Member(ctx context.Context, orgID, buID, principal string) (*store.TodoMember, error)
	PutMember(ctx context.Context, m *store.TodoMember) error
	DeleteMember(ctx context.Context, orgID, buID, principal string) error
	UnitsOf(ctx context.Context, principal string) ([]store.TodoMember, error)
}

// todos returns the configured repository or builds the Mongo one. A nil
// database leaves it nil and every backlog route answers storage_unavailable.
func (s *Service) todosRepo() todoRepo {
	if s.todos != nil {
		return s.todos
	}
	if s.DB == nil {
		return nil
	}
	s.todos = &mongoTodoRepo{db: s.DB}
	return s.todos
}

type mongoTodoRepo struct {
	db *mongo.Database
}

func (r *mongoTodoRepo) coll() *mongo.Collection { return r.db.Collection("bu_todos") }

func (r *mongoTodoRepo) Create(ctx context.Context, t *store.Todo) error {
	_, err := r.coll().InsertOne(ctx, t)
	if mongo.IsDuplicateKeyError(err) {
		return ErrConflict
	}
	return err
}

func (r *mongoTodoRepo) Load(ctx context.Context, id string) (*store.Todo, error) {
	var t store.Todo
	err := r.coll().FindOne(ctx, bson.M{"_id": id}).Decode(&t)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &t, nil
}

func (r *mongoTodoRepo) CAS(ctx context.Context, id string, rev int64, mutate func(*store.Todo)) error {
	cur, err := r.Load(ctx, id)
	if err != nil {
		return err
	}
	if cur.Rev != rev {
		return todoStateChanged(cur.Rev, cur.UpdatedBy, "")
	}
	next := *cur
	mutate(&next)
	next.Rev = rev + 1
	res, err := r.coll().ReplaceOne(ctx, bson.M{"_id": id, "rev": rev}, &next)
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return todoStateChanged(cur.Rev, cur.UpdatedBy, "")
	}
	return nil
}

func (r *mongoTodoRepo) List(ctx context.Context, f bson.M, sort bson.D, skip, limit int64) ([]store.Todo, error) {
	opts := options.Find().SetSort(sort)
	if limit > 0 {
		opts.SetLimit(limit)
	}
	if skip > 0 {
		opts.SetSkip(skip)
	}
	cur, err := r.coll().Find(ctx, f, opts)
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	out := []store.Todo{}
	for cur.Next(ctx) {
		var t store.Todo
		if err := cur.Decode(&t); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, cur.Err()
}

// ListByPriority computes the rank in an aggregation: no stored derived field,
// so an unset legacy row sorts last without a backfill (E-3).
func (r *mongoTodoRepo) ListByPriority(ctx context.Context, f bson.M, skip, limit int64) ([]store.Todo, error) {
	rank := bson.M{"$switch": bson.M{
		"branches": []bson.M{
			{"case": bson.M{"$eq": []any{"$priority", "P0"}}, "then": 0},
			{"case": bson.M{"$eq": []any{"$priority", "P1"}}, "then": 1},
			{"case": bson.M{"$eq": []any{"$priority", "P2"}}, "then": 2},
			{"case": bson.M{"$eq": []any{"$priority", "P3"}}, "then": 3},
		},
		"default": 4,
	}}
	pipeline := mongo.Pipeline{
		{{Key: "$match", Value: f}},
		{{Key: "$addFields", Value: bson.M{"_rank": rank}}},
		{{Key: "$sort", Value: bson.D{
			{Key: "_rank", Value: 1},
			{Key: "updated_at", Value: -1},
			{Key: "number", Value: -1},
		}}},
	}
	if skip > 0 {
		pipeline = append(pipeline, bson.D{{Key: "$skip", Value: skip}})
	}
	if limit > 0 {
		pipeline = append(pipeline, bson.D{{Key: "$limit", Value: limit}})
	}
	cur, err := r.coll().Aggregate(ctx, pipeline)
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	out := []store.Todo{}
	for cur.Next(ctx) {
		var t store.Todo
		if err := cur.Decode(&t); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, cur.Err()
}

func (r *mongoTodoRepo) Count(ctx context.Context, f bson.M) (int64, error) {
	return r.coll().CountDocuments(ctx, f)
}

func (r *mongoTodoRepo) All(ctx context.Context, f bson.M) ([]store.Todo, error) {
	return r.List(ctx, f, bson.D{{Key: "number", Value: 1}}, 0, 0)
}

// Group is the statistics read: one pass per dimension on the server, instead of
// pulling every row into the process.
func (r *mongoTodoRepo) Group(ctx context.Context, field string, f bson.M) (map[string]int64, error) {
	cur, err := r.coll().Aggregate(ctx, mongo.Pipeline{
		{{Key: "$match", Value: f}},
		{{Key: "$group", Value: bson.M{"_id": "$" + field, "n": bson.M{"$sum": 1}}}},
	})
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	out := map[string]int64{}
	for cur.Next(ctx) {
		var row struct {
			ID any   `bson:"_id"`
			N  int64 `bson:"n"`
		}
		if err := cur.Decode(&row); err != nil {
			return nil, err
		}
		key := ""
		if row.ID != nil {
			key = fmt.Sprint(row.ID)
		}
		out[key] += row.N
	}
	return out, cur.Err()
}

func (r *mongoTodoRepo) NextNumber(ctx context.Context, orgID, buID string) (int64, error) {
	opts := options.FindOneAndUpdate().SetUpsert(true).SetReturnDocument(options.After)
	var c store.TodoCounter
	err := r.db.Collection("bu_todo_counters").FindOneAndUpdate(ctx,
		bson.M{"_id": orgID + "/" + buID},
		bson.M{"$inc": bson.M{"next": 1}},
		opts,
	).Decode(&c)
	if err != nil {
		return 0, err
	}
	return c.Next, nil
}

func (r *mongoTodoRepo) batches() *mongo.Collection { return r.db.Collection("bu_todo_batches") }

func (r *mongoTodoRepo) SaveBatch(ctx context.Context, b *store.TodoBatch) error {
	_, err := r.batches().InsertOne(ctx, b)
	return err
}

func (r *mongoTodoRepo) LoadBatch(ctx context.Context, id string) (*store.TodoBatch, error) {
	var b store.TodoBatch
	err := r.batches().FindOne(ctx, bson.M{"_id": id}).Decode(&b)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &b, nil
}

func (r *mongoTodoRepo) CASBatch(ctx context.Context, id string, rev int64, mutate func(*store.TodoBatch)) error {
	cur, err := r.LoadBatch(ctx, id)
	if err != nil {
		return err
	}
	if cur.Rev != rev {
		return todoStateChanged(cur.Rev, "", "")
	}
	next := *cur
	mutate(&next)
	next.Rev = rev + 1
	res, err := r.batches().ReplaceOne(ctx, bson.M{"_id": id, "rev": rev}, &next)
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return todoStateChanged(cur.Rev, "", "")
	}
	return nil
}

func (r *mongoTodoRepo) ListBatches(ctx context.Context, f bson.M, sort bson.D) ([]store.TodoBatch, error) {
	cur, err := r.batches().Find(ctx, f, options.Find().SetSort(sort))
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	out := []store.TodoBatch{}
	for cur.Next(ctx) {
		var b store.TodoBatch
		if err := cur.Decode(&b); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, cur.Err()
}

func (r *mongoTodoRepo) BatchByInstance(ctx context.Context, instanceID string) (*store.TodoBatch, error) {
	var b store.TodoBatch
	err := r.batches().FindOne(ctx, bson.M{"instance_id": instanceID}).Decode(&b)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &b, nil
}

func (r *mongoTodoRepo) members() *mongo.Collection { return r.db.Collection("bu_todo_members") }

func (r *mongoTodoRepo) Members(ctx context.Context, orgID, buID string) ([]store.TodoMember, error) {
	cur, err := r.members().Find(ctx, bson.M{"org_id": orgID, "bu_id": buID},
		options.Find().SetSort(bson.D{{Key: "added_at", Value: 1}}))
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	out := []store.TodoMember{}
	for cur.Next(ctx) {
		var m store.TodoMember
		if err := cur.Decode(&m); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, cur.Err()
}

func (r *mongoTodoRepo) Member(ctx context.Context, orgID, buID, principal string) (*store.TodoMember, error) {
	var m store.TodoMember
	err := r.members().FindOne(ctx, bson.M{"org_id": orgID, "bu_id": buID, "principal": principal}).Decode(&m)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &m, nil
}

func (r *mongoTodoRepo) PutMember(ctx context.Context, m *store.TodoMember) error {
	_, err := r.members().ReplaceOne(ctx,
		bson.M{"org_id": m.OrgID, "bu_id": m.BUID, "principal": m.Principal}, m,
		options.Replace().SetUpsert(true))
	return err
}

func (r *mongoTodoRepo) DeleteMember(ctx context.Context, orgID, buID, principal string) error {
	_, err := r.members().DeleteOne(ctx, bson.M{"org_id": orgID, "bu_id": buID, "principal": principal})
	return err
}

func (r *mongoTodoRepo) UnitsOf(ctx context.Context, principal string) ([]store.TodoMember, error) {
	cur, err := r.members().Find(ctx, bson.M{"principal": principal},
		options.Find().SetSort(bson.D{{Key: "added_at", Value: 1}}))
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	out := []store.TodoMember{}
	for cur.Next(ctx) {
		var m store.TodoMember
		if err := cur.Decode(&m); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, cur.Err()
}

// todoFilterDoc is the one query builder the list and the statistics share.
// Derived from todo.Filter, field for field, so "statistics == the list under
// the same filter" is an equation rather than two similar queries.
func todoFilterDoc(f todo.Filter) bson.M {
	f = todo.Normalize(f)
	q := bson.M{"deleted_at": nil}
	switch f.View {
	case todo.ViewPending:
		q = bson.M{
			"transfer.state":      "pending",
			"transfer.target_org": f.OrgID,
			"transfer.target_bu":  f.BUID,
		}
	case todo.ViewTransferred:
		q = bson.M{
			"transfer.state":      "accepted",
			"transfer.source_org": f.OrgID,
			"transfer.source_bu":  f.BUID,
		}
	case todo.ViewTriage:
		q["org_id"], q["bu_id"] = f.OrgID, f.BUID
		q["triage.open"] = true
	default:
		q["org_id"], q["bu_id"] = f.OrgID, f.BUID
	}
	// The archive mode and an explicit state are an intersection, the same way
	// todo.Match reads them: "archived only" plus "done" matches nothing.
	// Without an explicit state the default list also drops finished rows.
	switch {
	case len(f.Status) > 0:
		statuses := f.Status
		switch f.Archived {
		case todo.ArchivedOnly:
			statuses = keepStatus(statuses, string(todo.StatusArchived))
		case todo.ArchivedExclude:
			statuses = dropStatus(statuses, string(todo.StatusArchived))
		}
		q["status"] = bson.M{"$in": statuses}
	case todo.DefaultHidesFinished(f):
		q["status"] = bson.M{"$nin": []string{
			string(todo.StatusArchived), string(todo.StatusDone), string(todo.StatusReviewed),
		}}
	case f.Archived == todo.ArchivedOnly:
		q["status"] = todo.StatusArchived
	case f.Archived == todo.ArchivedExclude:
		q["status"] = bson.M{"$ne": todo.StatusArchived}
	}
	if len(f.Type) > 0 {
		q["type"] = bson.M{"$in": f.Type}
	}
	if len(f.Source) > 0 {
		q["source"] = bson.M{"$in": f.Source}
	}
	if len(f.Assignee) > 0 {
		q["assignee"] = bson.M{"$in": f.Assignee}
	}
	if len(f.Priority) > 0 {
		// "unset" must catch both the legacy row that has no field (null) and the
		// new row saved as "". $in, not $or, so the keyword's $or stays intact.
		vals := make([]any, 0, len(f.Priority)+1)
		for _, p := range f.Priority {
			if p == "" {
				vals = append(vals, "", nil)
				continue
			}
			vals = append(vals, p)
		}
		q["priority"] = bson.M{"$in": vals}
	}
	if f.Keyword != "" {
		needle := bson.M{"$regex": regexp.QuoteMeta(f.Keyword), "$options": "i"}
		q["$or"] = []bson.M{
			{"title": needle}, {"problem": needle}, {"deferral.review_condition": needle},
		}
	}
	return q
}

// keepStatus narrows a state list to one value, and returns an empty list when
// it is not named: $in: [] matches nothing, as the intersection requires.
func keepStatus(statuses []string, keep string) []string {
	out := make([]string, 0, 1)
	for _, status := range statuses {
		if status == keep {
			out = append(out, status)
		}
	}
	return out
}

// dropStatus removes one value from a state list.
func dropStatus(statuses []string, drop string) []string {
	out := make([]string, 0, len(statuses))
	for _, status := range statuses {
		if status != drop {
			out = append(out, status)
		}
	}
	return out
}

// todoItem projects the storage document onto the pure rules' view.
func todoItem(t store.Todo) todo.Item {
	it := todo.Item{
		ID: t.ID, OrgID: t.OrgID, BUID: t.BUID, Number: t.Number,
		Status: todo.Status(t.Status), Type: t.Type, Source: t.Source, Assignee: t.Assignee,
		Title: t.Title, Problem: t.Problem, Restricted: t.Restricted, Priority: t.Priority,
		Deleted: t.DeletedAt != nil, BatchID: t.BatchID,
	}
	if t.Deferral != nil {
		it.ReviewCondition = t.Deferral.ReviewCondition
	}
	if t.Triage != nil {
		it.TriageOpen = t.Triage.Open
	}
	if t.Transfer != nil {
		it.TransferState = t.Transfer.State
		it.TransferFromOrg, it.TransferFromBU = t.Transfer.SourceOrg, t.Transfer.SourceBU
		it.TransferToOrg, it.TransferToBU = t.Transfer.TargetOrg, t.Transfer.TargetBU
	}
	if t.MergedInto != nil {
		it.MergedIntoID = t.MergedInto.ID
	}
	return it
}
