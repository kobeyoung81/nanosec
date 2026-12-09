package agent

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kobeyoung81/nanosec/nanoprotocol"
	"github.com/kobeyoung81/nanosec/nanoagent/internal/provider"
	"github.com/kobeyoung81/nanosec/nanoagent/internal/tool"
)

// A goal round is dispatched as web:<chat> while the reader's tab is on
// web:<chat>:v2. A /stop from either id has to reach the same turn: before
// conversationKey it did not, and the stop silently did nothing.
func TestStopCancelsAcrossSegments(t *testing.T) {
	a := &Agent{}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	h := a.registerTurn("web:chat-1", cancel)
	if !a.cancelTurn("web:chat-1:v2") {
		t.Fatal("cancelTurn from a later segment must find the turn")
	}
	if ctx.Err() == nil {
		t.Fatal("expected the turn context to be cancelled")
	}
	if a.cancelTurn("web:other") {
		t.Error("cancelTurn should not match another conversation")
	}
	a.unregisterTurn("web:chat-1", h)
	if a.cancelTurn("web:chat-1") {
		t.Error("cancelTurn should return false after unregister")
	}
}

// One conversation must have one execution lock: two ids for the same
// conversation used to mean two turns writing the session at once.
func TestOneLockPerConversation(t *testing.T) {
	a := &Agent{}
	if a.sessionLock("web:chat-1") != a.sessionLock("web:chat-1:v2") {
		t.Fatal("segments of one conversation must share the execution lock")
	}
	if a.sessionLock("web:chat-1") == a.sessionLock("web:chat-2") {
		t.Fatal("different conversations must not share a lock")
	}
}

// A stop that lands while a tool is running must end the loop: the tool's
// results are not worth another model call.
func TestReactLoopStopsAfterCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	chats := 0
	_, _, _, err := reactLoop(ctx, reactRequest{maxIter: 4}, reactHooks{
		buildMessages: func() []provider.Message { return nil },
		chat: func(context.Context, provider.ChatRequest, string) (*provider.ChatResponse, error) {
			chats++
			cancel() // the stop arrives while the completion is in flight
			return &provider.ChatResponse{ToolCalls: []provider.ToolCall{{ID: "1", Name: "bash", Arguments: "{}"}}}, nil
		},
		executeTool: func(context.Context, string, provider.ToolCall) (string, error) {
			return "ok", nil
		},
	})
	if chats != 1 {
		t.Fatalf("model was asked %d times, want 1 after the cancel", chats)
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

// A turn is not started on a context that is already cancelled.
func TestReactLoopDoesNotStartWithACancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	chats := 0
	_, _, _, err := reactLoop(ctx, reactRequest{maxIter: 2}, reactHooks{
		buildMessages: func() []provider.Message { return nil },
		chat: func(context.Context, provider.ChatRequest, string) (*provider.ChatResponse, error) {
			chats++
			return &provider.ChatResponse{Content: "should not happen"}, nil
		},
	})
	if chats != 0 {
		t.Fatalf("the model was asked %d times on a cancelled context", chats)
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

// A cancel that arrives between iterations (during summarization, say) must end
// the loop before the next model call is bought.
func TestReactLoopChecksCancelBetweenIterations(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	chats := 0
	_, _, _, err := reactLoop(ctx, reactRequest{maxIter: 4}, reactHooks{
		buildMessages: func() []provider.Message { return nil },
		beforeIteration: func(iteration int) {
			if iteration == 1 {
				cancel()
			}
		},
		chat: func(context.Context, provider.ChatRequest, string) (*provider.ChatResponse, error) {
			chats++
			return &provider.ChatResponse{ToolCalls: []provider.ToolCall{{ID: "1", Name: "bash", Arguments: "{}"}}}, nil
		},
		executeTool: func(context.Context, string, provider.ToolCall) (string, error) {
			return "ok", nil
		},
	})
	if chats != 1 {
		t.Fatalf("model was asked %d times, want 1", chats)
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

// A report refused because the goal is gone ends the round instead of driving
// another iteration "to fix it".
func TestReactLoopStopsWhenGoalIsGone(t *testing.T) {
	chats := 0
	_, _, _, err := reactLoop(context.Background(), reactRequest{maxIter: 4}, reactHooks{
		buildMessages: func() []provider.Message { return nil },
		chat: func(context.Context, provider.ChatRequest, string) (*provider.ChatResponse, error) {
			chats++
			return &provider.ChatResponse{ToolCalls: []provider.ToolCall{{ID: "1", Name: "goal_report", Arguments: "{}"}}}, nil
		},
		executeTool: func(context.Context, string, provider.ToolCall) (string, error) {
			return "", errGoalGone
		},
	})
	if chats != 1 {
		t.Fatalf("model was asked %d times, want 1", chats)
	}
	if !errors.Is(err, errGoalGone) {
		t.Fatalf("err = %v, want errGoalGone", err)
	}
}

// A cancelled turn must not wait out the retry delay before giving up.
func TestCallLLMDoesNotRetryAfterCancel(t *testing.T) {
	mock := provider.NewMock()
	calls := 0
	mock.StreamFunc = func(context.Context, provider.ChatRequest) (<-chan provider.ChatStreamEvent, error) {
		calls++
		return nil, context.Canceled
	}
	a := &Agent{config: Config{LLMMaxRetries: 3}}
	a.provider = mock

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	started := time.Now()
	_, err := a.callLLM(ctx, provider.ChatRequest{}, &nanoprotocol.InboundMessage{}, "m-1")
	elapsed := time.Since(started)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if calls != 1 {
		t.Fatalf("provider called %d times, want 1", calls)
	}
	if elapsed > 500*time.Millisecond {
		t.Fatalf("a cancelled turn waited %v before returning: it is retrying", elapsed)
	}
}

// stateServer answers the heartbeat. It models the store: a round mismatch and a
// goal that is no longer running are 409; running/verifying/paused are 200.
type stateServer struct {
	status string
	round  int
	beats  atomic.Int64
}

func (s *stateServer) start(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/workspace/goals/", func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/heartbeat") {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		s.beats.Add(1)
		if r.Header.Get("Authorization") == "" {
			t.Errorf("heartbeat carried no token")
		}
		var req struct {
			Round int `json:"round"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)

		switch s.status {
		case "running", "verifying", "paused":
			if req.Round != s.round {
				w.WriteHeader(http.StatusConflict)
				_ = json.NewEncoder(w).Encode(map[string]any{"code": "goal_not_running", "status": s.status})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "status": s.status})
		default:
			w.WriteHeader(http.StatusConflict)
			_ = json.NewEncoder(w).Encode(map[string]any{"code": "goal_not_running", "status": s.status})
		}
	})
	srv := httptest.NewServer(mux)
	t.Setenv("NANOSEC_WORKSPACE_URL", srv.URL)
	t.Cleanup(srv.Close)
	return srv
}

func goalBrief(goalID string, round int, verify bool) *nanoprotocol.InboundMessage {
	return &nanoprotocol.InboundMessage{
		UserID: "u-1", SessionID: "web:chat-1", Channel: "web", ChatID: "chat-1",
		Content: "brief",
		Metadata: map[string]any{
			"source": "goal", "goal_id": goalID, "round": float64(round), "verify": verify,
		},
	}
}

func TestGoalRoundDroppedWhenGoalCancelled(t *testing.T) {
	srv := &stateServer{status: "cancelled", round: 0}
	srv.start(t)
	a := &Agent{config: Config{UserID: "u-1"}}
	if _, ok := a.admitGoalRound(context.Background(), goalBrief("g-1", 0, false)); ok {
		t.Fatal("a brief for a cancelled goal must be dropped")
	}
	if srv.beats.Load() != 1 {
		t.Fatalf("heartbeats = %d, want 1 (the preflight is the heartbeat)", srv.beats.Load())
	}
}

func TestGoalRoundDroppedOnRoundMismatch(t *testing.T) {
	srv := &stateServer{status: "running", round: 2}
	srv.start(t)
	a := &Agent{config: Config{UserID: "u-1"}}
	if _, ok := a.admitGoalRound(context.Background(), goalBrief("g-1", 0, false)); ok {
		t.Fatal("a brief for an older round must be dropped")
	}
}

// A pause lets the current round finish but starts no new one: a brief that
// arrives while paused must not run.
func TestGoalRoundDroppedWhenPaused(t *testing.T) {
	srv := &stateServer{status: "paused", round: 0}
	srv.start(t)
	a := &Agent{config: Config{UserID: "u-1"}}
	if _, ok := a.admitGoalRound(context.Background(), goalBrief("g-1", 0, false)); ok {
		t.Fatal("a brief for a paused goal must be dropped")
	}
}

func TestGoalRoundDroppedForDuplicate(t *testing.T) {
	srv := &stateServer{status: "running", round: 0}
	srv.start(t)
	a := &Agent{config: Config{UserID: "u-1"}}
	key, ok := a.admitGoalRound(context.Background(), goalBrief("g-1", 0, false))
	if !ok {
		t.Fatal("the first brief must run")
	}
	defer a.releaseGoalRound(key)
	if _, ok := a.admitGoalRound(context.Background(), goalBrief("g-1", 0, false)); ok {
		t.Fatal("the second copy of the same round must be dropped")
	}
	if srv.beats.Load() != 1 {
		t.Fatalf("heartbeats = %d, want 1 (the duplicate dies before the preflight)", srv.beats.Load())
	}
}

func TestGoalRoundRunsWhenStillCurrent(t *testing.T) {
	srv := &stateServer{status: "verifying", round: 3}
	srv.start(t)
	a := &Agent{config: Config{UserID: "u-1"}}
	key, ok := a.admitGoalRound(context.Background(), goalBrief("g-1", 3, true))
	if !ok {
		t.Fatal("a verifying brief on the right round must run")
	}
	a.releaseGoalRound(key)
}

func TestHeartbeatCancelsTurnWhenGoalGone(t *testing.T) {
	srv := &stateServer{status: "cancelled"}
	srv.start(t)
	a := &Agent{config: Config{UserID: "u-1"}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	gc := tool.GoalContext{GoalID: "g-1", Round: 0}
	stop := a.startGoalHeartbeatEvery(ctx, gc, cancel, 5*time.Millisecond)
	defer stop()

	select {
	case <-ctx.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("a 409 from the heartbeat must cancel the turn")
	}
	if srv.beats.Load() == 0 {
		t.Fatal("no heartbeat was sent")
	}
}

func TestHeartbeatKeepsTurnForPausedGoal(t *testing.T) {
	srv := &stateServer{status: "paused"}
	srv.start(t)
	a := &Agent{config: Config{UserID: "u-1"}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	gc := tool.GoalContext{GoalID: "g-1", Round: 0}
	stop := a.startGoalHeartbeatEvery(ctx, gc, cancel, 5*time.Millisecond)
	defer stop()

	time.Sleep(50 * time.Millisecond)
	if ctx.Err() != nil {
		t.Fatal("a pause lets the current round finish: the heartbeat must not cancel it")
	}
	if srv.beats.Load() < 2 {
		t.Fatalf("heartbeats = %d, want several", srv.beats.Load())
	}
}

func TestHeartbeatStopsWithTurn(t *testing.T) {
	srv := &stateServer{status: "running"}
	srv.start(t)
	a := &Agent{config: Config{UserID: "u-1"}}
	ctx, cancel := context.WithCancel(context.Background())
	gc := tool.GoalContext{GoalID: "g-1", Round: 0}
	stop := a.startGoalHeartbeatEvery(ctx, gc, cancel, 5*time.Millisecond)
	time.Sleep(30 * time.Millisecond)
	// Only stop(): the context stays alive on purpose, so this proves the done
	// channel is what ends the loop, not a parent cancel.
	stop()
	time.Sleep(20 * time.Millisecond) // let a beat that was already in flight land
	before := srv.beats.Load()
	time.Sleep(40 * time.Millisecond)
	if after := srv.beats.Load(); after != before {
		t.Fatalf("heartbeats kept going after the turn ended: %d → %d", before, after)
	}
}

// The lease is 10 minutes and the heartbeat is half of it: the two constants are
// a contract, and the scheduler's contract test pins the other half.
func TestGoalHeartbeatIntervalIsFiveMinutes(t *testing.T) {
	if goalHeartbeatInterval != 5*time.Minute {
		t.Fatalf("goalHeartbeatInterval = %v, want 5m (half of the 10m lease)", goalHeartbeatInterval)
	}
}
