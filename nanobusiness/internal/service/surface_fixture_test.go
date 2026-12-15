package service

import (
	"context"
	"errors"
	"sort"
	"sync"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
)

// memActionRepo is the in-memory action log. It applies the same org filter and
// ordering the Mongo implementation declares, so the query tests exercise the
// interface rather than a mock.
type memActionRepo struct {
	mu         sync.Mutex
	rows       []store.ActionRecord
	failInsert bool
}

func newMemActionRepo() *memActionRepo { return &memActionRepo{} }

func (r *memActionRepo) Insert(_ context.Context, rec *store.ActionRecord) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.failInsert {
		return errors.New("action log unavailable")
	}
	r.rows = append(r.rows, *rec)
	return nil
}

func (r *memActionRepo) List(_ context.Context, orgID string, q ActionRecordQuery) ([]store.ActionRecord, int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	matched := []store.ActionRecord{}
	for _, rec := range r.rows {
		if rec.OrgID != orgID {
			continue
		}
		if q.ObjectType != "" && rec.ObjectType != q.ObjectType {
			continue
		}
		if q.ObjectID != "" && rec.ObjectID != q.ObjectID {
			continue
		}
		if q.Action != "" && rec.Action != q.Action {
			continue
		}
		if q.Result != "" && rec.Result != q.Result {
			continue
		}
		matched = append(matched, rec)
	}
	sort.SliceStable(matched, func(i, j int) bool {
		if !matched[i].At.Equal(matched[j].At) {
			return matched[i].At.After(matched[j].At)
		}
		return matched[i].ID < matched[j].ID
	})
	limit := q.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	total := int64(len(matched))
	if len(matched) > limit {
		matched = matched[:limit]
	}
	return matched, total, nil
}

func (r *memActionRepo) all() []store.ActionRecord {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]store.ActionRecord(nil), r.rows...)
}

func (r *memActionRepo) forObject(objectType, objectID string) []store.ActionRecord {
	out := []store.ActionRecord{}
	for _, rec := range r.all() {
		if rec.ObjectType == objectType && rec.ObjectID == objectID {
			out = append(out, rec)
		}
	}
	return out
}

// withActions attaches a fresh in-memory action log to a backlog fixture.
func (f *todoFixture) withActions() *memActionRepo {
	repo := newMemActionRepo()
	f.svc.actionRecords = repo
	return repo
}

// withActions attaches a fresh in-memory action log to an ack fixture and gives
// it a fake bus so task actions can post.
func (f *ackFixture) withActions() (*memActionRepo, *fakeBus) {
	repo := newMemActionRepo()
	f.svc.actionRecords = repo
	bus := &fakeBus{}
	f.svc.Bus = bus
	return repo, bus
}
