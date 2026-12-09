package server

import (
	"context"
	"log/slog"

	"github.com/kobeyoung81/nanosec/nanobus/internal/stream"
	"github.com/kobeyoung81/nanosec/nanoprotocol"
)

// inboundEvent turns an inbound message into a conversation-stream event, for the
// one kind of message the reader did not type.
//
// A goal round's brief is posted by the workspace, not by a browser: it has no
// local echo, so without this event the open conversation only shows it after a
// reload (the stream carries the agent's output, never the inbound). Nothing else
// is echoed — a message the reader typed is already in their own transcript.
func inboundEvent(msg nanoprotocol.InboundMessage) (stream.ChunkEvent, bool) {
	source, _ := msg.Metadata["source"].(string)
	if source != "goal" {
		return stream.ChunkEvent{}, false
	}
	return stream.ChunkEvent{
		Type:      "inbound",
		Channel:   msg.Channel,
		ChatID:    msg.ChatID,
		SessionID: msg.SessionID,
		MessageID: msg.MessageID,
		Content:   msg.Content,
		UserID:    msg.UserID,
		AgentID:   msg.AgentID,
	}, true
}

// emitInboundEvent publishes one goal round's brief on the conversation stream.
// Both entry points use it — the scheduler posts over REST, the WebSocket path
// serves gateways — so the event is built in exactly one place.
func (s *Server) emitInboundEvent(ctx context.Context, msg nanoprotocol.InboundMessage) {
	ev, ok := inboundEvent(msg)
	if !ok {
		return
	}
	// Take an id from the channel's ring before publishing. The channel-wide SSE
	// forwards only events above the id it last sent, so an event left at zero is
	// dropped there without a trace — which is exactly how the brief stayed
	// invisible until a reload, while the durable copy (conversation stream, and
	// therefore history) was written all along.
	ev.ID = s.chunks.Channel(ev.Channel).Append(ev)
	if err := s.recordAndBroadcast(ctx, ev); err != nil {
		slog.Warn("inbound: broadcast failed", "channel", msg.Channel, "chat_id", msg.ChatID, "error", err)
	}
}
