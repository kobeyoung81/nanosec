package service

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/todo"
)

// memTodoRepo is the in-memory backlog. It enforces the same rev window under
// one mutex that a single MongoDB document gives, so the concurrency tests
// exercise the protocol the real backend must implement. Its list executes the
// bson.M the service builds, which keeps todoFilterDoc itself under test.
type memTodoRepo struct {
	mu       sync.Mutex
	todos    map[string]store.Todo
	batches  map[string]store.TodoBatch
	members  map[string]store.TodoMember
	counters map[string]int64
}

func newMemTodoRepo() *memTodoRepo {
	return &memTodoRepo{
		todos:    map[string]store.Todo{},
		batches:  map[string]store.TodoBatch{},
		members:  map[string]store.TodoMember{},
		counters: map[string]int64{},
	}
}

func clone[T any](v T) T {
	raw, _ := json.Marshal(v)
	var out T
	_ = json.Unmarshal(raw, &out)
	return out
}

func (r *memTodoRepo) Create(_ context.Context, t *store.Todo) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.todos[t.ID]; ok {
		return ErrConflict
	}
	r.todos[t.ID] = clone(*t)
	return nil
}

func (r *memTodoRepo) Load(_ context.Context, id string) (*store.Todo, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	t, ok := r.todos[id]
	if !ok {
		return nil, ErrNotFound
	}
	cp := clone(t)
	return &cp, nil
}

func (r *memTodoRepo) CAS(_ context.Context, id string, rev int64, mutate func(*store.Todo)) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	cur, ok := r.todos[id]
	if !ok {
		return ErrNotFound
	}
	if cur.Rev != rev {
		return todoStateChanged(cur.Rev, cur.UpdatedBy, "")
	}
	next := clone(cur)
	mutate(&next)
	next.Rev = rev + 1
	r.todos[id] = next
	return nil
}

func (r *memTodoRepo) List(ctx context.Context, f bson.M, sortDoc bson.D, skip, limit int64) ([]store.Todo, error) {
	rows, err := r.All(ctx, f)
	if err != nil {
		return nil, err
	}
	// sort the way the service asks: the tests only use updated_at desc /
	// number asc, so a two-key sort is enough.
	if len(sortDoc) > 0 {
		sort.SliceStable(rows, func(i, j int) bool {
			for _, key := range sortDoc {
				cmp := compareField(rows[i], rows[j], key.Key)
				if cmp == 0 {
					continue
				}
				if key.Value == -1 {
					return cmp > 0
				}
				return cmp < 0
			}
			return false
		})
	}
	if skip > 0 {
		if skip >= int64(len(rows)) {
			return []store.Todo{}, nil
		}
		rows = rows[skip:]
	}
	if limit > 0 && limit < int64(len(rows)) {
		rows = rows[:limit]
	}
	return rows, nil
}

// ListByPriority is the in-memory twin of the Mongo aggregation: rank first,
// then the two recency keys, then page (FR-11).
func (r *memTodoRepo) ListByPriority(ctx context.Context, f bson.M, skip, limit int64) ([]store.Todo, error) {
	rows, err := r.All(ctx, f)
	if err != nil {
		return nil, err
	}
	sort.SliceStable(rows, func(i, j int) bool {
		ri, rj := todo.PriorityRank(todo.Priority(rows[i].Priority)), todo.PriorityRank(todo.Priority(rows[j].Priority))
		if ri != rj {
			return ri < rj
		}
		if !rows[i].UpdatedAt.Equal(rows[j].UpdatedAt) {
			return rows[i].UpdatedAt.After(rows[j].UpdatedAt)
		}
		return rows[i].Number > rows[j].Number
	})
	if skip > 0 {
		if skip >= int64(len(rows)) {
			return []store.Todo{}, nil
		}
		rows = rows[skip:]
	}
	if limit > 0 && limit < int64(len(rows)) {
		rows = rows[:limit]
	}
	return rows, nil
}

func compareField(a, b store.Todo, key string) int {
	switch key {
	case "number":
		return a.Number - b.Number
	case "updated_at":
		switch {
		case a.UpdatedAt.Before(b.UpdatedAt):
			return -1
		case a.UpdatedAt.After(b.UpdatedAt):
			return 1
		}
		return 0
	}
	return 0
}

func (r *memTodoRepo) Count(ctx context.Context, f bson.M) (int64, error) {
	rows, err := r.All(ctx, f)
	if err != nil {
		return 0, err
	}
	return int64(len(rows)), nil
}

func (r *memTodoRepo) All(_ context.Context, f bson.M) ([]store.Todo, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []store.Todo{}
	for _, t := range r.todos {
		raw, _ := bson.Marshal(t)
		var doc bson.M
		_ = bson.Unmarshal(raw, &doc)
		if matchDoc(doc, f) {
			out = append(out, clone(t))
		}
	}
	return out, nil
}

// Group is the same tally the Mongo pipeline computes: match, then count by one
// field. Empty and missing values land in the "" bucket, as they do there.
func (r *memTodoRepo) Group(ctx context.Context, field string, f bson.M) (map[string]int64, error) {
	rows, err := r.All(ctx, f)
	if err != nil {
		return nil, err
	}
	out := map[string]int64{}
	for _, t := range rows {
		raw, _ := bson.Marshal(t)
		var doc bson.M
		_ = bson.Unmarshal(raw, &doc)
		value, _ := lookup(doc, field)
		key := ""
		if value != nil {
			key = fmt.Sprint(value)
		}
		out[key]++
	}
	return out, nil
}

func (r *memTodoRepo) NextNumber(_ context.Context, orgID, buID string) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	key := orgID + "/" + buID
	r.counters[key]++
	return r.counters[key], nil
}

func (r *memTodoRepo) SaveBatch(_ context.Context, b *store.TodoBatch) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.batches[b.ID] = clone(*b)
	return nil
}

func (r *memTodoRepo) LoadBatch(_ context.Context, id string) (*store.TodoBatch, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	b, ok := r.batches[id]
	if !ok {
		return nil, ErrNotFound
	}
	cp := clone(b)
	return &cp, nil
}

func (r *memTodoRepo) CASBatch(_ context.Context, id string, rev int64, mutate func(*store.TodoBatch)) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	cur, ok := r.batches[id]
	if !ok {
		return ErrNotFound
	}
	if cur.Rev != rev {
		return todoStateChanged(cur.Rev, "", "")
	}
	next := clone(cur)
	mutate(&next)
	next.Rev = rev + 1
	r.batches[id] = next
	return nil
}

func (r *memTodoRepo) ListBatches(_ context.Context, f bson.M, _ bson.D) ([]store.TodoBatch, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []store.TodoBatch{}
	for _, b := range r.batches {
		raw, _ := bson.Marshal(b)
		var doc bson.M
		_ = bson.Unmarshal(raw, &doc)
		if matchDoc(doc, f) {
			out = append(out, clone(b))
		}
	}
	return out, nil
}

func (r *memTodoRepo) BatchByInstance(_ context.Context, instanceID string) (*store.TodoBatch, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, b := range r.batches {
		if b.InstanceID == instanceID {
			cp := clone(b)
			return &cp, nil
		}
	}
	return nil, ErrNotFound
}

func (r *memTodoRepo) Members(_ context.Context, orgID, buID string) ([]store.TodoMember, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []store.TodoMember{}
	for _, m := range r.members {
		if m.OrgID == orgID && m.BUID == buID {
			out = append(out, clone(m))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Principal < out[j].Principal })
	return out, nil
}

func (r *memTodoRepo) Member(_ context.Context, orgID, buID, principal string) (*store.TodoMember, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	m, ok := r.members[orgID+"/"+buID+"/"+principal]
	if !ok {
		return nil, ErrNotFound
	}
	cp := clone(m)
	return &cp, nil
}

func (r *memTodoRepo) PutMember(_ context.Context, m *store.TodoMember) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.members[m.OrgID+"/"+m.BUID+"/"+m.Principal] = clone(*m)
	return nil
}

func (r *memTodoRepo) DeleteMember(_ context.Context, orgID, buID, principal string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.members, orgID+"/"+buID+"/"+principal)
	return nil
}

func (r *memTodoRepo) UnitsOf(_ context.Context, principal string) ([]store.TodoMember, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []store.TodoMember{}
	for _, m := range r.members {
		if m.Principal == principal {
			out = append(out, clone(m))
		}
	}
	return out, nil
}

// --- a small evaluator for exactly the query shapes todoFilterDoc builds ---

func matchDoc(doc bson.M, q bson.M) bool {
	for key, want := range q {
		if key == "$or" {
			any := false
			for _, sub := range want.([]bson.M) {
				if matchDoc(doc, sub) {
					any = true
					break
				}
			}
			if !any {
				return false
			}
			continue
		}
		got, has := lookup(doc, key)
		if !matchValue(got, has, want) {
			return false
		}
	}
	return true
}

func lookup(doc bson.M, path string) (any, bool) {
	parts := strings.Split(path, ".")
	var cur any = doc
	for _, part := range parts {
		switch m := cur.(type) {
		case bson.M:
			cur = m[part]
		case map[string]any:
			cur = m[part]
		case bson.D:
			found := false
			for _, el := range m {
				if el.Key == part {
					cur, found = el.Value, true
					break
				}
			}
			if !found {
				return nil, false
			}
		default:
			return nil, false
		}
		if cur == nil {
			return nil, false
		}
	}
	return cur, true
}

func matchValue(got any, has bool, want any) bool {
	if m, ok := want.(bson.M); ok {
		for op, arg := range m {
			switch op {
			case "$ne":
				if arg == nil {
					if has && got != nil {
						return false
					}
					continue
				}
				if has && equalValue(got, arg) {
					return false
				}
			case "$in":
				// $in carries []string from the ordinary filters and []any from the
				// priority clause, where nil stands for "field missing or null".
				var list []any
				switch v := arg.(type) {
				case []string:
					for _, item := range v {
						list = append(list, item)
					}
				case []any:
					list = v
				default:
					return false
				}
				found := false
				for _, item := range list {
					if item == nil {
						if !has || got == nil {
							found = true
						}
						continue
					}
					if has && equalValue(got, item) {
						found = true
					}
				}
				if !found {
					return false
				}
			case "$nin":
				// $nin is the default list's shape: a missing field matches, a
				// field whose value is in the list does not.
				var list []any
				switch v := arg.(type) {
				case []string:
					for _, item := range v {
						list = append(list, item)
					}
				case []any:
					list = v
				default:
					return false
				}
				for _, item := range list {
					if item == nil {
						if !has || got == nil {
							return false
						}
						continue
					}
					if has && equalValue(got, item) {
						return false
					}
				}
			case "$regex":
				flags := ""
				if f, ok := m["$options"].(string); ok {
					flags = f
				}
				pattern := arg.(string)
				if strings.Contains(flags, "i") {
					pattern = "(?i)" + pattern
				}
				re, err := regexp.Compile(pattern)
				if err != nil {
					return false
				}
				s, ok := got.(string)
				if !ok || !re.MatchString(s) {
					return false
				}
			}
		}
		return true
	}
	if want == nil {
		return !has || got == nil
	}
	return has && equalValue(got, want)
}

func equalValue(got, want any) bool {
	switch w := want.(type) {
	case string:
		s, ok := got.(string)
		return ok && s == w
	case bool:
		b, ok := got.(bool)
		return ok && b == w
	case int:
		return numberValue(got) == float64(w)
	case int64:
		return numberValue(got) == float64(w)
	}
	// Named string types (todo.Status, store.TaskState, ...) reach here; Mongo
	// compares them as their underlying string, and so must the double.
	return fmt.Sprint(got) == fmt.Sprint(want)
}

func numberValue(v any) float64 {
	switch n := v.(type) {
	case int32:
		return float64(n)
	case int64:
		return float64(n)
	case float64:
		return n
	}
	return -1
}

// --- the fixture ---

type todoFixture struct {
	svc       *Service
	repo      *memTodoRepo
	now       time.Time
	units     map[string]string
	instances map[string]string

	missingParams   []string
	missingBindings []string
	startCalls      int
	startErr        error
}

func newTodoFixture(t *testing.T) *todoFixture {
	t.Helper()
	f := &todoFixture{
		repo:      newMemTodoRepo(),
		now:       time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC),
		units:     map[string]string{"u:a/bu1": "Unit One", "u:b/bu2": "Unit Two"},
		instances: map[string]string{},
	}
	f.svc = &Service{
		Store: store.New(store.NewMemPort()),
		Now:   func() time.Time { return f.now },
		todos: f.repo,
	}
	f.svc.todoUnitName = func(_ context.Context, orgID, buID string) (string, bool, error) {
		name, ok := f.units[orgID+"/"+buID]
		return name, ok, nil
	}
	f.svc.todoInstanceState = func(_ context.Context, id string) (string, bool) {
		state, ok := f.instances[id]
		return state, ok
	}
	f.svc.todoCheckStart = func(_ context.Context, _, _, _ string, _ map[string]any, _ map[string]spec.AssetBinding) ([]string, []string, error) {
		return f.missingParams, f.missingBindings, nil
	}
	f.svc.todoStarter = func(_ context.Context, orgID, buID, workflowID, actor string, _ map[string]any, _ map[string]spec.AssetBinding, idem string) (*StartResult, error) {
		if f.startErr != nil {
			return nil, f.startErr
		}
		f.startCalls++
		id := "wf_" + idem
		f.instances[id] = "running"
		return &StartResult{Workflow: &store.Workflow{ID: id, OrgID: orgID, BUID: buID, WorkflowID: workflowID, State: "running"}}, nil
	}
	return f
}

// TestMatchDoc_Nin pins the $nin case the default list's query relies on: a
// value in the list is out, a missing or null field is in, matching Mongo.
func TestMatchDoc_Nin(t *testing.T) {
	q := bson.M{"status": bson.M{"$nin": []string{"archived", "done", "reviewed"}}}
	if !matchDoc(bson.M{"status": "schedulable"}, q) {
		t.Fatal("a status outside $nin must match")
	}
	for _, status := range []string{"archived", "done", "reviewed"} {
		if matchDoc(bson.M{"status": status}, q) {
			t.Fatalf("%s is inside $nin and must not match", status)
		}
	}
	if !matchDoc(bson.M{}, q) {
		t.Fatal("a missing field must match $nin")
	}
	if !matchDoc(bson.M{"status": nil}, q) {
		t.Fatal("a null field must match $nin")
	}

	withNull := bson.M{"status": bson.M{"$nin": []any{nil, "done"}}}
	if matchDoc(bson.M{"status": nil}, withNull) || matchDoc(bson.M{}, withNull) {
		t.Fatal("null inside $nin must exclude null and missing fields")
	}
	if !matchDoc(bson.M{"status": "open"}, withNull) {
		t.Fatal("a non-null value outside $nin with null must still match")
	}
}
