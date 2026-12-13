package service

import (
	"context"
	"errors"
	"sync"
	"time"

	"go.mongodb.org/mongo-driver/v2/mongo"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
)

// versionCacheCap bounds the definition cache. One entry is the task-key ->
// duration slice of a version (about 1.4 KB), so the cap is about 0.7 MB.
// Versions are append-only and an instance pins its version_id, so an entry
// never goes stale; the cap only bounds memory.
const versionCacheCap = 512

// commitmentTable is the only part of a definition the sweep needs: how long
// after the instance started each task's commitment falls due.
type commitmentTable struct {
	due map[string]time.Duration
}

// breached reports whether the task's commitment is due at now. The instance's
// own start is the anchor, exactly as parseDue anchors on facts.StartedAt.
func (t *commitmentTable) breached(key string, startedAt, now time.Time) bool {
	if t == nil {
		return false
	}
	offset, ok := t.due[key]
	if !ok {
		return false
	}
	if startedAt.IsZero() {
		// parseDue re-anchors on "now" for a zero start, so the due date is
		// always still ahead; nothing can be breached.
		return false
	}
	return !now.Before(startedAt.Add(offset))
}

// tableOf projects a definition onto the commitment slice. A task whose due is
// not parsable, or that declares no commitment, is simply absent — the same
// "continue" the per-instance loop took.
func tableOf(wf spec.Workflow) *commitmentTable {
	due := map[string]time.Duration{}
	for i := range wf.Tasks {
		def := &wf.Tasks[i]
		if def.Commitment == nil || def.Commitment.Due == "" {
			continue
		}
		offset, ok := parseDueOffset(def.Commitment.Due)
		if !ok {
			continue
		}
		due[def.ID] = offset
	}
	return &commitmentTable{due: due}
}

// versionCommitments is a bounded cache keyed by version id. A nil table is a
// real answer ("this version declares no commitment") and is cached like any
// other; a read error is not cached, so the next sweep tries again.
type versionCommitments struct {
	mu    sync.Mutex
	cap   int
	rows  map[string]*commitmentTable
	order []string
}

func newVersionCommitments(capacity int) *versionCommitments {
	if capacity <= 0 {
		capacity = versionCacheCap
	}
	return &versionCommitments{cap: capacity, rows: map[string]*commitmentTable{}}
}

func (c *versionCommitments) get(versionID string) (*commitmentTable, bool) {
	if c == nil {
		return nil, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	table, ok := c.rows[versionID]
	return table, ok
}

func (c *versionCommitments) put(versionID string, table *commitmentTable) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.rows[versionID]; ok {
		c.rows[versionID] = table
		return
	}
	for len(c.rows) >= c.cap && len(c.order) > 0 {
		oldest := c.order[0]
		c.order = c.order[1:]
		delete(c.rows, oldest)
	}
	c.rows[versionID] = table
	c.order = append(c.order, versionID)
}

// commitmentTables answers one table per version. Only the misses are loaded,
// and each loaded version is read once per process (until evicted).
func (s *Service) commitmentTables(ctx context.Context, versionIDs []string) (map[string]*commitmentTable, error) {
	cache := s.commitmentCache()
	out := make(map[string]*commitmentTable, len(versionIDs))
	var firstErr error
	for _, id := range versionIDs {
		if table, ok := cache.get(id); ok {
			out[id] = table
			continue
		}
		table, err := s.loadCommitmentTable(ctx, id)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		cache.put(id, table)
		out[id] = table
	}
	return out, firstErr
}

// loadCommitmentTable reads one version through the same path every other
// reader uses, so the spec seam keeps working in tests. A version that does not
// exist (or is not published) is a cacheable "no commitments"; anything else
// (a database error, an unreadable spec) is returned and left uncached.
func (s *Service) loadCommitmentTable(ctx context.Context, versionID string) (*commitmentTable, error) {
	wfSpec, err := s.workflowSpec(ctx, &store.Workflow{VersionID: versionID})
	if err != nil {
		if errors.Is(err, ErrNotPublished) || errors.Is(err, mongo.ErrNoDocuments) {
			return nil, nil
		}
		return nil, err
	}
	return tableOf(wfSpec), nil
}

// commitmentCache initialises the cache on first use, so a Service built as a
// literal in a test behaves like one built by New/WithPort. The assignment is
// not locked: in production only the single sweep goroutine (main.go's
// sweepLoop) ever reaches it, and New/WithPort have already set the field.
func (s *Service) commitmentCache() *versionCommitments {
	if s.commitments == nil {
		s.commitments = newVersionCommitments(versionCacheCap)
	}
	return s.commitments
}
