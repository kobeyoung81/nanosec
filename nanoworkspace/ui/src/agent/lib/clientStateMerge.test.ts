import { describe, expect, it } from 'vitest'

import { parseStoredLayout } from './clientStateMerge'

const sizes = { leftPct: 18, rightPct: 26, bottomPct: 34 }

function layout(slots: Record<string, { tabs: string[]; active: string | null }>) {
  return {
    v: 1,
    slots: {
      left: { tabs: [], active: null },
      center: { tabs: [], active: null },
      right: { tabs: [], active: null },
      bottom: { tabs: [], active: null },
      ...slots,
    },
    sizes,
    lastSlot: {},
    hiddenSlots: {},
  }
}

describe('parseStoredLayout with the merged business panel', () => {
  it('moves it out of a side dock into the centre, and dedupes the two old ids', () => {
    const parsed = parseStoredLayout(layout({
      left: { tabs: ['agents', 'business.workflows', 'business.inbox'], active: 'business.inbox' },
      center: { tabs: ['chat'], active: 'chat' },
    }))
    expect(parsed?.slots.left.tabs).toEqual(['agents'])
    expect(parsed?.slots.center.tabs).toEqual(['chat', 'business.tasks'])
    // It was the active side panel, so it stays on screen after the move.
    expect(parsed?.slots.center.active).toBe('business.tasks')
    expect(parsed?.lastSlot['business.tasks']).toBe('center')
  })

  it('leaves a layout that never had the panel alone', () => {
    const parsed = parseStoredLayout(layout({
      left: { tabs: ['agents'], active: 'agents' },
      center: { tabs: ['chat'], active: 'chat' },
    }))
    expect(parsed?.slots.center.tabs).toEqual(['chat'])
    expect(parsed?.slots.center.active).toBe('chat')
  })

  it('keeps a business panel that is already in the centre', () => {
    const parsed = parseStoredLayout(layout({
      center: { tabs: ['chat', 'business.tasks'], active: 'business.tasks' },
    }))
    expect(parsed?.slots.center.tabs).toEqual(['chat', 'business.tasks'])
    expect(parsed?.slots.center.active).toBe('business.tasks')
  })
})
