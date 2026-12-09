package agent

// Round failures the platform has to hear about.
//
// A round that ends without a report (provider timeout, token limit, a killed
// container) leaves the goal at queue_state="running": the scheduler skips that
// state, so without a failure report the goal never moves again. The agent owns
// the turn, so it is the only party that knows the round ended badly; this file
// is the one-way message back to the workspace.

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/kobeyoung81/nanosec/nanoprotocol"
	"github.com/kobeyoung81/nanosec/nanoagent/internal/config"
)

// reportRoundFailure tells the workspace that this round did not produce a
// report. It is best effort: the user already sees the turn error, and a
// workspace that cannot be reached will reclaim the round by lease anyway.
func (a *Agent) reportRoundFailure(msg *nanoprotocol.InboundMessage, category, detail string) {
	gc := goalContextOf(msg)
	if gc.GoalID == "" {
		return
	}
	base := strings.TrimRight(config.WorkspaceURL(), "/")
	if base == "" {
		return
	}
	body, err := json.Marshal(map[string]any{
		"round":    gc.Round,
		"category": category,
		"detail":   detail,
	})
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		base+"/goals/"+url.PathEscape(gc.GoalID)+"/round-failed", bytes.NewReader(body))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	if token := config.InternalToken(); token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		slog.Warn("report round failure: request failed", "goal", gc.GoalID, "round", gc.Round, "error", err)
		return
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 300 {
		// 409 means the round already ended (a late report won): not a problem.
		slog.Debug("report round failure: not applied", "goal", gc.GoalID, "round", gc.Round, "status", resp.StatusCode)
	}
}
