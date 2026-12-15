package tool

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestAgentListSchemaHasNoNullProperties is the regression for the upstream
// rejection of agent_list's schema: the tool takes no arguments, and its
// schema must not carry "properties": null (a provider rejected that as an
// invalid JSON Schema). An omitted properties key or an empty object both mean
// the same thing and are both valid.
func TestAgentListSchemaHasNoNullProperties(t *testing.T) {
	tl := &agentListTool{}
	out, err := json.Marshal(tl.Parameters())
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if strings.Contains(string(out), `"properties":null`) {
		t.Fatalf("agent_list schema carries properties:null: %s", out)
	}
	if want := `{"type":"object"}`; string(out) != want {
		t.Fatalf("got %s, want %s", out, want)
	}
}
