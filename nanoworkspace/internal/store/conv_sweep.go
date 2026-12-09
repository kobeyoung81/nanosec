package store

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/kobeyoung81/nanosec/nanoworkspace/internal/admincfg"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// SweepReport is what one pass changed, for the log line and the CLI.
type SweepReport struct {
	// StalePending counts (message, agent) pairs whose turn was given up on.
	StalePending int
	// ClosedThreads counts the private threads this pass closed.
	ClosedThreads int
	// SystemRows counts the "this turn did not finish" rows written.
	SystemRows int
	// ToolResults counts expired tool_result rows deleted.
	ToolResults int
	// Threads counts closed private threads (and their rows) deleted.
	Threads int
	// TrimmedRows counts old tool_result rows deleted by the per-thread cap.
	TrimmedRows int
}

// sweepBatch bounds one pass: the sweeper runs every minute, so a backlog is
// drained over several passes instead of holding a long-lived cursor.
const sweepBatch = 200

// SweepStalePending gives up on turns that stopped making progress.
//
// A message's pending_agents is the "replying" marker. It is cleared by the
// turn's completion, which never arrives if the agent container dies or the
// forward fails. Age alone is not enough to call a turn dead: a long goal round
// can run for tens of minutes, and it keeps writing process rows while it works.
// So a (message, agent) pair is stale only when the message is older than the
// window AND the agent's private thread for that anchor is not open or has had
// no row in the window.
//
// When every pending agent on a message is stale, the list is cleared, a single
// system row is appended to the topic, and the private threads are closed. The
// stale_noted flag makes a second pass a no-op.
func (s *Store) SweepStalePending(ctx context.Context, now time.Time, ttl time.Duration) (SweepReport, error) {
	return s.sweepStalePending(ctx, now, ttl, false)
}

// CountStalePending reports what a sweep would do without writing anything.
func (s *Store) CountStalePending(ctx context.Context, now time.Time, ttl time.Duration) (SweepReport, error) {
	return s.sweepStalePending(ctx, now, ttl, true)
}

func (s *Store) sweepStalePending(ctx context.Context, now time.Time, ttl time.Duration, dry bool) (SweepReport, error) {
	rep := SweepReport{}
	if ttl <= 0 {
		ttl = 15 * time.Minute
	}
	cutoff := now.UTC().Add(-ttl)
	cur, err := s.messages().Find(ctx, bson.D{
		{Key: "pending_agents", Value: bson.D{{Key: "$exists", Value: true}, {Key: "$ne", Value: bson.A{}}}},
		{Key: "created_at", Value: bson.D{{Key: "$lt", Value: cutoff}}},
	}, options.Find().SetLimit(sweepBatch))
	if err != nil {
		return rep, fmt.Errorf("find stale pending: %w", err)
	}
	rows := []Message{}
	if err := cur.All(ctx, &rows); err != nil {
		_ = cur.Close(ctx)
		return rep, fmt.Errorf("decode stale pending: %w", err)
	}
	_ = cur.Close(ctx)

	for _, m := range rows {
		kept := make([]string, 0, len(m.PendingAgents))
		for _, agentID := range m.PendingAgents {
			active, err := s.convTurnActive(ctx, m.ThreadID, agentID, m.ID, cutoff)
			if err != nil {
				return rep, err
			}
			if active {
				kept = append(kept, agentID)
				continue
			}
			rep.StalePending++
			if dry {
				if th, err := s.GetThread(ctx, PrivateThreadID(m.ThreadID, agentID, m.ID)); err == nil && th.State == "open" {
					rep.ClosedThreads++
				}
				continue
			}
			closed, err := s.closePrivateThread(ctx, PrivateThreadID(m.ThreadID, agentID, m.ID), now)
			if err != nil {
				return rep, err
			}
			if closed {
				rep.ClosedThreads++
			}
		}
		if dry {
			if !m.StaleNoted {
				rep.SystemRows++
			}
			continue
		}
		if len(kept) > 0 {
			if _, err := s.messages().UpdateOne(ctx, bson.D{{Key: "_id", Value: m.ID}},
				bson.D{{Key: "$set", Value: bson.D{{Key: "pending_agents", Value: kept}}}}); err != nil {
				return rep, fmt.Errorf("keep active agents: %w", err)
			}
			continue
		}
		// Everything is stale. The filter makes "clear + note" one atomic claim,
		// so a second pass (or a concurrent one) cannot write a second note.
		res, err := s.messages().UpdateOne(ctx,
			bson.D{{Key: "_id", Value: m.ID}, {Key: "stale_noted", Value: bson.D{{Key: "$ne", Value: true}}}},
			bson.D{{Key: "$set", Value: bson.D{
				{Key: "pending_agents", Value: bson.A{}},
				{Key: "stale_noted", Value: true},
			}}})
		if err != nil {
			return rep, fmt.Errorf("clear stale pending: %w", err)
		}
		if res.MatchedCount == 0 {
			continue
		}
		if _, err := s.AppendMessage(ctx, Message{
			ThreadID:   m.ThreadID,
			AuthorKind: "system",
			AuthorID:   "system",
			Kind:       "system",
			Content:    "这一轮没有完成（" + humanDuration(ttl) + "没有活动，已放弃等待）",
		}); err != nil {
			return rep, fmt.Errorf("note the abandoned turn: %w", err)
		}
		rep.SystemRows++
	}
	return rep, nil
}

// convTurnActive reports whether this agent's turn on this anchor is still
// making progress: its private thread exists, is open, and has a row inside the
// window.
func (s *Store) convTurnActive(ctx context.Context, topicID, agentID, anchorID string, cutoff time.Time) (bool, error) {
	th, err := s.GetThread(ctx, PrivateThreadID(topicID, agentID, anchorID))
	if errors.Is(err, ErrThreadNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if th.State != "open" {
		return false, nil
	}
	var newest struct {
		CreatedAt time.Time `bson:"created_at"`
	}
	err = s.messages().FindOne(ctx, bson.D{{Key: "thread_id", Value: th.ID}},
		options.FindOne().SetSort(bson.D{{Key: "created_at", Value: -1}})).Decode(&newest)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read private thread's newest row: %w", err)
	}
	return newest.CreatedAt.After(cutoff), nil
}

// closePrivateThread closes the thread if it is still open; false means there
// was nothing to close. A missing row is not an error.
func (s *Store) closePrivateThread(ctx context.Context, threadID string, now time.Time) (bool, error) {
	res, err := s.threads().UpdateOne(ctx,
		bson.D{{Key: "_id", Value: threadID}, {Key: "state", Value: "open"}},
		bson.D{{Key: "$set", Value: bson.D{{Key: "state", Value: "closed"}, {Key: "closed_at", Value: now.UTC()}}}})
	if err != nil {
		return false, fmt.Errorf("close private thread: %w", err)
	}
	return res.ModifiedCount > 0, nil
}

// humanDuration renders a window the way the note reads: minutes when whole,
// seconds otherwise.
func humanDuration(d time.Duration) string {
	if d >= time.Minute && d%time.Minute == 0 {
		return fmt.Sprintf("%d 分钟", int(d.Minutes()))
	}
	if d >= time.Minute {
		return fmt.Sprintf("%.0f 分钟", d.Minutes())
	}
	return fmt.Sprintf("%d 秒", int(d.Seconds()))
}

// privateThreadRowCap bounds one private thread. The cap is checked through the
// thread's own next_seq, which only grows, so a capped thread stays a candidate
// and is trimmed a batch at a time until it is back under the cap.
var privateThreadRowCap = 5000

// SweepPrivateThreads expires the reading projection: old tool output, then whole
// closed private threads. It never touches a topic's post/system rows.
func (s *Store) SweepPrivateThreads(ctx context.Context, now time.Time, toolResultTTL, threadTTL time.Duration) (SweepReport, error) {
	return s.sweepPrivateThreads(ctx, now, toolResultTTL, threadTTL, false)
}

// CountPrivateThreads reports what the private-thread pass would do.
func (s *Store) CountPrivateThreads(ctx context.Context, now time.Time, toolResultTTL, threadTTL time.Duration) (SweepReport, error) {
	return s.sweepPrivateThreads(ctx, now, toolResultTTL, threadTTL, true)
}

func (s *Store) sweepPrivateThreads(ctx context.Context, now time.Time, toolResultTTL, threadTTL time.Duration, dry bool) (SweepReport, error) {
	rep := SweepReport{}

	// 1. tool_result rows older than the window. thought/tool_use stay: they are
	//    small and are the part a reader actually follows.
	if toolResultTTL > 0 {
		cutoff := now.UTC().Add(-toolResultTTL)
		for pass := 0; pass < 20; pass++ {
			cur, err := s.messages().Find(ctx, bson.D{
				{Key: "kind", Value: "tool_result"},
				{Key: "created_at", Value: bson.D{{Key: "$lt", Value: cutoff}}},
			}, options.Find().SetProjection(bson.D{{Key: "_id", Value: 1}}).SetLimit(500))
			if err != nil {
				return rep, fmt.Errorf("find expired tool_result: %w", err)
			}
			ids := []string{}
			for cur.Next(ctx) {
				var row struct {
					ID string `bson:"_id"`
				}
				if err := cur.Decode(&row); err == nil {
					ids = append(ids, row.ID)
				}
			}
			_ = cur.Close(ctx)
			if len(ids) == 0 {
				break
			}
			rep.ToolResults += len(ids)
			if dry {
				break
			}
			if _, err := s.messages().DeleteMany(ctx, bson.D{{Key: "_id", Value: bson.D{{Key: "$in", Value: ids}}}}); err != nil {
				return rep, fmt.Errorf("delete expired tool_result: %w", err)
			}
			if len(ids) < 500 {
				break
			}
		}
	}

	// 2. closed private threads older than the window: the thread and its rows go
	//    together. A topic is never selected here (parent_thread_id is empty).
	if threadTTL > 0 {
		cutoff := now.UTC().Add(-threadTTL)
		cur, err := s.threads().Find(ctx, bson.D{
			{Key: "parent_thread_id", Value: bson.D{{Key: "$exists", Value: true}, {Key: "$ne", Value: ""}}},
			{Key: "state", Value: bson.D{{Key: "$ne", Value: "open"}}},
			{Key: "closed_at", Value: bson.D{{Key: "$lt", Value: cutoff}}},
		}, options.Find().SetProjection(bson.D{{Key: "_id", Value: 1}}).SetLimit(200))
		if err != nil {
			return rep, fmt.Errorf("find expired threads: %w", err)
		}
		ids := []string{}
		for cur.Next(ctx) {
			var row struct {
				ID string `bson:"_id"`
			}
			if err := cur.Decode(&row); err == nil {
				ids = append(ids, row.ID)
			}
		}
		_ = cur.Close(ctx)
		for _, id := range ids {
			rep.Threads++
			if dry {
				continue
			}
			if _, err := s.messages().DeleteMany(ctx, bson.D{{Key: "thread_id", Value: id}}); err != nil {
				return rep, fmt.Errorf("delete private thread rows: %w", err)
			}
			if _, err := s.threads().DeleteOne(ctx, bson.D{{Key: "_id", Value: id}}); err != nil {
				return rep, fmt.Errorf("delete private thread: %w", err)
			}
		}
	}

	// 3. a single thread over the row cap: drop its oldest tool_result rows.
	cand, err := s.threads().Find(ctx, bson.D{
		{Key: "parent_thread_id", Value: bson.D{{Key: "$exists", Value: true}, {Key: "$ne", Value: ""}}},
		{Key: "next_seq", Value: bson.D{{Key: "$gt", Value: privateThreadRowCap}}},
	}, options.Find().SetProjection(bson.D{{Key: "_id", Value: 1}}).SetLimit(50))
	if err != nil {
		return rep, fmt.Errorf("find over-cap threads: %w", err)
	}
	candidates := []string{}
	for cand.Next(ctx) {
		var row struct {
			ID string `bson:"_id"`
		}
		if err := cand.Decode(&row); err == nil {
			candidates = append(candidates, row.ID)
		}
	}
	_ = cand.Close(ctx)
	for _, id := range candidates {
		rows, err := s.messages().CountDocuments(ctx, bson.D{{Key: "thread_id", Value: id}})
		if err != nil {
			return rep, fmt.Errorf("count thread rows: %w", err)
		}
		excess := rows - int64(privateThreadRowCap)
		if excess <= 0 {
			continue
		}
		want := excess
		if want > sweepBatch {
			want = sweepBatch
		}
		rep.TrimmedRows += int(want)
		if dry {
			continue
		}
		cur, err := s.messages().Find(ctx, bson.D{{Key: "thread_id", Value: id}, {Key: "kind", Value: "tool_result"}},
			options.Find().SetSort(bson.D{{Key: "seq", Value: 1}}).SetLimit(want).SetProjection(bson.D{{Key: "_id", Value: 1}}))
		if err != nil {
			return rep, fmt.Errorf("find over-cap rows: %w", err)
		}
		old := []string{}
		for cur.Next(ctx) {
			var row struct {
				ID string `bson:"_id"`
			}
			if err := cur.Decode(&row); err == nil {
				old = append(old, row.ID)
			}
		}
		_ = cur.Close(ctx)
		if len(old) > 0 {
			if _, err := s.messages().DeleteMany(ctx, bson.D{{Key: "_id", Value: bson.D{{Key: "$in", Value: old}}}}); err != nil {
				return rep, fmt.Errorf("trim thread rows: %w", err)
			}
		}
	}
	return rep, nil
}

// SweepAll runs the whole conversation sweep once with one configuration.
func (s *Store) SweepAll(ctx context.Context, now time.Time, cfg admincfg.ConvSweep) (SweepReport, error) {
	rep, err := s.SweepStalePending(ctx, now, cfg.PendingTTL)
	if err != nil {
		return rep, err
	}
	priv, err := s.SweepPrivateThreads(ctx, now, cfg.ToolResultTTL, cfg.PrivateThreadTTL)
	rep.ToolResults += priv.ToolResults
	rep.Threads += priv.Threads
	rep.TrimmedRows += priv.TrimmedRows
	return rep, err
}

// CountAll reports what SweepAll would do without writing anything.
func (s *Store) CountAll(ctx context.Context, now time.Time, cfg admincfg.ConvSweep) (SweepReport, error) {
	rep, err := s.CountStalePending(ctx, now, cfg.PendingTTL)
	if err != nil {
		return rep, err
	}
	priv, err := s.CountPrivateThreads(ctx, now, cfg.ToolResultTTL, cfg.PrivateThreadTTL)
	rep.ToolResults += priv.ToolResults
	rep.Threads += priv.Threads
	rep.TrimmedRows += priv.TrimmedRows
	return rep, err
}

// RunConvSweeper runs one pass per configured interval until ctx ends. The
// configuration is read every pass, so a change in admin_config applies on the
// next sweep without a restart.
func RunConvSweeper(ctx context.Context, s *Store, source admincfg.Source) {
	for {
		conf := admincfg.DefaultConvSweep()
		if source != nil {
			conf = source.ConvSweep(ctx)
		}
		interval := conf.Interval
		if interval <= 0 {
			interval = time.Minute
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(interval):
			rep, err := s.SweepAll(ctx, time.Now().UTC(), conf)
			if err != nil {
				slog.Warn("conv sweep", "error", err)
				continue
			}
			if rep.StalePending+rep.ClosedThreads+rep.SystemRows+rep.ToolResults+rep.Threads+rep.TrimmedRows > 0 {
				slog.Info("conv sweep",
					"stale_pending", rep.StalePending,
					"closed_threads", rep.ClosedThreads,
					"system_rows", rep.SystemRows,
					"tool_results", rep.ToolResults,
					"private_threads", rep.Threads,
					"trimmed_rows", rep.TrimmedRows,
					"pending_minutes", int(conf.PendingTTL.Minutes()),
					"tool_result_days", int(conf.ToolResultTTL.Hours()/24),
					"private_thread_days", int(conf.PrivateThreadTTL.Hours()/24))
			}
		}
	}
}
