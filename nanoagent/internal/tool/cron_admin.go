package tool

import (
	"context"

	"github.com/kobeyoung81/nanosec/nanoagent/internal/provider"
)

// CronAdminTool manages every scheduled task of the account, across agents
// (C-12). It is off by default (defaultOnBuiltinTools["cron_admin"] = false):
// the user grants it to one agent through the existing capability/tool switch,
// the same way agent management tools are granted. No new permission model.
//
// It shares the seven actions and the mode mapping of the `cron` tool; the one
// difference is `agent_id`: required on add, optional on update to move a task.
type CronAdminTool struct{ cronTool }

// NewCronAdminTool creates the account-scope tool.
func NewCronAdminTool(api CronAPI) *CronAdminTool {
	return &CronAdminTool{cronTool{api: api, admin: true, channel: "web"}}
}

// SetContext implements ContextualTool.
func (t *CronAdminTool) SetContext(channel, _ string) { t.setChannel(channel) }

func (t *CronAdminTool) Name() string                         { return "cron_admin" }
func (t *CronAdminTool) Description() string                  { return t.cronTool.Description() }
func (t *CronAdminTool) Parameters() provider.ParameterSchema { return t.cronTool.Parameters() }
func (t *CronAdminTool) Execute(ctx context.Context, params map[string]any) (string, error) {
	return t.cronTool.Execute(ctx, params)
}
