package web

import (
	"context"
	"net/url"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/kobeyoung81/nanosec/nanogateway/internal/channel"
	"github.com/kobeyoung81/nanosec/nanoprotocol"
)

// A business-unit task's session can be watched read-only: its socket receives
// the bu channel's chunks (matched by session id, since the chunk's chat id
// differs from the session record's), and a message frame never becomes a web
// turn.
func TestAdapter_BuSessionSocketIsReadOnlyAndReceivesChunks(t *testing.T) {
	mockPortal(t)
	bus := mockBusWithSession(t)
	defer bus.Close()

	addr := freePort(t)
	adapter := New(bus.URL, addr)

	inbound := make(chan channel.InboundMessage, 1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go adapter.Start(ctx, func(ctx context.Context, msg channel.InboundMessage) error {
		inbound <- msg
		return nil
	})
	time.Sleep(100 * time.Millisecond)

	wsURL := "ws://" + addr + "/ws/agent/architect-1?token=test-token&session_id=" + url.QueryEscape("bu:wf_1:wf_1:design")
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial ws: %v", err)
	}
	defer conn.Close()

	var ready wsEvent
	if err := conn.ReadJSON(&ready); err != nil {
		t.Fatalf("read ready: %v", err)
	}
	if ready.Type != "ready" || ready.SessionID != "bu:wf_1:wf_1:design" {
		t.Fatalf("unexpected ready event: %+v", ready)
	}

	if err := conn.WriteJSON(wsMessage{Type: "message", Content: "hello"}); err != nil {
		t.Fatalf("write message: %v", err)
	}
	select {
	case msg := <-inbound:
		t.Fatalf("a bu session socket dispatched an inbound message: %+v", msg)
	case <-time.After(200 * time.Millisecond):
	}

	if err := adapter.SendChunk(ctx, nanoprotocol.OutboundChunk{
		MessageID: "m1",
		AgentID:   "architect-1",
		Channel:   "bu",
		ChatID:    "wf_1:design",
		SessionID: "bu:wf_1:wf_1:design",
		Kind:      nanoprotocol.ChunkKindContent,
		Content:   "hello",
	}); err != nil {
		t.Fatalf("send chunk: %v", err)
	}

	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	var chunk wsEvent
	if err := conn.ReadJSON(&chunk); err != nil {
		t.Fatalf("read chunk: %v", err)
	}
	if chunk.Type != "chunk" || chunk.Content != "hello" || chunk.SessionID != "bu:wf_1:wf_1:design" {
		t.Fatalf("unexpected chunk event: %+v", chunk)
	}
}

// The bridge is the outbound-only channel for the bus's "bu" stream: it names
// itself bu, satisfies the channel interfaces, and hands events to the web
// adapter that holds the sockets.
func TestTaskBridgeIsOutboundOnly(t *testing.T) {
	var _ channel.Channel = NewTaskBridge(nil)
	var _ channel.StreamSender = NewTaskBridge(nil)

	b := NewTaskBridge(nil)
	if b.Name() != "bu" {
		t.Fatalf("Name() = %q, want bu", b.Name())
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- b.Start(ctx, nil) }()
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Start did not return after context cancellation")
	}
	if err := b.SendChunk(ctx, nanoprotocol.OutboundChunk{}); err != nil {
		t.Fatalf("SendChunk on a nil adapter: %v", err)
	}
	if err := b.SendComplete(ctx, nanoprotocol.OutboundComplete{}); err != nil {
		t.Fatalf("SendComplete on a nil adapter: %v", err)
	}
}
