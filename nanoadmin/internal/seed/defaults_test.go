package seed

import (
	"strconv"
	"testing"
)

func TestDefaultConfigItems_VoiceComponent(t *testing.T) {
	items := DefaultConfigItems()["voice"]
	if len(items) == 0 {
		t.Fatal("the voice component must be seeded so the portal can edit it")
	}
	keys := make(map[string]string, len(items))
	for _, item := range items {
		keys[item.Key] = item.Value
	}

	for key, want := range map[string]string{
		// Off until an operator attaches a provider: an enabled-but-unconfigured
		// voice would show a microphone that cannot work.
		"enabled":                   "false",
		"realtime.providerId":       "",
		"realtime.model":            "",
		"realtime.language":         "zh",
		"realtime.maxSeconds":       "120",
		"realtime.commitIntervalMs": "0",
		// The batch tier is off until a provider is attached; when it is turned
		// on it re-transcribes every take, which is what makes the accuracy
		// claim real by default.
		"batch.enabled":         "false",
		"batch.trigger":         "always",
		"batch.providerId":      "",
		"batch.model":           "",
		"batch.language":        "zh",
		"polish.enabled":        "true",
		"polish.modelId":        "",
		"polish.skipAfterBatch": "false",
		// Off by default, and stated explicitly: a reasoning model keeps
		// thinking when the parameter is missing, so "off" has to be sent.
		"polish.thinking": "none",
	} {
		got, ok := keys[key]
		if !ok {
			t.Fatalf("missing voice default %q", key)
		}
		if got != want {
			t.Fatalf("%s = %q, want %q", key, got, want)
		}
	}
	if keys["polish.prompt"] == "" {
		t.Fatal("the polish prompt must be seeded with a usable default")
	}
}

func TestDefaultConfigItems_AgentUsesPathKeys(t *testing.T) {
	items := DefaultConfigItems()["agent"]
	keys := make(map[string]string, len(items))
	for _, item := range items {
		keys[item.Key] = item.Value
	}

	for key, want := range map[string]string{
		"paths.dataRoot": "~/.nanosec",
		// paths.* are per-agent derived when empty (see the seed comments).
		"paths.sessionDir":   "",
		"paths.mediaBaseDir": "",
		"paths.workspaceDir": "",
		"paths.identityFile": "",
		"paths.bootstrapDir": "",
		"paths.memoryDir":    "",
		"paths.skillsDir":    "",
	} {
		got, ok := keys[key]
		if !ok {
			t.Fatalf("missing agent default %q", key)
		}
		if got != want {
			t.Fatalf("%s = %q, want %q", key, got, want)
		}
	}

	for _, removed := range []string{
		"agent.sessionDir",
		"tools.workspace",
		"media.basePath",
		// Platform LLM config now lives in the model catalog (migration 041).
		"provider.apiKey",
		"provider.baseUrl",
		"provider.defaultModel",
		"agent.defaultModelId",
		"agent.contextWindow",
		"agent.maxOutputTokens",
		"agent.default.provider.titleModel",
		"agent.default.provider.summarizeModel",
		"agent.default.provider.subagentModel",
		// Runtime policy/tool settings moved onto AgentTypes (migration 057).
		"agent.maxIterations",
		"agent.maxToolResultChars",
		"agent.summarizeTokenPercent",
		"agent.summarizeMessageThreshold",
		"agent.memoryRecentDays",
		"agent.sessionMode",
		"agent.sessionIdleTimeout",
		"agent.sessionMaxMessages",
		"agent.default.bootstrapPrompt",
		"tools.restrictToWorkspace",
		"tools.shell.timeout",
		// Long-running goals and the container cron file are retired (C-17).
		"goal.enabled",
		"paths.cronFile",
		// Web search tool retired in favour of MCP (migration 058).
		"tools.web.searchApiKey",
		"tools.web.maxResults",
	} {
		if _, ok := keys[removed]; ok {
			t.Fatalf("unexpected legacy agent default %q", removed)
		}
	}
}

// The agent container timezone is seeded so it is visible and editable in the
// config center: without it every agent container runs in UTC, which shifts
// prompt dates, cron schedules and git timestamps for a CST deployment.
func TestDefaultConfigItems_AgentTimezoneDefaultsToShanghai(t *testing.T) {
	for _, item := range DefaultConfigItems()["runner"] {
		if item.Key != "runner.agentTimezone" {
			continue
		}
		if item.Value != "Asia/Shanghai" {
			t.Fatalf("runner.agentTimezone = %q, want Asia/Shanghai", item.Value)
		}
		if item.Description == "" {
			t.Error("the seed needs a description: the config UI shows it")
		}
		return
	}
	t.Fatal("runner.agentTimezone is not seeded")
}

// The platform default mode for scheduled tasks is seeded so an operator can
// see and change it in the config center without hand-writing a key.
func TestDefaultConfigItems_ScheduledTaskModeDefaultsToBuild(t *testing.T) {
	for _, item := range DefaultConfigItems()["agent"] {
		if item.Key != "agent.scheduledTaskMode" {
			continue
		}
		if item.Value != "build" {
			t.Fatalf("agent.scheduledTaskMode = %q, want build", item.Value)
		}
		if item.Description == "" {
			t.Error("the seed needs a description: the config UI shows it")
		}
		return
	}
	t.Fatal("agent.scheduledTaskMode is not seeded")
}

// A fresh deployment must not inherit another stack's names. The network default
// used to be the legacy stack's network and the image default the pre-rename
// image name; both made a new stack attach agents to the wrong bus and run the
// wrong binary. The prefix has to be present so an operator sees the knob.
func TestDefaultConfigItems_RunnerNamesAreStackNeutral(t *testing.T) {
	want := map[string]string{
		"network":    "",
		"namePrefix": "",
		"agentImage": "kobeyoung81/nanoagent:nanosec",
	}
	got := map[string]string{}
	for _, item := range DefaultConfigItems()["runner"] {
		if _, ok := want[item.Key]; ok {
			got[item.Key] = item.Value
			if item.Description == "" {
				t.Errorf("%s needs a description: the console shows it", item.Key)
			}
		}
	}
	for key, value := range want {
		v, ok := got[key]
		if !ok {
			t.Fatalf("runner seed is missing %q", key)
		}
		if v != value {
			t.Errorf("runner.%s = %q, want %q", key, v, value)
		}
	}
}

// The conversation sweeper reads these from the workspace component; a missing
// key would silently fall back to a shipped default the operator cannot see.
func TestDefaultConfigItems_WorkspaceComponent(t *testing.T) {
	items := DefaultConfigItems()["workspace"]
	want := []string{
		"conv.pendingMinutes",
		"conv.toolResultDays",
		"conv.privateThreadDays",
		"conv.sweepIntervalSeconds",
		"conv.toolResultMaxBytes",
	}
	seen := map[string]bool{}
	for _, item := range items {
		seen[item.Key] = true
		if item.ValueType != "int" {
			t.Errorf("%s type = %q, want int", item.Key, item.ValueType)
		}
		n, err := strconv.Atoi(item.Value)
		if err != nil || n <= 0 {
			t.Errorf("%s value = %q, want a positive integer", item.Key, item.Value)
		}
	}
	for _, key := range want {
		if !seen[key] {
			t.Errorf("missing %s", key)
		}
	}
}

// TestRetiredConfig pins the retired configuration rows: they must not be in
// the defaults, and the seeder must name them so a deployed row is deleted.
func TestRetiredConfig(t *testing.T) {
	retired := map[string]bool{}
	for _, item := range RetiredConfigItems() {
		retired[item.Component+"."+item.Key] = true
	}
	for _, want := range []string{"agent.goal.enabled", "agent.paths.cronFile"} {
		if !retired[want] {
			t.Fatalf("RetiredConfigItems() lacks %s: %v", want, retired)
		}
	}
	agentKeys := map[string]bool{}
	for _, item := range DefaultConfigItems()["agent"] {
		agentKeys[item.Key] = true
	}
	if agentKeys["goal.enabled"] || agentKeys["paths.cronFile"] {
		t.Fatalf("a retired key is still seeded: goal.enabled=%v paths.cronFile=%v",
			agentKeys["goal.enabled"], agentKeys["paths.cronFile"])
	}
}
