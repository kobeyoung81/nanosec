package mcp

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/service"
)

// The runtime replaces a file argument with the URI the upload answered with; a
// caller that kept only the handle must work too, because both shapes reach the
// same tool.
func TestBlobID_AcceptsURIOrBareHash(t *testing.T) {
	cases := map[string]string{
		"bu-blob://abc123":    "abc123",
		"abc123":              "abc123",
		"  bu-blob://abc123 ": "abc123",
	}
	for in, want := range cases {
		if got := blobID(in); got != want {
			t.Fatalf("blobID(%q) = %q, want %q", in, got, want)
		}
	}
}

// asset_put's file argument is what keeps a long document out of the tool call.
// If the schema loses x-mcp-file the runtime silently stops uploading and the
// document goes back into the arguments — the failure this batch exists to fix.
func TestTools_AssetPutDeclaresAFileArgument(t *testing.T) {
	var found bool
	for _, tool := range Tools() {
		if tool.Name != "asset_put" {
			continue
		}
		found = true
		props, _ := tool.InputSchema["properties"].(map[string]any)
		file, ok := props["text_file"].(map[string]any)
		if !ok {
			t.Fatal("asset_put has no text_file argument")
		}
		if _, has := file["format"]; has {
			t.Fatalf("text_file still declares a format: %v", file)
		}
		if desc, _ := file["description"].(string); !strings.Contains(desc, "workspace") || !strings.Contains(desc, "not a URI") {
			t.Fatalf("text_file description must name a workspace path and forbid URIs: %q", desc)
		}
		if desc, _ := props["media_type"].(map[string]any)["description"].(string); desc == "" {
			t.Fatal("media_type has no description")
		}
		spec, ok := file["x-mcp-file"].(map[string]any)
		if !ok {
			t.Fatal("text_file does not declare x-mcp-file")
		}
		if spec["uploadEndpoint"] != "/mcp/blobs" {
			t.Fatalf("uploadEndpoint = %v, want /mcp/blobs", spec["uploadEndpoint"])
		}
		modes, _ := spec["transferModes"].([]string)
		if len(modes) != 1 || modes[0] != "upload" {
			t.Fatalf("transferModes = %v, want [upload]", modes)
		}
		if spec["maxSize"] != 256<<10 {
			t.Fatalf("maxSize = %v, want %d", spec["maxSize"], 256<<10)
		}
	}
	if !found {
		t.Fatal("asset_put is not on the execution surface")
	}
}

// A caller that declares an oversized body is refused before the server reads
// it, and the answer is 413 with the limit, not a generic 400 from the reader.
func TestBlobHandler_RefusesByContentLength(t *testing.T) {
	h := BlobHandler(&service.Service{})
	req := httptest.NewRequest(http.MethodPost, "/mcp/blobs",
		strings.NewReader(strings.Repeat("x", 1)))
	req.ContentLength = int64(service.MaxBlobBytes + 1)
	req.Header.Set("X-Nanowork-Agent-ID", "a-1")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want 413", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "limit") {
		t.Fatalf("body = %s", rec.Body.String())
	}
}

func TestBlobHandler_RequiresTheAgentHeader(t *testing.T) {
	h := BlobHandler(&service.Service{})
	req := httptest.NewRequest(http.MethodPost, "/mcp/blobs", strings.NewReader("x"))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
}
