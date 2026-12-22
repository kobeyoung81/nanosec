package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/service"
)

// asset_put has three submission forms; exactly one may be present. Passing
// text_file together with a locator used to silently ignore the locator.
func TestAssetPut_RefusesMoreThanOneSubmissionForm(t *testing.T) {
	s := &rpcServer{svc: &service.Service{}}
	cases := map[string]string{
		"text+text_file":    `{"task_id":"t","asset":"a","text":"x","text_file":"work/a.md"}`,
		"text+locator":      `{"task_id":"t","asset":"a","text":"x","locator":{"type":"inline"}}`,
		"text_file+locator": `{"task_id":"t","asset":"a","text_file":"work/a.md","locator":{"type":"inline"}}`,
	}
	for name, args := range cases {
		raw, err := json.Marshal(map[string]any{"name": "asset_put", "arguments": json.RawMessage(args)})
		if err != nil {
			t.Fatal(err)
		}
		out := s.callExecution(context.Background(), "agent:a", "org", raw)
		if isErr, _ := out["isError"].(bool); !isErr {
			t.Fatalf("%s: expected a bad-arguments error, got %v", name, out)
		}
		body, _ := json.Marshal(out)
		if !strings.Contains(string(body), "pass only one of text, text_file, locator") {
			t.Fatalf("%s: error = %s", name, body)
		}
	}
}
