package tool

import (
	"context"
	"strings"

	"github.com/kobeyoung81/nanosec/nanoagent/internal/provider"
)

// NoReplyTool is the agent's way of saying "I read it and have nothing to add".
//
// It is a control-flow tool, not an action: it changes nothing outside the turn,
// which is why it needs no permission key (协作设计 §6.3). The loop recognises it
// by name and answers the turn with a silent completion instead of a message —
// the model cannot reliably emit "nothing", and silence has to be something it
// can choose on purpose.
type NoReplyTool struct{}

func NewNoReplyTool() *NoReplyTool { return &NoReplyTool{} }

func (t *NoReplyTool) Name() string { return "no_reply" }

func (t *NoReplyTool) Description() string {
	return "End this turn without answering. Use it in a thread when you have nothing new to add " +
		"(agreement, thanks, something already said); never when you were mentioned by name."
}

func (t *NoReplyTool) Parameters() provider.ParameterSchema {
	return provider.ParameterSchema{
		Type: "object",
		Properties: map[string]provider.PropertySchema{
			"reason": {
				Type:        "string",
				Description: "One short sentence for the audit trail: why silence is the right answer.",
			},
		},
	}
}

// Execute answers with the reason (or a default), which the loop discards: the
// value never reaches the model, because the turn ends here.
func (t *NoReplyTool) Execute(_ context.Context, params map[string]any) (string, error) {
	if reason, ok := params["reason"].(string); ok {
		if trimmed := strings.TrimSpace(reason); trimmed != "" {
			return "silent: " + trimmed, nil
		}
	}
	return "silent", nil
}
