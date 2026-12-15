package provider

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestParameterSchemaOmitsNilProperties pins the wire shape of a tool schema
// with no parameters. An upstream provider rejected "properties": null as an
// invalid JSON Schema, so the key must be absent rather than null.
func TestParameterSchemaOmitsNilProperties(t *testing.T) {
	out, err := json.Marshal(ParameterSchema{Type: "object"})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if strings.Contains(string(out), `"properties":null`) {
		t.Fatalf("nil Properties marshaled to null: %s", out)
	}
	if want := `{"type":"object"}`; string(out) != want {
		t.Fatalf("got %s, want %s", out, want)
	}
}
