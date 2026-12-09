package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/kobeyoung81/nanosec/nanoagent/internal/config"
	"github.com/kobeyoung81/nanosec/nanoagent/internal/tool"
)

// goalHeartbeatInterval is how often a running round proves it is still alive.
//
// It must be shorter than the scheduler's claim lease (10 minutes) with room for
// one missed beat: a live round must never look dead to ReclaimStale, and a dead
// one must still be recovered. Keep it at half the lease.
const goalHeartbeatInterval = 5 * time.Minute

// startGoalHeartbeat keeps this round's claim fresh and watches for the goal
// going away.
//
// The scheduler reclaims a claim it has not heard about within the lease. A
// round that took longer than the lease used to be re-dispatched — a fresh copy
// every five minutes, each one a full turn. The heartbeat is the proof of life
// that makes the lease mean "the process died", not "the round is slow". When the
// goal is cancelled, deleted or has moved on, the same call is how the stop
// reaches a turn whose /stop was lost.
func (a *Agent) startGoalHeartbeat(ctx context.Context, gc tool.GoalContext, cancel context.CancelFunc) func() {
	return a.startGoalHeartbeatEvery(ctx, gc, cancel, goalHeartbeatInterval)
}

// startGoalHeartbeatEvery is the test seam: the interval is the only part of the
// loop that needs a clock.
func (a *Agent) startGoalHeartbeatEvery(ctx context.Context, gc tool.GoalContext, cancel context.CancelFunc, every time.Duration) func() {
	if gc.GoalID == "" || gc.Manual || every <= 0 {
		return func() {}
	}
	done := make(chan struct{})
	go func() {
		ticker := time.NewTicker(every)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
				status, current, err := a.heartbeatGoal(ctx, gc)
				if err != nil {
					// A network error or a 5xx: try again next beat. One missed
					// beat still leaves half the lease.
					slog.Warn("goal heartbeat failed", "goal", gc.GoalID, "round", gc.Round, "error", err)
					continue
				}
				if current {
					// running/verifying renew the claim; paused is answered 200
					// too, because a pause lets the current round finish.
					continue
				}
				slog.Info("goal heartbeat ended the round",
					"goal", gc.GoalID, "round", gc.Round, "verify", gc.Verify, "status", status)
				cancel()
				return
			}
		}
	}()
	return func() { close(done) }
}

// heartbeatGoal reports one beat.
//
// `current` says the goal still holds this round (running, verifying, or paused —
// a pause lets the current round finish). When it is false the caller ends the
// turn; `status` names why (cancelled, missing, …). An error means "could not
// ask", which is not a reason to kill a turn.
func (a *Agent) heartbeatGoal(ctx context.Context, gc tool.GoalContext) (status string, current bool, err error) {
	base := strings.TrimRight(config.WorkspaceURL(), "/")
	if base == "" {
		return "", false, fmt.Errorf("workspace url is not configured")
	}
	target := fmt.Sprintf("%s/api/v1/workspace/goals/%s/heartbeat", base, url.PathEscape(gc.GoalID))
	body, err := json.Marshal(map[string]any{
		"user_id": a.config.UserID,
		"round":   gc.Round,
		"verify":  gc.Verify,
	})
	if err != nil {
		return "", false, err
	}

	reqCtx, cancel := context.WithTimeout(ctx, goalStateTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		return "", false, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+config.InternalToken())

	resp, err := goalStateClient.Do(req)
	if err != nil {
		return "", false, err
	}
	defer func() { _ = resp.Body.Close() }()

	var payload struct {
		OK     bool   `json:"ok"`
		Code   string `json:"code"`
		Status string `json:"status"`
	}
	switch resp.StatusCode {
	case http.StatusOK:
		_ = json.NewDecoder(resp.Body).Decode(&payload)
		if payload.Status == "" {
			payload.Status = "running"
		}
		return payload.Status, true, nil
	case http.StatusNotFound:
		return "missing", false, nil
	case http.StatusConflict:
		_ = json.NewDecoder(resp.Body).Decode(&payload)
		if payload.Status == "" {
			payload.Status = "not-running"
		}
		return payload.Status, false, nil
	default:
		return "", false, fmt.Errorf("workspace answered %s", resp.Status)
	}
}
