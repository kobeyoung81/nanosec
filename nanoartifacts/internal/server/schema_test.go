package server

import "testing"

// A file argument is a workspace path. Advertising it as format: uri made the
// model write scheme-prefixed values such as work:/page.html.
func TestFileArgumentsDoNotAdvertiseURI(t *testing.T) {
	seen := 0
	for _, def := range toolDefinitions() {
		name, _ := def["name"].(string)
		schema, _ := def["inputSchema"].(map[string]any)
		props, _ := schema["properties"].(map[string]any)
		for _, param := range []string{"html_file", "download_to"} {
			prop, ok := props[param].(map[string]any)
			if !ok {
				continue
			}
			seen++
			if _, has := prop["format"]; has {
				t.Fatalf("%s.%s still declares format: %v", name, param, prop)
			}
			if _, has := prop["x-mcp-file"]; !has {
				t.Fatalf("%s.%s lost x-mcp-file", name, param)
			}
		}
	}
	if seen != 2 {
		t.Fatalf("found %d file arguments, want 2", seen)
	}
}
