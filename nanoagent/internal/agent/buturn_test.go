package agent

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/kobeyoung81/nanosec/nanoagent/internal/provider"
	"github.com/kobeyoung81/nanosec/nanoagent/internal/tool"
	"github.com/kobeyoung81/nanosec/nanoprotocol"
)

type buReportRecorder struct {
	mu      sync.Mutex
	reports []map[string]any
	events  chan string
}

func newBuReportServer(t *testing.T) (*httptest.Server, *buReportRecorder) {
	t.Helper()
	rec := &buReportRecorder{events: make(chan string, 32)}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/internal/v1/bu/turn-reports" {
			t.Errorf("report path = %q", r.URL.Path)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode report: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		rec.mu.Lock()
		rec.reports = append(rec.reports, body)
		rec.mu.Unlock()
		if ev, _ := body["event"].(string); ev != "" {
			select {
			case rec.events <- ev:
			default:
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"applied":true,"reason":""}`))
	}))
	t.Cleanup(srv.Close)
	return srv, rec
}

func (r *buReportRecorder) snapshot() []map[string]any {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]map[string]any, len(r.reports))
	copy(out, r.reports)
	return out
}

func (r *buReportRecorder) eventsList() []string {
	out := []string{}
	for _, body := range r.snapshot() {
		if ev, _ := body["event"].(string); ev != "" {
			out = append(out, ev)
		}
	}
	return out
}

func buTurnMessage(sessionID, reportURL string, heartbeat int) *nanoprotocol.InboundMessage {
	return &nanoprotocol.InboundMessage{
		UserID:    "1",
		AgentID:   "a",
		SessionID: sessionID,
		Channel:   "bu",
		ChatID:    "wf_1:T1",
		SenderID:  "bu:bu",
		MessageID: "bu:wf_1:T1:1:a1",
		Content:   "do the task",
		Metadata: map[string]any{
			"source":     "bu",
			"agent_mode": "build",
			"bu": map[string]any{
				"bu_id":             "bu",
				"workflow_id":       "wf_1",
				"workflow":          "flow",
				"task_id":           "wf_1:T1",
				"task_key":          "T1",
				"ack_required":      true,
				"report_url":        reportURL,
				"dispatch_id":       "dispatch-1",
				"heartbeat_seconds": heartbeat,
			},
		},
		Timestamp: time.Now(),
	}
}

func newBuTurnAgent(t *testing.T, resp func(context.Context, provider.ChatRequest) (*provider.ChatResponse, error), reg *tool.Registry) *Agent {
	t.Helper()
	if reg == nil {
		reg = tool.NewRegistry()
	}
	ag, _ := newScheduledAgent(t, t.TempDir(), reg, resp)
	ag.config.UserID = "1"
	ag.config.AgentID = "a"
	ag.busClient = &mockBusClient{}
	return ag
}

func TestBuTurn_StartedAndEndedReportsCarryTheContractFields(t *testing.T) {
	srv, rec := newBuReportServer(t)
	ag := newBuTurnAgent(t, func(context.Context, provider.ChatRequest) (*provider.ChatResponse, error) {
		return &provider.ChatResponse{Content: "done"}, nil
	}, nil)

	err := ag.processMessage(context.Background(), buTurnMessage("bu:wf_1:wf_1:T1", srv.URL, 0))
	if err != nil {
		t.Fatalf("processMessage: %v", err)
	}
	reports := rec.snapshot()
	if len(reports) != 2 {
		t.Fatalf("reports = %d, want 2: %v", len(reports), rec.eventsList())
	}
	if reports[0]["event"] != "started" || reports[1]["event"] != "ended" {
		t.Fatalf("events = [%v %v]", reports[0]["event"], reports[1]["event"])
	}
	first := reports[0]
	for field, want := range map[string]string{
		"org_id": "u:1", "workflow_id": "wf_1", "task_id": "wf_1:T1",
		"agent_id": "a", "dispatch_id": "dispatch-1",
	} {
		if first[field] != want {
			t.Fatalf("%s = %v, want %q", field, first[field], want)
		}
	}
	if first["turn_id"] == "" || first["turn_id"] != reports[1]["turn_id"] {
		t.Fatalf("turn_id first=%v second=%v", first["turn_id"], reports[1]["turn_id"])
	}
	if first["at"] == "" {
		t.Fatal("at is empty")
	}
}

func TestBuTurn_HeartbeatUsesMetadataInterval(t *testing.T) {
	msg := buTurnMessage("bu:wf_1:wf_1:T1", "http://example.invalid", 40)
	bt := (&Agent{}).newBuTurn(msg)
	if bt == nil {
		t.Fatal("bu turn not recognised")
	}
	if bt.interval != 40*time.Second {
		t.Fatalf("interval = %v, want 40s from metadata", bt.interval)
	}
}

func TestBuTurn_HeartbeatRenewsWhileTurnRuns(t *testing.T) {
	srv, rec := newBuReportServer(t)
	release := make(chan struct{})
	ag := newBuTurnAgent(t, func(ctx context.Context, _ provider.ChatRequest) (*provider.ChatResponse, error) {
		select {
		case <-release:
			return &provider.ChatResponse{Content: "done"}, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}, nil)

	done := make(chan error, 1)
	go func() {
		done <- ag.processMessage(context.Background(), buTurnMessage("bu:wf_1:wf_1:T1", srv.URL, 1))
	}()
	// Wait for at least two heartbeats.
	deadline := time.After(4 * time.Second)
	beats := 0
	for beats < 2 {
		select {
		case ev := <-rec.events:
			if ev == "heartbeat" {
				beats++
			}
		case <-deadline:
			t.Fatalf("heartbeats = %d, want at least 2", beats)
		}
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatalf("processMessage: %v", err)
	}
	afterEnd := len(rec.eventsList())
	time.Sleep(1200 * time.Millisecond)
	if got := len(rec.eventsList()); got != afterEnd {
		t.Fatalf("heartbeat continued after the turn ended: %d -> %d", afterEnd, got)
	}
	events := rec.eventsList()
	if events[0] != "started" || events[len(events)-1] != "ended" {
		t.Fatalf("events = %v, want started ... ended", events)
	}
}

func TestBuTurn_FailureReportsCategory(t *testing.T) {
	srv, rec := newBuReportServer(t)
	ag := newBuTurnAgent(t, func(context.Context, provider.ChatRequest) (*provider.ChatResponse, error) {
		return nil, errors.New("boom")
	}, nil)

	err := ag.processMessage(context.Background(), buTurnMessage("bu:wf_1:wf_1:T1", srv.URL, 0))
	if err == nil {
		t.Fatal("processMessage succeeded on a provider failure")
	}
	events := rec.eventsList()
	if len(events) != 2 || events[0] != "started" || events[1] != "failed" {
		t.Fatalf("events = %v, want [started failed]", events)
	}
	failure, _ := rec.snapshot()[1]["failure"].(map[string]any)
	if failure == nil || failure["category"] == "" {
		t.Fatalf("failure payload = %v", failure)
	}
}

func TestBuTurn_SilentTurnReportsEnded(t *testing.T) {
	srv, rec := newBuReportServer(t)
	reg := tool.NewRegistry()
	reg.Register(tool.NewNoReplyTool())
	step := 0
	ag := newBuTurnAgent(t, func(context.Context, provider.ChatRequest) (*provider.ChatResponse, error) {
		step++
		if step == 1 {
			return &provider.ChatResponse{ToolCalls: []provider.ToolCall{{
				ID: "c1", Name: "no_reply", Arguments: `{"reason":"nothing"}`,
			}}}, nil
		}
		return &provider.ChatResponse{Content: "unused"}, nil
	}, reg)
	if err := ag.processMessage(context.Background(), buTurnMessage("bu:wf_1:wf_1:T1", srv.URL, 0)); err != nil {
		t.Fatalf("processMessage: %v", err)
	}
	events := rec.eventsList()
	if len(events) != 2 || events[0] != "started" || events[1] != "ended" {
		t.Fatalf("silent turn events = %v, want [started ended]", events)
	}
}

func TestBuTurn_UserStopSendsNoFailure(t *testing.T) {
	srv, rec := newBuReportServer(t)
	started := make(chan struct{}, 1)
	ag := newBuTurnAgent(t, func(ctx context.Context, _ provider.ChatRequest) (*provider.ChatResponse, error) {
		select {
		case started <- struct{}{}:
		default:
		}
		<-ctx.Done()
		return nil, ctx.Err()
	}, nil)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- ag.processMessage(ctx, buTurnMessage("bu:wf_1:wf_1:T1", srv.URL, 0))
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("provider was never called")
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("processMessage after stop: %v", err)
	}
	events := rec.eventsList()
	for _, ev := range events {
		if ev == "failed" {
			t.Fatalf("a user stop reported failed: %v", events)
		}
	}
	if len(events) != 1 || events[0] != "started" {
		t.Fatalf("stop events = %v, want [started]", events)
	}
}

func TestBuTurn_IgnoredWithoutReportURL(t *testing.T) {
	ag := newBuTurnAgent(t, func(context.Context, provider.ChatRequest) (*provider.ChatResponse, error) {
		return &provider.ChatResponse{Content: "done"}, nil
	}, nil)
	msg := buTurnMessage("web:chat", "", 0)
	if bt := ag.newBuTurn(msg); bt != nil {
		t.Fatal("a message without report_url created a buTurn")
	}
}
