import { describe, expect, it } from 'vitest'

import { migratePanelID } from './layout'

describe('migratePanelID', () => {
  it('folds the three business panels into one task panel', () => {
    expect(migratePanelID('bu-list')).toBe('business.tasks')
    expect(migratePanelID('bu-inbox')).toBe('business.tasks')
    expect(migratePanelID('bu-runs')).toBe('business.tasks')
    expect(migratePanelID('business.workflows')).toBe('business.tasks')
    expect(migratePanelID('business.inbox')).toBe('business.tasks')
  })

  it('drops the two panels that no longer exist', () => {
    expect(migratePanelID('bu-library')).toBeNull()
    expect(migratePanelID('bu-checks')).toBeNull()
  })

  it('leaves every other id alone', () => {
    expect(migratePanelID('chat')).toBe('chat')
    expect(migratePanelID('business.tasks')).toBe('business.tasks')
  })
})
