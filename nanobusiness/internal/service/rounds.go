package service

import (
	"time"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
)

// appendRound starts a new round on a task a transition re-opens. The round that
// was sent back keeps its own times: that is the whole point of the array.
func appendRound(t *store.Task, causedBy string, now time.Time) {
	if len(t.Rounds) == 0 {
		// A task created before rounds existed: give it round 1 first, so the
		// rework count does not start at 1 for a task that ran only twice.
		t.Rounds = append(t.Rounds, store.TaskRound{Round: 1, StartedAt: now})
	}
	t.Rounds = append(t.Rounds, store.TaskRound{
		Round: len(t.Rounds) + 1, Rework: true, StartedAt: now, CausedBy: causedBy,
	})
}

// lastRound is the round a write belongs to; nil for a task with no rounds.
func lastRound(t *store.Task) *store.TaskRound {
	if len(t.Rounds) == 0 {
		return nil
	}
	return &t.Rounds[len(t.Rounds)-1]
}

// reworkCount is the number of times a transition sent this task back. Round 1
// is the first implementation, so it is not rework.
func reworkCount(t *store.Task) int {
	if len(t.Rounds) == 0 {
		return 0
	}
	return len(t.Rounds) - 1
}

// RoundRow is one round as the arithmetic sees it: no database, no clock.
type RoundRow struct {
	TaskID       string
	BUID         string
	Round        int
	Rework       bool
	StartedAt    time.Time
	DispatchedAt *time.Time
	AckedAt      *time.Time
	DeliveredAt  *time.Time
}

// RoundSummary is the overview's rework block. A nil average means "no sample":
// showing zero for missing data would be a lie, and nil + omitempty is what lets
// the panel tell "0 秒" from "没有数据".
type RoundSummary struct {
	Rework              int64    `json:"tasks_reworked_7d"`
	DispatchToAckAvgSec *float64 `json:"dispatch_to_ack_avg_seconds,omitempty"`
	DispatchToAckN      int64    `json:"dispatch_to_ack_samples"`
	AckToDeliverAvgSec  *float64 `json:"ack_to_deliver_avg_seconds,omitempty"`
	AckToDeliverN       int64    `json:"ack_to_deliver_samples"`
}

// SummarizeRounds counts the rework rounds that started inside [since, now] and
// averages the two waits of those rounds. One window for all three numbers: a
// round is in or out, never half-counted.
func SummarizeRounds(rows []RoundRow, since, now time.Time) RoundSummary {
	var out RoundSummary
	var d2a, a2d float64
	for _, r := range rows {
		if r.StartedAt.Before(since) || r.StartedAt.After(now) {
			continue
		}
		if r.Rework {
			out.Rework++
		}
		if r.DispatchedAt != nil && r.AckedAt != nil && !r.AckedAt.Before(*r.DispatchedAt) {
			d2a += r.AckedAt.Sub(*r.DispatchedAt).Seconds()
			out.DispatchToAckN++
		}
		if r.AckedAt != nil && r.DeliveredAt != nil && !r.DeliveredAt.Before(*r.AckedAt) {
			a2d += r.DeliveredAt.Sub(*r.AckedAt).Seconds()
			out.AckToDeliverN++
		}
	}
	if out.DispatchToAckN > 0 {
		avg := d2a / float64(out.DispatchToAckN)
		out.DispatchToAckAvgSec = &avg
	}
	if out.AckToDeliverN > 0 {
		avg := a2d / float64(out.AckToDeliverN)
		out.AckToDeliverAvgSec = &avg
	}
	return out
}
