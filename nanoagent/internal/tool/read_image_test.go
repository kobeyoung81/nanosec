package tool

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/kobeyoung81/nanosec/nanoagent/internal/provider"
)

func pngBytes() []byte {
	return append([]byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}, []byte(strings.Repeat("\x00\x01\x02\x03", 400))...)
}

// TestReadImages_PngReturnsImageRef pins the picture path: a supported image
// within the 8 MB cap comes back as text plus one workspace-relative ImageRef.
func TestReadImages_PngReturnsImageRef(t *testing.T) {
	dir := t.TempDir()
	data := pngBytes()
	writeFixture(t, dir, "quad.png", data)
	if err := os.MkdirAll(filepath.Join(dir, "uploads"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFixture(t, dir, "uploads/pic.png", data)

	reg := NewRegistry()
	reg.Register(&ReadFileTool{Workspace: dir})

	text, images, err := reg.ExecuteImages(context.Background(), "read", `{"path":"quad.png"}`)
	if err != nil {
		t.Fatalf("ExecuteImages: %v", err)
	}
	if len(images) != 1 {
		t.Fatalf("images = %+v, want 1 ImageRef", images)
	}
	if images[0].Path != "quad.png" || images[0].MimeType != "image/png" || images[0].Bytes != len(data) {
		t.Errorf("ImageRef = %+v, want {Path:quad.png MimeType:image/png Bytes:%d}", images[0], len(data))
	}
	if !strings.Contains(text, "attached for viewing") {
		t.Errorf("text = %q, want attached for viewing", text)
	}
	if strings.Contains(text, "not read —") {
		t.Errorf("text = %q, an image must not be refused", text)
	}
	if strings.Contains(text, "\x00") {
		t.Error("the picture report must not carry raw bytes")
	}

	_, nested, err := reg.ExecuteImages(context.Background(), "read", `{"path":"uploads/pic.png"}`)
	if err != nil {
		t.Fatalf("ExecuteImages nested: %v", err)
	}
	if len(nested) != 1 || nested[0].Path != "uploads/pic.png" {
		t.Errorf("nested ImageRef = %+v, want Path uploads/pic.png", nested)
	}

	// The reference is the workspace-relative path, not the caller's spelling.
	_, spelled, err := reg.ExecuteImages(context.Background(), "read", `{"path":"./quad.png"}`)
	if err != nil {
		t.Fatalf("ExecuteImages ./quad.png: %v", err)
	}
	if len(spelled) != 1 || spelled[0].Path != "quad.png" {
		t.Errorf("ImageRef for ./quad.png = %+v, want Path quad.png", spelled)
	}
}

// TestReadImages_SharedWorkspacePathRelativeToSharedRoot pins the other hit
// root: a picture in the shared workspace resolves relative to that root, the
// shape resolveImagePath accepts on the next turn.
func TestReadImages_SharedWorkspacePathRelativeToSharedRoot(t *testing.T) {
	dir := t.TempDir()
	shared := t.TempDir()
	if err := os.MkdirAll(filepath.Join(shared, "uploads"), 0o755); err != nil {
		t.Fatal(err)
	}
	data := pngBytes()
	if err := os.WriteFile(filepath.Join(shared, "uploads", "shared.png"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	reg := NewRegistry()
	reg.Register(&ReadFileTool{Workspace: dir, SharedWorkspace: shared})

	_, images, err := reg.ExecuteImages(context.Background(), "read", `{"path":`+strconv.Quote(filepath.Join(shared, "uploads", "shared.png"))+`}`)
	if err != nil {
		t.Fatalf("ExecuteImages shared: %v", err)
	}
	if len(images) != 1 || images[0].Path != "uploads/shared.png" {
		t.Fatalf("shared ImageRef = %+v, want Path uploads/shared.png", images)
	}
	if images[0].MimeType != "image/png" || images[0].Bytes != len(data) {
		t.Errorf("shared ImageRef fields = %+v", images[0])
	}
}

// TestReadImages_TextOnlyChannelSeparatesText pins Execute as the text-only
// channel (subagents and other text carriers call it): it names the picture
// without promising it was attached.
func TestReadImages_TextOnlyChannelSeparatesText(t *testing.T) {
	dir := t.TempDir()
	writeFixture(t, dir, "quad.png", pngBytes())
	reg := NewRegistry()
	reg.Register(&ReadFileTool{Workspace: dir})

	text, err := reg.Execute(context.Background(), "read", `{"path":"quad.png"}`)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if !strings.Contains(text, "text-only path") {
		t.Errorf("text = %q, want text-only path", text)
	}
	if strings.Contains(text, "attached for viewing") {
		t.Errorf("text = %q, must not claim attached for viewing", text)
	}
}

// TestReadImages_OverLimitIsNotAttached pins the 8 MB cap: the report names
// the limit and no ImageRef comes back.
func TestReadImages_OverLimitIsNotAttached(t *testing.T) {
	dir := t.TempDir()
	big := make([]byte, maxReadImageBytes+1)
	copy(big, pngBytes())
	writeFixture(t, dir, "big.png", big)
	reg := NewRegistry()
	reg.Register(&ReadFileTool{Workspace: dir})

	text, images, err := reg.ExecuteImages(context.Background(), "read", `{"path":"big.png"}`)
	if err != nil {
		t.Fatalf("ExecuteImages: %v", err)
	}
	if len(images) != 0 {
		t.Errorf("images = %+v, want none over the limit", images)
	}
	if !strings.Contains(text, "over the 8 MB viewing limit, not shown.") {
		t.Errorf("text = %q, want the over-limit report", text)
	}
	if strings.Contains(text, "attached for viewing") {
		t.Errorf("text = %q, must not claim attached for viewing", text)
	}

	textOnly, err := reg.Execute(context.Background(), "read", `{"path":"big.png"}`)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if !strings.Contains(textOnly, "over the 8 MB viewing limit, not shown.") {
		t.Errorf("text-only channel over-limit = %q", textOnly)
	}
}

// TestReadImages_NonImageBinaryStillRefused pins the boundary: only
// png/jpeg/webp/gif get the picture path; other binaries keep the refusal.
func TestReadImages_NonImageBinaryStillRefused(t *testing.T) {
	dir := t.TempDir()
	zip := append([]byte{'P', 'K', 0x03, 0x04}, []byte(strings.Repeat("\x00\x01\x02\x03", 400))...)
	writeFixture(t, dir, "archive.zip", zip)
	reg := NewRegistry()
	reg.Register(&ReadFileTool{Workspace: dir})

	text, images, err := reg.ExecuteImages(context.Background(), "read", `{"path":"archive.zip"}`)
	if err != nil {
		t.Fatalf("ExecuteImages: %v", err)
	}
	if len(images) != 0 {
		t.Errorf("images = %+v, want none for a zip", images)
	}
	if !strings.Contains(text, "not read —") {
		t.Errorf("text = %q, want the binary refusal report", text)
	}
}

// TestReadImages_TextFileUnchanged pins the text path on the image-aware entry
// point: same result as Execute, no ImageRef.
func TestReadImages_TextFileUnchanged(t *testing.T) {
	dir := t.TempDir()
	writeFixture(t, dir, "a.txt", []byte("hello world"))
	reg := NewRegistry()
	reg.Register(&ReadFileTool{Workspace: dir})

	text, images, err := reg.ExecuteImages(context.Background(), "read", `{"path":"a.txt"}`)
	if err != nil {
		t.Fatalf("ExecuteImages: %v", err)
	}
	if text != "hello world" || images != nil {
		t.Errorf("text = %q images = %+v, want the verbatim text and no images", text, images)
	}
}

// TestReadImages_MissingPathErrors pins AC-18: a missing file is an error, not
// a panic and not an empty picture.
func TestReadImages_MissingPathErrors(t *testing.T) {
	dir := t.TempDir()
	reg := NewRegistry()
	reg.Register(&ReadFileTool{Workspace: dir})

	text, images, err := reg.ExecuteImages(context.Background(), "read", `{"path":"missing.png"}`)
	if err == nil {
		t.Fatalf("ExecuteImages(missing) = %q, %+v, nil; want an error", text, images)
	}
	if images != nil {
		t.Errorf("images = %+v, want nil on error", images)
	}
	if _, err := reg.Execute(context.Background(), "read", `{"path":"missing.png"}`); err == nil {
		t.Error("Execute(missing) must error too")
	}
}

type textOnlyTool struct{}

func (textOnlyTool) Name() string        { return "text_only" }
func (textOnlyTool) Description() string { return "text only test tool" }
func (textOnlyTool) Parameters() provider.ParameterSchema {
	return provider.ParameterSchema{Type: "object"}
}
func (textOnlyTool) Execute(_ context.Context, params map[string]any) (string, error) {
	if name, _ := params["name"].(string); name != "" {
		return "hello " + name, nil
	}
	return "hello", nil
}

// TestRegistry_ExecuteImagesFallsBackToExecute pins the optional interface:
// tools that do not implement ImageTool behave exactly as Execute, with no
// images, and argument parsing stays identical.
func TestRegistry_ExecuteImagesFallsBackToExecute(t *testing.T) {
	reg := NewRegistry()
	reg.Register(textOnlyTool{})

	text, images, err := reg.ExecuteImages(context.Background(), "text_only", `{"name":"bob"}`)
	if err != nil {
		t.Fatalf("ExecuteImages: %v", err)
	}
	if text != "hello bob" || images != nil {
		t.Errorf("text = %q images = %+v, want hello bob and nil images", text, images)
	}

	if _, _, err := reg.ExecuteImages(context.Background(), "text_only", `{not json`); err == nil {
		t.Error("malformed arguments must error like Execute")
	}
	if _, _, err := reg.ExecuteImages(context.Background(), "nope", `{}`); err == nil {
		t.Error("unknown tool must error like Execute")
	}
}
