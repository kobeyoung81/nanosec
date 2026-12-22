package cron

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/kobeyoung81/nanosec/nanoprotocol"
)

// Poster is the one bus call the dispatcher makes: enqueue an inbound message.
type Poster interface {
	PostInbound(ctx context.Context, msg nanoprotocol.InboundMessage) error
}

// ModeResolver asks the platform which mode a task's turn runs in when the task
// itself says "follow" (let the agent's setting decide).
type ModeResolver interface {
	ScheduledTaskMode(ctx context.Context, agentID string) (string, error)
}

// Defaults for the platform dispatcher.
const (
	DefaultInterval = time.Second
	DefaultBatch    = 50
)

// Scheduler is the platform loop: every tick it finds enabled tasks whose
// next_run_at_ms is due, advances each trigger point atomically, and posts one
// inbound message for every advance it won.
//
// The advance happens before the post on purpose (design T-03): a replica that
// loses the advance does not post, so a trigger point fires at most once even
// with several replicas ticking at the same time. A crash between the advance
// and the post loses that one run — never duplicates it.
type Scheduler struct {
	repo  Repo
	post  Poster
	modes ModeResolver
	// Interval, Batch and Now are knobs the tests set; the zero values mean
	// the production defaults.
	Interval time.Duration
	Batch    int
	Now      func() time.Time
	Logger   *slog.Logger

	mu sync.Mutex
}

// NewScheduler builds the dispatcher over the repository and the bus client.
func NewScheduler(repo Repo, post Poster, modes ModeResolver) *Scheduler {
	return &Scheduler{repo: repo, post: post, modes: modes, Logger: slog.Default()}
}

// Run ticks until ctx is cancelled.
func (s *Scheduler) Run(ctx context.Context) {
	interval := s.Interval
	if interval <= 0 {
		interval = DefaultInterval
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if _, err := s.Tick(ctx); err != nil {
				s.Logger.Warn("cron tick failed", "error", err)
			}
		}
	}
}

// Tick runs one dispatch pass and reports how many runs it delivered.
func (s *Scheduler) Tick(ctx context.Context) (int, error) {
	if s.repo == nil {
		return 0, nil
	}
	// One tick at a time inside one process: the ticker and a test calling Tick
	// cannot interleave their advance/post pairs.
	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.now()
	batch := s.Batch
	if batch <= 0 {
		batch = DefaultBatch
	}
	due, err := s.repo.Due(ctx, now.UnixMilli(), batch)
	if err != nil {
		return 0, err
	}
	delivered := 0
	for _, task := range due {
		if task.State.NextRunAtMS == nil {
			continue
		}
		next, enabled, err := advance(task, now)
		if err != nil {
			s.Logger.Warn("cron task has an unusable schedule", "task", task.ID, "error", err)
			continue
		}
		won, err := s.repo.Claim(ctx, task.ID, *task.State.NextRunAtMS, next, enabled, now)
		if err != nil {
			s.Logger.Warn("cron claim failed", "task", task.ID, "error", err)
			continue
		}
		if !won {
			// Another replica (or an earlier tick) already advanced this trigger
			// point; posting here would double-fire it.
			continue
		}
		mode := task.Mode
		if mode == "" {
			mode = ModeBuild
			if s.modes != nil {
				resolved, err := s.modes.ScheduledTaskMode(ctx, task.AgentID)
				if err != nil {
					s.Logger.Warn("resolve scheduled task mode", "task", task.ID, "agent", task.AgentID, "error", err)
				} else if resolved == ModePlan || resolved == ModeBuild {
					mode = resolved
				}
			}
		}
		msg := InboundFor(task, mode, now)
		if s.post == nil {
			_ = s.repo.MarkDelivery(ctx, task.ID, "error", "the bus is not configured")
			continue
		}
		if err := s.post.PostInbound(ctx, msg); err != nil {
			s.Logger.Warn("cron delivery failed", "task", task.ID, "error", err)
			_ = s.repo.MarkDelivery(ctx, task.ID, "error", err.Error())
			continue
		}
		delivered++
	}
	return delivered, nil
}

// advance computes the task's state once this trigger point has been claimed:
// every → now + every_ms, cron → the expression's next hit, at → disabled with
// no next run (one-shot; the row stays so "last run" is readable).
func advance(task *Task, now time.Time) (*int64, bool, error) {
	switch task.Schedule.Kind {
	case KindEvery:
		if task.Schedule.EveryMS == nil {
			return nil, false, fieldError(CodeScheduleInvalid, "every_ms is required")
		}
		next := now.UnixMilli() + *task.Schedule.EveryMS
		return &next, true, nil
	case KindCron:
		schedule, err := ParseExpr(task.Schedule.Expr)
		if err != nil {
			return nil, false, err
		}
		next := schedule.Next(now).UnixMilli()
		return &next, true, nil
	case KindAt:
		return nil, false, nil
	default:
		return nil, false, fieldError(CodeScheduleInvalid, "schedule kind must be every, cron or at")
	}
}

func (s *Scheduler) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}
