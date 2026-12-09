package server

import (
	"testing"

	"github.com/kobeyoung81/nanosec/nanoadmin/internal/store"
)

// TestMaskedMcpList_HidesHeaderValues is the leak this file was written for: the
// admin catalogue used to return the bearer in clear, so anyone with the internal
// token could read every MCP credential the platform stores.
func TestMaskedMcpList_HidesHeaderValues(t *testing.T) {
	recs := []store.McpServerRecord{
		{
			Capability: store.Capability{ID: "mcp:one", Name: "one", Scope: "platform", DefaultEnabled: true},
			Transport:  "http",
			URL:        "http://one:8080/mcp",
			Headers:    map[string]string{"Authorization": "Bearer secret-token", "X-Trace": "abc"},
		},
		{
			Capability: store.Capability{ID: "mcp:two", Name: "two", Scope: "platform"},
			Transport:  "sse",
			URL:        "http://two:8080/sse",
		},
	}
	out := maskedMcpList(recs)
	if len(out) != 2 {
		t.Fatalf("got %d entries", len(out))
	}
	if len(out[0].Headers) != 2 {
		t.Fatalf("header names are part of the contract, got %+v", out[0].Headers)
	}
	for k, v := range out[0].Headers {
		if v != maskValue {
			t.Errorf("header %q returned %q, want the mask", k, v)
		}
	}
	if out[0].URL != "http://one:8080/mcp" || out[1].Transport != "sse" {
		t.Errorf("the rest of the definition was altered: %+v / %+v", out[0], out[1])
	}
	if len(out[1].Headers) != 0 {
		t.Errorf("a server without headers grew some: %+v", out[1].Headers)
	}
}

// TestPreserveMaskedHeaders_RestoresTheStoredSecret is the other half: an edit
// that sends the mask back must not overwrite the credential.
func TestPreserveMaskedHeaders_RestoresTheStoredSecret(t *testing.T) {
	stored := map[string]string{"Authorization": "Bearer secret-token"}
	incoming := map[string]string{"Authorization": maskValue, "X-New": "value"}
	preserveMaskedHeaders(incoming, stored)
	if incoming["Authorization"] != "Bearer secret-token" {
		t.Fatalf("the mask overwrote the credential: %q", incoming["Authorization"])
	}
	if incoming["X-New"] != "value" {
		t.Errorf("a real new value was replaced: %q", incoming["X-New"])
	}
}
