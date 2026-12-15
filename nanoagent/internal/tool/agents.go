package tool

import (
	"context"
	"fmt"
	"strings"

	"github.com/kobeyoung81/nanosec/nanoagent/internal/agentadmin"
	"github.com/kobeyoung81/nanosec/nanoagent/internal/provider"
)

// The six tools the account's built-in agent uses to run its own account
// (协作设计 §5.2). They are ordinary built-in tools: named exactly like the
// permission keys' subjects, off by default in the binary, and enabled for a type
// by its belt.
//
// AgentAdmin is the client they share; a fake implements it in tests, so the
// tools are covered without a portal or a bus.
type AgentAdmin interface {
	List(ctx context.Context) ([]agentadmin.Agent, error)
	Get(ctx context.Context, id string) (*agentadmin.Agent, error)
	Create(ctx context.Context, in agentadmin.CreateInput) (string, error)
	Update(ctx context.Context, id string, in agentadmin.UpdateInput) error
	Delete(ctx context.Context, id string) error
	SendMessage(ctx context.Context, ownerID, to, content string) (string, error)
}

// AgentTools returns the six tools bound to one client and the caller's owner id
// (the account whose agents they manage).
func AgentTools(client AgentAdmin, ownerID string) []Tool {
	return []Tool{
		&agentListTool{client: client},
		&agentInfoTool{client: client},
		&agentCreateTool{client: client},
		&agentUpdateTool{client: client},
		&agentDeleteTool{client: client},
		&agentMessageTool{client: client, ownerID: ownerID},
	}
}

func stringParam(params map[string]any, key string) string {
	if value, ok := params[key].(string); ok {
		return strings.TrimSpace(value)
	}
	return ""
}

func stringPtr(params map[string]any, key string) *string {
	if value, ok := params[key].(string); ok {
		return &value
	}
	return nil
}

func agentLine(agent agentadmin.Agent) string {
	kind := agent.Kind
	if kind == "" {
		kind = "agent"
	}
	return fmt.Sprintf("%s\t%s\t%s\t%s", agent.ID, agent.DisplayName, agent.TypeID, kind)
}

// ---- agent_list ----

type agentListTool struct{ client AgentAdmin }

func (t *agentListTool) Name() string { return "agent_list" }

func (t *agentListTool) Description() string {
	return "List this account's agents. Read-only and always allowed."
}

func (t *agentListTool) Parameters() provider.ParameterSchema {
	return provider.ParameterSchema{Type: "object", Properties: map[string]provider.PropertySchema{}}
}

func (t *agentListTool) Execute(ctx context.Context, _ map[string]any) (string, error) {
	agents, err := t.client.List(ctx)
	if err != nil {
		return "", err
	}
	if len(agents) == 0 {
		return "no agents", nil
	}
	lines := make([]string, 0, len(agents))
	for _, agent := range agents {
		lines = append(lines, agentLine(agent))
	}
	return strings.Join(lines, "\n"), nil
}

// ---- agent_info ----

type agentInfoTool struct{ client AgentAdmin }

func (t *agentInfoTool) Name() string { return "agent_info" }

func (t *agentInfoTool) Description() string {
	return "Read one of this account's agents by id."
}

func (t *agentInfoTool) Parameters() provider.ParameterSchema {
	return provider.ParameterSchema{
		Type: "object",
		Properties: map[string]provider.PropertySchema{
			"agent_id": {Type: "string", Description: "The agent's id, from agent_list."},
		},
	}
}

func (t *agentInfoTool) Execute(ctx context.Context, params map[string]any) (string, error) {
	id := stringParam(params, "agent_id")
	if id == "" {
		return "", fmt.Errorf("agent_id is required")
	}
	agent, err := t.client.Get(ctx, id)
	if err != nil {
		return "", err
	}
	return agentLine(*agent), nil
}

// ---- agent_create ----

type agentCreateTool struct{ client AgentAdmin }

func (t *agentCreateTool) Name() string { return "agent_create" }

func (t *agentCreateTool) Description() string {
	return "Create an agent in this account. The tier's agent limit still applies."
}

func (t *agentCreateTool) Parameters() provider.ParameterSchema {
	return provider.ParameterSchema{
		Type: "object",
		Properties: map[string]provider.PropertySchema{
			"display_name": {Type: "string", Description: "What the sidebar shows. Must be unique in the account."},
			"type_id":      {Type: "string", Description: "Optional agent type, e.g. build (the default)."},
			"description":  {Type: "string", Description: "Optional one-line description."},
		},
	}
}

func (t *agentCreateTool) Execute(ctx context.Context, params map[string]any) (string, error) {
	name := stringParam(params, "display_name")
	if name == "" {
		return "", fmt.Errorf("display_name is required")
	}
	id, err := t.client.Create(ctx, agentadmin.CreateInput{
		DisplayName: name,
		TypeID:      stringParam(params, "type_id"),
		Description: stringParam(params, "description"),
	})
	if err != nil {
		return "", err
	}
	return "created " + id, nil
}

// ---- agent_update ----

type agentUpdateTool struct{ client AgentAdmin }

func (t *agentUpdateTool) Name() string { return "agent_update" }

func (t *agentUpdateTool) Description() string {
	return "Rename an agent or change its description. Absent fields are left alone."
}

func (t *agentUpdateTool) Parameters() provider.ParameterSchema {
	return provider.ParameterSchema{
		Type: "object",
		Properties: map[string]provider.PropertySchema{
			"agent_id":     {Type: "string", Description: "The agent to update."},
			"display_name": {Type: "string", Description: "New name; must stay unique."},
			"description":  {Type: "string", Description: "New one-line description."},
		},
	}
}

func (t *agentUpdateTool) Execute(ctx context.Context, params map[string]any) (string, error) {
	id := stringParam(params, "agent_id")
	if id == "" {
		return "", fmt.Errorf("agent_id is required")
	}
	in := agentadmin.UpdateInput{
		DisplayName: stringPtr(params, "display_name"),
		Description: stringPtr(params, "description"),
	}
	if in.DisplayName == nil && in.Description == nil {
		return "", fmt.Errorf("nothing to update: pass display_name or description")
	}
	if err := t.client.Update(ctx, id, in); err != nil {
		return "", err
	}
	return "updated " + id, nil
}

// ---- agent_delete ----

type agentDeleteTool struct{ client AgentAdmin }

func (t *agentDeleteTool) Name() string { return "agent_delete" }

func (t *agentDeleteTool) Description() string {
	return "Delete one of this account's agents. The built-in agent cannot be deleted."
}

func (t *agentDeleteTool) Parameters() provider.ParameterSchema {
	return provider.ParameterSchema{
		Type: "object",
		Properties: map[string]provider.PropertySchema{
			"agent_id": {Type: "string", Description: "The agent to delete."},
		},
	}
}

func (t *agentDeleteTool) Execute(ctx context.Context, params map[string]any) (string, error) {
	id := stringParam(params, "agent_id")
	if id == "" {
		return "", fmt.Errorf("agent_id is required")
	}
	if err := t.client.Delete(ctx, id); err != nil {
		return "", err
	}
	return "deleted " + id, nil
}

// ---- agent_message ----

type agentMessageTool struct {
	client  AgentAdmin
	ownerID string
}

func (t *agentMessageTool) Name() string { return "agent_message" }

func (t *agentMessageTool) Description() string {
	return "Send a message to another agent of this account. It arrives as a direct thread, so the answer comes back there."
}

func (t *agentMessageTool) Parameters() provider.ParameterSchema {
	return provider.ParameterSchema{
		Type: "object",
		Properties: map[string]provider.PropertySchema{
			"agent_id": {Type: "string", Description: "The agent to message."},
			"content":  {Type: "string", Description: "The message."},
		},
	}
}

func (t *agentMessageTool) Execute(ctx context.Context, params map[string]any) (string, error) {
	id := stringParam(params, "agent_id")
	content := stringParam(params, "content")
	if id == "" || content == "" {
		return "", fmt.Errorf("agent_id and content are required")
	}
	threadID, err := t.client.SendMessage(ctx, t.ownerID, id, content)
	if err != nil {
		return "", err
	}
	return "sent in thread " + threadID, nil
}
