import { describe, expect, it } from 'vitest'

import { defaultMobileActive, defaultMobileTabs, MOBILE_DEFAULT_TABS } from './mobileTabs'

const ALL = [
  'agents',
  'chat',
  'channel',
  'files',
  'tasks',
  'channel-members',
  'business.tasks',
  'git',
  'terminal',
  'user-config',
]

describe('defaultMobileTabs', () => {
  it('opens with the conversation and the group chat, then the rest of the strip', () => {
    expect(defaultMobileTabs(ALL)).toEqual([...MOBILE_DEFAULT_TABS])
    // The group chat is a panel of its own, so a phone carries both faces; the
    // roster is a drawer under the group header, never a tab.
    expect(defaultMobileTabs(ALL).slice(0, 4)).toEqual(['agents', 'chat', 'channel', 'files'])
    expect(defaultMobileTabs(ALL)).not.toContain('channel-members')
    // The retired goal panel is not a default tab on a phone either.
    expect(MOBILE_DEFAULT_TABS).not.toContain('tasks')
  })

  it('drops a default the manifest does not ship, and falls back to its first panel', () => {
    expect(defaultMobileTabs(['agents', 'chat', 'files'])).toEqual(['agents', 'chat', 'files'])
    expect(defaultMobileTabs(['only-one'])).toEqual(['only-one'])
  })
})

describe('defaultMobileActive', () => {
  it('opens on the conversation when it is in the set', () => {
    expect(defaultMobileActive([...MOBILE_DEFAULT_TABS])).toBe('chat')
  })

  it('falls back to the first tab when the conversation is absent', () => {
    expect(defaultMobileActive(['agents', 'files'])).toBe('agents')
  })
})
