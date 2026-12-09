import { describe, expect, it } from 'vitest'

import { barPanels, toggleMobilePanel } from './mobileBar'

// The regression these lock down (20995ba): the bar was filtered to the open tab
// set, so a panel outside the defaults had no way in and closing the active panel
// erased its own icon.

describe('barPanels', () => {
  it('lists every panel, whatever is open', () => {
    const all = ['agents', 'channels', 'chat', 'git', 'terminal'].map((id) => ({ id }))
    expect(barPanels(all).map((panel) => panel.id)).toEqual(['agents', 'channels', 'chat', 'git', 'terminal'])
  })

  it('keeps a panel in the bar when it is not open', () => {
    const all = ['agents', 'chat', 'git'].map((id) => ({ id }))
    const open = ['agents']
    // The only argument is the full list: nothing here can narrow it by `open`.
    expect(barPanels(all)).toHaveLength(3)
    expect(open).not.toEqual(expect.arrayContaining(['git']))
  })
})

describe('toggleMobilePanel', () => {
  it('opens a panel that is not in the set and shows it', () => {
    expect(toggleMobilePanel(['agents'], 'agents', 'git')).toEqual({
      tabs: ['agents', 'git'],
      active: 'git',
    })
  })

  it('shows an open panel that is not the active one', () => {
    expect(toggleMobilePanel(['agents', 'git'], 'agents', 'git')).toEqual({
      tabs: ['agents', 'git'],
      active: 'git',
    })
  })

  it('closes the active panel and leaves the rest alone', () => {
    expect(toggleMobilePanel(['agents', 'git'], 'git', 'git')).toEqual({
      tabs: ['agents'],
      active: null,
    })
  })

  it('closing a panel does not make it unreachable: the bar still has it', () => {
    const all = ['agents', 'git'].map((id) => ({ id }))
    const after = toggleMobilePanel(['agents', 'git'], 'git', 'git')
    expect(after.tabs).not.toContain('git')
    expect(barPanels(all).map((panel) => panel.id)).toContain('git')
  })
})
