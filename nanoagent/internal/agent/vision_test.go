package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kobeyoung81/nanosec/nanoagent/internal/provider"
	"github.com/kobeyoung81/nanosec/nanoprotocol"
)

func TestWithinRoot(t *testing.T) {
	root := "/data/agents/alice"
	cases := []struct {
		path string
		want bool
	}{
		{filepath.Join(root, "uploads/img.png"), true},
		{filepath.Join(root, "a/b/../c.png"), true},
		{filepath.Join(root, "..", "bob", "secret.png"), false},
		{"/etc/passwd", false},
	}
	for _, tc := range cases {
		if got := withinRoot(tc.path, root); got != tc.want {
			t.Errorf("withinRoot(%q) = %v, want %v", tc.path, got, tc.want)
		}
	}
}

func TestExpandMedia(t *testing.T) {
	dir := t.TempDir()
	shared := t.TempDir()

	// A small "png" (content is opaque to the adapter).
	img := filepath.Join(dir, "uploads", "pic.png")
	if err := os.MkdirAll(filepath.Dir(img), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(img, []byte("not-a-real-png-but-fine"), 0o644); err != nil {
		t.Fatal(err)
	}

	a := &Agent{config: Config{WorkspaceDir: dir, SharedWorkspaceDir: shared}}

	msgs := []provider.Message{
		{Role: "user", Content: "look", Images: []provider.ImageRef{{Path: "uploads/pic.png", MimeType: "image/png"}}},
		{Role: "user", Content: "text only"},
	}
	out := a.expandMedia(msgs)

	if len(out[0].Parts) != 2 {
		t.Fatalf("expected text+image parts, got %+v", out[0].Parts)
	}
	if out[0].Parts[1].Type != "image_url" || out[0].Parts[1].ImageURL[:15] != "data:image/png;" {
		t.Errorf("unexpected image part: %+v", out[0].Parts[1])
	}
	if out[1].Parts != nil {
		t.Errorf("text-only message should be untouched: %+v", out[1].Parts)
	}
	// The source slice must not be mutated with base64.
	if msgs[0].Parts != nil {
		t.Error("source message was mutated")
	}
}

func TestExpandMedia_SkipsOutsideWorkspaceAndOversize(t *testing.T) {
	dir := t.TempDir()
	a := &Agent{config: Config{WorkspaceDir: dir, VisionMaxImageBytes: 4}}

	// Path traversal must be refused.
	out := a.expandMedia([]provider.Message{
		{Role: "user", Content: "x", Images: []provider.ImageRef{{Path: "../secret.png", MimeType: "image/png"}}},
	})
	if out[0].Parts != nil {
		t.Errorf("traversal path should be skipped, got %+v", out[0].Parts)
	}

	// Oversize file must be skipped.
	img := filepath.Join(dir, "big.png")
	if err := os.WriteFile(img, []byte("way-too-big"), 0o644); err != nil {
		t.Fatal(err)
	}
	out = a.expandMedia([]provider.Message{
		{Role: "user", Content: "x", Images: []provider.ImageRef{{Path: "big.png", MimeType: "image/png"}}},
	})
	if out[0].Parts != nil {
		t.Errorf("oversize image should be skipped, got %+v", out[0].Parts)
	}
}

func writeTestPNG(t *testing.T, dir, rel string) {
	t.Helper()
	path := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("not-a-real-png-but-fine"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestExpandMedia_ToolImagesBecomeFollowingUserParts(t *testing.T) {
	dir := t.TempDir()
	writeTestPNG(t, dir, "uploads/pic.png")
	a := &Agent{config: Config{WorkspaceDir: dir}}

	msgs := []provider.Message{
		{Role: "assistant", ToolCalls: []provider.ToolCall{{ID: "c1", Name: "read", Arguments: "{}"}}},
		{Role: "tool", ToolCallID: "c1", Content: "uploads/pic.png: image (image/png, 23 bytes) — attached for viewing.", Images: []provider.ImageRef{{Path: "uploads/pic.png", MimeType: "image/png", Bytes: 23}}},
		{Role: "assistant", Content: "the picture shows a quad"},
	}
	out := a.expandMedia(msgs)
	if len(out) != 4 {
		t.Fatalf("expandMedia returned %d messages, want 4 (tool row + synthetic user)", len(out))
	}
	if out[1].Role != "tool" || out[1].Parts != nil {
		t.Fatalf("tool row must stay text-only, got %+v", out[1])
	}
	synth := out[2]
	if synth.Role != "user" {
		t.Fatalf("synthetic message after the tool row = %q, want user", synth.Role)
	}
	if !strings.Contains(synth.Content, "[image result: uploads/pic.png (image/png)]") {
		t.Errorf("synthetic text = %q", synth.Content)
	}
	if len(synth.Parts) != 2 || synth.Parts[0].Type != "text" || synth.Parts[1].Type != "image_url" {
		t.Fatalf("synthetic parts = %+v, want text + image_url", synth.Parts)
	}
	if !strings.HasPrefix(synth.Parts[1].ImageURL, "data:image/png;base64,") {
		t.Errorf("image part is not an inline PNG: %.40q", synth.Parts[1].ImageURL)
	}
	if out[3].Role != "assistant" {
		t.Errorf("the message after the synthetic user = %q, want assistant", out[3].Role)
	}
	if msgs[1].Parts != nil || len(msgs[1].Images) != 1 {
		t.Error("expandMedia must not mutate the caller's messages")
	}
}

func TestExpandMedia_ConsecutiveToolImagesGoAfterTheRun(t *testing.T) {
	dir := t.TempDir()
	writeTestPNG(t, dir, "uploads/a.png")
	writeTestPNG(t, dir, "uploads/b.png")
	a := &Agent{config: Config{WorkspaceDir: dir}}

	msgs := []provider.Message{
		{Role: "assistant", ToolCalls: []provider.ToolCall{{ID: "c1", Name: "read", Arguments: "{}"}, {ID: "c2", Name: "read", Arguments: "{}"}}},
		{Role: "tool", ToolCallID: "c1", Content: "a", Images: []provider.ImageRef{{Path: "uploads/a.png", MimeType: "image/png"}}},
		{Role: "tool", ToolCallID: "c2", Content: "b", Images: []provider.ImageRef{{Path: "uploads/b.png", MimeType: "image/png"}}},
	}
	out := a.expandMedia(msgs)
	if len(out) != 4 {
		t.Fatalf("expandMedia returned %d messages, want 4", len(out))
	}
	if out[1].Parts != nil || out[2].Parts != nil {
		t.Errorf("tool rows must have no parts: %+v / %+v", out[1].Parts, out[2].Parts)
	}
	if out[3].Role != "user" {
		t.Fatalf("out[3] = %q, want the one synthetic user", out[3].Role)
	}
	users := 0
	for _, m := range out {
		if m.Role == "user" {
			users++
		}
	}
	if users != 1 {
		t.Fatalf("got %d user messages, want exactly 1 synthetic user", users)
	}
	if !strings.Contains(out[3].Content, "[image result: uploads/a.png (image/png)]") ||
		!strings.Contains(out[3].Content, "[image result: uploads/b.png (image/png)]") {
		t.Errorf("synthetic text = %q", out[3].Content)
	}
	if len(out[3].Parts) != 3 || out[3].Parts[1].Type != "image_url" || out[3].Parts[2].Type != "image_url" {
		t.Errorf("synthetic parts = %+v, want text + two image_url", out[3].Parts)
	}
}

func TestExpandMedia_UserImagesStillInlined(t *testing.T) {
	dir := t.TempDir()
	writeTestPNG(t, dir, "uploads/pic.png")
	a := &Agent{config: Config{WorkspaceDir: dir}}

	msgs := []provider.Message{{
		Role:    "user",
		Content: "看",
		Images:  []provider.ImageRef{{Path: "uploads/pic.png", MimeType: "image/png"}},
		Media: []nanoprotocol.MediaItem{{
			Platform: "local",
			URL:      "uploads/pic.png",
			MimeType: "image/png",
			Filename: "pic.png",
		}},
	}}
	out := a.expandMedia(msgs)
	if len(out[0].Parts) != 2 {
		t.Fatalf("expected text + image parts, got %+v", out[0].Parts)
	}
	wantNote := `[Received file: "pic.png" (image/png) at uploads/pic.png]`
	if out[0].Parts[0].Text != "看\n"+wantNote {
		t.Errorf("text part = %q, want 看 + note", out[0].Parts[0].Text)
	}
	if !strings.Contains(out[0].Content, "看") || !strings.Contains(out[0].Content, wantNote) {
		t.Errorf("content = %q, want the typed text and the media note", out[0].Content)
	}
	if out[0].Parts[1].Type != "image_url" || !strings.HasPrefix(out[0].Parts[1].ImageURL, "data:image/png;base64,") {
		t.Errorf("unexpected image part: %+v", out[0].Parts[1])
	}
}

func TestExpandMedia_VideoWithTextStillGetsNote(t *testing.T) {
	a := &Agent{config: Config{WorkspaceDir: t.TempDir()}}
	msgs := []provider.Message{{
		Role:    "user",
		Content: "这个附件叫什么名字？只回复文件名。",
		Media: []nanoprotocol.MediaItem{{
			Platform: "local",
			URL:      "uploads/1-clip.mp4",
			MimeType: "video/mp4",
			Filename: "clip.mp4",
		}},
	}}
	out := a.expandMedia(msgs)
	wantNote := `[Received file: "clip.mp4" (video/mp4) at uploads/1-clip.mp4]`
	if out[0].Content != "这个附件叫什么名字？只回复文件名。\n"+wantNote {
		t.Errorf("content = %q, want the question + the video note", out[0].Content)
	}
	if out[0].Parts != nil {
		t.Errorf("video-only media must stay text (no parts), got %+v", out[0].Parts)
	}

	old := a.expandMedia([]provider.Message{{Role: "user", Content: "old row"}})
	if old[0].Content != "old row" || old[0].Parts != nil {
		t.Errorf("an old row without Media changed: %+v", old[0])
	}
}

func TestExpandMedia_BlankContentUsesNotesWithoutLeadingNewline(t *testing.T) {
	a := &Agent{config: Config{WorkspaceDir: t.TempDir()}}
	out := a.expandMedia([]provider.Message{{
		Role:    "user",
		Content: "",
		Media: []nanoprotocol.MediaItem{{
			Platform: "local",
			URL:      "uploads/1-clip.mp4",
			MimeType: "video/mp4",
			Filename: "clip.mp4",
		}},
	}})
	want := `[Received file: "clip.mp4" (video/mp4) at uploads/1-clip.mp4]`
	if out[0].Content != want {
		t.Errorf("blank-content text = %q, want exactly the note", out[0].Content)
	}
}
