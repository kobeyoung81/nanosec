import { describe, expect, it } from 'vitest'

import { migratePanelID, togglePlugin } from './layout'
import type { WorkbenchLayout } from './types'

describe('migratePanelID', () => {
  it('folds the three business panels into one task panel', () => {
    expect(migratePanelID('bu-list')).toBe('business.tasks')
    expect(migratePanelID('bu-inbox')).toBe('business.tasks')
    expect(migratePanelID('bu-runs')).toBe('business.tasks')
    expect(migratePanelID('business.workflows')).toBe('business.tasks')
    expect(migratePanelID('business.inbox')).toBe('business.tasks')
  })

  it('drops the panels that no longer exist', () => {
    expect(migratePanelID('bu-library')).toBeNull()
    expect(migratePanelID('bu-checks')).toBeNull()
    // The long-running goal panel (id "tasks") is retired; a stored layout keeps
    // no trace of it.
    expect(migratePanelID('tasks')).toBeNull()
  })

  it('leaves every other id alone', () => {
    expect(migratePanelID('chat')).toBe('chat')
    expect(migratePanelID('business.tasks')).toBe('business.tasks')
  })
})

// The activity bar is the third way into a dock: besides the header control and
// the layout switch, clicking a panel icon must be able to reveal a dock that is
// hidden. Before this, `togglePlugin` never read `hiddenSlots`, so on a hidden
// dock the first click only reshuffled tabs inside an invisible region.
describe('togglePlugin', () => {
  const defs = { files: 'right', git: 'right', agents: 'left', terminal: 'bottom', chat: 'center', board: 'center' } as const

  function makeLayout(patch: Partial<WorkbenchLayout> = {}): WorkbenchLayout {
    return {
      v: 1,
      docks: {
        left: { tabs: [], active: null },
        center: { tabs: ['chat'], active: 'chat' },
        right: { tabs: [], active: null },
        bottom: { tabs: [], active: null },
        ...patch.docks,
      },
      sizes: { leftPct: 18, rightPct: 22, bottomPct: 30 },
      lastSlot: {},
      hiddenSlots: {},
      ...patch,
    }
  }

  it('reveals the dock and keeps the active panel in place (T1)', () => {
    const layout = makeLayout({
      docks: { ...makeLayout().docks, right: { tabs: ['files'], active: 'files' } },
      hiddenSlots: { right: true },
    })
    expect(togglePlugin(layout, 'files', defs)).toBe('right')
    expect(layout.hiddenSlots.right).toBe(false)
    expect(layout.docks.right.tabs).toEqual(['files'])
    expect(layout.docks.right.active).toBe('files')
  })

  it('reveals the dock and activates an inactive tab (T2)', () => {
    const layout = makeLayout({
      docks: { ...makeLayout().docks, right: { tabs: ['files', 'git'], active: 'files' } },
      hiddenSlots: { right: true },
    })
    expect(togglePlugin(layout, 'git', defs)).toBe('right')
    expect(layout.hiddenSlots.right).toBe(false)
    expect(layout.docks.right.active).toBe('git')
    expect(layout.docks.right.tabs).toEqual(['files', 'git'])
  })

  it('reveals a hidden dock when the panel is opened from lastSlot (T3)', () => {
    const layout = makeLayout({ lastSlot: { git: 'right' }, hiddenSlots: { right: true } })
    expect(togglePlugin(layout, 'git', defs)).toBe('right')
    expect(layout.hiddenSlots.right).toBe(false)
    expect(layout.docks.right.tabs).toEqual(['git'])
    expect(layout.docks.right.active).toBe('git')
  })

  it('reveals a hidden dock when the panel is opened from defaults (T4)', () => {
    const layout = makeLayout({ hiddenSlots: { right: true } })
    expect(togglePlugin(layout, 'git', defs)).toBe('right')
    expect(layout.hiddenSlots.right).toBe(false)
    expect(layout.docks.right.tabs).toEqual(['git'])
    expect(layout.docks.right.active).toBe('git')
  })

  it('still removes the active panel of a visible dock (T5)', () => {
    const layout = makeLayout({
      docks: { ...makeLayout().docks, right: { tabs: ['files'], active: 'files' } },
    })
    expect(togglePlugin(layout, 'files', defs)).toBe('right')
    expect(layout.docks.right.tabs).toEqual([])
    expect(layout.hiddenSlots.right).toBeUndefined()
  })

  it('still only activates an inactive panel of a visible dock (T6)', () => {
    const layout = makeLayout({
      docks: { ...makeLayout().docks, right: { tabs: ['files', 'git'], active: 'files' } },
    })
    expect(togglePlugin(layout, 'git', defs)).toBe('right')
    expect(layout.docks.right.active).toBe('git')
    expect(layout.docks.right.tabs).toEqual(['files', 'git'])
  })

  it('applies to the left dock too (T7)', () => {
    const layout = makeLayout({
      docks: { ...makeLayout().docks, left: { tabs: ['agents'], active: 'agents' } },
      hiddenSlots: { left: true },
    })
    expect(togglePlugin(layout, 'agents', defs)).toBe('left')
    expect(layout.hiddenSlots.left).toBe(false)
    expect(layout.docks.left.tabs).toEqual(['agents'])
  })

  it('applies to the bottom dock too (T8)', () => {
    const layout = makeLayout({
      docks: { ...makeLayout().docks, bottom: { tabs: ['terminal'], active: 'terminal' } },
      hiddenSlots: { bottom: true },
    })
    expect(togglePlugin(layout, 'terminal', defs)).toBe('bottom')
    expect(layout.hiddenSlots.bottom).toBe(false)
    expect(layout.docks.bottom.tabs).toEqual(['terminal'])
  })

  it('never touches the dock sizes (T9)', () => {
    const layout = makeLayout({
      docks: { ...makeLayout().docks, right: { tabs: ['files'], active: 'files' } },
      hiddenSlots: { right: true },
    })
    const before = { ...layout.sizes }
    togglePlugin(layout, 'files', defs)
    togglePlugin(layout, 'files', defs)
    expect(layout.sizes).toEqual(before)
  })

  it('has no hidden flag for the centre dock (T11)', () => {
    const layout = makeLayout({ hiddenSlots: { right: true } })
    expect(togglePlugin(layout, 'board', defs)).toBe('center')
    expect(layout.docks.center.tabs).toEqual(['chat', 'board'])
    expect(layout.docks.center.active).toBe('board')
    expect(layout.hiddenSlots).toEqual({ right: true })
  })

  it('does not write the flag when the dock is already visible (T12)', () => {
    const layout = makeLayout()
    expect(togglePlugin(layout, 'git', defs)).toBe('right')
    expect(layout.docks.right.tabs).toEqual(['git'])
    expect('right' in layout.hiddenSlots).toBe(false)
  })

  it('is a reveal on the first click and a removal on the second (T10)', () => {
    const layout = makeLayout({
      docks: { ...makeLayout().docks, right: { tabs: ['files'], active: 'files' } },
      hiddenSlots: { right: true },
    })
    togglePlugin(layout, 'files', defs)
    expect(layout.docks.right.tabs).toEqual(['files'])
    togglePlugin(layout, 'files', defs)
    expect(layout.docks.right.tabs).toEqual([])
  })
})
