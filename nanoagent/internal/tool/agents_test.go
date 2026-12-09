package tool

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/kobeyoung81/nanosec/nanoagent/internal/agentadmin"
)

// fakeAdmin answers the six tools without a portal or a bus.
type fakeAdmin struct {
	agents  []agentadmin.Agent
	created agentadmin.CreateInput
	updated struct {
		id string
		in agentadmin.UpdateInput
	}
	deleted string
	sent    struct {
		owner, to, content string
	}
	fail error
}

func (f *fakeAdmin) List(context.Context) ([]agentadmin.Agent, error) {
	return f.agents, f.fail
}

func (f *fakeAdmin) Get(_ context.Context, id string) (*agentadmin.Agent, error) {
	for i := range f.agents {
		if f.agents[i].ID == id {
			return &f.agents[i], f.fail
		}
	}
	return nil, errors.New("agent not found")
}

func (f *fakeAdmin) Create(_ context.Context, in agentadmin.CreateInput) (string, error) {
	f.created = in
	return "new-1", f.fail
}

func (f *fakeAdmin) Update(_ context.Context, id string, in agentadmin.UpdateInput) error {
	f.updated.id, f.updated.in = id, in
	return f.fail
}

func (f *fakeAdmin) Delete(_ context.Context, id string) error {
	f.deleted = id
	return f.fail
}

func (f *fakeAdmin) SendMessage(_ context.Context, owner, to, content string) (string, error) {
	f.sent.owner, f.sent.to, f.sent.content = owner, to, content
	return "thread-1", f.fail
}

func toolsByAgent(client AgentAdmin) map[string]Tool {
	out := map[string]Tool{}
	for _, t := range AgentTools(client, "owner-1") {
		out[t.Name()] = t
	}
	return out
}

// The six names are the contract with the permission catalog and the MCP shell.
func TestAgentToolsNames(t *testing.T) {
	tools := toolsByAgent(&fakeAdmin{})
	want := []string{"agent_list", "agent_info", "agent_create", "agent_update", "agent_delete", "agent_message"}
	for _, name := range want {
		if _, ok := tools[name]; !ok {
			t.Errorf("missing tool %q", name)
		}
	}
	if len(tools) != len(want) {
		t.Fatalf("tools = %d, want %d", len(tools), len(want))
	}
}

func TestAgentToolsExecute(t *testing.T) {
	fake := &fakeAdmin{agents: []agentadmin.Agent{
		{ID: "a-1", DisplayName: "助理", TypeID: "build", Kind: "genesis"},
		{ID: "a-2", DisplayName: "前端", TypeID: "build"},
	}}
	tools := toolsByAgent(fake)
	ctx := context.Background()

	// list: one line per agent, id first.
	out, err := tools["agent_list"].Execute(ctx, nil)
	if err != nil || !strings.Contains(out, "a-1\t助理") || !strings.Contains(out, "a-2\t前端") {
		t.Fatalf("list = (%q, %v)", out, err)
	}

	// info: by id, and a required parameter.
	if out, err := tools["agent_info"].Execute(ctx, map[string]any{"agent_id": "a-2"}); err != nil || !strings.Contains(out, "前端") {
		t.Fatalf("info = (%q, %v)", out, err)
	}
	if _, err := tools["agent_info"].Execute(ctx, nil); err == nil {
		t.Fatal("info without an id must fail")
	}

	// create: name is required and travels as the input.
	if _, err := tools["agent_create"].Execute(ctx, nil); err == nil {
		t.Fatal("create without a name must fail")
	}
	if out, err := tools["agent_create"].Execute(ctx, map[string]any{"display_name": "新的"}); err != nil || !strings.Contains(out, "new-1") {
		t.Fatalf("create = (%q, %v)", out, err)
	}
	if fake.created.DisplayName != "新的" {
		t.Fatalf("create input = %+v", fake.created)
	}

	// update: only the fields given.
	name := "改名"
	if out, err := tools["agent_update"].Execute(ctx, map[string]any{"agent_id": "a-2", "display_name": name}); err != nil || !strings.Contains(out, "a-2") {
		t.Fatalf("update = (%q, %v)", out, err)
	}
	if fake.updated.id != "a-2" || fake.updated.in.DisplayName == nil || *fake.updated.in.DisplayName != name || fake.updated.in.Description != nil {
		t.Fatalf("update input = %+v", fake.updated)
	}
	if _, err := tools["agent_update"].Execute(ctx, map[string]any{"agent_id": "a-2"}); err == nil {
		t.Fatal("update with nothing to change must fail")
	}

	// delete and message carry their arguments through.
	if _, err := tools["agent_delete"].Execute(ctx, map[string]any{"agent_id": "a-2"}); err != nil || fake.deleted != "a-2" {
		t.Fatalf("delete = %q (%v)", fake.deleted, err)
	}
	if out, err := tools["agent_message"].Execute(ctx, map[string]any{"agent_id": "a-2", "content": "你好"}); err != nil || !strings.Contains(out, "thread-1") {
		t.Fatalf("message = (%q, %v)", out, err)
	}
	if fake.sent.owner != "owner-1" || fake.sent.to != "a-2" || fake.sent.content != "你好" {
		t.Fatalf("sent = %+v", fake.sent)
	}
}
