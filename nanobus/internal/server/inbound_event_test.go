package server

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kobeyoung81/nanosec/nanoprotocol"
)

// TestInboundEvent_GoalRoundIsEchoed is the fix: a round's brief is inbound and
// has to reach the open conversation, so it becomes a stream event.
func TestInboundEvent_GoalRoundIsEchoed(t *testing.T) {
	ev, ok := inboundEvent(nanoprotocol.InboundMessage{
		UserID: "u1", AgentID: "a1", Channel: "web", ChatID: "c1", SessionID: "web:c1",
		MessageID: "m1", Content: "【长程目标 · 第 1 轮】…",
		Metadata: map[string]any{"source": "goal"},
	})
	if !ok {
		t.Fatal("a goal round was not turned into an event")
	}
	if ev.Type != "inbound" || ev.ChatID != "c1" || ev.SessionID != "web:c1" || ev.Content == "" {
		t.Fatalf("event = %+v", ev)
	}
}

// TestInboundEvent_UserMessageIsNotEchoed keeps the reader's own messages out:
// they are already in the transcript that sent them, and echoing them would need
// a de-duplication rule this platform does not have yet.
func TestInboundEvent_UserMessageIsNotEchoed(t *testing.T) {
	for _, md := range []map[string]any{nil, {}, {"source": "cron"}, {"source": "web"}} {
		if _, ok := inboundEvent(nanoprotocol.InboundMessage{Channel: "web", ChatID: "c1", Metadata: md}); ok {
			t.Errorf("metadata %v was echoed", md)
		}
	}
}

// TestEmitInboundEvent_ReachesTheChannelStreamWithAnID pins the part that broke
// the live delivery: an event broadcast on the channel subject without an id is
// dropped by the stream's own ordering guard (it only forwards events above the
// last id it sent), so the brief never left the bus and the browser only showed
// it after a reload.
func TestEmitInboundEvent_ReachesTheChannelStreamWithAnID(t *testing.T) {
	s := wireServer(t)
	sub := s.sse.subscribe("web")
	defer s.sse.unsubscribe("web", sub)

	s.emitInboundEvent(context.Background(), nanoprotocol.InboundMessage{
		UserID: "u1", AgentID: "a1", Channel: "web", ChatID: "c1", SessionID: "web:c1",
		MessageID: "m1", Content: "【长程目标 · 第 1 轮】…",
		Metadata: map[string]any{"source": "goal"},
	})

	select {
	case ev := <-sub.ch:
		if ev.Type != "inbound" || ev.ChatID != "c1" || ev.Content == "" {
			t.Fatalf("event = %+v", ev)
		}
		if ev.ID <= 0 {
			t.Fatalf("inbound event id = %d: the channel stream drops every event that is not above the id it last sent, so a brief without one never reaches the browser", ev.ID)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("nothing reached the channel stream")
	}

	// A gateway that connects right afterwards must be able to read it back.
	replay := s.chunks.Channel("web").EventsFrom(0)
	if len(replay) != 1 || replay[0].Type != "inbound" {
		t.Fatalf("ring replay = %+v", replay)
	}
}

// TestChannelStream_ServesTheBrief is the same contract from the other side: a
// gateway that opens the channel stream (a fresh replica, or a reconnect inside
// the retained window) reads the brief back out of the ring.
func TestChannelStream_ServesTheBrief(t *testing.T) {
	s := wireServer(t)
	ts := httptest.NewServer(restMux(t, s))
	defer ts.Close()

	s.emitInboundEvent(context.Background(), nanoprotocol.InboundMessage{
		UserID: "u1", AgentID: "a1", Channel: "web", ChatID: "c1", SessionID: "web:c1",
		Content: "【长程目标 · 第 2 轮】…", Metadata: map[string]any{"source": "goal"},
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/v1/outbound/stream?channel=web", nil)
	if err != nil {
		t.Fatalf("build request: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("open stream: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	reader := bufio.NewReader(resp.Body)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("read: %v", err)
		}
		if strings.HasPrefix(line, "event: inbound") {
			return
		}
	}
	t.Fatal("the channel stream never served the brief")
}
