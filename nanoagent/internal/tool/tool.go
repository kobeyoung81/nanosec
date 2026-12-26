package tool

import (
	"context"

	"github.com/kobeyoung81/nanosec/nanoagent/internal/provider"
	"github.com/kobeyoung81/nanosec/nanoprotocol"
)

// BusClient is the subset of the bus client used by tools that send messages
// or media (interface for testability).
type BusClient interface {
	PostOutbound(msg nanoprotocol.OutboundMessage) error
}

// Tool defines the interface that all agent tools must implement.
type Tool interface {
	Name() string
	Description() string
	Parameters() provider.ParameterSchema
	Execute(ctx context.Context, params map[string]any) (string, error)
}

// ImageTool is implemented by tools that can return pictures along with their
// text (the read tool, when the file is a supported image). Execute remains the
// text-only path — subagents and other text channels call it — so its text must
// not promise a picture was attached.
type ImageTool interface {
	ExecuteImages(ctx context.Context, params map[string]any) (text string, images []provider.ImageRef, err error)
}
