package agent

import (
	"encoding/base64"
	"fmt"
	"log/slog"
	"mime"
	"os"
	"path/filepath"
	"strings"

	"github.com/kobeyoung81/nanosec/nanoagent/internal/provider"
	"github.com/kobeyoung81/nanosec/nanoprotocol"
)

const (
	// defaultVisionMaxImageBytes caps one inlined image (raw bytes).
	defaultVisionMaxImageBytes = 8 << 20
	// defaultVisionMaxImagesPerMessage caps attachments per user turn.
	defaultVisionMaxImagesPerMessage = 4
)

// allowedImageMIME lists the image types inlined for vision models.
var allowedImageMIME = map[string]bool{
	"image/png":  true,
	"image/jpeg": true,
	"image/webp": true,
	"image/gif":  true,
}

// mediaNote renders a short, model-readable description of an attachment,
// including its workspace path so the agent can act on it with file tools.
func mediaNote(item nanoprotocol.MediaItem) string {
	name := item.Filename
	if name == "" {
		name = item.MediaID
	}
	mime := item.MimeType
	if mime == "" {
		mime = "unknown type"
	}
	if item.URL != "" {
		return fmt.Sprintf("[Received file: %q (%s) at %s]", name, mime, item.URL)
	}
	return fmt.Sprintf("[Received file: %q (%s)]", name, mime)
}

// imageRefFromMedia converts an inbound media item into a local image
// reference when it names an image in the agent/shared workspace. Non-image or
// non-local media yields false and stays a text note.
func imageRefFromMedia(item nanoprotocol.MediaItem) (provider.ImageRef, bool) {
	if item.MimeType != "" && !strings.HasPrefix(item.MimeType, "image/") {
		return provider.ImageRef{}, false
	}
	p := strings.TrimPrefix(item.URL, "file://")
	if p == "" {
		return provider.ImageRef{}, false
	}
	return provider.ImageRef{Path: p, MimeType: item.MimeType}, true
}

// mediaNotes renders one "[Received file: …]" line per attachment: the form
// the model reads at request time, and the one the old code stored in content
// when the user typed nothing.
func mediaNotes(media []nanoprotocol.MediaItem) string {
	if len(media) == 0 {
		return ""
	}
	notes := make([]string, 0, len(media))
	for _, item := range media {
		notes = append(notes, mediaNote(item))
	}
	return strings.Join(notes, "\n")
}

// mediaFilename is the short name a title can fall back to when a user message
// carries only attachments: the first item's filename, else its media id.
func mediaFilename(media []nanoprotocol.MediaItem) string {
	if len(media) == 0 {
		return ""
	}
	if media[0].Filename != "" {
		return media[0].Filename
	}
	return media[0].MediaID
}

// userMessageForTurn builds the user row recorded in the session. Local
// attachments keep the typed text verbatim (possibly empty) and carry the
// media references — the model reads their notes at request time, and the
// transcript has a durable path to render them after a reload. Other channels
// keep the old shape: no media field, and the notes become the content when
// the user sent no text.
func userMessageForTurn(content string, media []nanoprotocol.MediaItem) provider.Message {
	msg := provider.Message{Role: "user", Content: content}
	if len(media) == 0 {
		return msg
	}
	var images []provider.ImageRef
	local := false
	for _, item := range media {
		if ref, ok := imageRefFromMedia(item); ok {
			images = append(images, ref)
		}
		if item.Platform == "local" {
			local = true
		}
	}
	msg.Images = images
	if local {
		msg.Media = media
		return msg
	}
	if msg.Content == "" {
		msg.Content = mediaNotes(media)
	}
	return msg
}

// expandMedia prepares the messages for one provider call without writing
// anything back to the session:
//
//   - a message carrying Media gets its request text from the media notes
//     (after the user's words, or alone when the words are blank) — the old
//     code only did this at persist time and dropped it whenever the user had
//     typed something;
//   - image references (a user message's attachments, or a tool row's read
//     picture) become inline image parts, bounded by the vision limits;
//   - a tool row that returned a picture is sent as text only; one synthetic
//     user message after the contiguous run of tool rows carries the pictures,
//     because a Chat Completions tool message is not a portable multimodal
//     shape and the assistant tool_calls must be followed directly by its tool
//     responses.
func (a *Agent) expandMedia(msgs []provider.Message) []provider.Message {
	maxBytes := a.config.VisionMaxImageBytes
	if maxBytes <= 0 {
		maxBytes = defaultVisionMaxImageBytes
	}
	maxImages := a.config.VisionMaxImagesPerMessage
	if maxImages <= 0 {
		maxImages = defaultVisionMaxImagesPerMessage
	}

	// Step 1: request text for media messages, and fold tool pictures into a
	// synthetic user message after each contiguous tool run.
	work := make([]provider.Message, 0, len(msgs))
	var toolImages []provider.ImageRef
	var toolLines []string
	flushToolImages := func() {
		if len(toolImages) == 0 {
			return
		}
		work = append(work, provider.Message{
			Role:    "user",
			Content: strings.Join(toolLines, "\n"),
			Images:  toolImages,
		})
		toolImages, toolLines = nil, nil
	}
	for _, m := range msgs {
		if m.Role != "tool" {
			flushToolImages()
		}
		if len(m.Media) > 0 {
			notes := mediaNotes(m.Media)
			if strings.TrimSpace(m.Content) == "" {
				m.Content = notes
			} else {
				m.Content = m.Content + "\n" + notes
			}
		}
		if m.Role == "tool" && len(m.Images) > 0 {
			for _, ref := range m.Images {
				toolImages = append(toolImages, ref)
				toolLines = append(toolLines, fmt.Sprintf("[image result: %s (%s)]", ref.Path, ref.MimeType))
			}
			m.Images = nil
			m.Parts = nil
		}
		work = append(work, m)
	}
	flushToolImages()

	// Step 2: inline ImageRefs as parts (the original rules and limits). A tool
	// row no longer carries Images after step 1, so it never gets image parts.
	out := make([]provider.Message, len(work))
	copy(out, work)
	for i, m := range out {
		if len(m.Images) == 0 || len(m.Parts) > 0 {
			continue
		}
		parts := make([]provider.ContentPart, 0, len(m.Images)+1)
		if strings.TrimSpace(m.Content) != "" {
			parts = append(parts, provider.ContentPart{Type: "text", Text: m.Content})
		}
		added := 0
		for _, ref := range m.Images {
			if added >= maxImages {
				slog.Warn("vision: per-message image limit reached", "limit", maxImages)
				break
			}
			dataURL, err := a.imageDataURL(ref, maxBytes)
			if err != nil {
				slog.Warn("vision: skipping image", "path", ref.Path, "error", err)
				continue
			}
			parts = append(parts, provider.ContentPart{Type: "image_url", ImageURL: dataURL})
			added++
		}
		if added > 0 {
			out[i].Parts = parts
		}
	}
	return out
}

// imageDataURL reads one image reference within the workspace roots and returns
// an inline data: URL.
func (a *Agent) imageDataURL(ref provider.ImageRef, maxBytes int) (string, error) {
	path, err := a.resolveImagePath(ref.Path)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("stat: %w", err)
	}
	if info.IsDir() {
		return "", fmt.Errorf("is a directory")
	}
	if info.Size() > int64(maxBytes) {
		return "", fmt.Errorf("image is %d bytes, exceeds max %d", info.Size(), maxBytes)
	}
	mimeType := ref.MimeType
	if mimeType == "" {
		mimeType = mime.TypeByExtension(filepath.Ext(path))
	}
	if i := strings.IndexByte(mimeType, ';'); i >= 0 {
		mimeType = strings.TrimSpace(mimeType[:i])
	}
	if !allowedImageMIME[mimeType] {
		return "", fmt.Errorf("unsupported image type %q", mimeType)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read: %w", err)
	}
	return "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(data), nil
}

// resolveImagePath resolves a workspace-relative image path, rejecting any
// escape from the agent/shared workspace roots.
func (a *Agent) resolveImagePath(rel string) (string, error) {
	if rel == "" {
		return "", fmt.Errorf("empty path")
	}
	if filepath.IsAbs(rel) {
		return "", fmt.Errorf("absolute path not allowed")
	}
	for _, root := range []string{a.config.WorkspaceDir, a.config.SharedWorkspaceDir} {
		if root == "" {
			continue
		}
		abs := filepath.Join(root, rel)
		if withinRoot(abs, root) {
			return abs, nil
		}
	}
	return "", fmt.Errorf("path %q is outside the agent and shared workspaces", rel)
}

// withinRoot reports whether abs resolves inside root.
func withinRoot(abs, root string) bool {
	rel, err := filepath.Rel(filepath.Clean(root), filepath.Clean(abs))
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator))
}
