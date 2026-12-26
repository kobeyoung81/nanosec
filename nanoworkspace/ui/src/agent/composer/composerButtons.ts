// What the composer's trailing controls show: a microphone slot and an action
// slot, decided together.
//
// The composer used to put one control in one slot: the same position was the
// microphone, the send button, Stop, the dictation spinner, as the state
// changed. Splitting the slot in two means a person can start dictation with
// text already typed, and can still see the microphone (disabled) while the
// agent is working. Keeping the decision in a pure function is what makes the
// combination testable.

import type { VoicePhase } from '../voice/useRealtimeVoice'

export type MicSlot = 'hidden' | 'idle' | 'active' | 'busy'
export type ActionSlot = 'send' | 'stop'

export type ComposerButtonsInput = {
  /** The agent has a turn in flight (the action slot shows Stop). */
  working: boolean
  /** Where the dictation session is. */
  voice: VoicePhase
  /** The microphone can be used: browser support and a configured platform. */
  voiceAvailable: boolean
  /** Any text in the box — typed, or produced by dictation. */
  hasDraft: boolean
  /** Attachments already staged (images or videos). */
  hasAttachments: boolean
  /** The turn may be sent at all (connected). */
  canSend: boolean
  /** An upload is running; Send waits for it. */
  uploading: boolean
}

export type ComposerButtons = {
  mic: MicSlot
  micEnabled: boolean
  action: ActionSlot
  sendEnabled: boolean
}

export function composerButtons(input: ComposerButtonsInput): ComposerButtons {
  const hasContent = input.hasDraft || input.hasAttachments

  let mic: MicSlot
  if (!input.voiceAvailable) {
    mic = 'hidden'
  } else if (
    input.voice === 'connecting' ||
    input.voice === 'recording' ||
    input.voice === 'reconnecting'
  ) {
    mic = 'active'
  } else if (input.voice !== 'idle') {
    mic = 'busy'
  } else {
    mic = 'idle'
  }

  const micEnabled = mic === 'active' ? true : mic === 'idle' ? input.canSend && !input.working : false

  const action: ActionSlot = input.working ? 'stop' : 'send'
  const sendEnabled =
    action === 'send' && input.canSend && hasContent && !input.uploading && input.voice === 'idle'

  return { mic, micEnabled, action, sendEnabled }
}
