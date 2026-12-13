package agent

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/kobeyoung81/nanosec/nanoagent/internal/provider"
	"github.com/kobeyoung81/nanosec/nanoagent/internal/tool"
)

// TestSubagent_EmptyCompletionRetriesOnceThenFails verifies the subagent
// mirrors the main loop: an empty completion (no content, no tool calls) is
// retried once, and repeated emptiness fails the subagent instead of
// announcing an empty result.
func TestSubagent_EmptyCompletionRetriesOnceThenFails(t *testing.T) {
	mockProvider := provider.NewMock()
	callCount := 0
	mockProvider.ResponseFunc = func(ctx context.Context, req provider.ChatRequest) (*provider.ChatResponse, error) {
		callCount++
		return &provider.ChatResponse{Content: ""}, nil
	}

	mgr := NewSubagentManager(
		SubagentConfig{MaxIterations: 5, Workspace: t.TempDir()},
		map[string]SubagentProfile{"test": {MaxIterations: 5}},
		nil,
		mockProvider,
		&MockBusClient{},
		"test-user",
	)

	_, err := mgr.execute(context.Background(), SubagentProfile{MaxIterations: 5}, tool.CallerPolicy{}, "do something", subagentSession{}, noSubagentProgress)
	if err == nil {
		t.Fatal("expected an error for repeated empty completions")
	}
	if !strings.Contains(err.Error(), "empty completion from provider after retry") {
		t.Errorf("unexpected error: %v", err)
	}
	if callCount != 2 {
		t.Fatalf("expected exactly 2 LLM calls (1 + retry), got %d", callCount)
	}
}

// TestSubagent_EmptyCompletionThenSuccess verifies the single retry can
// recover a healthy subagent result after one empty completion.
func TestSubagent_EmptyCompletionThenSuccess(t *testing.T) {
	mockProvider := provider.NewMock()
	callCount := 0
	mockProvider.ResponseFunc = func(ctx context.Context, req provider.ChatRequest) (*provider.ChatResponse, error) {
		callCount++
		if callCount == 1 {
			return &provider.ChatResponse{Content: ""}, nil
		}
		return &provider.ChatResponse{Content: "result"}, nil
	}

	mgr := NewSubagentManager(
		SubagentConfig{MaxIterations: 5, Workspace: t.TempDir()},
		map[string]SubagentProfile{"test": {MaxIterations: 5}},
		nil,
		mockProvider,
		&MockBusClient{},
		"test-user",
	)

	res, err := mgr.execute(context.Background(), SubagentProfile{MaxIterations: 5}, tool.CallerPolicy{}, "do something", subagentSession{}, noSubagentProgress)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if res != "result" {
		t.Errorf("unexpected result %q", res)
	}
	if callCount != 2 {
		t.Fatalf("expected 2 LLM calls, got %d", callCount)
	}
}

// TestSubagent_TruncatesToolResult verifies a subagent tool result is capped by
// the manager's MaxToolResultChars when the profile does not override it.
func TestSubagent_TruncatesToolResult(t *testing.T) {
	mockProvider := provider.NewMock()
	callCount := 0
	mockProvider.ResponseFunc = func(ctx context.Context, req provider.ChatRequest) (*provider.ChatResponse, error) {
		callCount++
		if callCount == 1 {
			return &provider.ChatResponse{ToolCalls: []provider.ToolCall{{ID: "c1", Name: "big", Arguments: "{}"}}}, nil
		}
		return &provider.ChatResponse{Content: "done"}, nil
	}

	factory := func(p SubagentProfile, _ tool.CallerPolicy) *tool.Registry {
		reg := tool.NewRegistry()
		reg.Register(&MockTool{NameVal: "big", ExecuteFunc: func(ctx context.Context, params map[string]any) (string, error) {
			return strings.Repeat("x", 5000), nil
		}})
		return reg
	}

	mgr := NewSubagentManager(
		SubagentConfig{MaxIterations: 5, Workspace: t.TempDir(), MaxToolResultChars: 20},
		map[string]SubagentProfile{"test": {MaxIterations: 5}},
		factory,
		mockProvider,
		&MockBusClient{},
		"test-user",
	)

	if _, err := mgr.execute(context.Background(), SubagentProfile{MaxIterations: 5}, tool.CallerPolicy{}, "go", subagentSession{}, noSubagentProgress); err != nil {
		t.Fatalf("execute: %v", err)
	}
	if callCount != 2 {
		t.Fatalf("expected 2 LLM calls, got %d", callCount)
	}
	var toolMsg string
	for _, m := range mockProvider.Calls[1].Messages {
		if m.Role == "tool" {
			toolMsg = m.Content
		}
	}
	if !strings.Contains(toolMsg, "truncated") {
		t.Fatalf("tool result was not truncated: %q", toolMsg)
	}
	// The profile budget is the body; the marker and paging footer may use the
	// reserve above it, and nothing more.
	// The budget is the body; the marker (which now names where the cut text
	// went) may use the reserve and its own length above it.
	if limit := 20 + toolResultFooterReserve; len(toolMsg) > limit+256 {
		t.Fatalf("tool result kept too much content: %d bytes, limit %d", len(toolMsg), limit)
	}
}

// TestSubagent_FailedToolKeepsItsOutput is the reviewer's B5: a subagent tool
// that fails after producing output (a timeout keeps its partial output) must
// hand that output to the model, not replace it with the error alone.
func TestSubagent_FailedToolKeepsItsOutput(t *testing.T) {
	mockProvider := provider.NewMock()
	callCount := 0
	mockProvider.ResponseFunc = func(ctx context.Context, req provider.ChatRequest) (*provider.ChatResponse, error) {
		callCount++
		if callCount == 1 {
			return &provider.ChatResponse{ToolCalls: []provider.ToolCall{{ID: "c1", Name: "slow", Arguments: "{}"}}}, nil
		}
		return &provider.ChatResponse{Content: "done"}, nil
	}

	factory := func(p SubagentProfile, _ tool.CallerPolicy) *tool.Registry {
		reg := tool.NewRegistry()
		reg.Register(&MockTool{NameVal: "slow", ExecuteFunc: func(ctx context.Context, params map[string]any) (string, error) {
			return "before the kill\n[timeout] 命令超过 3s 上限，已终止\n", fmt.Errorf("command timed out after 3s")
		}})
		return reg
	}

	mgr := NewSubagentManager(
		SubagentConfig{MaxIterations: 5, Workspace: t.TempDir()},
		map[string]SubagentProfile{"test": {MaxIterations: 5}},
		factory,
		mockProvider,
		&MockBusClient{},
		"test-user",
	)
	if _, err := mgr.execute(context.Background(), SubagentProfile{MaxIterations: 5}, tool.CallerPolicy{}, "go", subagentSession{}, noSubagentProgress); err != nil {
		t.Fatalf("execute: %v", err)
	}
	var toolMsg string
	for _, m := range mockProvider.Calls[1].Messages {
		if m.Role == "tool" {
			toolMsg = m.Content
		}
	}
	for _, want := range []string{"before the kill", "[timeout]", "[exit: command timed out after 3s]"} {
		if !strings.Contains(toolMsg, want) {
			t.Errorf("the subagent's tool message is missing %q: %q", want, toolMsg)
		}
	}
}

// TestSubagent_FailedToolStillAppendsResult verifies a tool execution error is
// answered with a "tool" message, so the subagent's next request is not
// rejected with "tool_calls must be followed by tool messages".
func TestSubagent_FailedToolStillAppendsResult(t *testing.T) {
	mockProvider := provider.NewMock()
	callCount := 0
	mockProvider.ResponseFunc = func(ctx context.Context, req provider.ChatRequest) (*provider.ChatResponse, error) {
		callCount++
		if callCount == 1 {
			return &provider.ChatResponse{ToolCalls: []provider.ToolCall{{ID: "c1", Name: "boom", Arguments: "{}"}}}, nil
		}
		return &provider.ChatResponse{Content: "done"}, nil
	}

	factory := func(p SubagentProfile, _ tool.CallerPolicy) *tool.Registry {
		reg := tool.NewRegistry()
		reg.Register(&MockTool{NameVal: "boom", ExecuteFunc: func(ctx context.Context, params map[string]any) (string, error) {
			return "", fmt.Errorf("kaboom")
		}})
		return reg
	}

	mgr := NewSubagentManager(
		SubagentConfig{MaxIterations: 5, Workspace: t.TempDir()},
		map[string]SubagentProfile{"test": {MaxIterations: 5}},
		factory,
		mockProvider,
		&MockBusClient{},
		"test-user",
	)

	res, err := mgr.execute(context.Background(), SubagentProfile{MaxIterations: 5}, tool.CallerPolicy{}, "go", subagentSession{}, noSubagentProgress)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if res != "done" {
		t.Fatalf("unexpected result %q", res)
	}
	if callCount != 2 {
		t.Fatalf("expected 2 LLM calls, got %d", callCount)
	}
	var toolMsg *provider.Message
	for i := range mockProvider.Calls[1].Messages {
		m := &mockProvider.Calls[1].Messages[i]
		if m.Role == "tool" && m.ToolCallID == "c1" {
			toolMsg = m
		}
	}
	if toolMsg == nil {
		t.Fatalf("no tool result appended for failed call: %+v", mockProvider.Calls[1].Messages)
	}
	if !strings.Contains(toolMsg.Content, "kaboom") {
		t.Fatalf("tool result did not carry the error: %q", toolMsg.Content)
	}
}

// noSubagentProgress is the no-op progress sink used by the subagent tests.
func noSubagentProgress(string, string) {}

// TestSubagent_CarriesOwnAndParent pins the delegated identity: the subagent
// reports a session of its own and the session that asked for it, and the two
// are different values.
func TestSubagent_CarriesOwnAndParent(t *testing.T) {
	mock := provider.NewMock()
	mock.Response = &provider.ChatResponse{Content: "done"}
	mgr := NewSubagentManager(
		SubagentConfig{MaxIterations: 3, Workspace: t.TempDir()},
		map[string]SubagentProfile{"test": {MaxIterations: 3}},
		nil,
		mock,
		&MockBusClient{},
		"test-user",
	)

	if _, err := mgr.Run(context.Background(), tool.CallerPolicy{}, tool.TaskRequest{SubagentType: "test", Prompt: "go", SessionID: "web:abc"}, "web", "chat"); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(mock.Calls) != 1 {
		t.Fatalf("captured %d calls, want 1", len(mock.Calls))
	}
	got := mock.Calls[0]
	if !strings.HasPrefix(got.SessionID, "sub:") {
		t.Errorf("subagent session = %q, want a sub: value", got.SessionID)
	}
	if got.SessionID == "web:abc" {
		t.Error("subagent reused its parent's session")
	}
	if got.ParentSessionID != "web:abc" {
		t.Errorf("parent session = %q, want web:abc", got.ParentSessionID)
	}
}

// TestSubagent_RetryKeepsSessions pins the retry boundary: a retried completion
// keeps the same session and parent, and only the per-request id may change.
func TestSubagent_RetryKeepsSessions(t *testing.T) {
	fastRetry(t)
	mock := provider.NewMock()
	calls := 0
	mock.ResponseFunc = func(ctx context.Context, req provider.ChatRequest) (*provider.ChatResponse, error) {
		calls++
		if calls == 1 {
			return nil, fmt.Errorf("openai chat stream: error, status code: 502, message: Bad Gateway")
		}
		return &provider.ChatResponse{Content: "recovered"}, nil
	}
	mgr := NewSubagentManager(
		SubagentConfig{MaxIterations: 3, Workspace: t.TempDir()},
		map[string]SubagentProfile{"test": {MaxIterations: 3}},
		nil,
		mock,
		&MockBusClient{},
		"test-user",
	)

	if _, err := mgr.Run(context.Background(), tool.CallerPolicy{}, tool.TaskRequest{SubagentType: "test", Prompt: "go", SessionID: "web:abc"}, "web", "chat"); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(mock.Calls) != 2 {
		t.Fatalf("captured %d calls, want 2 (1 + retry)", len(mock.Calls))
	}
	if mock.Calls[0].SessionID != mock.Calls[1].SessionID {
		t.Errorf("session changed on retry: %q != %q", mock.Calls[0].SessionID, mock.Calls[1].SessionID)
	}
	if mock.Calls[0].ParentSessionID != mock.Calls[1].ParentSessionID || mock.Calls[1].ParentSessionID != "web:abc" {
		t.Errorf("parent changed on retry: %q / %q", mock.Calls[0].ParentSessionID, mock.Calls[1].ParentSessionID)
	}
}

// TestSubagent_ParallelSessionsDiffer pins that two delegations from the same
// parent get their own sessions while pointing at the same parent.
func TestSubagent_ParallelSessionsDiffer(t *testing.T) {
	mock := provider.NewMock()
	mock.Response = &provider.ChatResponse{Content: "done"}
	mgr := NewSubagentManager(
		SubagentConfig{MaxIterations: 3, Workspace: t.TempDir()},
		map[string]SubagentProfile{"test": {MaxIterations: 3}},
		nil,
		mock,
		&MockBusClient{},
		"test-user",
	)

	req := tool.TaskRequest{SubagentType: "test", Prompt: "go", SessionID: "web:abc"}
	if _, err := mgr.Run(context.Background(), tool.CallerPolicy{}, req, "web", "chat"); err != nil {
		t.Fatalf("first Run: %v", err)
	}
	if _, err := mgr.Run(context.Background(), tool.CallerPolicy{}, req, "web", "chat"); err != nil {
		t.Fatalf("second Run: %v", err)
	}
	if len(mock.Calls) != 2 {
		t.Fatalf("captured %d calls, want 2", len(mock.Calls))
	}
	if mock.Calls[0].SessionID == mock.Calls[1].SessionID {
		t.Errorf("two delegations shared the session %q", mock.Calls[0].SessionID)
	}
	for i, c := range mock.Calls {
		if c.ParentSessionID != "web:abc" {
			t.Errorf("call %d parent = %q, want web:abc", i, c.ParentSessionID)
		}
	}
}
