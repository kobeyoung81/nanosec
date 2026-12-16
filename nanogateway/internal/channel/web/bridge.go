package web

import (
	"context"

	"github.com/kobeyoung81/nanosec/nanogateway/internal/channel"
	"github.com/kobeyoung81/nanosec/nanoprotocol"
)

// TaskBridge is the outbound-only channel named "bu".
//
// A business-unit task's stream is watched, never posted to: its chunks are
// recorded on the bus under channel "bu", and the browser's process drawer reads
// them through a read-only socket the web adapter already holds. Registering
// this name as a channel gives the gateway's channel-wide subscription something
// to read that stream for; every event is handed to the web adapter, which
// delivers it to the connected browsers by session id.
type TaskBridge struct{ web *Adapter }

// NewTaskBridge wires the bu stream to the web adapter's connections.
func NewTaskBridge(web *Adapter) *TaskBridge { return &TaskBridge{web: web} }

func (b *TaskBridge) Name() string { return "bu" }

// Start blocks until the gateway stops: this channel has no inbound listener.
func (b *TaskBridge) Start(ctx context.Context, _ channel.InboundHandler) error {
	<-ctx.Done()
	return nil
}

func (b *TaskBridge) Send(context.Context, channel.OutboundMessage) error { return nil }

func (b *TaskBridge) Stop() error { return nil }

func (b *TaskBridge) SendChunk(ctx context.Context, chunk nanoprotocol.OutboundChunk) error {
	if b.web == nil {
		return nil
	}
	return b.web.SendChunk(ctx, chunk)
}

func (b *TaskBridge) SendComplete(ctx context.Context, complete nanoprotocol.OutboundComplete) error {
	if b.web == nil {
		return nil
	}
	return b.web.SendComplete(ctx, complete)
}
