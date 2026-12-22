package cron

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kobeyoung81/nanosec/nanoprotocol"
)

type recordPoster struct {
	mu   sync.Mutex
	msgs []nanoprotocol.InboundMessage
	err  error
}

func (p *recordPoster) PostInbound(_ context.Context, msg nanoprotocol.InboundMessage) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.err != nil {
		return p.err
	}
	p.msgs = append(p.msgs, msg)
	return nil
}

func (p *recordPoster) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.msgs)
}

type stubModes struct {
	mode string
	err  error
}

func (m stubModes) ScheduledTaskMode(context.Context, string) (string, error) {
	return m.mode, m.err
}

func everyTask(id, userID, agentID string, next time.Time, everyMS int64) *Task {
	n := next.UnixMilli()
	return &Task{
		ID: id, UserID: userID, AgentID: agentID, Name: "patrol", Message: "check the logs",
		Channel: "web", ChatID: "task-" + id, Mode: "",
		Enabled:  true,
		Schedule: Schedule{Kind: KindEvery, EveryMS: &everyMS},
		State:    State{NextRunAtMS: &n},
	}
}

func newTestScheduler(repo Repo, post Poster, modes ModeResolver, now time.Time) *Scheduler {
	s := NewScheduler(repo, post, modes)
	s.Now = func() time.Time { return now }
	return s
}

func TestNoGoalDispatchWithoutTasks(t *testing.T) {
	repo := NewMemoryRepo()
	post := &recordPoster{}
	s := newTestScheduler(repo, post, stubModes{mode: "build"}, time.Now())
	if n, err := s.Tick(context.Background()); err != nil || n != 0 {
		t.Fatalf("tick = %d, %v, want 0", n, err)
	}
	if post.count() != 0 {
		t.Fatalf("posted %d messages with no task", post.count())
	}
}

func TestDispatchToTargetAgentsOwnConversation(t *testing.T) {
	now := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	repo := NewMemoryRepo()
	task := everyTask("cron-1", "u1", "agent-b", now.Add(-time.Second), 60_000)
	task.ChatID = "task-abc"
	task.Mode = "build"
	if err := repo.Create(context.Background(), task); err != nil {
		t.Fatal(err)
	}
	post := &recordPoster{}
	s := newTestScheduler(repo, post, stubModes{mode: "plan"}, now)
	if n, err := s.Tick(context.Background()); err != nil || n != 1 {
		t.Fatalf("tick = %d, %v, want 1", n, err)
	}
	if post.count() != 1 {
		t.Fatalf("posted %d messages", post.count())
	}
	msg := post.msgs[0]
	if msg.AgentID != "agent-b" || msg.UserID != "u1" {
		t.Fatalf("target = %s/%s", msg.UserID, msg.AgentID)
	}
	if msg.SessionID != "web:task-abc" || msg.Channel != "web" || msg.ChatID != "task-abc" {
		t.Fatalf("session = %s (%s/%s)", msg.SessionID, msg.Channel, msg.ChatID)
	}
	if msg.SenderID != "cron" {
		t.Fatalf("sender = %q", msg.SenderID)
	}
	if !strings.Contains(msg.Content, "check the logs") || !strings.Contains(msg.Content, "patrol") {
		t.Fatalf("content = %q", msg.Content)
	}
	if msg.Metadata["source"] != "cron" || msg.Metadata["cron_job"] != "cron-1" ||
		msg.Metadata["cron_name"] != "patrol" || msg.Metadata["agent_mode"] != "build" {
		t.Fatalf("metadata = %v", msg.Metadata)
	}
}

func TestOncePerTriggerPointAndDisabledSkipped(t *testing.T) {
	now := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	repo := NewMemoryRepo()
	task := everyTask("cron-1", "u1", "agent-a", now.Add(-time.Second), 60_000)
	off := everyTask("cron-off", "u1", "agent-a", now.Add(-time.Second), 60_000)
	off.Enabled = false
	if err := repo.Create(context.Background(), task); err != nil {
		t.Fatal(err)
	}
	if err := repo.Create(context.Background(), off); err != nil {
		t.Fatal(err)
	}
	post := &recordPoster{}
	// Two schedulers on one repo are two replicas ticking at the same time.
	a := newTestScheduler(repo, post, stubModes{mode: "build"}, now)
	b := newTestScheduler(repo, post, stubModes{mode: "build"}, now)
	var wg sync.WaitGroup
	wg.Add(2)
	for _, s := range []*Scheduler{a, b} {
		go func(s *Scheduler) {
			defer wg.Done()
			_, _ = s.Tick(context.Background())
		}(s)
	}
	wg.Wait()
	if post.count() != 1 {
		t.Fatalf("delivered %d for one trigger point, want 1", post.count())
	}
	for _, m := range post.msgs {
		if m.Metadata["cron_job"] == "cron-off" {
			t.Fatal("disabled task fired")
		}
	}
}

func TestSameTaskSameConversationDifferentTasksDiffer(t *testing.T) {
	now := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	repo := NewMemoryRepo()
	a := everyTask("cron-a", "u1", "agent-a", now.Add(-time.Second), 60_000)
	b := everyTask("cron-b", "u1", "agent-a", now.Add(-time.Second), 60_000)
	if err := repo.Create(context.Background(), a); err != nil {
		t.Fatal(err)
	}
	if err := repo.Create(context.Background(), b); err != nil {
		t.Fatal(err)
	}
	post := &recordPoster{}
	s := newTestScheduler(repo, post, stubModes{mode: "build"}, now)
	if _, err := s.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	later := now.Add(2 * time.Minute)
	s.Now = func() time.Time { return later }
	if _, err := s.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if post.count() != 4 {
		t.Fatalf("delivered %d, want 4", post.count())
	}
	byTask := map[string][]string{}
	for _, m := range post.msgs {
		byTask[m.Metadata["cron_job"].(string)] = append(byTask[m.Metadata["cron_job"].(string)], m.SessionID)
	}
	if len(byTask["cron-a"]) != 2 || byTask["cron-a"][0] != byTask["cron-a"][1] {
		t.Fatalf("one task changed conversation: %v", byTask["cron-a"])
	}
	if byTask["cron-a"][0] == byTask["cron-b"][0] {
		t.Fatalf("two tasks share a conversation: %v", byTask)
	}
}

func TestThreeScheduleKinds(t *testing.T) {
	now := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	ctx := context.Background()

	// every: the next run is exactly every_ms after the tick.
	repo := NewMemoryRepo()
	every := everyTask("cron-every", "u1", "a", now.Add(-time.Second), 60_000)
	if err := repo.Create(ctx, every); err != nil {
		t.Fatal(err)
	}
	post := &recordPoster{}
	s := newTestScheduler(repo, post, stubModes{mode: "build"}, now)
	if _, err := s.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	got, err := repo.Get(ctx, "u1", "cron-every")
	if err != nil {
		t.Fatal(err)
	}
	if got.State.NextRunAtMS == nil || *got.State.NextRunAtMS != now.UnixMilli()+60_000 {
		t.Fatalf("every next = %v, want %d", got.State.NextRunAtMS, now.UnixMilli()+60_000)
	}

	// cron: next is the expression's next hit.
	cronRepo := NewMemoryRepo()
	n := now.Add(-time.Second).UnixMilli()
	ct := &Task{ID: "cron-c", UserID: "u1", AgentID: "a", Name: "c", Message: "m", Channel: "web", ChatID: "task-c",
		Enabled: true, Schedule: Schedule{Kind: KindCron, Expr: "0 9 * * *"}, State: State{NextRunAtMS: &n}}
	if err := cronRepo.Create(ctx, ct); err != nil {
		t.Fatal(err)
	}
	cpost := &recordPoster{}
	cs := newTestScheduler(cronRepo, cpost, stubModes{mode: "build"}, now)
	if _, err := cs.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	cgot, err := cronRepo.Get(ctx, "u1", "cron-c")
	if err != nil {
		t.Fatal(err)
	}
	wantNext := time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC).UnixMilli()
	if cgot.State.NextRunAtMS == nil || *cgot.State.NextRunAtMS != wantNext {
		t.Fatalf("cron next = %v, want %d", cgot.State.NextRunAtMS, wantNext)
	}

	// at: fires once, then disabled with no next run.
	atRepo := NewMemoryRepo()
	atTime := now.Add(-time.Second).UnixMilli()
	at := &Task{ID: "cron-at", UserID: "u1", AgentID: "a", Name: "at", Message: "m", Channel: "web", ChatID: "task-at",
		Enabled: true, Schedule: Schedule{Kind: KindAt, AtMS: &atTime}, State: State{NextRunAtMS: &atTime}}
	if err := atRepo.Create(ctx, at); err != nil {
		t.Fatal(err)
	}
	apost := &recordPoster{}
	as := newTestScheduler(atRepo, apost, stubModes{mode: "build"}, now)
	if _, err := as.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	agot, err := atRepo.Get(ctx, "u1", "cron-at")
	if err != nil {
		t.Fatal(err)
	}
	if agot.Enabled || agot.State.NextRunAtMS != nil {
		t.Fatalf("at after fire: enabled=%v next=%v", agot.Enabled, agot.State.NextRunAtMS)
	}
	as.Now = func() time.Time { return now.Add(time.Hour) }
	if _, err := as.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if apost.count() != 1 {
		t.Fatalf("at fired %d times, want 1", apost.count())
	}
}

func TestModeResolution(t *testing.T) {
	now := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	ctx := context.Background()
	cases := []struct {
		name     string
		taskMode string
		resolver ModeResolver
		wantMode string
	}{
		{"explicit build", "build", stubModes{mode: "plan"}, "build"},
		{"explicit plan", "plan", stubModes{mode: "build"}, "plan"},
		{"follow uses the agent setting", "", stubModes{mode: "plan"}, "plan"},
		{"follow falls back to build on resolver error", "", stubModes{err: errors.New("down")}, "build"},
	}
	for _, c := range cases {
		repo := NewMemoryRepo()
		task := everyTask("cron-m", "u1", "a", now.Add(-time.Second), 60_000)
		task.Mode = c.taskMode
		if err := repo.Create(ctx, task); err != nil {
			t.Fatal(err)
		}
		post := &recordPoster{}
		s := newTestScheduler(repo, post, c.resolver, now)
		if _, err := s.Tick(ctx); err != nil {
			t.Fatal(err)
		}
		if post.count() != 1 {
			t.Fatalf("%s: delivered %d", c.name, post.count())
		}
		if got := post.msgs[0].Metadata["agent_mode"]; got != c.wantMode {
			t.Errorf("%s: agent_mode = %v, want %s", c.name, got, c.wantMode)
		}
	}
}

func TestDeliveryFailureRecordsError(t *testing.T) {
	now := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	repo := NewMemoryRepo()
	task := everyTask("cron-f", "u1", "a", now.Add(-time.Second), 60_000)
	if err := repo.Create(context.Background(), task); err != nil {
		t.Fatal(err)
	}
	post := &recordPoster{err: errors.New("bus down")}
	s := newTestScheduler(repo, post, stubModes{mode: "build"}, now)
	if _, err := s.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	got, _ := repo.Get(context.Background(), "u1", "cron-f")
	if got.State.LastStatus != "error" || !strings.Contains(got.State.LastError, "bus down") {
		t.Fatalf("state = %+v", got.State)
	}
}

// staleDueRepo hands the same due snapshot to every Tick, like two replicas
// that read the due list before either advanced it: the claim is the only thing
// that decides who posts.
type staleDueRepo struct {
	*MemoryRepo
	snapshot []*Task
}

func (r *staleDueRepo) Due(_ context.Context, _ int64, _ int) ([]*Task, error) {
	out := make([]*Task, 0, len(r.snapshot))
	for _, task := range r.snapshot {
		out = append(out, cloneTask(task))
	}
	return out, nil
}

func TestLostClaimDoesNotPost(t *testing.T) {
	now := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	ctx := context.Background()
	mem := NewMemoryRepo()
	task := everyTask("cron-claim", "u1", "agent-a", now.Add(-time.Second), 60_000)
	if err := mem.Create(ctx, task); err != nil {
		t.Fatal(err)
	}
	snap, err := mem.Due(ctx, now.UnixMilli(), 10)
	if err != nil || len(snap) != 1 {
		t.Fatalf("snapshot = %d, %v", len(snap), err)
	}
	repo := &staleDueRepo{MemoryRepo: mem, snapshot: snap}
	post := &recordPoster{}
	s := newTestScheduler(repo, post, stubModes{mode: "build"}, now)
	if n, err := s.Tick(ctx); err != nil || n != 1 {
		t.Fatalf("first tick = %d, %v, want 1", n, err)
	}
	// The second tick sees the same stale due row; its claim loses, so it must
	// not post.
	if n, err := s.Tick(ctx); err != nil || n != 0 {
		t.Fatalf("second tick = %d, %v, want 0", n, err)
	}
	if post.count() != 1 {
		t.Fatalf("posted %d messages for one trigger point, want 1", post.count())
	}
}
