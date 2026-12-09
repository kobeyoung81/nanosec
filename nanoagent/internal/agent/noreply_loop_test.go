package agent

import (
	"context"
	"os"
	"testing"

	"github.com/kobeyoung81/nanosec/nanoprotocol"
	"github.com/kobeyoung81/nanosec/nanoagent/internal/provider"
	"github.com/kobeyoung81/nanosec/nanoagent/internal/session"
	"github.com/kobeyoung81/nanosec/nanoagent/internal/tool"
)

// no_reply ends the turn without an answer: one silent completion, no second
// model call, and no spoken content. That is the exit the design gives an agent
// in a thread (协作设计 §6.3).
func TestNoReplyEndsTheTurnSilently(t *testing.T) {
	tmpDir, _ := os.MkdirTemp("", "agent-noreply-test")
	defer os.RemoveAll(tmpDir)

	sessStore, _ := session.NewStore(tmpDir)
	toolReg := tool.NewRegistry()
	toolReg.Register(tool.NewNoReplyTool())

	mockProvider := provider.NewMock()
	var completions []nanoprotocol.OutboundComplete
	mockBus := &MockBusClient{PostCompleteFunc: func(c nanoprotocol.OutboundComplete) error {
		completions = append(completions, c)
		return nil
	}}

	agent, _ := New(Config{UserID: "test-user", MaxIterations: 5, SessionDir: tmpDir}, mockBus, mockProvider, toolReg)
	agent.sessions = sessStore

	step := 0
	mockProvider.ResponseFunc = func(context.Context, provider.ChatRequest) (*provider.ChatResponse, error) {
		step++
		if step == 1 {
			return &provider.ChatResponse{
				ToolCalls: []provider.ToolCall{{
					ID: "call-1", Name: "no_reply", Arguments: `{"reason":"nothing new to add"}`,
				}},
			}, nil
		}
		return &provider.ChatResponse{Content: "this must never be sent"}, nil
	}

	err := agent.processMessage(context.Background(), &nanoprotocol.InboundMessage{
		UserID: "test-user", SessionID: "thread:t-1:a-1:v1", Channel: "thread", ChatID: "t-1:a-1",
		Content: "大家好",
	})
	if err != nil {
		t.Fatalf("processMessage: %v", err)
	}
	if step != 1 {
		t.Fatalf("the model was asked %d times, want 1 (no_reply ends the loop)", step)
	}
	if len(completions) != 1 {
		t.Fatalf("completions = %d, want exactly 1", len(completions))
	}
	got := completions[0]
	if !got.Silent {
		t.Fatalf("completion is not silent: %+v", got)
	}
	if got.FullContent != "" || got.Error != "" {
		t.Fatalf("a silent completion must carry neither content nor an error: %+v", got)
	}
	if got.SessionID != "thread:t-1:a-1:v1" {
		t.Fatalf("session = %q", got.SessionID)
	}
}
