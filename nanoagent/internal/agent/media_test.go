package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/kobeyoung81/nanosec/nanoagent/internal/provider"
	"github.com/kobeyoung81/nanosec/nanoagent/internal/session"
	"github.com/kobeyoung81/nanosec/nanoprotocol"
)

func TestUserMessageForTurn_VideoAttachmentIsPersisted(t *testing.T) {
	media := []nanoprotocol.MediaItem{{
		Platform: "local",
		URL:      "uploads/1-clip.mp4",
		MimeType: "video/mp4",
		Filename: "clip.mp4",
	}}
	msg := userMessageForTurn("这是视频", media)
	if msg.Role != "user" || msg.Content != "这是视频" {
		t.Fatalf("message = %+v, want role user with the typed text", msg)
	}
	if len(msg.Media) != 1 || msg.Media[0].Platform != "local" || msg.Media[0].Filename != "clip.mp4" ||
		msg.Media[0].MimeType != "video/mp4" || msg.Media[0].URL != "uploads/1-clip.mp4" {
		t.Fatalf("media = %+v, want the video reference kept verbatim", msg.Media)
	}
	if len(msg.Images) != 0 {
		t.Errorf("a video attachment must not enter Images: %+v", msg.Images)
	}
}

func TestUserMessageForTurn_EmptyContentKeepsMedia(t *testing.T) {
	media := []nanoprotocol.MediaItem{{Platform: "local", URL: "uploads/1-a.png", MimeType: "image/png", Filename: "a.png"}}
	msg := userMessageForTurn("", media)
	if msg.Content != "" {
		t.Errorf("content = %q, want empty (notes are derived at request time)", msg.Content)
	}
	if len(msg.Media) != 1 || len(msg.Images) != 1 || msg.Images[0].Path != "uploads/1-a.png" {
		t.Errorf("message = %+v, want Media and the image ref", msg)
	}
}

func TestUserMessageForTurn_ExternalChannelKeepsOldShape(t *testing.T) {
	media := []nanoprotocol.MediaItem{{Platform: "wecom", URL: "file:///data/media/abc", MimeType: "image/png", Filename: "we.png"}}
	empty := userMessageForTurn("", media)
	if len(empty.Media) != 0 {
		t.Errorf("external channel must not store Media: %+v", empty.Media)
	}
	if empty.Content != `[Received file: "we.png" (image/png) at file:///data/media/abc]` {
		t.Errorf("external blank content = %q, want the old note text", empty.Content)
	}
	if len(empty.Images) != 1 {
		t.Errorf("external image ref missing: %+v", empty.Images)
	}

	text := userMessageForTurn("hello", media)
	if text.Content != "hello" {
		t.Errorf("external content = %q, want the typed text untouched", text.Content)
	}
	if len(text.Media) != 0 {
		t.Errorf("external channel must not store Media: %+v", text.Media)
	}
}

func TestUserMessageForTurn_NoMedia(t *testing.T) {
	msg := userMessageForTurn("plain", nil)
	if msg.Role != "user" || msg.Content != "plain" || msg.Media != nil || msg.Images != nil {
		t.Fatalf("message = %+v, want a plain user row", msg)
	}
}

func TestProviderMessageMediaJSONRoundTrip(t *testing.T) {
	msg := provider.Message{
		Role:    "user",
		Content: "",
		Media: []nanoprotocol.MediaItem{{
			Platform: "local",
			URL:      "uploads/1-clip.mp4",
			MimeType: "video/mp4",
			Filename: "clip.mp4",
		}},
	}
	data, err := json.Marshal(msg)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if !strings.Contains(string(data), `"media":[`) {
		t.Fatalf("persisted JSON lacks the media field: %s", data)
	}
	var back provider.Message
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(back.Media) != 1 || back.Media[0].Filename != "clip.mp4" || back.Media[0].MimeType != "video/mp4" ||
		back.Media[0].URL != "uploads/1-clip.mp4" {
		t.Fatalf("media after round trip = %+v", back.Media)
	}

	var old provider.Message
	if err := json.Unmarshal([]byte(`{"role":"user","content":"old row"}`), &old); err != nil {
		t.Fatalf("unmarshal old row: %v", err)
	}
	if old.Media != nil {
		t.Errorf("an old row without media must decode with Media nil: %+v", old.Media)
	}
}

func TestMediaFilenameAndNotes(t *testing.T) {
	withName := []nanoprotocol.MediaItem{{Filename: "clip.mp4", MediaID: "m1", URL: "uploads/clip.mp4", MimeType: "video/mp4"}}
	if got := mediaFilename(withName); got != "clip.mp4" {
		t.Errorf("mediaFilename = %q, want clip.mp4", got)
	}
	noName := []nanoprotocol.MediaItem{{MediaID: "m2", URL: "uploads/2.mp4", MimeType: "video/mp4"}}
	if got := mediaFilename(noName); got != "m2" {
		t.Errorf("mediaFilename fallback = %q, want m2", got)
	}
	if got := mediaFilename(nil); got != "" {
		t.Errorf("mediaFilename(nil) = %q", got)
	}
	notes := mediaNotes([]nanoprotocol.MediaItem{
		{Filename: "a.png", URL: "uploads/a.png", MimeType: "image/png"},
		{Filename: "b.mp4", URL: "uploads/b.mp4", MimeType: "video/mp4"},
	})
	want := "[Received file: \"a.png\" (image/png) at uploads/a.png]\n[Received file: \"b.mp4\" (video/mp4) at uploads/b.mp4]"
	if notes != want {
		t.Errorf("mediaNotes = %q, want %q", notes, want)
	}
	if got := mediaNotes(nil); got != "" {
		t.Errorf("mediaNotes(nil) = %q", got)
	}
}

func TestProvisionalTitle_FallsBackToMediaFilename(t *testing.T) {
	sess := session.New("p:media")
	sess.AddMessage(provider.Message{
		Role:    "user",
		Content: "",
		Media:   []nanoprotocol.MediaItem{{Platform: "local", Filename: "clip.mp4", MimeType: "video/mp4", URL: "uploads/1-clip.mp4"}},
	})
	if got := provisionalTitle(sess); got != "clip.mp4" {
		t.Fatalf("provisionalTitle = %q, want clip.mp4", got)
	}
}

func TestTitleInputs_FallsBackToMediaFilename(t *testing.T) {
	sess := session.New("t:media")
	sess.AddMessage(provider.Message{
		Role:    "user",
		Content: "",
		Media:   []nanoprotocol.MediaItem{{Platform: "local", Filename: "clip.mp4", MimeType: "video/mp4", URL: "uploads/1-clip.mp4"}},
	})
	inputs := titleInputs(sess, 10)
	if len(inputs) != 1 || inputs[0] != "User: clip.mp4" {
		t.Fatalf("titleInputs = %q, want User: clip.mp4", inputs)
	}
}

func TestSummarizeMessages_IncludesMediaNotes(t *testing.T) {
	mock := provider.NewMock()
	mock.Response = &provider.ChatResponse{Content: "summary"}
	s := newSummarizer(mock, "model", "")
	_, err := s.summarizeMessages(context.Background(), []provider.Message{{
		Role:    "user",
		Content: "",
		Media:   []nanoprotocol.MediaItem{{Platform: "local", Filename: "clip.mp4", MimeType: "video/mp4", URL: "uploads/1-clip.mp4"}},
	}}, "", "test:sess", nil)
	if err != nil {
		t.Fatalf("summarizeMessages: %v", err)
	}
	if len(mock.Calls) != 1 {
		t.Fatalf("captured %d calls, want 1", len(mock.Calls))
	}
	content := mock.Calls[0].Messages[1].Content
	if !strings.Contains(content, "User: ") || !strings.Contains(content, `[Received file: "clip.mp4" (video/mp4) at uploads/1-clip.mp4]`) {
		t.Errorf("summarizer input = %q, want the user line with the media note", content)
	}
}
