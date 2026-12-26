// What the composer accepts as an attachment, and how big each kind may be.
//
// The limits are shared by the file picker (accept), the uploader (classification
// + size verdict) and the viewer (is an attachment shown as a picture or as a
// video?) so the three can never drift: a video that passes the picker must not
// be rejected by the uploader as if it were an image.

export const MAX_IMAGE_BYTES = 8 * 1024 * 1024
export const MAX_VIDEO_BYTES = 50 * 1024 * 1024
export const FILE_ACCEPT = 'image/*,video/mp4,video/webm'

export type AttachmentKind = 'image' | 'video'
export type AttachmentVerdict = 'ok' | 'image-too-large' | 'video-too-large'

const IMAGE_EXTENSIONS = new Set(['png', 'jpg', 'jpeg', 'webp', 'gif'])
const VIDEO_EXTENSIONS = new Set(['mp4', 'webm'])

// attachmentKind classifies a picked file. The browser's MIME type wins when it
// says image/* or video/*; an empty or generic type (common on some systems)
// falls back to the extension.
export function attachmentKind(file: { type?: string; name?: string }): AttachmentKind | null {
  const type = file.type ?? ''
  if (type.startsWith('image/')) {
    return 'image'
  }
  if (type.startsWith('video/')) {
    return 'video'
  }
  const name = file.name ?? ''
  const dot = name.lastIndexOf('.')
  if (dot < 0) {
    return null
  }
  const ext = name.slice(dot + 1).toLowerCase()
  if (IMAGE_EXTENSIONS.has(ext)) {
    return 'image'
  }
  if (VIDEO_EXTENSIONS.has(ext)) {
    return 'video'
  }
  return null
}

// validateAttachment applies the per-kind limit. An over-limit file is never
// uploaded and never enters the attachment row; the caller shows the matching
// toast and keeps going with the rest of the selection.
export function validateAttachment(file: { size: number }, kind: AttachmentKind): AttachmentVerdict {
  if (kind === 'image' && file.size > MAX_IMAGE_BYTES) {
    return 'image-too-large'
  }
  if (kind === 'video' && file.size > MAX_VIDEO_BYTES) {
    return 'video-too-large'
  }
  return 'ok'
}

// isImageMedia decides which viewer an attachment gets: a picture thumbnail
// (image/*) or the video player. A missing mime type is not an image.
export function isImageMedia(item: { mime_type?: string }): boolean {
  return (item.mime_type ?? '').startsWith('image/')
}
