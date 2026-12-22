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
