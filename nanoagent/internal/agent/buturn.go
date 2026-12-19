package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/kobeyoung81/nanosec/nanoagent/internal/config"
	"github.com/kobeyoung81/nanosec/nanoprotocol"
)

// buTurnMeta is the task binding a business-unit dispatch carries.
type buTurnMeta struct {
	OrgID            string
	WorkflowID       string
	TaskID           string
	DispatchID       string
	ReportURL        string
	HeartbeatSeconds int
}

// buTurnMetadataOf reads metadata.bu. A message without task_id or report_url is
// an ordinary turn (web, cron, goal) and never reports anything.
func buTurnMetadataOf(msg *nanoprotocol.InboundMessage) (buTurnMeta, bool) {
	if msg == nil || msg.Metadata == nil {
		return buTurnMeta{}, false
	}
	raw, ok := msg.Metadata["bu"].(map[string]any)
	if !ok {
		return buTurnMeta{}, false
	}
	meta := buTurnMeta{
		OrgID:      buString(raw["org_id"]),
		WorkflowID: buString(raw["workflow_id"]),
		TaskID:     buString(raw["task_id"]),
		DispatchID: buString(raw["dispatch_id"]),
		ReportURL:  strings.TrimRight(buString(raw["report_url"]), "/"),
	}
	meta.HeartbeatSeconds = buInt(raw["heartbeat_seconds"])
	if meta.OrgID == "" {
		user := strings.TrimPrefix(strings.TrimSpace(msg.UserID), "u:")
		if user != "" {
			meta.OrgID = "u:" + user
		}
	}
	if meta.TaskID == "" || meta.ReportURL == "" {
		return buTurnMeta{}, false
	}
	return meta, true
}

func buString(v any) string {
	s, _ := v.(string)
	return strings.TrimSpace(s)
}

func buInt(v any) int {
	switch n := v.(type) {
	case int:
		return n
	case int64:
		return int(n)
	case float64:
		return int(n)
	case json.Number:
		i, _ := n.Int64()
		return int(i)
	}
	return 0
}

// buTurn is one BU task turn's lifetime: started on turn entry, heartbeats on
// the interval the business unit handed out, and ends with ended/failed (stop
// is silent by contract).
type buTurn struct {
	agent      *Agent
	meta       buTurnMeta
	turnID     string
	interval   time.Duration
	httpClient *http.Client

	mu       sync.Mutex
	terminal bool

	hbOnce sync.Once
	stopCh chan struct{}
	doneCh chan struct{}
}

var buReportClient = &http.Client{Timeout: 5 * time.Second}

func (a *Agent) newBuTurn(msg *nanoprotocol.InboundMessage) *buTurn {
	meta, ok := buTurnMetadataOf(msg)
	if !ok {
		return nil
	}
	return &buTurn{
		agent:      a,
		meta:       meta,
		turnID:     uuid.NewString(),
		interval:   time.Duration(meta.HeartbeatSeconds) * time.Second,
		httpClient: buReportClient,
	}
}

// startBuTurn reports started and runs the heartbeat until the turn ends. A
// report failure is logged only; it must never break the turn.
func (a *Agent) startBuTurn(ctx context.Context, msg *nanoprotocol.InboundMessage) *buTurn {
	bt := a.newBuTurn(msg)
	if bt == nil {
		return nil
	}
	bt.begin(ctx)
	return bt
}

func (t *buTurn) begin(ctx context.Context) {
	if t == nil {
		return
	}
	t.report(TurnEventStarted, "", "")
	if t.interval <= 0 {
		return
	}
	t.stopCh = make(chan struct{})
	t.doneCh = make(chan struct{})
	go func() {
		defer close(t.doneCh)
		ticker := time.NewTicker(t.interval)
		defer ticker.Stop()
		for {
			select {
			case <-t.stopCh:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
				t.report(TurnEventHeartbeat, "", "")
			}
		}
	}()
}

// close stops the heartbeat without reporting (the deferred cleanup path).
func (t *buTurn) close() {
	if t == nil {
		return
	}
	t.stopHeartbeat()
}

func (t *buTurn) stopHeartbeat() {
	if t == nil || t.stopCh == nil {
		return
	}
	t.hbOnce.Do(func() {
		close(t.stopCh)
		<-t.doneCh
	})
}

func (t *buTurn) markTerminal() bool {
	if t == nil {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.terminal {
		return false
	}
	t.terminal = true
	return true
}

// ended reports a normal turn end (including a silent turn).
func (t *buTurn) ended() {
	if !t.markTerminal() {
		return
	}
	t.stopHeartbeat()
	t.report(TurnEventEnded, "", "")
}

// failed reports a turn failure with the existing TurnError* category.
func (t *buTurn) failed(category, detail string) {
	if !t.markTerminal() {
		return
	}
	t.stopHeartbeat()
	if category == "" {
		category = nanoprotocol.TurnErrorInternal
	}
	if category == nanoprotocol.TurnErrorStopped {
		return
	}
	t.report(TurnEventFailed, category, detail)
}

// stopped stops the heartbeat and sends nothing: a user stop and a cancelled
// goal are not failures.
func (t *buTurn) stopped() {
	if !t.markTerminal() {
		return
	}
	t.stopHeartbeat()
}

func (t *buTurn) report(event, category, detail string) {
	if t == nil || t.agent == nil {
		return
	}
	body := map[string]any{
		"org_id":      t.meta.OrgID,
		"workflow_id": t.meta.WorkflowID,
		"task_id":     t.meta.TaskID,
		"agent_id":    strings.TrimPrefix(t.agent.config.AgentID, PrincipalAgentPrefix),
		"dispatch_id": t.meta.DispatchID,
		"turn_id":     t.turnID,
		"event":       event,
		"at":          time.Now().UTC().Format(time.RFC3339),
	}
	if event == TurnEventFailed {
		body["failure"] = map[string]any{"category": category, "detail": detail}
	}
	payload, err := json.Marshal(body)
	if err != nil {
		slog.Warn("bu turn report: encode failed", "task", t.meta.TaskID, "event", event, "error", err)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	target := t.meta.ReportURL + "/internal/v1/bu/turn-reports"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(payload))
	if err != nil {
		slog.Warn("bu turn report: request failed", "task", t.meta.TaskID, "event", event, "error", err)
		return
	}
	req.Header.Set("Content-Type", "application/json")
	if token := config.InternalToken(); token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	client := t.httpClient
	if client == nil {
		client = buReportClient
	}
	resp, err := client.Do(req)
	if err != nil {
		slog.Warn("bu turn report: post failed", "task", t.meta.TaskID, "event", event, "error", err)
		return
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode/100 != 2 {
		slog.Warn("bu turn report: rejected", "task", t.meta.TaskID, "event", event, "status", resp.StatusCode)
	}
}

// TurnEvent* mirror the internal report contract.
const (
	TurnEventStarted   = "started"
	TurnEventEnded     = "ended"
	TurnEventFailed    = "failed"
	TurnEventHeartbeat = "heartbeat"
)

// PrincipalAgentPrefix is the assignee prefix the business unit uses.
const PrincipalAgentPrefix = "agent:"
