import { describe, expect, it } from 'vitest'

import { composerButtons, type ComposerButtonsInput } from './composerButtons'

const base: ComposerButtonsInput = {
  working: false,
  voice: 'idle',
  voiceAvailable: true,
  hasDraft: false,
  hasAttachments: false,
  canSend: true,
  uploading: false,
}

describe('composerButtons', () => {
  it('空输入：mic 可用、send 禁用', () => {
    expect(composerButtons(base)).toEqual({
      mic: 'idle',
      micEnabled: true,
      action: 'send',
      sendEnabled: false,
    })
  })

  it('有文字 / 有附件 → sendEnabled 真、mic 仍可用', () => {
    expect(composerButtons({ ...base, hasDraft: true })).toEqual({
      mic: 'idle',
      micEnabled: true,
      action: 'send',
      sendEnabled: true,
    })
    expect(composerButtons({ ...base, hasAttachments: true })).toEqual({
      mic: 'idle',
      micEnabled: true,
      action: 'send',
      sendEnabled: true,
    })
    expect(composerButtons({ ...base, hasDraft: true }).micEnabled).toBe(
      composerButtons(base).micEnabled,
    )
    expect(composerButtons({ ...base, hasAttachments: true }).micEnabled).toBe(
      composerButtons(base).micEnabled,
    )
  })

  it('有文字时麦克风仍可起听', () => {
    const state = composerButtons({ ...base, hasDraft: true, voice: 'idle' })
    expect(state.mic).toBe('idle')
    expect(state.micEnabled).toBe(true)
  })

  it('回复中：stop + mic 可见不可用', () => {
    expect(composerButtons({ ...base, working: true })).toEqual({
      mic: 'idle',
      micEnabled: false,
      action: 'stop',
      sendEnabled: false,
    })
  })

  it('语音不可用：无麦克风、发送照常', () => {
    expect(composerButtons({ ...base, voiceAvailable: false })).toEqual({
      mic: 'hidden',
      micEnabled: false,
      action: 'send',
      sendEnabled: false,
    })
    expect(composerButtons({ ...base, voiceAvailable: false, hasDraft: true })).toEqual({
      mic: 'hidden',
      micEnabled: false,
      action: 'send',
      sendEnabled: true,
    })
  })

  it('录音 / 重连 → mic active；识别 / 润色 → mic busy', () => {
    for (const voice of ['connecting', 'recording', 'reconnecting'] as const) {
      expect(composerButtons({ ...base, voice }), voice).toEqual({
        mic: 'active',
        micEnabled: true,
        action: 'send',
        sendEnabled: false,
      })
      expect(composerButtons({ ...base, voice, hasDraft: true }).sendEnabled, voice).toBe(false)
    }
    for (const voice of ['finalizing', 'refining', 'polishing'] as const) {
      expect(composerButtons({ ...base, voice }), voice).toEqual({
        mic: 'busy',
        micEnabled: false,
        action: 'send',
        sendEnabled: false,
      })
      expect(composerButtons({ ...base, voice, hasDraft: true }).sendEnabled, voice).toBe(false)
    }
  })

  it('上传中发送禁用、其他槽照常', () => {
    expect(composerButtons({ ...base, hasDraft: true, uploading: true })).toEqual({
      mic: 'idle',
      micEnabled: true,
      action: 'send',
      sendEnabled: false,
    })
    expect(composerButtons({ ...base, uploading: true })).toEqual({
      mic: 'idle',
      micEnabled: true,
      action: 'send',
      sendEnabled: false,
    })
  })

  it('未连接时两个槽都不可用', () => {
    expect(composerButtons({ ...base, canSend: false, hasDraft: true })).toEqual({
      mic: 'idle',
      micEnabled: false,
      action: 'send',
      sendEnabled: false,
    })
  })

  it('回复中即使有文字也保持 stop 与不可发', () => {
    expect(composerButtons({ ...base, working: true, hasDraft: true })).toEqual({
      mic: 'idle',
      micEnabled: false,
      action: 'stop',
      sendEnabled: false,
    })
  })

  it('语音不可用且回复中：action 仍为 stop', () => {
    expect(composerButtons({ ...base, voiceAvailable: false, working: true })).toEqual({
      mic: 'hidden',
      micEnabled: false,
      action: 'stop',
      sendEnabled: false,
    })
  })
})
