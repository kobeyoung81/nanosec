package cron

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/url"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kobeyoung81/nanosec/nanoworkspace/internal/store"
	"github.com/kobeyoung81/nanosec/nanoworkspace/migrations"
)

// mongoRepo opens a throwaway database and applies the workspace manifests.
// Skipped unless NANOSEC_WORKSPACE_MONGO_URI is exported, like the other store
// integration tests (the unit suite runs without a database).
func mongoRepo(t *testing.T) (*store.Store, *MongoRepo, string) {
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
	u.Path = "/workspace_cron_test_" + hex.EncodeToString(b[:])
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
	return st, NewMongoRepo(st.DB()), u.String()
}

func TestTaskSurvivesStoreReopen(t *testing.T) {
	st, repo, uri := mongoRepo(t)
	now := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	task := everyTask("cron-1", "u1", "agent-a", now, 60_000)
	task.CreatedAt = now
	task.UpdatedAt = now
	if err := repo.Create(context.Background(), task); err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := st.Close(context.Background()); err != nil {
		t.Fatalf("close: %v", err)
	}
	st2, err := store.Open(context.Background(), uri)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer func() { _ = st2.Close(context.Background()) }()
	repo2 := NewMongoRepo(st2.DB())
	got, err := repo2.Get(context.Background(), "u1", "cron-1")
	if err != nil {
		t.Fatalf("get after reopen: %v", err)
	}
	if got.ID != task.ID || got.Name != task.Name || got.AgentID != task.AgentID ||
		got.State.NextRunAtMS == nil || *got.State.NextRunAtMS != *task.State.NextRunAtMS {
		t.Fatalf("task changed across reopen: %+v", got)
	}
	// Another account cannot read it.
	if _, err := repo2.Get(context.Background(), "u2", "cron-1"); err != ErrNotFound {
		t.Fatalf("cross-account read error = %v", err)
	}
}

func TestClaimDueOnlyOneWinner(t *testing.T) {
	_, repo, _ := mongoRepo(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	task := everyTask("cron-claim", "u1", "agent-a", now.Add(-time.Second), 60_000)
	if err := repo.Create(ctx, task); err != nil {
		t.Fatalf("create: %v", err)
	}
	due, err := repo.Due(ctx, now.UnixMilli(), 10)
	if err != nil || len(due) != 1 {
		t.Fatalf("due = %d, %v", len(due), err)
	}
	oldNext := *due[0].State.NextRunAtMS
	next := now.UnixMilli() + 60_000
	var wins atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ok, err := repo.Claim(ctx, task.ID, oldNext, &next, true, now)
			if err != nil {
				t.Errorf("claim: %v", err)
				return
			}
			if ok {
				wins.Add(1)
			}
		}()
	}
	wg.Wait()
	if wins.Load() != 1 {
		t.Fatalf("claim winners = %d, want 1", wins.Load())
	}
}
