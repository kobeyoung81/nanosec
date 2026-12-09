package agent

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/kobeyoung81/nanosec/nanoprotocol"
	"github.com/kobeyoung81/nanosec/nanoagent/internal/tool"
)

// errGoalGone ends a turn whose goal is no longer running.
//
// It is the one thing a round cannot work around: the report the round exists to
// submit is refused by the host, so continuing only burns tokens. The caller
// turns it into the same neutral stop a /stop produces.
var errGoalGone = errors.New("the goal this round belongs to is no longer running")

// goalStateTimeout bounds the preflight and heartbeat calls. The workspace is a
// sibling container on the same network; a request that takes longer than this
// is a failure to answer, not a slow answer.
const goalStateTimeout = 5 * time.Second

// goalStateClient is shared: one connection pool, one timeout. Tests point the
// workspace URL at an httptest server.
var goalStateClient = &http.Client{Timeout: goalStateTimeout}

// goalState is the part of a goal the agent has to agree on before running a
// round. Anything else in the document is the panel's business.
type goalState struct {
	Status string `json:"status"`
	Round  int    `json:"round"`
}

// goalRoundKey identifies one round of one goal. The verification round keeps
// the work round's number, so the phase is part of the key.
func goalRoundKey(goalID string, round int, verify bool) string {
	return fmt.Sprintf("%s:%d:%t", goalID, round, verify)
}

// admitGoalRound decides whether a scheduler brief may become a turn.
//
// A brief is only valid while the goal is still on the round it names. Three
// things can make it stale, and each has been observed:
//
//   - the goal was cancelled or deleted while the brief sat in the bus queue;
//   - the round was re-dispatched because its claim expired, so a second copy
//     of the same round is already running here;
//   - the round advanced (a report landed) while an older copy waited.
//
// None of them may start a turn: the model would repeat work and its report
// would be refused at the end. The caller releases the returned key when the
// turn ends; "" means this message was not a scheduled brief.
func (a *Agent) admitGoalRound(ctx context.Context, msg *nanoprotocol.InboundMessage) (string, bool) {
	gc := goalContextOf(msg)
	if gc.GoalID == "" || gc.Manual {
		return "", true
	}
	key := goalRoundKey(gc.GoalID, gc.Round, gc.Verify)
	if !a.claimGoalRound(key) {
		logDroppedRound(gc, "this round is already running here", "")
		return "", false
	}
	status, ok := a.goalRoundIsCurrent(ctx, gc)
	if !ok {
		a.releaseGoalRound(key)
		logDroppedRound(gc, "the goal is no longer on this round", status)
		return "", false
	}
	return key, true
}

// claimGoalRound reserves a round for this process, returning false when it is
// already reserved.
func (a *Agent) claimGoalRound(key string) bool {
	a.goalMu.Lock()
	defer a.goalMu.Unlock()
	if a.goalRounds == nil {
		a.goalRounds = make(map[string]string)
	}
	if _, busy := a.goalRounds[key]; busy {
		return false
	}
	a.goalRounds[key] = key
	return true
}

func (a *Agent) releaseGoalRound(key string) {
	if key == "" {
		return
	}
	a.goalMu.Lock()
	delete(a.goalRounds, key)
	a.goalMu.Unlock()
}

func logDroppedRound(gc tool.GoalContext, why, status string) {
	attrs := []any{
		"goal", gc.GoalID,
		"round", gc.Round,
		"verify", gc.Verify,
		"why", why,
	}
	if status != "" {
		attrs = append(attrs, "status", status)
	}
	slog.Info("goal round dropped", attrs...)
}

// goalRoundIsCurrent asks the workspace whether the goal still holds the round
// this brief names.
//
// The question is the heartbeat: one call both proves this round is the current
// one and claims it. A goal that was cancelled, deleted or already advanced
// answers "no", and the brief dies before a session row or a model call. Asking
// and claiming are the same act on purpose — two calls would leave a window in
// which the round could advance between them.
func (a *Agent) goalRoundIsCurrent(ctx context.Context, gc tool.GoalContext) (string, bool) {
	status, current, err := a.heartbeatGoal(ctx, gc)
	if err != nil {
		slog.Warn("goal preflight failed", "goal", gc.GoalID, "error", err)
		return status, false
	}
	if !current {
		return status, false
	}
	want := "running"
	if gc.Verify {
		want = "verifying"
	}
	return status, status == want
}
