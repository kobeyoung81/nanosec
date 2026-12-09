import { describe, expect, it } from 'vitest'
import { trailingAction, type TrailingActionInput } from './trailingAction'

const base: TrailingActionInput = {
  working: false,
  voice: 'idle',
  voiceAvailable: true,
  hasDraft: false,
  hasAttachments: false,
}

describe('trailingAction', () => {
  it('shows Stop while the agent has a turn in flight', () => {
    expect(trailingAction({ ...base, working: true })).toBe('stop-turn')
  })

  it('shows Stop while a long-running goal is executing, even with no local turn', () => {
    // A goal round is dispatched by the scheduler: this tab never sent the
    // message, so `working` is false while the agent is plainly busy. Without
    // this the red square was not on screen when the reader needed it.
    expect(trailingAction({ ...base, working: false, goalRunning: true })).toBe('stop-turn')
  })

  it('prefers Stop over the microphone while a goal runs', () => {
    expect(trailingAction({ ...base, goalRunning: true })).toBe('stop-turn')
  })

  it('sends when there is text and nothing is running', () => {
    expect(trailingAction({ ...base, hasDraft: true })).toBe('send')
  })

  it('offers the microphone on an empty idle composer', () => {
    expect(trailingAction(base)).toBe('mic')
  })

  it('keeps the recorder while dictation owns the slot', () => {
    expect(trailingAction({ ...base, voice: 'recording' })).toBe('mic-active')
  })

  it('shows the spinner while dictation is being transcribed', () => {
    expect(trailingAction({ ...base, voice: 'finalizing' })).toBe('spinner')
  })
})
