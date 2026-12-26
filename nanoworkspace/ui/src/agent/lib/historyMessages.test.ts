import { describe, expect, it } from 'vitest'

import { isImageMedia } from './attachments'
import { messagesFromProvider, parseProviderMessages } from './historyMessages'

describe('messagesFromProvider media', () => {
  it('user 行带 media → ChatMediaItem', () => {
    const out = messagesFromProvider(
      [
        {
          role: 'user',
          content: '看这张图',
          media: [{ url: 'uploads/x.png', mime_type: 'image/png', filename: 'x.png' }],
        },
      ],
      'h',
    )
    expect(out).toHaveLength(1)
    const msg = out[0]
    expect(msg.role).toBe('user')
    if (msg.role !== 'user') throw new Error('expected a user message')
    expect(msg.content).toBe('看这张图')
    expect(msg.media).toEqual([
      {
        platform: undefined,
        media_id: undefined,
        filename: 'x.png',
        mime_type: 'image/png',
        url: 'uploads/x.png',
      },
    ])
    expect(msg.media?.[0].url).toBe('uploads/x.png')
  })

  it('刷新后的持久化行带 media', () => {
    const raw = JSON.stringify([
      {
        role: 'user',
        content: '',
        media: [
          {
            platform: 'local',
            filename: 'x.png',
            mime_type: 'image/png',
            url: 'uploads/1-x.png',
          },
        ],
      },
    ])
    const out = messagesFromProvider(parseProviderMessages(raw), 'h')
    const msg = out[0]
    if (msg.role !== 'user') throw new Error('expected a user message')
    expect(msg.content).toBe('')
    expect(msg.media).toEqual([
      {
        platform: 'local',
        media_id: undefined,
        filename: 'x.png',
        mime_type: 'image/png',
        url: 'uploads/1-x.png',
      },
    ])
  })

  it('无 media 的旧用户消息只回 content', () => {
    const out = messagesFromProvider(
      [{ role: 'user', content: '[Received file: "x.png" (image/png) at uploads/x.png]' }],
      'h',
    )
    const msg = out[0]
    if (msg.role !== 'user') throw new Error('expected a user message')
    expect(msg.content).toBe('[Received file: "x.png" (image/png) at uploads/x.png]')
    expect(msg.media).toBeUndefined()
  })

  it('只保留 url 非空的项；没有有效项时省略 media', () => {
    const out = messagesFromProvider(
      [
        {
          role: 'user',
          content: 'a',
          media: [
            { filename: 'no-url.png', mime_type: 'image/png' },
            { filename: 'empty-url.png', mime_type: 'image/png', url: '' },
          ],
        },
        {
          role: 'user',
          content: 'b',
          media: [
            { filename: 'bad.png', mime_type: 'image/png', url: '' },
            { filename: 'ok.png', mime_type: 'image/png', url: 'uploads/ok.png' },
          ],
        },
      ],
      'h',
    )
    const first = out[0]
    const second = out[1]
    if (first.role !== 'user' || second.role !== 'user') throw new Error('expected user messages')
    expect(first.media).toBeUndefined()
    expect(Object.prototype.hasOwnProperty.call(first, 'media')).toBe(false)
    expect(second.media).toHaveLength(1)
    expect(second.media?.[0].filename).toBe('ok.png')
    expect(second.media?.[0].url).toBe('uploads/ok.png')
  })

  it('video media 映射', () => {
    const out = messagesFromProvider(
      [
        {
          role: 'user',
          content: '这是视频',
          media: [
            {
              platform: 'local',
              filename: 'clip.mp4',
              mime_type: 'video/mp4',
              url: 'uploads/1-clip.mp4',
            },
          ],
        },
      ],
      'h',
    )
    const msg = out[0]
    if (msg.role !== 'user') throw new Error('expected a user message')
    expect(msg.media).toEqual([
      {
        platform: 'local',
        media_id: undefined,
        filename: 'clip.mp4',
        mime_type: 'video/mp4',
        url: 'uploads/1-clip.mp4',
      },
    ])
    expect(isImageMedia(msg.media![0])).toBe(false)
  })

  it('刷新还原 video media', () => {
    const raw = JSON.stringify([
      {
        role: 'user',
        content: '',
        media: [
          {
            platform: 'local',
            filename: 'clip.mp4',
            mime_type: 'video/mp4',
            url: 'uploads/2-clip.mp4',
          },
        ],
      },
    ])
    const out = messagesFromProvider(parseProviderMessages(raw), 'h')
    const msg = out[0]
    if (msg.role !== 'user') throw new Error('expected a user message')
    expect(msg.media?.[0].filename).toBe('clip.mp4')
    expect(msg.media?.[0].mime_type).toBe('video/mp4')
    expect(msg.media?.[0].url).toBe('uploads/2-clip.mp4')
    expect(isImageMedia(msg.media![0])).toBe(false)
  })

  it('不回填旧消息的 images 字段', () => {
    const out = messagesFromProvider(
      [
        {
          role: 'user',
          content: 'look',
          images: [{ path: 'uploads/pic.png', mime_type: 'image/png' }],
        } as never,
      ],
      'h',
    )
    const msg = out[0]
    if (msg.role !== 'user') throw new Error('expected a user message')
    expect(msg.media).toBeUndefined()
  })
})
