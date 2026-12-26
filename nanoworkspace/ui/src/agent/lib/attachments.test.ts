import { describe, expect, it } from 'vitest'

import {
  MAX_IMAGE_BYTES,
  MAX_VIDEO_BYTES,
  FILE_ACCEPT,
  attachmentKind,
  isImageMedia,
  validateAttachment,
} from './attachments'

describe('attachments', () => {
  it('image 分类与 8 MB 上限', () => {
    expect(MAX_IMAGE_BYTES).toBe(8 * 1024 * 1024)
    expect(attachmentKind({ type: 'image/png', name: 'a.png' })).toBe('image')
    expect(attachmentKind({ type: 'image/jpeg', name: 'photo' })).toBe('image')
    expect(attachmentKind({ type: 'image/webp', name: 'a.webp' })).toBe('image')
    expect(attachmentKind({ type: 'image/gif', name: 'a.gif' })).toBe('image')
    expect(attachmentKind({ type: '', name: 'a.png' })).toBe('image')
    expect(attachmentKind({ type: 'application/octet-stream', name: 'PHOTO.JPG' })).toBe('image')
    expect(attachmentKind({ type: '', name: 'pic.jpeg' })).toBe('image')
    expect(validateAttachment({ size: MAX_IMAGE_BYTES }, 'image')).toBe('ok')
    expect(validateAttachment({ size: MAX_IMAGE_BYTES + 1 }, 'image')).toBe('image-too-large')
    expect(validateAttachment({ size: 9 * 1024 * 1024 }, 'image')).toBe('image-too-large')
  })

  it('video 分类与 50 MB 上限', () => {
    expect(MAX_VIDEO_BYTES).toBe(50 * 1024 * 1024)
    expect(FILE_ACCEPT).toBe('image/*,video/mp4,video/webm')
    expect(attachmentKind({ type: 'video/mp4', name: 'clip.mp4' })).toBe('video')
    expect(attachmentKind({ type: 'video/webm', name: 'clip.webm' })).toBe('video')
    expect(attachmentKind({ type: '', name: 'clip.webm' })).toBe('video')
    expect(attachmentKind({ type: 'application/octet-stream', name: 'clip.MP4' })).toBe('video')
    expect(validateAttachment({ size: MAX_VIDEO_BYTES }, 'video')).toBe('ok')
    expect(validateAttachment({ size: MAX_VIDEO_BYTES + 1 }, 'video')).toBe('video-too-large')
    expect(validateAttachment({ size: 60 * 1024 * 1024 }, 'video')).toBe('video-too-large')
  })

  it('60 MB 视频 → video-too-large', () => {
    expect(validateAttachment({ size: 60 * 1024 * 1024 }, 'video')).toBe('video-too-large')
    expect(validateAttachment({ size: 50 * 1024 * 1024 }, 'video')).toBe('ok')
  })

  it('> 8 MB 图片 → image-too-large', () => {
    expect(validateAttachment({ size: 9 * 1024 * 1024 }, 'image')).toBe('image-too-large')
  })

  it('其余类型为 null，不归入任何附件', () => {
    expect(attachmentKind({ type: 'application/pdf', name: 'a.pdf' })).toBeNull()
    expect(attachmentKind({ type: 'text/plain', name: 'a.txt' })).toBeNull()
    expect(attachmentKind({ type: '', name: 'a.mov' })).toBeNull()
    expect(attachmentKind({ type: '', name: 'noext' })).toBeNull()
    expect(attachmentKind({ type: '', name: 'a.xyz' })).toBeNull()
    expect(attachmentKind({ type: 'video/quicktime', name: 'a.mov' })).toBe('video')
  })

  it('图片 + 视频混选保序', () => {
    const picked = [
      { type: 'image/png', name: 'a.png', size: 1024 },
      { type: 'video/mp4', name: 'b.mp4', size: 1024 },
    ]
    expect(picked.map(attachmentKind)).toEqual(['image', 'video'])
    expect(picked.map((file) => validateAttachment(file, attachmentKind(file)!))).toEqual(['ok', 'ok'])
  })

  it('isImageMedia 只认 image/* 前缀', () => {
    expect(isImageMedia({ mime_type: 'image/png' })).toBe(true)
    expect(isImageMedia({ mime_type: 'image/jpeg' })).toBe(true)
    expect(isImageMedia({ mime_type: 'video/mp4' })).toBe(false)
    expect(isImageMedia({ mime_type: '' })).toBe(false)
    expect(isImageMedia({})).toBe(false)
  })
})
