import { describe, expect, it } from 'vitest'
import { agentRowStatus } from './agentRowStatus'

const none = { running: false, awaiting: false, unread: false }

describe('agentRowStatus', () => {
  it('a pending question wins over a running turn', () => {
    expect(agentRowStatus({ ...none, running: true, awaiting: true })?.tone).toBe('awaiting')
  })

  it('a running turn wins over unread', () => {
    expect(agentRowStatus({ ...none, running: true, unread: true })?.tone).toBe('running')
  })

  it('unread is shown when nothing runs', () => {
    expect(agentRowStatus({ ...none, unread: true })).toEqual({
      tone: 'unread',
      dot: 'bg-success',
      labelKey: 'agent.tabs.unread',
    })
  })

  it('nothing to say leaves the line empty', () => {
    expect(agentRowStatus(none)).toBeNull()
  })
})
